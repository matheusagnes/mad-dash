package pivot

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"app/engine/failure"
	"app/engine/model"
	"app/engine/phpjson"
	"app/engine/reference"
	"app/engine/sqlgen"
)

func TestEveryRecordedPivot(t *testing.T) {
	reference.Each(t, "PivotQueryPlanner.plan", func(t *testing.T, c reference.Case) {
		spec, err := Parse(decode(t, c.In["pivot"]))
		var plan *Plan
		if err == nil {
			params := maps.Collect(phpjson.Entries(decode(t, c.In["baseParams"])))
			options := sqlgen.Options{MaxRows: 20000, Rows: scope(t, c.In["rowScope"]), Params: params, Bind: bindCountry}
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

func FuzzParse(f *testing.F) {
	f.Add([]byte(`{"rows":["a",{"field":"b","bucket":"day"}],"cols":["c"],"values":["m",{"metric":"n","label":"N"}],"options":{"rowTotals":true}}`))
	f.Add([]byte(`{"rows":[["a"]],"values":[{}],"filters":[{"field":"a","op":"in","value":[1]}],"options":[]}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		value, err := phpjson.Decode(data)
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

// bindCountry is enough for the recorded pivots: :country is their only parameter.
func bindCountry(sql, _ string, values map[string]any) (string, []any, error) {
	args := slices.Repeat([]any{values["country"]}, strings.Count(sql, ":country"))

	return strings.ReplaceAll(sql, ":country", "?"), args, nil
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
	value, err := phpjson.Decode(data)
	if err != nil {
		t.Fatal(err)
	}

	return value
}
