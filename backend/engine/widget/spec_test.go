package widget

import (
	"encoding/json/v2"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"app/engine/failure"
	"app/engine/model"
	"app/engine/ordered"
	"app/engine/reference"
	"app/engine/sqlgen"
)

func TestEveryRecordedSpec(t *testing.T) {
	reference.Each(t, "WidgetSpecValidator.validate", func(t *testing.T, c reference.Case) {
		kind, _ := decode(t, c.In["kind"]).(string)
		engine, _ := decode(t, c.In["engine"]).(string)
		var m *sqlgen.Model
		if dataset, ok := decode(t, c.In["dataset"]).(*ordered.Map); ok {
			definition, _ := dataset.Get("$datasetModel")
			var err error
			if m, err = sqlgen.Parse(definition, engine); err != nil {
				t.Fatal(err)
			}
		}
		spec, err := ParseFor(Kind(kind), decode(t, c.In["spec"]), m, engine)
		if c.Error == nil || strings.HasPrefix(c.Error.Message, "spec.display.type must be one of") {
			// There are more types now, and the case may have one of them.
			if display, ok := decode(t, c.In["spec"]).(*ordered.Map); ok && err == nil && c.Error != nil {
				written, _ := display.Get("display")
				chosen, _ := written.(*ordered.Map).Get("type")
				if name, _ := chosen.(string); slices.Contains(Types, Type(name)) {
					return
				}
			}
			if c.Error != nil {
				c.Error.Message = "spec.display.type must be one of: " + join(Types) + "."
			}
		}
		if refusedAsRecorded(t, c, err) {
			return
		}
		roundTrip(t, spec, m, engine)
	})
}

func TestEveryRecordedGoal(t *testing.T) {
	reference.Each(t, "PeriodGoal.definition", func(t *testing.T, c reference.Case) {
		goal, err := ParseGoal(decode(t, c.In["goal"]))
		if refusedAsRecorded(t, c, err) {
			return
		}
		var want Goal
		if err := json.Unmarshal(c.Out, &want); err != nil {
			t.Fatal(err)
		}
		if *goal != want {
			t.Errorf("got %+v, want %+v", *goal, want)
		}
	})

	reference.Each(t, "PeriodGoal.assertKind", func(t *testing.T, c reference.Case) {
		kind, _ := decode(t, c.In["kind"]).(string)
		_, err := Parse(Kind(kind), decode(t, c.In["spec"]))
		if c.Error != nil {
			refusedAsRecorded(t, c, err)
		} else if err != nil && strings.Contains(err.Error(), "Period goals require") {
			t.Errorf("got %v", err)
		}
	})

	reference.Each(t, "PeriodGoal.query", func(t *testing.T, c reference.Case) {
		var recorded struct {
			Definition model.Definition `json:"$dataset"`
		}
		if err := json.Unmarshal(c.In["dataset"], &recorded); err != nil {
			t.Fatal(err)
		}
		m, err := sqlgen.Prepare(recorded.Definition)
		if err != nil {
			t.Fatal(err)
		}
		question, err := sqlgen.ParseQuestion(decode(t, c.In["query"]))
		if err != nil {
			if c.Error == nil {
				t.Errorf("got %v", err)
			}

			return // refused before the goal is read
		}
		spec := &Spec{Kind: Model, Query: &question}
		if written, ok := decode(t, c.In["spec"]).(*ordered.Map).Get("goal"); ok {
			spec.Goal, err = ParseGoal(written)
		}
		var got sqlgen.Question
		if err == nil {
			got, err = spec.Question(m)
		}
		if refusedAsRecorded(t, c, err) {
			return
		}
		want, err := sqlgen.ParseQuestion(decode(t, c.Out))
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("got %+v, want %s", got, c.Out)
		}
	})
}

// roundTrip: what was accepted is stored, read again, and is the same.
func roundTrip(t *testing.T, spec *Spec, m *sqlgen.Model, engine string) {
	t.Helper()
	text := stored(t, spec)
	again, err := ParseFor(spec.Kind, decode(t, []byte(text)), m, engine)
	if err != nil {
		t.Fatalf("%s was stored and then refused: %v", text, err)
	}
	if got := stored(t, again); got != text {
		t.Errorf("%s became %s", text, got)
	}
}

func stored(t *testing.T, spec *Spec) string {
	t.Helper()
	text, err := json.Marshal(spec, json.Deterministic(true))
	if err != nil {
		t.Fatal(err)
	}

	return string(text)
}

// clearer are the refusals that say something else than PHP, by what it said.
var clearer = map[string]string{
	// A click may go down through levels, or do nothing.
	"spec.display.drill.mode must be one of: filter, dashboard, url.": "spec.display.drill.mode must be one of: filter, dashboard, url, levels, none.",
	// Of a goal over {"metrics": "revenue"}: PHP counted what is not a list.
	"A period goal needs one metric and no grouping.": `"metrics" must be a list.`,
	// There is one more type.
	"spec.display.type must be one of: kpis, bar, bars, line, area, donut, gauge, funnel, table, list, progress, scatter, combo, trend, stages.": "spec.display.type must be one of: kpis, bar, bars, line, area, donut, gauge, funnel, table, list, progress, scatter, combo, trend, stages, histogram.",
}

func refusedAsRecorded(t *testing.T, c reference.Case, err error) bool {
	t.Helper()
	if c.Error == nil {
		if err != nil {
			t.Fatalf("got %v", err)
		}

		return false
	}
	var refused *failure.Error
	if !errors.As(err, &refused) {
		t.Fatalf("got %v, want %s", err, c.Error.Message)
	}
	if message, ok := clearer[c.Error.Message]; ok && refused.Message == message {
		return true
	}
	details, err := json.Marshal(refused.Details)
	if err != nil {
		t.Fatal(err)
	}
	if refused.Code != c.Error.Code || refused.Status != c.Error.Status || refused.Message != c.Error.Message ||
		string(details) != string(c.Error.Details) {
		t.Errorf("got %d %v %s, want %+v %s", refused.Status, refused, details, c.Error, c.Error.Details)
	}

	return true
}

func decode(t testing.TB, data []byte) any {
	t.Helper()
	value, err := ordered.Decode(data)
	if err != nil {
		t.Fatalf("%s: %v", data, err)
	}

	return value
}

func TestTheLookOfAQuestionIsAboutItsColumns(t *testing.T) {
	number := &model.Format{Kind: "number"}
	spec := Spec{
		Query: &sqlgen.Question{
			Dimensions: []sqlgen.Dimension{{Field: "country"}}, Metrics: []string{"revenue"},
			Filters:      []model.Filter{{Field: "salary"}},
			Calculations: []sqlgen.Calculation{{Name: "share", Metric: "revenue"}},
		},
	}
	style := Style{
		Labels: map[string]string{"country": "Country", "salary": "Pay"}, Formats: map[string]*model.Format{"share": number, "gone": number},
		ComboRoles: map[string]Role{"gone": "line"}, Align: map[string]Side{"revenue": "right", "gone": "left"},
		Conditions: []Condition{{Col: "revenue"}, {Col: "gone"}, {Col: "revenue", ValueCol: "gone"}},
		Goals:      []GoalLine{{Of: "revenue"}, {}, {Col: "gone", Of: "revenue"}, {Of: "gone"}},
		GroupBy:    "gone", Totals: []string{"revenue", "gone"}, Legend: "off",
	}
	got := style.About(spec.Columns())
	want := Style{
		Labels: map[string]string{"country": "Country"}, Formats: map[string]*model.Format{"share": number},
		ComboRoles: map[string]Role{}, Align: map[string]Side{"revenue": "right"},
		Conditions: []Condition{{Col: "revenue"}}, Goals: []GoalLine{{Of: "revenue"}, {}}, Totals: []string{"revenue"}, Legend: "off",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if len(style.Conditions) != 3 || style.Conditions[1].Col != "gone" {
		t.Error("the look of the card changed too")
	}
}
