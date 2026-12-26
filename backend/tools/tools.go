// Package tools is what an agent may do for a person, from outside or from the chat. Each
// one calls the handler that the studio calls, as that person: the rules, the limits and
// the errors are the same.
package tools

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"runtime/debug"
	"slices"
	"strings"

	"go.laravel.com/web"

	"app/api"
	"app/audit"
	"app/models"
	"app/sources"
	"app/usage"
)

type Tool struct {
	// Name is stored in the tokens that allow it, so it cannot change.
	Name        string
	Description string
	Minimum     models.Role
	// Writes is for what changes something that everybody inside already sees.
	Writes bool
	// Destructive is for what takes something away. Nobody gets it without asking.
	Destructive bool
	// Asked is for what a token has only when somebody chose it, though it takes nothing away.
	Asked bool
	// Exposes is for what lets others see more, or changes what they see.
	Exposes bool
	// Counts is for the ones whose answer has numbers of the data.
	Counts bool
	// Draws is for the ones whose answer is a card.
	Draws     bool
	Arguments []Argument

	run func(*call) (any, error)
}

type Argument struct {
	Name, Type, Description string
	Required                bool
	Enum                    []string
}

// Types of an argument, as JSON Schema names them.
const (
	text    = "string"
	integer = "integer"
	number  = "number"
	boolean = "boolean"
	object  = "object"
	list    = "array"
)

// Scope is what a person lets a program do, in few enough parts to read before agreeing.
type Scope string

const (
	ToRead   Scope = "read"
	ToWrite  Scope = "write"
	ToShare  Scope = "share"
	ToDelete Scope = "delete"
)

// Scopes are all of them, from the one that matters least.
var Scopes = []Scope{ToRead, ToWrite, ToShare, ToDelete}

func (t *Tool) Scope() Scope {
	switch {
	case t.Destructive:
		return ToDelete
	case t.Exposes:
		return ToShare
	case t.Writes:
		return ToWrite
	default:
		return ToRead
	}
}

// Find returns nil when there is no tool with the name.
func Find(name string) *Tool {
	i := slices.IndexFunc(All, func(t Tool) bool { return t.Name == name })
	if i < 0 {
		return nil
	}

	return &All[i]
}

// Names are of every tool.
func Names() []string {
	names := make([]string, len(All))
	for i := range All {
		names[i] = All[i].Name
	}

	return names
}

// MustBeChosen is for the ones that no token has by itself.
func (t *Tool) MustBeChosen() bool { return t.Destructive || t.Asked }

// Defaults are the tools that a token allows when nobody chose them.
func Defaults() []string {
	var names []string
	for i := range All {
		if !All[i].MustBeChosen() {
			names = append(names, All[i].Name)
		}
	}

	return names
}

// Schema describes the arguments, in JSON Schema.
func (t *Tool) Schema() map[string]any {
	properties, required := map[string]any{}, []string{}
	for _, argument := range t.Arguments {
		property := map[string]any{"type": argument.Type}
		if argument.Description != "" {
			property["description"] = argument.Description
		}
		if argument.Enum != nil {
			property["enum"] = argument.Enum
		}
		properties[argument.Name] = property
		if argument.Required {
			required = append(required, argument.Name)
		}
	}

	return map[string]any{"type": object, "properties": properties, "required": required, "additionalProperties": false}
}

// Result is what the agent reads. What went wrong is also an answer, with the envelope of
// the API, so that the agent can fix its own call.
type Result struct {
	JSON jsontext.Value
	// Code is the one of the error, or empty.
	Code string
	// Drawing is the whole block of a card that was drawn, for who can show it.
	Drawing jsontext.Value
}

// Run needs a request that already knows the person and the organization.
func (t *Tool) Run(r *web.Request, arguments jsontext.Value) (result Result) {
	defer func() {
		// It may run far from who recovers for the server, and would take it down.
		if panicked := recover(); panicked != nil {
			slog.ErrorContext(r, "A tool panicked.", "tool", t.Name, "panic", panicked, "stack", string(debug.Stack()))
			result = Refuse(r, fmt.Errorf("tool %s panicked", t.Name))
		}
	}()

	if refused := t.beyond(r); refused != nil {
		return *refused
	}
	read, err := t.read(arguments)
	if err != nil {
		return Refuse(r, err)
	}
	asked := &call{Request: r.WithContext(sources.WithoutPersonal(audit.ByAssistant(usage.WithoutViews(r.Context())))), sent: read}
	if t.Counts {
		if err := asked.mustBeTrusted(); err != nil {
			return Refuse(r, err)
		}
	}
	answer, err := t.run(asked)
	if err != nil {
		if web.StatusOf(err) >= http.StatusInternalServerError {
			slog.ErrorContext(r, "A tool failed.", "tool", t.Name, "error", err)
		}

		return Refuse(r, err)
	}
	body, err := json.Marshal(answer)
	if err != nil {
		return Refuse(r, err)
	}

	return Result{JSON: body, Drawing: asked.drawing}
}

// Refuse is the result of an error.
func Refuse(r *web.Request, err error) Result {
	body := api.Envelope(err)
	if body.Code == api.ResourceNotFound {
		body.Message = "No such resource in this organization, or this person may not see it. Check the ulid."
	}
	written, err := json.Marshal(map[string]any{"error": body})
	if err != nil {
		slog.ErrorContext(r, "An error cannot be written.", "error", err)
	}

	return Result{JSON: written, Code: body.Code}
}

type arguments map[string]jsontext.Value

// read checks what does not depend on the handler, which sees the rest. Null is the same
// as nothing.
func (t *Tool) read(sent jsontext.Value) (arguments, error) {
	read := arguments{}
	if len(sent) > 0 {
		if err := json.Unmarshal(sent, &read); err != nil {
			return nil, refused("", "The arguments must be a JSON object.")
		}
	}
	names := make([]string, len(t.Arguments))
	if t.Destructive && string(read["confirm"]) != "true" {
		return nil, refused("confirm", "Pass confirm: true, once the person agreed to it.")
	}
	for i, argument := range t.Arguments {
		names[i] = argument.Name
		value, ok := read[argument.Name]
		if ok && value.Kind() == 'n' {
			delete(read, argument.Name)
			ok = false
		}
		if !ok {
			if argument.Required {
				return nil, refused(argument.Name, fmt.Sprintf("The `%s` argument is required.", argument.Name))
			}

			continue
		}
		value, ok = typed(value, argument.Type)
		if !ok {
			return nil, refused(argument.Name, fmt.Sprintf("The `%s` argument must be of type %s.", argument.Name, argument.Type))
		}
		read[argument.Name] = value
	}
	for _, name := range slices.Sorted(maps.Keys(read)) {
		if !slices.Contains(names, name) {
			return nil, refused(name, fmt.Sprintf("`%s` has no `%s` argument. It takes: %s.", t.Name, name, strings.Join(names, ", ")))
		}
	}

	return read, nil
}

func typed(value jsontext.Value, want string) (jsontext.Value, bool) {
	kind := value.Kind()
	// Some clients send a document as text.
	if document := ""; kind == '"' && (want == object || want == list) && json.Unmarshal(value, &document) == nil {
		value = jsontext.Value(document)
		if !value.IsValid() {
			return nil, false
		}
		kind = value.Kind()
	}
	switch want {
	case text:
		return value, kind == '"'
	case integer, number:
		return value, kind == '0'
	case boolean:
		return value, kind == 't' || kind == 'f'
	case object:
		return value, kind == '{'
	default:
		return value, kind == '['
	}
}

func refused(field, message string) error {
	if field == "" {
		return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, message)
	}

	return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, message, map[string]string{"field": field})
}
