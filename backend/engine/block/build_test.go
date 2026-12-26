package block

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"app/engine/failure"
	"app/engine/model"
	"app/engine/pivot"
	"app/engine/result"
	"app/engine/sqlgen"
	"app/engine/widget"
)

// answer has the columns name:type, and numbers when there is no type.
func answer(columns string, rows ...[]any) Data {
	data := Data{Rows: rows}
	for _, column := range strings.Fields(columns) {
		name, kind, found := strings.Cut(column, ":")
		if !found {
			kind = "number"
		}
		data.Columns = append(data.Columns, Column{Name: name, Type: result.Type(kind)})
	}

	return data
}

func TestBlocks(t *testing.T) {
	for name, c := range map[string]struct {
		data Data
		spec Spec
		want string
	}{
		"a histogram has the ranges without anything, and in order": {
			Data{
				Columns: []Column{{Name: "total", Type: result.Number, Format: &model.Format{Kind: model.Range, Step: 2.5}}, {Name: "n", Type: result.Number}},
				Rows:    [][]any{{7.5, int64(1)}, {nil, int64(9)}, {int64(0), int64(4)}},
			},
			Spec{Type: widget.Histogram},
			`{"type":"bar","labelFormat":{"kind":"range","step":2.5},"horizontal":false,"data":[{"label":"0","value":4},{"label":"2.5","value":0},{"label":"5","value":0},{"label":"7.5","value":1}],"histogram":true}`,
		},
		"days of the week keep their numbers, and say what they are": {
			Data{
				Columns: []Column{{Name: "day", Type: result.Number, Format: &model.Format{Kind: model.Weekday}}, {Name: "n", Type: result.Number}},
				Rows:    [][]any{{int64(1), int64(4)}, {int64(7), int64(2)}},
			},
			Spec{Type: widget.Donut},
			`{"type":"donut","labelFormat":{"kind":"weekday"},"data":[{"label":"1","value":4},{"label":"7","value":2}]}`,
		},
		"a value without a label is drawn": {
			answer("country:string n", []any{nil, int64(4)}, []any{"BR", nil}, []any{"", "2.5"}),
			Spec{Type: widget.Funnel},
			`{"type":"funnel","steps":[{"label":"","value":4},{"label":"","value":2.5}]}`,
		},
		"a text among numbers does not move the others": {
			answer("day:date n", []any{"2026-01-01", int64(1)}, []any{"2026-01-02", "n/a"}, []any{"2026-01-03", int64(3)}),
			Spec{Type: widget.Area},
			`{"type":"area","labelFormat":{"kind":"date"},"xLabels":["2026-01-01","2026-01-02","2026-01-03"],"series":[{"name":"n","color":"var(--c-4)","points":[1,0,3],"missing":[1]}]}`,
		},
		"a column of texts is not a series": {
			answer("m:string a b:string c", []any{"x", int64(1), "?", int64(2)}),
			Spec{Type: widget.Combo, Map: &widget.Map{LabelCol: "m", Series: []widget.Series{{Col: "b"}, {Col: "a", Role: widget.BarRole}, {Col: "c"}}}},
			`{"type":"combo","categories":["x"],"bars":[{"name":"a","color":"var(--c-5)","values":[1]}],"lines":[{"name":"c","color":"var(--c-3)","points":[2],"dashed":false}],"dualAxis":false}`,
		},
		"roles by column": {
			answer("m:string a b", []any{"x", int64(1), int64(2)}),
			Spec{Type: widget.Combo, Style: widget.Style{ComboRoles: map[string]widget.Role{"a": widget.LineRole, "b": widget.BarRole}}},
			`{"type":"combo","categories":["x"],"bars":[{"name":"b","color":"var(--c-2)","values":[2]}],"lines":[{"name":"a","color":"var(--c-5)","points":[1],"dashed":false}],"dualAxis":false}`,
		},
		"both columns with the same name": {
			answer("id id name:string", []any{int64(1), int64(9), "a"}),
			Spec{Type: widget.Table},
			`{"type":"table","columns":[{"key":"id","label":"id","align":"right"},{"key":"id 2","label":"id","align":"right"},{"key":"name","label":"name"}],"rows":[{"id":1,"id 2":9,"name":"a"}]}`,
		},
		"a column asked for twice, and one that is not there": {
			answer("a", []any{int64(1)}),
			Spec{Type: widget.Table, Map: &widget.Map{Columns: []widget.Column{{Key: "a", Label: "A"}, {Key: "a", Label: "B"}, {Key: "z", Label: "Z"}}}},
			`{"type":"table","columns":[{"key":"a","label":"A"},{"key":"a","label":"B"},{"key":"z","label":"Z"}],"rows":[{"a":1,"z":""}]}`,
		},
		"cells and totals": {
			answer("ok:boolean photo:binary total size", []any{true, result.Binary("x"), "12345678901234567.5", "7"}),
			Spec{Type: widget.Table, Style: widget.Style{GroupBy: "ok", Totals: []string{"total", "none"}, GrandTotal: new(false)}},
			`{"type":"table","columns":[{"key":"ok","label":"ok"},{"key":"photo","label":"photo"},{"key":"total","label":"total","align":"right"},{"key":"size","label":"size","align":"right"}],` +
				`"rows":[{"ok":"true","photo":"(binary)","total":12345678901234568,"size":"7"}],"groupBy":"ok","totals":["total"],"grandTotal":false}`,
		},
		"an empty table keeps its columns": {
			answer("a"), Spec{Type: widget.Table},
			`{"type":"table","columns":[{"key":"a","label":"a","align":"right"}],"rows":[]}`,
		},
		"a goal is above every other maximum": {
			answer("total quota", []any{int64(10), int64(99)}),
			Spec{
				Type: widget.Gauge, Map: &widget.Map{ValueCol: "total", MaxCol: "quota"},
				Goal: &widget.Goal{Field: "day", From: "2026-01-01", To: "2026-01-31", Target: 40}, Style: widget.Style{Min: new(5.0)},
			},
			`{"type":"gauge","value":10,"max":40,"min":0,"goal":{"field":"day","from":"2026-01-01","to":"2026-01-31","target":40}}`,
		},
		"a goal on its first day": {
			answer("total", []any{int64(0)}),
			Spec{
				Type: widget.Gauge, Map: &widget.Map{ValueCol: "total"}, Today: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
				Goal: &widget.Goal{Field: "day", From: "2026-01-01", To: "2026-01-31", Target: 31},
			},
			`{"type":"gauge","value":0,"max":31,"min":0,"goal":{"field":"day","from":"2026-01-01","to":"2026-01-31","target":31},"pace":{"state":"on_pace","expected":1}}`,
		},
		"a maximum of the row": {
			answer("total quota", []any{int64(10), int64(99)}),
			Spec{Type: widget.Gauge, Map: &widget.Map{ValueCol: "total", MaxCol: "quota"}, Style: widget.Style{Max: new(5.0)}},
			`{"type":"gauge","value":10,"max":99}`,
		},
		"bands of a part of the end and of a column": {
			answer("total quota floor", []any{int64(10), int64(80), int64(20)}),
			Spec{Type: widget.Gauge, Map: &widget.Map{ValueCol: "total", MaxCol: "quota"}, Style: widget.Style{Zones: []widget.Zone{
				{Col: "floor", Tone: widget.Negative}, {UpTo: new(5.0), Tone: widget.Warning}, {Share: new(1.0), Tone: widget.Positive},
			}}},
			`{"type":"gauge","value":10,"max":80,"zones":[{"upTo":20,"tone":"neg"},{"upTo":20,"tone":"warn"},{"upTo":80,"tone":"pos"}]}`,
		},
		"a band that is not known takes the others": {
			answer("total quota floor", []any{int64(10), int64(80), nil}),
			Spec{Type: widget.Gauge, Map: &widget.Map{ValueCol: "total", MaxCol: "quota"}, Style: widget.Style{Zones: []widget.Zone{
				{Col: "floor", Tone: widget.Negative}, {Share: new(1.0), Tone: widget.Positive},
			}}},
			`{"type":"gauge","notices":[{"reason":"no_goal","count":1}],"value":10,"max":80}`,
		},
		"colors of the rows": {
			answer("a:string n c:string", []any{"x", int64(1), "#fff"}, []any{"y", int64(2), "red;background:url(x)"}, []any{"z", int64(3), nil}),
			Spec{Type: widget.Bar, Map: &widget.Map{LabelCol: "a", ValueCol: "n", ColorCol: "c"}, Style: widget.Style{Colors: []string{"red", "blue"}}},
			`{"type":"bar","horizontal":false,"data":[{"label":"x","value":1,"color":"#fff"},{"label":"y","value":2,"color":"blue"},{"label":"z","value":3,"color":"red"}]}`,
		},
		"annotations follow the steps that are drawn": {
			answer("a:string n", []any{"x", int64(10)}, []any{"gone", nil}, []any{"y", int64(5)}, []any{"z", int64(5)}),
			Spec{Type: widget.Stages, Style: widget.Style{Annotate: &widget.Annotate{Every: widget.Delta}, StageNotes: []string{"note"}}},
			`{"type":"stages","steps":[{"label":"x","value":10},{"label":"y","value":5},{"label":"z","value":5}],` +
				`"annotations":[{"after":0,"kind":"delta","value":-5,"note":"note","dir":"down","tone":"neg"},{"after":1,"kind":"delta","value":0}]}`,
		},
		"numbers written by hand and columns": {
			answer("n was since:string", []any{0.1 + 0.2, int64(3), "May"}),
			Spec{Type: widget.KPIs, Map: &widget.Map{Items: []widget.KPI{
				{Col: "n", SubCol: "since", DeltaCol: "was", Dir: "up", Tone: widget.Positive}, {Label: "Fixed", Value: "7", Sub: "s", Delta: "d"}, {Col: "none"},
			}}},
			`{"type":"kpis","items":[{"label":"n","value":"0.3","sub":"May","delta":"3","dir":"up","tone":"pos","format":{"kind":"number"}},{"label":"Fixed","value":"7","sub":"s","delta":"d"},{"label":"none","value":""}]}`,
		},
		"how much a number changed": {
			Data{
				Columns: []Column{
					{Name: "n", Type: result.Number}, {Name: "last", Label: "Last year", Of: "n", Type: result.Number}, {Name: "up", Of: "n", Type: result.Number, Format: &model.Format{Kind: "number", Signed: true}},
					{Name: "down", Of: "n", Type: result.Number, Format: &model.Format{Kind: "number", Signed: true}}, {Name: "same", Of: "n", Type: result.Number, Format: &model.Format{Kind: "number", Signed: true}},
					{Name: "alone", Label: "Alone", Of: "other", Type: result.Number},
				},
				Rows: [][]any{{int64(3), nil, 0.5, int64(-1), int64(0), int64(9)}},
			},
			Spec{Type: widget.KPIs},
			`{"type":"kpis","items":[{"label":"n","value":"3","format":{"kind":"number"},"comparisons":[{"label":"Last year","value":"","format":{"kind":"number"}},{"label":"up","value":"0.5","format":{"kind":"number","signed":true},"dir":"up","tone":"pos"},` +
				`{"label":"down","value":"-1","format":{"kind":"number","signed":true},"dir":"down","tone":"neg"},{"label":"same","value":"0","format":{"kind":"number","signed":true}}]},{"label":"Alone","value":"9","format":{"kind":"number"}}]}`,
		},
		"less is better": {
			Data{
				Columns: []Column{{Name: "x", Type: result.Date}, {Name: "n", Type: result.Number}, {Name: "up", Of: "n", Type: result.Number, Format: &model.Format{Kind: "number", Signed: true}}},
				Rows:    [][]any{{"2026-01-01", int64(3), nil}, {"2026-02-01", int64(6), int64(3)}},
			},
			Spec{Type: widget.Trend, Style: widget.Style{Invert: true}},
			`{"type":"trend","labelFormat":{"kind":"date"},"value":6,"points":[3,6],"invert":true,"previousValue":3,"deltaPct":100,"xLabels":["2026-01-01","2026-02-01"],` +
				`"comparisons":[{"label":"up","value":"3","format":{"kind":"number","signed":true},"dir":"up","tone":"neg"}]}`,
		},
		"series whose names have the same color": {
			answer("x:date Sales Costs Tax", []any{"2026-01-01", int64(1), int64(2), int64(3)}),
			Spec{Type: widget.Line},
			`{"type":"line","labelFormat":{"kind":"date"},"xLabels":["2026-01-01"],"series":[{"name":"Sales","color":"var(--c-2)","points":[1],"dashed":false,"area":false},` +
				`{"name":"Costs","color":"var(--c-3)","points":[2],"dashed":false,"area":false},{"name":"Tax","color":"` + colorOf("Tax") + `","points":[3],"dashed":false,"area":false}]}`,
		},
		"a list": {
			answer("a:string b:string n", []any{"x", "y", int64(1)}, []any{nil, nil, nil}), Spec{Type: widget.List},
			`{"type":"list","items":[{"title":"x","sub":"y","right":"1"},{"title":""}],"format":{"kind":"number"}}`,
		},
		"progress": {
			answer("a:string n most sub:string", []any{"x", int64(1), int64(3), nil}, []any{"y", int64(1), nil, "s"}, []any{"z", nil, nil, nil}, []any{"w", int64(5), int64(0), nil}),
			Spec{Type: widget.Progress, Map: &widget.Map{LabelCol: "a", ValueCol: "n", MaxCol: "most", SubCol: "sub"}, Style: widget.Style{Target: new(9.0), ShowPercent: true}},
			`{"type":"progress","items":[{"label":"x","value":1,"max":3,"sub":"33.3%"},{"label":"y","value":1,"max":9,"sub":"s"},{"label":"w","value":5,"max":0}]}`,
		},
		"points": {
			answer("x y size kind:string", []any{int64(1), int64(2), int64(3), "k"}, []any{int64(1), nil, nil, nil}, []any{int64(4), int64(5), nil, nil}),
			Spec{Type: widget.Scatter, Map: &widget.Map{XCol: "x", YCol: "y", SizeCol: "size", ColorCol: "kind"}},
			`{"type":"scatter","points":[{"x":1,"y":2,"label":"k","size":3,"color":"` + colorOf("k") + `"},{"x":4,"y":5}],"xLabel":"x","yLabel":"y"}`,
		},
		"growth from nothing has no percentage": {
			answer("day:date n", []any{"2026-01-01", int64(0)}, []any{"2026-01-02", int64(5)}), Spec{Type: widget.Trend},
			`{"type":"trend","labelFormat":{"kind":"date"},"value":5,"points":[0,5],"invert":false,"previousValue":0,"xLabels":["2026-01-01","2026-01-02"]}`,
		},
		"a click sends the values as they are": {
			answer("day:date ok:boolean n", []any{"2026-01-01", true, int64(1)}, []any{nil, nil, int64(2)}),
			Spec{Type: widget.Line, Emit: []widget.Emit{{From: "day", As: "from"}, {From: "ok", As: "ok"}, {From: "none", As: "none"}}},
			`{"type":"line","labelFormat":{"kind":"date"},"xLabels":["2026-01-01",""],"series":[{"name":"n","color":"var(--c-4)","points":[1,2],"dashed":false,"area":false}],"k":[{"from":"2026-01-01","ok":true},{}]}`,
		},
	} {
		block, err := Build(c.data, c.spec)
		if err != nil {
			t.Errorf("%s: %v", name, err)

			continue
		}
		if got := marshal(t, block); string(got) != c.want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, c.want)
		}
	}
}

func TestWhatIsZeroOrLeftOutForLackOfANumberIsKnown(t *testing.T) {
	data := answer("day:date n", []any{"2026-01-01", int64(1)}, []any{"2026-01-02", nil}, []any{"2026-01-03", int64(0)})
	for kind, missing := range map[widget.Type]func(Block) bool{
		widget.Line:   func(b Block) bool { return slices.Equal(b.(*Line).Series[0].Missing, []int{1}) },
		widget.Bars:   func(b Block) bool { return slices.Equal(b.(*Bars).Series[0].Missing, []int{1}) },
		widget.Trend:  func(b Block) bool { return slices.Equal(b.(*Trend).Missing, []int{1}) },
		widget.Bar:    func(b Block) bool { return b.(*Bar).Partial },
		widget.Donut:  func(b Block) bool { return b.(*Donut).Partial },
		widget.Funnel: func(b Block) bool { return b.(*Funnel).Partial },
		widget.Stages: func(b Block) bool { return b.(*Stages).Partial },
		widget.Progress: func(b Block) bool {
			return b.(*Progress).Partial
		},
	} {
		block, err := Build(data, Spec{Type: kind})
		if err != nil || !missing(block) {
			t.Errorf("%s: got %+v %v", kind, block, err)
		}
	}
}

func TestTheDaysOfAWeekBeginWhereTheOrganizationChose(t *testing.T) {
	week := func(rows ...[]any) Data {
		data := answer("day total", rows...)
		data.Columns[0].Format = &model.Format{Kind: model.Weekday, First: 5} // Saturday

		return data
	}
	days := func(data Data) string {
		data.FirstDay()
		var days []any
		for _, row := range data.Rows {
			days = append(days, row[0])
		}

		return fmt.Sprint(days)
	}
	kept := week([]any{nil, 9}, []any{int64(1), 1}, []any{int64(2), 5}, []any{int64(6), 2}, []any{int64(7), 3})
	for want, data := range map[string]Data{
		"[<nil> 6 7 1 2]": kept,
		"[2 1 7 6]":       week([]any{int64(7), 1}, []any{int64(6), 1}, []any{int64(2), 1}, []any{int64(1), 1}),
		// By the total, and not by the day.
		"[2 7 1]": week([]any{int64(2), 9}, []any{int64(7), 8}, []any{int64(1), 1}),
	} {
		if got := days(data); got != want {
			t.Errorf("got %s instead of %s", got, want)
		}
	}
	if kept.Rows[1][0] != int64(1) {
		t.Error("the rows of an answer that others read were moved")
	}
}

func TestRefusedMaps(t *testing.T) {
	data := answer("a:string n", []any{"x", int64(1)})
	texts := answer("a:string b:string", []any{"x", "y"})
	columns := []widget.Series{{Col: "n"}}
	for _, c := range []struct {
		data Data
		t    widget.Type
		m    *widget.Map
		want string
	}{
		{data, widget.KPIs, &widget.Map{}, "map.items"},
		{data, widget.Bars, &widget.Map{LabelCol: "a"}, "map.labelCol and map.series"},
		{data, widget.Line, &widget.Map{XCol: "a"}, "are required for line."},
		{data, widget.Combo, &widget.Map{LabelCol: "a"}, "map.labelCol and map.series"},
		{data, widget.Gauge, &widget.Map{}, "map.valueCol"},
		{data, widget.List, &widget.Map{}, "map.titleCol"},
		{data, widget.Progress, &widget.Map{}, "are required for progress."},
		{data, widget.Bar, &widget.Map{LabelCol: "a", ValueCol: "none"}, "did not produce"},
		{data, widget.Bars, &widget.Map{LabelCol: "none", Series: columns}, "did not produce"},
		{data, widget.Area, &widget.Map{XCol: "none", Series: columns}, "did not produce"},
		{data, widget.Line, &widget.Map{XCol: "a", Series: []widget.Series{{Col: "n"}, {Col: "none"}}}, "did not produce"},
		{data, widget.Combo, &widget.Map{LabelCol: "none", Series: []widget.Series{{Col: "n"}, {Col: "n"}}}, "did not produce"},
		{data, widget.Combo, &widget.Map{LabelCol: "a", Series: []widget.Series{{Col: "n"}, {Col: "a"}}}, "did not produce"},
		{data, widget.List, &widget.Map{TitleCol: "none"}, "did not produce"},
		{texts, widget.Donut, nil, "did not produce"},
		{texts, widget.Bars, nil, "did not produce"},
		{texts, widget.Progress, nil, "did not produce"},
		{texts, widget.Trend, nil, "did not produce"},
		{texts, widget.Scatter, &widget.Map{XCol: "a", YCol: "b"}, "did not produce"},
		{Data{}, widget.Table, nil, "did not produce"},
	} {
		_, err := Build(c.data, Spec{Type: c.t, Map: c.m})
		var refused *failure.Error
		if !errors.As(err, &refused) || refused.Code != failure.InvalidWidget || !strings.Contains(refused.Message, c.want) {
			t.Errorf("%s with %+v: got %v, want %q", c.t, c.m, err, c.want)
		}
	}
}

func TestPivotWithSubtotals(t *testing.T) {
	plan := &pivot.Plan{
		Query: &sqlgen.Query{Limit: 10, Columns: []sqlgen.Column{
			{Ref: "country", Label: "Country", Type: model.String}, {Ref: "paid", Label: "Paid", Type: model.Boolean},
			{Ref: "year", Label: "Year", Type: model.Number}, {Ref: "status", Label: "Status", Type: model.String},
		}},
		Rows: 2, Columns: 2,
		Measures: []pivot.Measure{
			{Key: "ticket", Label: "Ticket", Agg: model.Avg, Value: 4, Weights: &pivot.Weights{Sum: 5, Count: 6}, Folds: true},
			{Key: "least", Label: "Least", Agg: model.Min, Value: 7, Folds: true},
		},
		Totals: pivot.Totals{Subtotals: new(true)},
	}
	// The symbol of a missing value is also a country here, and 2025 comes last.
	block, warnings, err := NewPivot(plan, [][]any{
		{nil, true, int64(2026), "new", 2.0, 4.0, int64(2), int64(1)},
		{"∅", nil, int64(2026), "old", nil, nil, int64(0), nil},
		{"∅", false, int64(2025), "old", 5.0, 5.0, int64(1), "3"},
		{"∅", false, int64(2026), "new", 1.0, 3.0, int64(3), int64(-2)},
	}, nil, &widget.Style{Title: "Sales"}, []widget.Emit{{From: "year", As: "y"}}, Limits{10, 10, 100})
	if err != nil || warnings != nil {
		t.Fatal(warnings, err)
	}
	const want = `{"type":"pivot","rowFields":["Country","Paid"],"colFields":["Year","Status"],` +
		`"rowHeaders":[["∅","true"],["∅","∅"],["∅","false"]],"colHeaders":[["2025","old"],["2026","new"],["2026","old"]],` +
		`"measures":[{"key":"ticket","label":"Ticket"},{"key":"least","label":"Least"}],` +
		`"cells":[[null,null,2,1,null,null],[null,null,null,null,null,null],[5,3,1,-2,null,null]],` +
		`"title":"Sales","kColKeys":["y",null],` +
		`"rowTotals":[[2,1],[null,null],[2,-2]],"colTotals":[5,3,1.4,-2,null,null],"grandTotal":[2,-2],` +
		`"rowSubtotals":[{"path":["∅"],"cells":[null,null,2,1,null,null],"total":[2,1]},{"path":["∅"],"cells":[5,3,1,-2,null,null],"total":[2,-2]}]}`
	if got := marshal(t, block); string(got) != want {
		t.Errorf("\n got %s\nwant %s", got, want)
	}
}

func TestTotalsOfATableThatDoNotAddUp(t *testing.T) {
	average := &model.Format{Kind: "number", NoSum: true}
	data := Data{Columns: []Column{{Name: "city", Type: result.String}, {Name: "sales", Type: result.Number}, {Name: "ticket", Type: result.Number, Format: average}},
		Rows: [][]any{{"a", int64(3), 1.0}, {"", int64(2), 2.0}, {nil, int64(1), 3.0}}}
	spec := Spec{Type: widget.Table, Totals: &Totals{
		Dimensions: 1, All: []any{int64(6), "1.5"}, Groups: [][]any{{"a", int64(3), 1.0}, {"", int64(2), 2.0}, {nil, int64(1), 3.0}},
	}}
	spec.Style.Totals, spec.Style.GroupBy = []string{"sales", "ticket"}, "city"
	spec.Style.Format = &model.Format{Kind: "currency", Currency: "BRL"}
	built, err := Build(data, spec)
	if err != nil {
		t.Fatal(err)
	}
	const want = `"totalRow":{"ticket":1.5},"subtotalRows":[{"group":"a","values":{"ticket":1}}]}`
	if got := string(marshal(t, built)); !strings.HasSuffix(got, want) {
		t.Errorf("got %s\nwant %s", got, want)
	}
	spec.Type, spec.Totals = widget.Bar, nil
	if built, err = Build(data, spec); err != nil {
		t.Fatal(err)
	}
	if got := string(marshal(t, built)); !strings.Contains(got, `"currency":"BRL"`) {
		t.Errorf("got %s", got)
	}
}

// The ticket of a group is not made from the ones of its parts, so the database gives it.
func TestPivotWithTotalsThatWereAskedFor(t *testing.T) {
	plan := &pivot.Plan{
		Query: &sqlgen.Query{Limit: 10, Columns: []sqlgen.Column{
			{Label: "Country", Type: model.String}, {Label: "Paid", Type: model.Boolean}, {Label: "Year", Type: model.Number},
		}},
		Rows: 2, Columns: 1,
		Measures: []pivot.Measure{{Key: "ticket", Label: "Ticket", Value: 3}, {Key: "sales", Label: "Sales", Agg: model.Sum, Value: 4, Folds: true}},
		Totals:   pivot.Totals{Subtotals: new(true)},
		Asked:    []pivot.Group{{Rows: 2}, {Columns: 1}, {}, {Rows: 1, Columns: 1}, {Rows: 1}},
	}
	block, warnings, err := NewPivot(plan, [][]any{
		{"BR", true, int64(2026), 1.0, int64(10)},
		{"PT", nil, int64(2025), 2.0, int64(20)},
		{"PT", true, int64(2025), nil, int64(30)},
	}, [][][]any{
		{{"BR", true, 1.0, int64(10)}, {"PT", nil, 2.0, int64(20)}, {"new since", nil, 9.0, int64(9)}},
		{{int64(2026), 1.0, int64(10)}, {int64(2025), 1.6, int64(50)}},
		{{1.5, int64(60)}},
		{{"BR", int64(2026), 1.0, int64(10)}, {"PT", int64(2025), 1.6, int64(50)}},
		{{"BR", 1.0, int64(10)}, {"PT", 1.6, int64(50)}},
	}, &widget.Style{}, nil, Limits{10, 10, 100})
	if err != nil || warnings != nil {
		t.Fatal(warnings, err)
	}
	const want = `"cells":[[null,null,1,10],[2,20,null,null],[null,30,null,null]],` +
		`"rowTotals":[[1,10],[2,20],[null,30]],"colTotals":[1.6,50,1,10],"grandTotal":[1.5,60],` +
		`"rowSubtotals":[{"path":["BR"],"cells":[null,null,1,10],"total":[1,10]},{"path":["PT"],"cells":[1.6,50,null,null],"total":[1.6,50]}]}`
	if got := string(marshal(t, block)); !strings.HasSuffix(got, want) {
		t.Errorf("\n got %s\nwant %s", got, want)
	}
}

func TestPivotLimits(t *testing.T) {
	plan := &pivot.Plan{
		Query: &sqlgen.Query{Limit: 2, Columns: []sqlgen.Column{{Label: "Photo"}}}, Rows: 1,
		Measures: []pivot.Measure{{Key: "n", Label: "N", Agg: model.CountDistinct, Value: 1}},
		Totals:   pivot.Totals{Rows: new(false), Columns: new(false), Grand: new(false)},
	}
	rows := [][]any{{result.Binary("a"), int64(1)}, {result.Binary("b"), int64(2)}}
	block, warnings, err := NewPivot(plan, rows, nil, &widget.Style{}, nil, Limits{2, 1, 2})
	const want = `{"type":"pivot","rowFields":["Photo"],"colFields":[],"rowHeaders":[["(binary)"],["(binary)"]],"colHeaders":[[]],"measures":[{"key":"n","label":"N"}],"cells":[[1],[2]]}`
	if err != nil || warnings != nil || string(marshal(t, block)) != want {
		t.Errorf("got %s %v %v", marshal(t, block), warnings, err)
	}
	if block, _, _ := NewPivot(plan, nil, nil, &widget.Style{}, nil, Limits{}); block.header().Type != CalloutType {
		t.Errorf("without rows it is %+v", block)
	}
	_, _, err = NewPivot(plan, append(rows, rows[0]), nil, &widget.Style{}, nil, Limits{9, 9, 9})
	var refused *failure.Error
	if !errors.As(err, &refused) || refused.Code != failure.PivotTooLarge {
		t.Errorf("rows were left out and it said %v", err)
	}
}

func TestATextThatIsNotUnicodeDoesNotBreakTheObject(t *testing.T) {
	for _, value := range []any{Keys{{"a\xff", "b"}}, TableRows{[][]any{{"b"}}, []string{"a\xff"}}} {
		if data, err := json.Marshal(value); err == nil && !jsontext.Value(data).IsValid() {
			t.Errorf("got %s", data)
		}
	}
}

func BenchmarkTable(b *testing.B) {
	var data Data
	for i := range 20 {
		column := Column{Name: fmt.Sprintf("column_%d", i), Type: result.Number}
		if i%2 == 0 {
			column.Type = result.String
		}
		data.Columns = append(data.Columns, column)
	}
	for i := range 1000 {
		row := make([]any, 20)
		for j := range row {
			if row[j] = any(float64(i) + 0.25); j%2 == 0 {
				row[j] = "some text"
			}
		}
		data.Rows = append(data.Rows, row)
	}
	b.Run("build", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := Build(data, Spec{Type: widget.Table}); err != nil {
				b.Fatal(err)
			}
		}
	})
	block, _ := Build(data, Spec{Type: widget.Table})
	b.Run("marshal", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			data, err := json.Marshal(block)
			if err != nil {
				b.Fatal(err)
			}
			b.SetBytes(int64(len(data)))
		}
	})
}
