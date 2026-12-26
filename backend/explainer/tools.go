package explainer

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"maps"
	"reflect"
	"slices"
	"strings"

	"go.laravel.com/lang"

	"app/api"
	"app/boards"
	"app/engine/dashboard"
	"app/engine/failure"
	"app/engine/insight"
	"app/engine/llm"
	"app/engine/ordered"
	"app/engine/sheet"
	"app/outside"
	"app/services"
	"app/sources"
	"app/tenant"
)

var (
	ofWidget = map[string]any{"type": "string", "description": "ULID of a widget, from list_dashboard_widgets."}
	filters  = "Values of adjustable filters by their key, for example {\"country\":\"BR\"}. " +
		"A date_range takes two dates, as in 2026-07-01..2026-07-31, or a period, as in last-30-days, last-1-month, this-month, year-to-date or last-30-days-from-1-year-ago. "
)

func object(properties map[string]any, required ...string) map[string]any {
	return map[string]any{"type": "object", "properties": properties, "required": append([]string{}, required...)}
}

func values(description string) map[string]any {
	return map[string]any{
		"type": "object", "description": description,
		"additionalProperties": map[string]any{"type": []string{"string", "number", "boolean"}},
	}
}

var functions = []llm.Function{
	{
		Name: "list_dashboard_widgets", Schema: object(map[string]any{}),
		Description: "The name of the dashboard, and its widgets. Nothing outside of it can be read.",
	},
	{
		Name: "list_dashboard_filters", Schema: object(map[string]any{}),
		Description: "The filters of the dashboard: the ones you may set, with their options, and the locked ones, which always apply.",
	},
	{
		Name:        "read_widget",
		Schema:      object(map[string]any{"widgetUlid": ofWidget, "filters": values(filters + "Leave it out for what the person sees at first.")}, "widgetUlid"),
		Description: "The numbers of a widget, as series with what changed from the first point to the last, and as a table. `appliedFilters` has the filters that did apply.",
	},
	{
		Name: "compare_periods",
		Schema: object(map[string]any{
			"widgetUlid": ofWidget, "current": values(filters), "baseline": values(filters + "They are for what to compare with."),
		}, "widgetUlid", "current", "baseline"),
		Description: "The same widget with two different values of its filters, and what changed between them.",
	},
}

// reader runs the tools for one question.
type reader struct {
	visit    *outside.Visit
	document *boards.Document
	limits   *services.VisitorSettings
	reads    int
}

type arguments struct {
	Widget                     string `json:"widgetUlid"`
	Filters, Current, Baseline sent
}

// sent are values for the filters. Some models write an object as a text.
type sent map[string]any

func (s *sent) UnmarshalJSONFrom(decoder *jsontext.Decoder) error {
	value, err := decoder.ReadValue()
	if err != nil {
		return err
	}
	var text string
	if value.Kind() == '"' && json.Unmarshal(value, &text) == nil {
		value = jsontext.Value(text)
	}
	*s = sent{}
	decoded, err := ordered.Decode(value)
	if err != nil {
		return nil // nothing was asked for, and the locks hold
	}
	for name, one := range ordered.Entries(decoded) {
		switch one.(type) {
		case string, bool, int64, float64:
			(*s)[name] = one
		}
	}

	return nil
}

func (r *reader) run(ctx context.Context, call llm.Call) llm.Result {
	ctx = sources.WithoutPersonal(ctx)
	answer, err := r.answer(ctx, call)
	if err == nil {
		var written []byte
		if written, err = json.Marshal(answer, json.Deterministic(true)); err == nil {
			return llm.Result{Value: written}
		}
	}

	return refusal(ctx, err)
}

type listed struct {
	Dashboard   string                   `json:"dashboard"`
	Description *string                  `json:"description"`
	Widgets     []boards.PublishedWidget `json:"widgets"`
}

func (r *reader) answer(ctx context.Context, call llm.Call) (any, error) {
	var sent arguments
	if err := json.Unmarshal(call.Arguments, &sent, json.MatchCaseInsensitiveNames(true)); err != nil {
		return nil, failure.New(failure.InvalidParams, "The arguments do not follow the schema.", nil)
	}
	switch call.Name {
	case "list_dashboard_widgets":
		published := r.document.Published()

		return listed{published.Name, published.Description, published.Widgets}, nil
	case "list_dashboard_filters":
		return r.filters()
	case "read_widget":
		return r.read(ctx, sent.Widget, sent.Filters)
	case "compare_periods":
		return r.compare(ctx, &sent)
	}

	return nil, failure.New(failure.InvalidParams, "There is no such tool.", nil)
}

// refusal tells only what somebody outside may know: a database that fails says how it is
// made.
func refusal(ctx context.Context, err error) llm.Result {
	code, message := "query.failed", "This widget could not be read right now."
	if known, ok := errors.AsType[*api.Error](err); ok && known.Code == api.EmbedWidgetOutOfScope {
		code, message = known.Code, known.Message
	} else if known, ok := errors.AsType[*failure.Error](err); ok && known.Code == failure.InvalidParams {
		code, message = known.Code, known.Message
	} else if ctx.Err() == nil {
		slog.WarnContext(ctx, "The assistant of a visitor could not read a widget.", "error", err)
	}
	written, err := json.Marshal(map[string]any{"error": map[string]string{"code": code, "message": message}})
	if err != nil {
		written = []byte(`{}`)
	}

	return llm.Result{Value: written, Failed: true}
}

type filter struct {
	Key        string             `json:"key"`
	Label      string             `json:"label"`
	Type       string             `json:"type"`
	Adjustable bool               `json:"adjustable"`
	Default    any                `json:"default,omitzero"`
	Options    []dashboard.Option `json:"options,omitzero"`
}

const maxOptions = 100

// filters does not tell the value of a locked one, nor what else it could have been.
func (r *reader) filters() (any, error) {
	reached, err := r.document.Reached()
	if err != nil {
		return nil, err
	}
	shown, err := r.document.Shown(reached, r.visit.Access(r.document))
	if err != nil {
		return nil, err
	}
	all := make([]filter, len(shown))
	for i, one := range shown {
		all[i] = filter{Key: one.Key, Label: one.Label, Type: string(one.Type), Adjustable: !one.Locked}
		if !one.Locked {
			all[i].Default, all[i].Options = one.Default, one.Options[:min(len(one.Options), maxOptions)]
		}
	}

	return map[string]any{"filters": all}, nil
}

type reading struct {
	Widget     named            `json:"widget"`
	Applied    map[string]any   `json:"appliedFilters"`
	Series     []insight.Series `json:"series"`
	MoreSeries bool             `json:"moreSeries,omitzero"`
	Table      *table           `json:"table"`
	Rows       int              `json:"rowCount"`
	Incomplete bool             `json:"incomplete"`
}

type named struct {
	ULID  string `json:"ulid"`
	Name  string `json:"name"`
	Chart string `json:"chart"`
}

type table struct {
	Headers []string   `json:"headers"`
	Rows    [][]string `json:"rows"`
	Total   int        `json:"total"`
}

func (r *reader) read(ctx context.Context, ulid string, sent sent) (*reading, error) {
	if r.reads++; r.reads > maxReads {
		return nil, failure.New(failure.InvalidParams, "Too many widgets were read for one question. Answer with what you have.", nil)
	}
	ulid = strings.ToLower(strings.TrimSpace(ulid))
	if !r.document.Has(ulid) {
		return nil, api.Fail(403, api.EmbedWidgetOutOfScope, "The widget is not part of the dashboard.")
	}
	card, err := r.document.Card(ctx, ulid)
	if err != nil {
		return nil, err
	}
	access := r.visit.Access(r.document)
	request := &boards.Request{
		Board: r.document.Board, Dashboard: r.visit.Dashboard, Access: access, Origin: string(r.visit.Channel),
		EmbedJTI: r.visit.EmbedJTI, Sent: dashboard.Sent{Filters: sent, Params: sent},
	}
	drawing, err := card.Draw(ctx, request)
	if err != nil {
		return nil, err
	}
	applied, err := card.Affected(ctx, request)
	if err != nil {
		return nil, err
	}
	for name := range applied {
		if _, locked := access.Locked[name]; locked || !slices.Contains(access.Allowed, name) {
			applied[name] = "(locked)"
		}
	}
	answer := drawing.Answer()
	read := &reading{
		Widget: named{ulid, card.Name, string(card.Spec.Display.Type)}, Applied: applied,
		Rows: drawing.Meta.RowCount, Incomplete: answer.Truncated || answer.CellsCut,
	}
	read.Series, read.MoreSeries = insight.Read(drawing.Block, r.limits.Series, r.limits.Points)
	if tabulated, ok := sheet.Tabulate(drawing.Block, new(tenant.Reader(ctx, lang.Locale(ctx)))); ok {
		read.Table = r.table(&tabulated)
	}

	return read, nil
}

// maxCell is for one long text, which could fill what the model reads.
const maxCell = 200

func (r *reader) table(from *sheet.Table) *table {
	to := &table{Headers: from.Headers, Rows: [][]string{}, Total: len(from.Rows)}
	for _, row := range from.Rows[:min(len(from.Rows), r.limits.Rows)] {
		texts := make([]string, len(row))
		for i, cell := range row {
			texts[i] = cell.String()
			if letters := []rune(texts[i]); len(letters) > maxCell {
				texts[i] = string(letters[:maxCell]) + "…"
			}
		}
		to.Rows = append(to.Rows, texts)
	}

	return to
}

type compared struct {
	Metric string `json:"metric"`
	Sum    delta  `json:"sum"`
	Mean   delta  `json:"mean"`
}

// delta has nil where one side has no such series, which is not zero.
type delta struct {
	Current  *float64 `json:"current"`
	Baseline *float64 `json:"baseline"`
	insight.Change
}

func deltaOf(current, baseline *float64) delta {
	return delta{current, baseline, insight.ChangeOf(baseline, current)}
}

func (r *reader) compare(ctx context.Context, sent *arguments) (any, error) {
	current, err := r.read(ctx, sent.Widget, sent.Current)
	if err != nil {
		return nil, err
	}
	baseline, err := r.read(ctx, sent.Widget, sent.Baseline)
	if err != nil {
		return nil, err
	}
	if reflect.DeepEqual(current.Applied, baseline.Applied) {
		return nil, failure.New(failure.InvalidParams,
			"Both sides have the same filters, so there is nothing to compare. Only the adjustable filters of this widget can be different.", nil)
	}
	before := map[string]insight.Series{}
	for _, series := range baseline.Series {
		before[series.Metric] = series
	}
	changes := []compared{}
	for _, now := range current.Series {
		then := before[now.Metric]
		delete(before, now.Metric)
		changes = append(changes, compared{now.Metric, deltaOf(now.Sum, then.Sum), deltaOf(now.Mean, then.Mean)})
	}
	for _, name := range slices.Sorted(maps.Keys(before)) {
		changes = append(changes, compared{name, deltaOf(nil, before[name].Sum), deltaOf(nil, before[name].Mean)})
	}
	current.Table, baseline.Table = nil, nil

	return map[string]any{"current": current, "baseline": baseline, "changes": changes}, nil
}
