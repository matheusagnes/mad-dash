package pivot

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"

	"app/engine/failure"
	"app/engine/model"
	"app/engine/ordered"
	"app/engine/reference"
	"app/engine/sqlgen"
)

func TestEveryRecordedPivot(t *testing.T) {
	reference.Each(t, "PivotQueryPlanner.plan", func(t *testing.T, c reference.Case) {
		spec, err := Parse(decode(t, c.In["pivot"]))
		var plan *Plan
		if err == nil {
			params := maps.Collect(ordered.Entries(decode(t, c.In["baseParams"])))
			options := sqlgen.Options{MaxRows: 20000, Rows: scope(t, c.In["rowScope"]), Params: params}
			if limit := c.Config["limits.pivot_cells"]; limit != nil {
				read(t, limit, &options.MaxRows)
			}
			if string(c.In["rowCap"]) != "null" {
				read(t, c.In["rowCap"], &options.MaxRows)
			}
			var engine string
			read(t, c.In["engine"], &engine)
			var dataset struct {
				Definition model.Definition `json:"$dataset"`
			}
			read(t, c.In["dataset"], &dataset)
			plan, err = New(prepare(t, dataset.Definition), spec, engine, options)
		}
		if c.Error != nil {
			var refused *failure.Error
			if !errors.As(err, &refused) || refused.Code != c.Error.Code || refused.Message != c.Error.Message {
				t.Errorf("got %v, want %v", err, c.Error)
			}

			return
		}
		if err != nil {
			t.Fatal(err)
		}

		type measure struct {
			Key        string            `json:"key"`
			Label      string            `json:"label"`
			Agg        model.Aggregation `json:"agg"`
			ValueIndex int               `json:"valueIndex"`
			SumIndex   int               `json:"sumIndex,omitzero"`
			CountIndex int               `json:"countIndex,omitzero"`
			Format     *model.Format     `json:"format,omitzero"`
		}
		var want struct {
			Query struct {
				SQL      string
				Bindings jsontext.Value
			}
			RowDims, ColDims int
			Measures         []measure
		}
		read(t, c.Out, &want)
		var measures []measure
		for _, m := range plan.Measures {
			got := measure{Key: m.Key, Label: m.Label, Agg: m.Agg, ValueIndex: m.Value, Format: m.Format}
			if m.Format != nil && m.Format.NoSum { // which PHP did not say
				if got.Format.NoSum = false; *got.Format == (model.Format{Kind: "number"}) && m.Agg != model.CountDistinct {
					got.Format = nil
				}
			}
			if m.Weights != nil {
				got.SumIndex, got.CountIndex = m.Weights.Sum, m.Weights.Count
			}
			measures = append(measures, got)
		}
		gotJSON, _ := json.Marshal(measures)
		wantJSON, _ := json.Marshal(want.Measures)
		if string(gotJSON) != string(wantJSON) || plan.Rows != want.RowDims || plan.Columns != want.ColDims {
			t.Errorf("got %d x %d, %s\nwant %d x %d, %s", plan.Rows, plan.Columns, gotJSON, want.RowDims, want.ColDims, wantJSON)
		}
		args := decode(t, want.Query.Bindings).([]any)
		if plan.Query.SQL != want.Query.SQL || !slices.Equal(plan.Query.Args, args) {
			t.Errorf("got  %s %v\nwant %s %v", plan.Query.SQL, plan.Query.Args, want.Query.SQL, args)
		}
	})
}

func TestInvalidPivots(t *testing.T) {
	for source, want := range map[string]string{
		`null`:                                                           "spec.pivot.rows must have between 1 and 3 entries.",
		`{"rows":"a"}`:                                                   "spec.pivot.rows must be a list of dimensions.",
		`{"rows":[{"field":""}]}`:                                        "spec.pivot.rows[0] must be a field name or {field, bucket?}.",
		`{"rows":["a"],"cols":["b","c","d"]}`:                            "spec.pivot.cols must have between 0 and 2 entries.",
		`{"rows":["a"],"values":[]}`:                                     "spec.pivot.values must have between 1 and 5 entries.",
		`{"rows":["a"],"values":[1]}`:                                    "spec.pivot.values[0] must be a metric name or {metric}.",
		`{"rows":["a"],"values":["m","m"]}`:                              "Duplicate pivot value metric 'm' (measure keys must be unique).",
		`{"rows":["a"],"cols":["a"],"values":["m"]}`:                     "Field 'a' appears on both pivot axes; each field may be used once.",
		`{"rows":["a"],"values":[{"metric":"m","label":1}]}`:             "spec.pivot.values[0].label must be a string.",
		`{"rows":["a"],"values":["m"],"options":[1]}`:                    "spec.pivot.options must be an object of booleans.",
		`{"rows":["a"],"values":["m"],"options":{"total":true}}`:         `Unknown pivot option "total" (use: rowTotals, colTotals, grandTotal, rowSubtotals).`,
		`{"rows":["a"],"values":["m"],"options":{"rowTotals":1}}`:        "spec.pivot.options.rowTotals must be a boolean.",
		`{"rows":["a"],"values":["m"],"filters":{"field":"a","op":"="}}`: `"filters" must be a list.`,
	} {
		_, err := Parse(decode(t, []byte(source)))
		var refused *failure.Error
		if !errors.As(err, &refused) || refused.Message != want {
			t.Errorf("%s: got %v, want %q", source, err, want)
		}
	}
}

func TestAverageBringsItsWeights(t *testing.T) {
	m := prepare(t, model.Definition{
		Primary: "o",
		Tables:  []model.Table{{Alias: "o", Name: "orders"}},
		Fields: []model.Field{
			{Name: "status", Label: "Status", Type: model.String, Table: "o", Column: "status"},
			{Name: "__pivot_sum_0", Label: "Taken", Type: model.Number, Table: "o", Column: "total"},
		},
		Metrics: []model.Metric{{
			Name: "ticket", Label: "Ticket", Agg: model.Avg, Field: "__pivot_sum_0",
			Filter: []model.Filter{{Field: "status", Op: "=", Value: "paid"}},
		}},
	})
	spec, err := Parse(decode(t, []byte(
		`{"rows":["status"],"values":[{"metric":"ticket","label":"Average"}],"options":{"rowTotals":true,"colTotals":false,"grandTotal":true,"rowSubtotals":false}}`)))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := New(m, spec, sqlgen.PostgreSQL, sqlgen.Options{MaxRows: 10, Rows: sqlgen.EveryRow})
	if err != nil {
		t.Fatal(err)
	}
	if got := plan.Measures[0]; got.Label != "Average" || *got.Weights != (Weights{2, 3}) || !*plan.Totals.Rows || *plan.Totals.Columns {
		t.Errorf("got %+v, %+v", got, plan.Totals)
	}
	if got := plan.Query.Columns; got[2].Ref != "__pivot_sum_0_" || got[3].Ref != "__pivot_count_0" {
		t.Errorf("got %+v", got)
	}
	const row = `(case when ("o"."status" = ?) then "o"."total" end)`
	want := `select "o"."status" as "d0", avg` + row + ` as "m0", sum` + row + ` as "m1", count` + row +
		` as "m2" from "orders" as "o" group by "o"."status" order by "d0" asc nulls first limit 11`
	if plan.Query.SQL != want || len(plan.Query.Args) != 3 {
		t.Errorf("got %s %v", plan.Query.SQL, plan.Query.Args)
	}

	spec.Values[0].Metric = "status"
	if _, err := New(m, spec, sqlgen.PostgreSQL, sqlgen.Options{Rows: sqlgen.EveryRow}); err == nil {
		t.Error("a field was taken as a metric")
	}
}

// The totals that the cells do not add up to are other questions.
func TestTotalsToAskFor(t *testing.T) {
	m := prepare(t, model.Definition{
		Primary: "o",
		Tables:  []model.Table{{Alias: "o", Name: "orders", Key: []string{"id"}}, {Alias: "i", Name: "items"}},
		Joins:   []model.Join{{Left: "o", Right: "i", Type: model.LeftJoin, Cardinality: model.Many, On: []model.Pair{{Left: "id", Right: "order_id"}}}},
		Fields: []model.Field{
			{Name: "status", Type: model.String, Table: "o", Column: "status"}, {Name: "city", Type: model.String, Table: "o", Column: "city"},
			{Name: "product", Type: model.String, Table: "i", Column: "product"}, {Name: "total", Type: model.Number, Table: "o", Column: "total"},
		},
		Metrics: []model.Metric{
			{Name: "revenue", Agg: model.Sum, Field: "total"}, {Name: "average", Agg: model.Avg, Field: "total"},
			{Name: "cities", Agg: model.CountDistinct, Field: "city"},
			{Name: "orders", Agg: model.Count, Field: "*"}, {Name: "ticket", Expression: "revenue / orders"},
		},
	})
	for text, want := range map[string]string{
		`{"rows":["status"],"cols":["city"],"values":["revenue","average"]}`:                                                                                       "[]",
		`{"rows":["status"],"cols":["city"],"values":["revenue","ticket"]}`:                                                                                        "[[status] [city] []]",
		`{"rows":["status"],"values":["cities"]}`:                                                                                                                  "[[]]",
		`{"rows":["status"],"values":["ticket"],"options":{"rowTotals":false,"colTotals":false,"grandTotal":false}}`:                                               "[]",
		`{"rows":["status","city"],"cols":["product"],"values":["ticket"],"options":{"rowTotals":false,"colTotals":false,"grandTotal":false,"rowSubtotals":true}}`: "[[status product] [status]]",
		// An order is in the groups of all its products.
		`{"rows":["status"],"cols":["product"],"values":["revenue"]}`:                                "[[status] [product] []]",
		`{"rows":["status"],"cols":["product"],"values":["average"]}`:                                "[[status] [product] []]",
		`{"rows":["status"],"values":["ticket"],"filters":[{"field":"revenue","op":">","value":1}]}`: "[] incomplete",
	} {
		spec, err := Parse(decode(t, []byte(text)))
		if err != nil {
			t.Fatal(err)
		}
		plan, err := New(m, spec, sqlgen.SQLite, sqlgen.Options{MaxRows: 10, Rows: sqlgen.EveryRow})
		if err != nil {
			t.Fatal(err)
		}
		asked := [][]string{}
		for _, group := range plan.Asked {
			names := []string{}
			for _, dimension := range group.Question.Dimensions {
				names = append(names, dimension.Field)
			}
			asked = append(asked, names)
		}
		got := fmt.Sprint(asked)
		if plan.Incomplete {
			got += " incomplete"
		}
		if got != want {
			t.Errorf("%s: got %s, want %s", text, got, want)
		}
	}
}

func FuzzParse(f *testing.F) {
	f.Add([]byte(`{"rows":["a",{"field":"b","bucket":"day"}],"cols":["c"],"values":["m",{"metric":"n","label":"N"}],"options":{"rowTotals":true}}`))
	f.Add([]byte(`{"rows":[["a"]],"values":[{}],"filters":[{"field":"a","op":"in","value":[1]}],"options":[]}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		value, err := ordered.Decode(data)
		if err != nil {
			return
		}
		spec, err := Parse(value)
		if err != nil {
			return
		}
		if len(spec.Rows) == 0 || len(spec.Rows) > maxRows || len(spec.Columns) > maxColumns ||
			len(spec.Values) == 0 || len(spec.Values) > maxValues {
			t.Errorf("accepted %s", data)
		}
	})
}

// scope reads the recorded restriction. In these cases it is one number for each table.
func scope(t *testing.T, data []byte) *sqlgen.RowScope {
	t.Helper()
	var recorded *struct {
		Tables []struct {
			Name, Mode, Column string
			Values             []int64
		} `json:"$rowScope"`
	}
	read(t, data, &recorded)
	if recorded == nil {
		return sqlgen.EveryRow
	}
	var tables []sqlgen.TableRows
	for _, table := range recorded.Tables {
		rows := sqlgen.TableRows{Name: table.Name, All: table.Mode == "all", Column: table.Column}
		for _, value := range table.Values {
			rows.Values = append(rows.Values, value)
		}
		tables = append(tables, rows)
	}
	scope, err := sqlgen.NewRowScope(tables)
	if err != nil {
		t.Fatal(err)
	}

	return scope
}

func prepare(t *testing.T, definition model.Definition) *sqlgen.Model {
	t.Helper()
	m, err := sqlgen.Prepare(definition)
	if err != nil {
		t.Fatal(err)
	}

	return m
}

func read(t *testing.T, data []byte, target any) {
	t.Helper()
	if err := json.Unmarshal(data, target, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatalf("%s: %v", data, err)
	}
}

func decode(t *testing.T, data []byte) any {
	t.Helper()
	value, err := ordered.Decode(data)
	if err != nil {
		t.Fatal(err)
	}

	return value
}
