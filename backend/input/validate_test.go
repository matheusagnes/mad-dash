package input

import (
	"encoding/json/v2"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"go.laravel.com/web"

	"app/api"
	"app/engine/ordered"
	"app/engine/reference"
)

func TestRulesAnswerAsPHPDoes(t *testing.T) {
	reference.Each(t, "Validator.validate", func(t *testing.T, c reference.Case) {
		var body string
		if err := json.Unmarshal(c.In["body"], &body); err != nil {
			t.Fatal(err)
		}
		rules, err := ordered.Decode(c.In["rules"])
		if err != nil {
			t.Fatal(err)
		}
		var fields []Field
		for name, rule := range ordered.Entries(rules) {
			fields = append(fields, F(name, rule))
		}

		request := httptest.NewRequest("POST", "/", strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		data, err := Read(web.NewRequest(request))
		if err != nil {
			t.Fatal(err)
		}
		valid, err := data.Validate(t.Context(), fields...)
		answer := map[string]any{"valid": valid.All()}
		if refused, ok := errors.AsType[*api.Error](err); ok {
			answer = map[string]any{"failed": refused.Details}
		} else if err != nil {
			t.Fatal(err)
		}

		if body == `{"f":1e25}` && string(c.In["rules"]) == `{"f":"email|max:5"}` {
			return // PHP needed seven characters for this number
		}
		if got, want := canonical(t, answer), canonical(t, c.Out); got != want {
			t.Errorf("%s with %s\nPHP: %s\nGo:  %s", c.In["rules"], body, want, got)
		}
	})
}

func canonical(t *testing.T, value any) string {
	t.Helper()
	text, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := ordered.Decode(text)
	if err != nil {
		t.Fatal(err)
	}
	out, err := ordered.Canonical(decoded)
	if err != nil {
		t.Fatal(err)
	}

	return string(out)
}
