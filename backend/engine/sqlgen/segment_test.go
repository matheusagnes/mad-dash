package sqlgen

import (
	"reflect"
	"strings"
	"testing"

	"app/engine/model"
)

// A segment is its conditions: whoever uses it asks what they would ask by writing them.
func TestASegmentIsItsConditions(t *testing.T) {
	conditions := []model.Filter{{Field: "status", Op: "=", Value: "paid"}, {Field: "total", Op: ">", Value: int64(10)}}
	m := Shop(t, func(d *model.Definition) {
		d.Segments = []model.Segment{{Name: "good", Filter: conditions}}
		d.Metrics = append(d.Metrics,
			model.Metric{Name: "in_segment", Label: "x", Agg: model.Count, Field: model.AllRows, Filter: []model.Filter{{Field: "paid", Op: "=", Value: true}, {Segment: "good"}}},
			model.Metric{Name: "written_out", Label: "x", Agg: model.Count, Field: model.AllRows, Filter: append([]model.Filter{{Field: "paid", Op: "=", Value: true}}, conditions...)})
	})
	build := func(question string) *Query {
		query, err := Build(m, ParseText(t, question), PostgreSQL, Options{MaxRows: 10, Rows: EveryRow})
		if err != nil {
			t.Fatal(err)
		}

		return query
	}
	const written = `{"field":"status","op":"=","value":"paid"},{"field":"total","op":">","value":10}`
	for with, without := range map[string]string{
		`{"metrics":["orders"],"filters":[{"segment":"good"},{"field":"revenue","op":">","value":1}]}`: `{"metrics":["orders"],"filters":[` + written + `,{"field":"revenue","op":">","value":1}]}`,
		`{"metrics":["in_segment"]}`: `{"metrics":["written_out"]}`,
	} {
		a, b := build(with), build(without)
		if a.SQL != b.SQL || !reflect.DeepEqual(a.Args, b.Args) {
			t.Errorf("%s: got %s %v, want %s %v", with, a.SQL, a.Args, b.SQL, b.Args)
		}
	}
	// One list of conditions or the other, as the options of a filter ask.
	either := func(filters ...model.Filter) *Query {
		question := ParseText(t, `{"dimensions":["status"]}`)
		question.Any = [][]model.Filter{filters, {{Field: "paid", Op: "=", Value: true}}}
		query, err := Build(m, question, PostgreSQL, Options{MaxRows: 10, Rows: EveryRow})
		if err != nil {
			t.Fatal(err)
		}

		return query
	}
	if a, b := either(model.Filter{Segment: "good"}), either(conditions...); a.SQL != b.SQL || !reflect.DeepEqual(a.Args, b.Args) {
		t.Errorf("got %s %v, want %s %v", a.SQL, a.Args, b.SQL, b.Args)
	}
	if stored := m.Definition().Metrics; len(stored[len(stored)-2].Filter) != 2 {
		t.Errorf("the metric is stored with %v", stored[len(stored)-2].Filter)
	}
	if _, err := Build(m, ParseText(t, `{"metrics":["orders"],"filters":[{"segment":"god"}]}`), PostgreSQL, Options{Rows: EveryRow}); err == nil || !strings.HasSuffix(err.Error(), "Unknown segment 'god'.") {
		t.Errorf("got %v", err)
	}
}

func TestASegmentThatCannotBeUsedIsRefused(t *testing.T) {
	definition := Shop(t).Definition()
	definition.Segments = []model.Segment{{Name: "good", Label: "Good", Filter: []model.Filter{{Field: "total", Op: "contains", Value: "x"}}}}
	if _, err := Accept(definition, PostgreSQL); err == nil || !strings.Contains(err.Error(), "Segment 'good': Op 'contains'") {
		t.Errorf("got %v", err)
	}
}
