// Package formulas helps whoever writes an expression: what the language has, whether a text
// is right, and a first version of it from words. The parser of the engine is the only one
// that knows the language.
package formulas

import (
	"context"
	_ "embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"go.laravel.com/web"

	"app/aikeys"
	"app/api"
	"app/engine/expr"
	"app/engine/failure"
	"app/engine/llm"
	"app/engine/model"
	"app/engine/ordered"
	"app/input"
	"app/models"
	"app/services"
)

// Index lists the functions that an expression of each kind may use.
func Index(r *web.Request) *web.Response {
	type function struct {
		*expr.Function
		In []expr.Kind `json:"in"`
	}
	all := make([]function, len(expr.Functions))
	for i := range expr.Functions {
		all[i].Function = &expr.Functions[i]
		for _, kind := range kinds {
			if kind.Has(&expr.Functions[i]) {
				all[i].In = append(all[i].In, kind)
			}
		}
	}

	return api.OK(all)
}

var kinds = []expr.Kind{expr.OfField, expr.OfMetric, expr.OfSummary}

// asked is a formula, with the names that whoever writes it has on the screen. Nothing is
// looked for in the database, so the answer tells nothing that the person did not send.
type asked struct {
	kind  expr.Kind
	names []name
}

type name struct {
	Name   string `json:"name"`
	Label  string `json:"label"`
	Type   string `json:"type"`
	Metric bool   `json:"metric,omitzero"`
}

const mostNames = 1000

func read(r *web.Request, fields ...input.Field) (input.Data, *asked, error) {
	data, err := input.Read(r)
	if err != nil {
		return data, nil, err
	}
	data, err = data.Validate(r, append(fields,
		input.F("kind", "required|string|in:field,metric,summary"),
		input.F("names", fmt.Sprintf("present|array|list|max:%d", mostNames)),
		input.F("names.*.name", "required|string|max:200"),
		input.F("names.*.label", "sometimes|nullable|string|max:255"),
		input.F("names.*.type", "required|string|in:string,number,date,datetime,boolean"),
		input.F("names.*.metric", "sometimes|boolean"),
	)...)
	if err != nil {
		return data, nil, err
	}
	a := &asked{kind: expr.Kind(data.String("kind"))}
	items, _ := data.Get("names")
	list, _ := items.([]any)
	for _, item := range list {
		one := input.NewData(item)
		a.names = append(a.names, name{one.String("name"), one.String("label"), one.String("type"), one.Bool("metric")})
	}

	return data, a, nil
}

type checked struct {
	// Text is the formula with the spaces and the lines in place.
	Text string `json:"text"`
	// Type is of what it gives, or null when its text does not tell.
	Type *string `json:"type"`
	// Problem is null for a formula that is right.
	Problem *problem `json:"problem"`
}

type problem struct {
	Message string       `json:"message"`
	Details *ordered.Map `json:"details"` // reason, line and col, among others
}

// Check answers with what is wrong, and where. That is not an error of the request.
func Check(r *web.Request) *web.Response {
	data, a, err := read(r, input.F("text", "present|nullable|string|max:20000"))
	if err != nil {
		return web.Fail(err)
	}
	text := data.String("text")
	node, err := a.parse(text)
	if refused, ok := errors.AsType[*failure.Error](err); ok {
		return api.OK(checked{Text: text, Problem: &problem{refused.Message, refused.Details}})
	}
	if err != nil {
		return web.Fail(err)
	}
	answer := checked{Text: expr.Format(text, a.kind)}
	of := a.typeOf
	if _, whole := node.(*expr.Aggregate); whole {
		of = a.typeOfField
	}
	if kind := expr.TypeOf(node, of); kind != "" {
		answer.Type = &kind
	}

	return api.OK(answer)
}

func (a *asked) find(called string, metric bool) *name {
	for i := range a.names {
		if a.names[i].Name == called && a.names[i].Metric == metric {
			return &a.names[i]
		}
	}

	return nil
}

// typeOf is the type of a name that is not inside a summary.
func (a *asked) typeOf(called string) string { return a.typeAs(called, a.kind != expr.OfField) }

func (a *asked) typeOfField(called string) string { return a.typeAs(called, false) }

func (a *asked) typeAs(called string, metric bool) string {
	if found := a.find(called, metric); found != nil {
		return found.Type
	}

	return ""
}

func (a *asked) parse(text string) (expr.Node, error) {
	node, err := expr.ParseAs(text, a.kind)
	if err != nil {
		return nil, err
	}

	if err := a.known(node, a.kind != expr.OfField); err != nil {
		return nil, err
	}

	return node, expr.CheckSummaries(node, a.typeOfField)
}

// known refuses a name that is not there. Inside a summary the names are of fields.
func (a *asked) known(node expr.Node, metrics bool) error {
	if _, ok := node.(*expr.Aggregate); ok {
		metrics = false
	}
	if field, ok := node.(*expr.Field); ok && a.find(field.Name, metrics) == nil {
		var candidates []string
		for _, one := range a.names {
			if one.Metric == metrics {
				candidates = append(candidates, one.Name)
			}
		}
		if !metrics && a.kind == expr.OfSummary && a.find(field.Name, true) != nil {
			return expr.Refuse(node, "metric_inside", fmt.Sprintf("'%s' is a metric already. Summaries are of fields.", field.Name))
		}
		if metrics && a.kind == expr.OfSummary && a.find(field.Name, false) != nil {
			return expr.Refuse(node, "field_outside", fmt.Sprintf("'%s' is a field: say how to put its rows together, as in sum(%[1]s).", field.Name))
		}

		return expr.Refuse(node, "name", fmt.Sprintf("Unknown name '%s'.", field.Name), "suggestion", model.Suggest(field.Name, candidates))
	}
	for _, child := range expr.Children(node) {
		if err := a.known(child, metrics); err != nil {
			return err
		}
	}

	return nil
}

//go:embed instructions.md
var instructions string

// What a formula may cost.
const (
	maxTokens = 2000
	tries     = 2
	patience  = 45 * time.Second
)

// Draft writes a formula from words, with the key of the person. Only one that the parser
// takes comes out, and it goes nowhere until the person accepts it.
func Draft(r *web.Request) *web.Response {
	data, a, err := read(r,
		input.F("ask", "required|string|max:1000"),
		input.F("text", "sometimes|nullable|string|max:2000"),
	)
	if err != nil {
		return web.Fail(err)
	}
	chosen, err := aikeys.Personal(r, r.User[models.User]().ID, "", "")
	if err != nil {
		return web.Fail(err)
	}
	request, err := json.Marshal(map[string]any{
		"kind": a.kind, "names": a.names, "ask": data.String("ask"), "current": data.String("text"),
	}, json.Deterministic(true))
	if err != nil {
		return web.Fail(err)
	}
	question := chosen.Question()
	question.Instructions = instructions + a.language()
	question.MaxTokens = maxTokens
	question.Messages = []llm.Message{{Role: llm.User, Text: string(request)}}

	ctx, cancel := context.WithTimeout(r, patience)
	defer cancel()
	for range tries {
		answer, err := services.From(r).Models.Ask(ctx, question, nil)
		if refused, ok := errors.AsType[*llm.Error](err); ok {
			return web.Fail(api.Fail(http.StatusBadGateway, api.AIUnavailable, refused.Error(), map[string]string{"provider": refused.Provider}))
		}
		if err != nil {
			return web.Fail(err)
		}
		text := bare(answer.Text)
		if text == "" {
			break
		}
		_, wrong := a.parse(text)
		if wrong == nil {
			return api.OK(struct {
				Text string `json:"text"`
			}{expr.Format(text, a.kind)})
		}
		question.Messages = append(question.Messages, llm.Message{Role: llm.Assistant, Text: answer.Text},
			llm.Message{Role: llm.User, Text: "That was refused: " + wrong.Error() + ". Send the corrected formula, and nothing else."})
	}

	return web.Fail(api.Fail(http.StatusUnprocessableEntity, api.AINoFormula,
		"No formula came out of that. Say it with the names of the fields, or write it yourself."))
}

// language lists what the parser takes, so that the instructions never say something else.
func (a *asked) language() string {
	var out strings.Builder
	for i := range expr.Functions {
		f := &expr.Functions[i]
		if !a.kind.Has(f) || f.Name == "case" || f.Name == "cast" {
			continue
		}
		fmt.Fprintf(&out, "- %s(%s)", f.Name, strings.Join(f.Arguments, ", "))
		if len(f.Units) > 0 {
			fmt.Fprintf(&out, ", unit: %s", strings.Join(f.Units, " "))
		}
		out.WriteString("\n")
	}

	return out.String()
}

// bare takes a formula out of the marks that models like to put around code.
func bare(text string) string {
	text = strings.TrimSpace(text)
	if fenced, ok := strings.CutPrefix(text, "```"); ok {
		lines := strings.Split(strings.TrimSuffix(strings.TrimSpace(fenced), "```"), "\n")
		if len(lines) > 1 && !slices.ContainsFunc([]rune(strings.TrimSpace(lines[0])), func(r rune) bool { return r < 'a' || r > 'z' }) {
			lines = lines[1:] // the name of a language
		}
		text = strings.Join(lines, "\n")
	}

	return strings.TrimSpace(strings.Trim(strings.TrimSpace(text), "`"))
}
