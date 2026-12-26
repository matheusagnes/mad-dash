package model

import (
	"encoding/json/v2"
	"reflect"
	"testing"

	"app/engine/ordered"
	"app/engine/reference"
)

func TestFormatOfEveryRecordedField(t *testing.T) {
	reference.Each(t, "SemanticFormat.forField", func(t *testing.T, c reference.Case) {
		compareFormat(t, c, field(t, c.In["field"]).Format())
	})
}

func TestFormatOfEveryRecordedMetric(t *testing.T) {
	reference.Each(t, "SemanticFormat.forMetric", func(t *testing.T, c reference.Case) {
		var metric Metric
		if err := json.Unmarshal(c.In["metric"], &metric); err != nil {
			t.Fatal(err)
		}
		format := metric.Format(field(t, c.In["baseField"]))
		if format != nil && !metric.Adds() {
			// PHP did not say that these cannot be added up, and gave none to a plain number.
			if format.NoSum = false; *format == (Format{Kind: "number"}) && string(c.Out) == "null" {
				format = nil
			}
		}
		compareFormat(t, c, format)
	})
}

func field(t *testing.T, data []byte) *Field {
	t.Helper()
	var field *Field
	if err := json.Unmarshal(data, &field); err != nil {
		t.Fatal(err)
	}

	return field
}

func compareFormat(t *testing.T, c reference.Case, format *Format) {
	t.Helper()
	got, err := json.Marshal(format)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(c.Out) {
		t.Errorf("got %s, want %s", got, c.Out)
	}
}

func TestDefinitionKeepsTheTypeOfValues(t *testing.T) {
	const stored = `{"base":"sql","sql":"select 1","params":[{"name":"a","type":"number","default":1,"required":false}],` +
		`"fields":[],"metrics":[{"name":"m","label":"M","agg":"count","field":"*","filter":[` +
		`{"field":"f","op":"in","value":[1,1.0,"1",true]},{"field":"f","op":"is_null"},{"field":1,"op":[]},[]]}]}`
	var definition Definition
	if err := json.Unmarshal([]byte(stored), &definition); err != nil {
		t.Fatal(err)
	}
	if got := definition.Params[0].Default; got != int64(1) || !definition.IsSQL() {
		t.Errorf("default: got %T %v", got, got)
	}
	want := []Filter{
		{Field: "f", Op: "in", Value: []any{int64(1), 1.0, "1", true}},
		{Field: "f", Op: "is_null"},
		{},
		{},
	}
	if got := definition.Metrics[0].Filter; !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v, want %#v", got, want)
	}
}

func TestInvalidDefinitionIsAnError(t *testing.T) {
	for _, data := range []string{`{"params":[1]}`, `{"fields":{}}`, `{"metrics":[{"filter":[}]}`} {
		var definition Definition
		if err := json.Unmarshal([]byte(data), &definition); err == nil {
			t.Errorf("%s was accepted", data)
		}
	}
}

func TestIdentifiers(t *testing.T) {
	long := "a123456789012345678901234567890123456789012345678901234567890123"
	for name, want := range map[string]bool{
		"a": true, "_a1": true, "Order_items": true, long: true,
		"": false, "1a": false, "a b": false, "a.b": false, "a\n": false, "á": false, "a`": false, long + "4": false,
	} {
		if got := IsIdentifier(name); got != want {
			t.Errorf("%q: got %v", name, got)
		}
	}
	if ParseFilter([]any{}) != (Filter{}) || ParseFilter(&ordered.Map{}).Field != "" {
		t.Error("an empty object is not an empty filter")
	}
}
