package block

import (
	"math"
	"strings"
	"testing"

	"app/engine/model"
	"app/engine/result"
	"app/engine/widget"
)

func number64(n float64) *float64 { return &n }

func TestShapes(t *testing.T) {
	average := &model.Format{Kind: "number", NoSum: true}
	sales := answer("region:string month:date sales",
		[]any{"South", "2026-02-01", 5.0}, []any{"South", "2026-01-01", 0.0}, []any{"North", "2026-02-01", 10.0})
	flows := func(rows ...[]any) Data { return answer("from:string to:string n", rows...) }
	averages := answer("uf:string n", []any{"SP", 1.0}, []any{"São Paulo", 9.0})
	averages.Columns[1].Format = average
	for name, c := range map[string]struct {
		data Data
		spec Spec
		want string
	}{
		"the steps end at the total": {
			answer("what:string n", []any{"Sales", 0.1}, []any{"More", 0.2}, []any{"Costs", -0.4}),
			Spec{Type: widget.Waterfall, Style: widget.Style{TotalLabel: "Profit"}},
			`{"type":"waterfall","steps":[{"label":"Sales","value":0.1,"from":0,"to":0.1,"tone":"pos"},` +
				`{"label":"More","value":0.2,"from":0.1,"to":0.3,"tone":"pos"},{"label":"Costs","value":-0.4,"from":0.3,"to":-0.1,"tone":"neg"}],` +
				`"total":-0.1,"totalLabel":"Profit"}`,
		},
		"in the order that somebody chose": {
			answer("what:string n", []any{"Costs", -4.0}, []any{"Other", 1.0}, []any{"Sales", 9.0}),
			Spec{Type: widget.Waterfall, Style: widget.Style{Order: []string{"Sales", "Gone", "Costs"}}},
			`{"type":"waterfall","steps":[{"label":"Sales","value":9,"from":0,"to":9,"tone":"pos"},` +
				`{"label":"Costs","value":-4,"from":9,"to":5,"tone":"neg"},{"label":"Other","value":1,"from":5,"to":6,"tone":"pos"}],"total":6}`,
		},
		"a pair without a row is not zero": {
			sales, Spec{Type: widget.Heatmap},
			`{"type":"heatmap","labelFormat":{"kind":"date"},"xLabels":["2026-01-01","2026-02-01"],"yLabels":["South","North"],` +
				`"values":[[0,5],[null,10]],"shades":[[null,{"strength":0.5}],[null,{"strength":1}]]}`,
		},
		"days in order, each of them once": {
			answer("at:datetime n", []any{"2026-01-02 09:00:00", 1.0}, []any{"2026-01-01", 4.0}, []any{"2026-01-02 10:00:00", 2.0}, []any{nil, 1.0}),
			Spec{Type: widget.Calendar},
			`{"type":"calendar","notices":[{"reason":"no_dates","count":1}],` +
				`"days":[{"date":"2026-01-01","value":4,"shade":{"strength":1}},{"date":"2026-01-02","value":3}]}`,
		},
		"states by any of their names": {
			answer("uf:string n", []any{"sp", 1.0}, []any{"São  Paulo", 2.0}, []any{"parana", 0.0}, []any{"53", 5.0}, []any{"Lisboa", 9.0}, []any{nil, 1.0}, []any{"Acre", nil}),
			Spec{Type: widget.Brazil},
			`{"type":"map_br","notices":[{"reason":"unknown_state","count":2,"examples":["Lisboa"]}],` +
				`"data":[{"uf":"DF","value":5,"shade":{"strength":1}},{"uf":"PR","value":0},{"uf":"SP","value":3,"shade":{"strength":0.6}}]}`,
		},
		"municipalities of a state": {
			answer("city:string n", []any{"Campinas - SP", 1.0}, []any{"3509502", 2.0}, []any{"santos", 0.0}, []any{"Niterói", 9.0}),
			Spec{Type: widget.Brazil, Style: widget.Style{Region: "SP"}},
			`{"type":"map_br","notices":[{"reason":"unknown_city","count":1,"examples":["Niterói"]}],"region":"SP",` +
				`"data":[{"uf":"SP","code":"3509502","name":"Campinas","value":3,"shade":{"strength":1}},{"uf":"SP","code":"3548500","name":"Santos","value":0}]}`,
		},
		"countries": {
			answer("country:string n", []any{"Brasil", 1.0}, []any{"USA", 2.0}, []any{"Atlantis", 9.0}),
			Spec{Type: widget.Brazil, Style: widget.Style{Region: "world"}},
			`{"type":"map_br","notices":[{"reason":"unknown_place","count":1,"examples":["Atlantis"]}],"region":"world",` +
				`"data":[{"code":"BR","name":"Brasil","value":1},{"code":"US","name":"USA","value":2,"shade":{"strength":1}}]}`,
		},
		"pins, the largest first": {
			answer("lat lng name:string n", []any{-23.55, -46.63, "Sé", 1.0}, []any{-22.9, -43.2, "Rio", 5.0}, []any{0.0, 0.0, "Nowhere", 1.0}, []any{nil, 1.0, "Lost", 1.0}),
			Spec{Type: widget.PointsMap, Map: &widget.Map{LatCol: "lat", LngCol: "lng", LabelCol: "name", ValueCol: "n"}},
			`{"type":"map_points","notices":[{"reason":"no_place","count":2}],"pins":[` +
				`{"x":471.4,"y":433,"label":"Rio","value":5,"shade":{"strength":1}},{"x":418.9,"y":443,"label":"Sé","value":1}]}`,
		},
		"a point out of Brazil shows the world": {
			answer("lat lng", []any{38.72, -9.14}, []any{-23.55, -46.63}),
			Spec{Type: widget.PointsMap, Map: &widget.Map{LatCol: "lat", LngCol: "lng"}},
			`{"type":"map_points","region":"world","pins":[{"x":949.2,"y":314.4,"label":"38.7200, -9.1400"},{"x":740.9,"y":746.9,"label":"-23.5500, -46.6300"}]}`,
		},
		"squares of the ones that are close": {
			answer("lat lng n", []any{-23.55, -46.63, 1.0}, []any{-23.56, -46.64, 2.0}, []any{-3.1, -60.0, 4.0}),
			Spec{Type: widget.PointsMap, Map: &widget.Map{LatCol: "lat", LngCol: "lng", ValueCol: "n"}, Style: widget.Style{Cells: 30}},
			`{"type":"map_points","pins":[{"x":400,"y":440,"label":"-24.00, -47.21","value":3,"count":2},` +
				`{"x":200,"y":120,"label":"-3.20, -60.28","value":4,"count":1,"shade":{"strength":1}}],"side":20}`,
		},
		"postal codes without a table": {
			answer("cep:string n", []any{"01001-000", 1.0}),
			Spec{Type: widget.PointsMap, Map: &widget.Map{PostalCol: "cep"}},
			`{"type":"map_points","notices":[{"reason":"no_postal_codes","count":1}],"pins":[]}`,
		},
		"averages of one state are not added": {
			averages, Spec{Type: widget.Brazil},
			`{"type":"map_br","notices":[{"reason":"repeated_state","count":1,"examples":["São Paulo"]}],` +
				`"data":[{"uf":"SP","value":1,"shade":{"strength":0.5}}],"format":{"kind":"number","noSum":true}}`,
		},
		"a branch is the sum of its leaves": {
			answer("a:string b:string n", []any{"x", "1", 2.0}, []any{"y", "1", 3.0}, []any{"x", "2", 4.0}, []any{"y", "3", -1.0}),
			Spec{Type: widget.Treemap},
			`{"type":"treemap","notices":[{"reason":"not_positive","count":1,"examples":["3"]}],` +
				`"nodes":[{"label":"x","value":6,"color":"` + colorOf("x") + `","children":[{"label":"1","value":2},{"label":"2","value":4}]},` +
				`{"label":"y","value":3,"color":"` + colorOf("y") + `","children":[{"label":"1","value":3}]}]}`,
		},
		"a flow that comes back is left out": {
			flows([]any{"a", "b", 1.0}, []any{"b", "c", 2.0}, []any{"c", "a", 3.0}, []any{"a", "a", 4.0}, []any{"a", "b", 5.0}),
			Spec{Type: widget.Sankey},
			`{"type":"sankey","notices":[{"reason":"loop","count":2,"examples":["c → a","a → a"]}],` +
				`"links":[{"from":"a","to":"b","value":6},{"from":"b","to":"c","value":2}]}`,
		},
		// The quartiles are the ones of percentile_cont in PostgreSQL.
		"a number that is far from the others": {
			answer("a:string n", []any{"x", 4.0}, []any{"x", 1.0}, []any{"x", 2.0}, []any{"x", 3.0}, []any{"x", 100.0}, []any{"y", 7.0}),
			Spec{Type: widget.BoxPlot},
			`{"type":"boxplot","boxes":[{"label":"x","count":5,"low":1,"q1":2,"median":3,"q3":4,"high":4,"outliers":[100]},` +
				`{"label":"y","count":1,"low":7,"q1":7,"median":7,"q3":7,"high":7}]}`,
		},
		"tasks that make no sense are left out": {
			answer("task:string begin:date finish:date", []any{"A", "2026-02-01", "2026-02-10"}, []any{"B", "2026-01-05", nil}, []any{"C", "2026-03-01", "2026-02-01"}, []any{"D", nil, "2026-02-01"}),
			Spec{Type: widget.Gantt},
			`{"type":"gantt","labelFormat":{"kind":"date"},"notices":[{"reason":"no_dates","count":2,"examples":["C","D"]}],` +
				`"tasks":[{"label":"A","start":"2026-02-01","end":"2026-02-10","color":"` + colorOf("") + `"},{"label":"B","start":"2026-01-05","color":"` + colorOf("") + `"}],` +
				`"from":"2026-01-05","to":"2026-02-10"}`,
		},
		"an axis for each category": {
			answer("a:string n m", []any{"x", 1.0, 5.0}, []any{"y", 3.0, nil}), Spec{Type: widget.Radar},
			`{"type":"radar","categories":["x","y"],"series":[{"name":"n","color":"var(--c-4)","values":[1,3]},` +
				`{"name":"m","color":"` + freeColor("m", []string{"var(--c-4)"}) + `","values":[5,0],"missing":[1]}],"max":5}`,
		},
		"a slice cannot be negative": {
			answer("a:string n", []any{"x", 1.0}, []any{"y", -3.0}), Spec{Type: widget.Pie},
			`{"type":"pie","notices":[{"reason":"not_positive","count":1,"examples":["y"]}],"data":[{"label":"x","value":1},{"label":"y","value":-3}]}`,
		},
	} {
		block, err := Build(c.data, c.spec)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got := string(marshal(t, block)); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, c.want)
		}
	}
}

func TestNamesHaveTheirOwnColorsWhileThereAreEnough(t *testing.T) {
	groups, seen := named{}, map[string]bool{}
	for _, name := range []string{"Ana", "Bia", "Caio", "Davi", "Eva", "Fábio", "Ana"} {
		seen[groups.color(name)] = true
	}
	if len(seen) != colors || groups.color("Ana") != colorOf("Ana") {
		t.Errorf("got %v", groups)
	}
	if got := groups.color("Gil"); got != colorOf("Gil") {
		t.Errorf("one too many got %s", got)
	}
}

// The quartiles are the ones of percentile_cont in PostgreSQL.
func TestQuartilesBetweenTwoNumbers(t *testing.T) {
	if box := boxOf([]float64{20, 1, 10, 2}); box.Q1 != 1.75 || box.Median != 6 || box.Q3 != 12.5 {
		t.Errorf("got %+v", box)
	}
}

func TestShapesWithoutTheirColumns(t *testing.T) {
	one := answer("a:string n", []any{"x", 1.0})
	for _, kind := range []widget.Type{widget.Heatmap, widget.Sankey, widget.Gantt} {
		if _, err := Build(one, Spec{Type: kind}); err == nil || !strings.Contains(err.Error(), "it needs") {
			t.Errorf("%s: %v", kind, err)
		}
	}
	// A goal is a line, and never a series.
	data := answer("a:string n goal", []any{"x", 1.0, 3.0}, []any{"y", 2.0, nil})
	block, err := Build(data, Spec{Type: widget.Bars, Style: widget.Style{Goals: []widget.GoalLine{{Col: "goal"}, {Value: number64(9), Label: "Best"}}}})
	if err != nil {
		t.Fatal(err)
	}
	const want = `"goals":[{"values":[3,0],"missing":[1]},{"label":"Best","value":9}]}`
	if got := string(marshal(t, block)); !strings.HasSuffix(got, want) || strings.Contains(got, `"name":"goal"`) {
		t.Errorf("got %s", got)
	}
}

// The numbers are the ones of regr_slope and regr_intercept in PostgreSQL.
func TestTrendLine(t *testing.T) {
	points := trendLine([]float64{2, 3, 7, 0, 9}, []int{3})
	want := []float64{2, 3.857142857142857, 5.714285714285714, 7.571428571428571, 9.428571428571429}
	for i := range want {
		if math.Abs(points[i]-want[i]) > 1e-9 {
			t.Fatalf("got %v, want %v", points, want)
		}
	}
	if points := trendLine([]float64{2, 0}, []int{1}); points != nil {
		t.Errorf("a line of one point: %v", points)
	}
	data := answer("x y", []any{1.0, 3.0}, []any{3.0, 7.0}, []any{2.0, 5.0})
	block, err := Build(data, Spec{Type: widget.Scatter, Style: widget.Style{TrendLine: true}})
	if err != nil {
		t.Fatal(err)
	}
	if line := block.(*Scatter).TrendLine; line == nil || *line != [2][2]float64{{1, 3}, {3, 7}} {
		t.Errorf("got %v", line)
	}
}

func TestEachCategoryOfAPercentStackIsWhole(t *testing.T) {
	data := answer("a:string n m", []any{"x", 1.0, 2.0}, []any{"y", 5.0, -5.0}, []any{"z", 0.0, nil})
	for _, kind := range []widget.Type{widget.Bars, widget.Area} {
		block, err := Build(data, Spec{Type: kind, Style: widget.Style{Percent: true}})
		if err != nil {
			t.Fatal(err)
		}
		var shares [][]float64
		switch b := block.(type) {
		case *Bars:
			shares = [][]float64{b.Series[0].Shares, b.Series[1].Shares}
			if !b.Stacked || !b.Percent || b.Series[0].Values[1] != 5 {
				t.Errorf("got %+v", b)
			}
		case *Line:
			shares = [][]float64{b.Series[0].Shares, b.Series[1].Shares}
		}
		for i, whole := range []float64{1, 1, 0} {
			if sum := math.Abs(shares[0][i]) + math.Abs(shares[1][i]); math.Abs(sum-whole) > 1e-12 {
				t.Errorf("%s: category %d makes %v", kind, i, sum)
			}
		}
	}
}

func TestALogarithmNeedsNumbersAboveZero(t *testing.T) {
	style := widget.Style{Axes: &widget.Axes{Scale: widget.Logarithm, Ticks: 4}}
	for n, log := range map[float64]bool{1: true, 0: false, -1: false} {
		block, err := Build(answer("a:string n", []any{"x", n}, []any{"y", 10.0}), Spec{Type: widget.Bar, Style: style})
		if err != nil {
			t.Fatal(err)
		}
		bar := block.(*Bar)
		if (bar.Axes.Scale == widget.Logarithm) != log || bar.Axes.Ticks != 4 || len(bar.Notices) > 0 == log {
			t.Errorf("%v: %+v %v", n, bar.Axes, bar.Notices)
		}
	}
	if style.Axes.Scale != widget.Logarithm {
		t.Error("the choice of the widget changed")
	}
}

func TestConditions(t *testing.T) {
	data := answer("who:string n goal", []any{"a", 5.0, 10.0}, []any{"b", -5.0, -9.0}, []any{"c", nil, 1.0}, []any{"d", 20.0, nil})
	rule := func(op string, value any, tone widget.Tone) widget.Condition {
		return widget.Condition{Col: "n", Kind: widget.RuleCondition, Op: op, Value: value, Tone: tone}
	}
	looksOf := func(conditions ...widget.Condition) string {
		t.Helper()
		block, err := Build(data, Spec{Type: widget.Table, Style: widget.Style{Conditions: conditions}})
		if err != nil {
			t.Fatal(err)
		}

		return string(marshal(t, block.(*Table).Looks))
	}
	than := rule("<", nil, widget.Negative)
	than.ValueCol, than.Label = "goal", "Below"
	between := rule("between", -5.0, widget.Warning)
	between.To = number64(5)
	bar := widget.Condition{Col: "n", Kind: widget.BarCondition}
	scale := widget.Condition{Col: "n", Kind: widget.ScaleCondition}
	sides := widget.Condition{Col: "n", Kind: widget.ScaleCondition, Scale: widget.GoodBad, Invert: true}
	names := widget.Condition{Col: "who", Kind: widget.RuleCondition, Op: "=", Value: "A", Tone: widget.Neutral}
	for _, c := range []struct {
		conditions []widget.Condition
		want       string
	}{
		{[]widget.Condition{rule(">", 4.0, widget.Positive), rule(">", 10.0, widget.Warning)},
			`[{"col":"n","cells":[{"tone":"pos"},null,null,{"tone":"pos"}]}]`},
		{[]widget.Condition{than}, `[{"col":"n","cells":[{"tone":"neg","label":"Below"},null,null,null]}]`},
		{[]widget.Condition{between}, `[{"col":"n","cells":[{"tone":"warn"},{"tone":"warn"},null,null]}]`},
		{[]widget.Condition{rule("is_null", nil, widget.Warning)}, `[{"col":"n","cells":[null,null,{"tone":"warn"},null]}]`},
		{[]widget.Condition{names}, `[{"col":"who","cells":[{"tone":"neutral"},null,null,null]}]`},
		{[]widget.Condition{bar}, `[{"col":"n","cells":[{"bar":[0.2,0.4]},{"bar":[0,0.2]},null,{"bar":[0.2,1]}]}]`},
		{[]widget.Condition{scale, rule(">", 10.0, widget.Positive)}, `[{"col":"n","cells":[{"strength":0.4},null,null,{"tone":"pos"}]}]`},
		{[]widget.Condition{sides}, `[{"col":"n","cells":[{"tone":"neg","strength":0.25},{"tone":"pos","strength":0.25},null,{"tone":"neg","strength":1}]}]`},
		{[]widget.Condition{rule(">", 99.0, widget.Positive)}, `null`},
	} {
		if got := looksOf(c.conditions...); got != c.want && !(c.want == "null" && got == "[]") {
			t.Errorf("%+v:\n got %s\nwant %s", c.conditions, got, c.want)
		}
	}
}

func TestGoalsOfANumber(t *testing.T) {
	style := widget.Style{
		Goals:      []widget.GoalLine{{Value: number64(200), Label: "Goal", Of: "m"}, {Col: "goal"}},
		Conditions: []widget.Condition{{Col: "n", Kind: widget.RuleCondition, Op: "<", ValueCol: "goal", Tone: widget.Negative}},
	}
	block, err := Build(answer("n m goal", []any{5.0, 50.0, 10.0}), Spec{Type: widget.KPIs, Style: style})
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"type":"kpis","items":[{"label":"n","value":"5","format":{"kind":"number"},"look":{"tone":"neg"},"comparisons":[{"label":"","value":"10","format":{"kind":"number"},"goal":true,"reached":0.5}]},` +
		`{"label":"m","value":"50","format":{"kind":"number"},"comparisons":[{"label":"Goal","value":"200","format":{"kind":"number"},"goal":true,"reached":0.25}]}]}`
	if got := string(marshal(t, block)); got != want {
		t.Errorf("\n got %s\nwant %s", got, want)
	}
	for kind, max := range map[widget.Type]string{widget.Gauge: `"max":10`, widget.Progress: `"max":10`} {
		block, err := Build(answer("a:string n goal", []any{"x", 5.0, 10.0}), Spec{Type: kind, Style: widget.Style{Goals: []widget.GoalLine{{Col: "goal"}}}})
		if err != nil {
			t.Fatal(err)
		}
		if got := string(marshal(t, block)); !strings.Contains(got, max) {
			t.Errorf("%s: %s", kind, got)
		}
	}
}

func TestDatesAreWrittenByTheirBucket(t *testing.T) {
	for bucket, want := range map[string]string{"": "", "week": "", "month": "month", "quarter": "quarter", "year": "year"} {
		data := Data{
			Columns: []Column{{Name: "d", Type: result.Date, Bucket: bucket, Group: true}, {Name: "n", Type: result.Number}},
			Rows:    [][]any{{"2026-01-01", 1.0}},
		}
		block, err := Build(data, Spec{Type: widget.Bar, Style: widget.Style{Format: &model.Format{Kind: "currency"}}})
		if err != nil {
			t.Fatal(err)
		}
		bar := block.(*Bar)
		if bar.LabelFormat == nil || string(bar.LabelFormat.Date) != want || bar.Format.Kind != "currency" {
			t.Errorf("%s: %+v %+v", bucket, bar.LabelFormat, bar.Format)
		}
		chosen := map[string]*model.Format{"d": {Kind: "date", FormatOptions: model.FormatOptions{Date: "long"}}}
		if block, err = Build(data, Spec{Type: widget.Table, Style: widget.Style{Formats: chosen}}); err != nil {
			t.Fatal(err)
		}
		if got := block.(*Table).Columns[0].Format; string(got.Date) != "long" {
			t.Errorf("got %+v", got)
		}
	}
}

func TestTheGoalOfATable(t *testing.T) {
	data := answer("who:string n goal", []any{"a", 5.0, 10.0}, []any{"b", 3.0, 0.0}, []any{"c", nil, 10.0})
	block, err := Build(data, Spec{Type: widget.Table, Style: widget.Style{Goals: []widget.GoalLine{
		{Col: "goal"}, {Value: number64(20), Label: "of the year", Of: "n"},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"type":"table","columns":[{"key":"who","label":"who"},{"key":"n","label":"n","align":"right"},` +
		`{"key":"n %%","label":"% of the year","align":"right","format":{"kind":"percent","noSum":true}},` +
		`{"key":"n %","label":"%","align":"right","format":{"kind":"percent","noSum":true}},{"key":"goal","label":"goal","align":"right"}],` +
		`"rows":[{"who":"a","n":5,"n %%":0.25,"n %":0.5,"goal":10},{"who":"b","n":3,"n %%":0.15,"n %":"","goal":0},{"who":"c","n":"","n %%":"","n %":"","goal":10}]}`
	if got := string(marshal(t, block)); got != want {
		t.Errorf("\n got %s\nwant %s", got, want)
	}
	if len(data.Rows[0]) != 3 {
		t.Error("the answer itself was changed")
	}
}

func TestEachYearIsASeries(t *testing.T) {
	for bucket, c := range map[string]struct {
		days string
		want string
	}{
		"month":   {"2024-11-01 2025-03-01 2025-11-01", `["03","11"],"series":[{"name":"2024","color":"","points":[0,1],"missing":[0]},{"name":"2025","color":"","points":[2,3]}]`},
		"":        {"2024-11-01 2025-03-01 2025-11-01", `["03","11"],"series":[{"name":"2024","color":"","points":[0,1],"missing":[0]},{"name":"2025","color":"","points":[2,3]}]`},
		"day":     {"2024-02-29 2025-01-15 2025-02-28", `["01-15","02-28","02-29"],"series":[{"name":"2024","color":"","points":[0,0,1],"missing":[0,1]},{"name":"2025","color":"","points":[2,3,0],"missing":[2]}]`},
		"quarter": {"2024-10-01 2025-01-01 2025-10-01", `["Q1","Q4"],"series":[{"name":"2024","color":"","points":[0,1],"missing":[0]},{"name":"2025","color":"","points":[2,3]}]`},
		// The week of December 30, 2024 is the first of 2025.
		"week": {"2024-01-08 2024-12-30 2025-01-06", `["W01","W02"],"series":[{"name":"2024","color":"","points":[0,1],"missing":[0]},{"name":"2025","color":"","points":[2,3]}]`},
	} {
		data := answer("day:date n")
		data.Columns[0].Bucket = bucket
		for i, day := range strings.Fields(c.days) {
			data.Rows = append(data.Rows, []any{day, float64(i + 1)})
		}
		block, err := Build(data, Spec{Type: widget.Line, Style: widget.Style{ByYear: true}})
		if err != nil {
			t.Fatal(err)
		}
		line := block.(*Line)
		for i := range line.Series {
			line.Series[i].Color, line.Series[i].Dashed, line.Series[i].Area = "", nil, nil
		}
		if got := string(marshal(t, block)); !strings.Contains(got, `"xLabels":`+c.want) {
			t.Errorf("%s:\n got %s\nwant %s", bucket, got, c.want)
		}
	}
}

func TestNumbersThatStandForANameAreWrittenInEveryChart(t *testing.T) {
	weekday, month, hour := &model.Format{Kind: model.Weekday}, &model.Format{Kind: model.Month}, &model.Format{Kind: model.Hour}
	groups := func(rows [][]any, formats ...*model.Format) Data {
		data := Data{Rows: rows}
		for i, format := range formats {
			data.Columns = append(data.Columns, Column{Name: string(rune('a' + i)), Type: result.Number, Format: format, Group: true})
		}
		data.Columns = append(data.Columns, Column{Name: "n", Type: result.Number})

		return data
	}
	one := func(day int64) []any { return []any{day, 1.0} }
	for name, c := range map[string]struct {
		kind widget.Type
		data Data
		want []string
	}{
		"both sides, by their numbers": {
			widget.Heatmap, groups([][]any{{int64(10), int64(7), 1.0}, {int64(9), int64(1), 2.0}, {nil, int64(2), 3.0}}, hour, weekday),
			[]string{`"labelFormat":{"kind":"hour"}`, `"xLabels":["9","10",""]`, `"yLabels":["1","2","7"]`, `"yFormat":{"kind":"weekday"}`},
		},
		"the levels under the first": {
			widget.Treemap, groups([][]any{{int64(1), int64(3), 1.0}}, month, weekday),
			[]string{`"labelFormat":{"kind":"month"}`, `"levelFormats":[{"kind":"weekday"}]`},
		},
		"Monday to January is not a loop": {
			widget.Sankey, groups([][]any{{int64(1), int64(1), 5.0}, {int64(2), int64(1), 4.0}}, weekday, month),
			[]string{`"labelFormat":{"kind":"weekday"},"links":[{"from":"1","to":"1","value":5},{"from":"2","to":"1","value":4}]`, `"toFormat":{"kind":"month"}`},
		},
		"Monday to Monday is": {
			widget.Sankey, groups([][]any{{int64(1), int64(1), 5.0}, {int64(2), int64(1), 4.0}}, weekday, weekday),
			[]string{`"notices":[{"reason":"loop","count":1`, `"links":[{"from":"2","to":"1","value":4}]`},
		},
		"boxes":     {widget.BoxPlot, groups([][]any{one(7), one(1)}, weekday), []string{`"labelFormat":{"kind":"weekday"}`, `"boxes":[{"label":"1"`}},
		"a radar":   {widget.Radar, groups([][]any{one(1), one(7)}, weekday), []string{`"labelFormat":{"kind":"weekday"},"categories":["1","7"]`}},
		"steps":     {widget.Waterfall, groups([][]any{one(1)}, weekday), []string{`"labelFormat":{"kind":"weekday"},"steps":[{"label":"1"`}},
		"slices":    {widget.Pie, groups([][]any{one(1)}, weekday), []string{`"labelFormat":{"kind":"weekday"},"data":[{"label":"1"`}},
		"no levels": {widget.Sunburst, answer("a:string b:string n", []any{"x", "y", 1.0}), []string{`{"type":"sunburst","nodes":[{`}},
	} {
		block, err := Build(c.data, Spec{Type: c.kind})
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		got := string(marshal(t, block))
		for _, want := range c.want {
			if !strings.Contains(got, want) {
				t.Errorf("%s:\n got %s\nwant %s", name, got, want)
			}
		}
	}
}

func TestWhatHasNoYearIsNotSplitByYears(t *testing.T) {
	for name, column := range map[string]Column{
		"months of any year": {Name: "at", Type: result.Number, Format: &model.Format{Kind: model.Month}},
		"hours of a day":     {Name: "at", Type: result.Datetime, Bucket: "hour"},
	} {
		data := Data{
			Columns: []Column{column, {Name: "n", Type: result.Number}},
			Rows:    [][]any{{"2026-01-01 08:00:00", 1.0}, {"2026-01-01 09:00:00", 2.0}},
		}
		block, err := Build(data, Spec{Type: widget.Line, Style: widget.Style{ByYear: true}, Map: &widget.Map{XCol: "at", Series: []widget.Series{{Name: "n", Col: "n"}}}})
		if err != nil {
			t.Fatal(err)
		}
		if line := block.(*Line); len(line.Series) != 1 || len(line.XLabels) != 2 {
			t.Errorf("%s: %s", name, marshal(t, block))
		}
	}
}
