package insight

import (
	"encoding/json/v2"
	"math"
	"slices"
	"testing"
	"time"

	"app/engine/block"
	"app/engine/model"
	"app/engine/result"
	"app/engine/widget"
)

type rows = [][]any

// draw makes the block a widget would have. The names are "column" or "column:type", of
// numbers when nothing is said.
func draw(t *testing.T, kind widget.Type, columns []block.Column, rows rows) Answer {
	t.Helper()
	b, err := block.Build(block.Data{Columns: columns, Rows: rows}, block.Spec{Type: kind})
	if err != nil {
		t.Fatal(err)
	}

	return Answer{Block: b}
}

func number(name string) block.Column { return block.Column{Name: name, Type: result.Number} }
func text(name string) block.Column   { return block.Column{Name: name, Type: result.String} }
func date(name string) block.Column   { return block.Column{Name: name, Type: result.Date} }

func money(name string) block.Column {
	return block.Column{Name: name, Type: result.Number, Format: &model.Format{Kind: "currency"}}
}

func on(day string) time.Time {
	at, err := time.Parse(time.DateOnly, day)
	if err != nil {
		panic(err)
	}

	return at
}

func TestReadings(t *testing.T) {
	countries := []block.Column{text("country"), number("revenue")}
	averages := []block.Column{text("country"), {Name: "ticket", Type: result.Number, Format: &model.Format{Kind: "number", NoSum: true}}}
	months := []block.Column{date("month"), number("revenue")}
	answers := map[string]Answer{
		"table":            draw(t, widget.Table, countries, rows{{"BR", 200.5}, {"JP", 300.75}, {"DE", 99.9}}),
		"with nulls":       draw(t, widget.Table, countries, rows{{"BR", nil}, {"JP", 300.75}, {"DE", 99.9}}),
		"nulls only":       draw(t, widget.Table, countries, rows{{"BR", nil}}),
		"no rows":          draw(t, widget.Table, countries, nil),
		"with text":        draw(t, widget.Table, countries, rows{{"BR", int64(1)}, {"JP", "n/a"}}),
		"long numbers":     draw(t, widget.Table, countries, rows{{"BR", "12345678901234567.50"}, {"JP", "7"}}),
		"same names":       draw(t, widget.Table, []block.Column{number("Total"), number("total")}, rows{{int64(1), int64(2)}}),
		"line":             draw(t, widget.Line, months, rows{{"2026-06-01", int64(100)}, {"2026-07-01", int64(100)}, {"2026-08-01", int64(75)}}),
		"line with a hole": draw(t, widget.Line, months, rows{{"2026-06-01", int64(100)}, {"2026-07-01", nil}, {"2026-08-01", int64(75)}}),
		"bar":              draw(t, widget.Bar, countries, rows{{"BR", int64(1)}, {"DE", int64(2)}, {"BR", int64(3)}}),
		"bar with a hole":  draw(t, widget.Bar, countries, rows{{"BR", nil}, {"DE", int64(2)}}),
		"kpis":             draw(t, widget.KPIs, []block.Column{number("a"), number("b")}, rows{{int64(1200), nil}}),
		"waterfall":        draw(t, widget.Waterfall, countries, rows{{"BR", 10.0}, {"DE", -4.0}}),
		"states":           draw(t, widget.Brazil, countries, rows{{"SP", 10.0}, {"Bahia", 4.0}}),
		"compared": {Block: &block.KPIs{Items: []block.KPI{{Label: "a", Value: "5", Comparisons: []block.Comparison{
			{Label: "last year", Value: "-0.25"}, {Label: "last month"},
		}}}}},
		"huge":        draw(t, widget.Table, countries, rows{{"BR", 1e13}, {"JP", 9e14}}),
		"averages":    draw(t, widget.Bar, averages, rows{{"BR", 10.0}, {"DE", 20.0}}),
		"one average": draw(t, widget.Bar, averages, rows{{"BR", 10.0}}),
		"nothing":     {Block: block.NoResults()},
	}
	truncated := answers["table"]
	truncated.Truncated = true
	answers["truncated"] = truncated

	for _, c := range []struct {
		answer, metric string
		aggregation    Aggregation
		want           float64
		reason         string
	}{
		{"table", "revenue", First, 200.5, ""},
		{"table", "revenue", Max, 300.75, ""},
		{"table", "revenue", Min, 99.9, ""},
		{"table", "revenue", Sum, 601.15, ""},
		{"table", "REVENUE", First, 200.5, ""},
		{"table", "country", Sum, 0, MetricUnavailable},
		{"table", "gone", Sum, 0, MetricUnavailable},
		// PHP took the second row for the first.
		{"with nulls", "revenue", First, 0, NumberUnavailable},
		{"with nulls", "revenue", Min, 99.9, ""},
		{"nulls only", "revenue", Sum, 0, NumberUnavailable},
		{"no rows", "revenue", Sum, 0, MetricUnavailable},
		{"nothing", "revenue", Sum, 0, MetricUnavailable},
		// PHP added up the rows it understood.
		{"with text", "revenue", Sum, 0, MetricUnavailable},
		{"long numbers", "revenue", First, 12345678901234567.5, NumberUnavailable},
		{"long numbers", "revenue", Min, 7, ""},
		// PHP took the first of them.
		{"same names", "TOTAL", First, 0, MetricUnavailable},
		{"same names", "total", First, 2, ""},
		// The chart draws a zero there, and PHP sent it.
		{"line with a hole", "revenue", Min, 75, ""},
		{"line with a hole", "revenue", PercentChange, 0, ChangeUnavailable},
		{"line", "revenue", PercentChange, -25, ""},
		{"bar", "value", Sum, 6, ""},
		{"averages", "value", Sum, 0, SumUnavailable},
		{"averages", "value", Max, 20, ""},
		{"one average", "value", Sum, 10, ""},
		{"bar", "BR", Sum, 4, ""},
		{"bar", "DE", First, 2, ""},
		{"bar with a hole", "value", First, 0, NumberUnavailable},
		{"bar with a hole", "value", Max, 2, ""},
		{"kpis", "a", First, 1200, ""},
		{"kpis", "b", First, 0, NumberUnavailable},
		{"waterfall", "value", Sum, 6, ""},
		{"waterfall", "DE", First, -4, ""},
		{"states", "BA", First, 4, ""},
		{"compared", "a: last year", First, -0.25, ""},
		{"compared", "a: last month", First, 0, NumberUnavailable},
		// The database has no room for it, and PHP failed when it kept the reading.
		{"huge", "revenue", Sum, 0, NumberUnavailable},
		// PHP gave the total of the rows that were left.
		{"truncated", "revenue", Sum, 0, ResultTruncated},
		{"truncated", "revenue", Max, 0, ResultTruncated},
		{"truncated", "revenue", First, 200.5, ""},
	} {
		rule := Rule{c.metric, c.aggregation, AtLeast, math.Inf(-1)}
		reading, met, err := rule.Evaluate(answers[c.answer], on("2026-09-01"))
		if Reason(err) != c.reason || (err == nil) != (c.reason == "") {
			t.Errorf("%s of %s in %s: got %v %v", c.aggregation, c.metric, c.answer, reading.Value, err)
		} else if err == nil && (math.Abs(reading.Value-c.want) > 1e-9 || !met) {
			t.Errorf("%s of %s in %s: got %v", c.aggregation, c.metric, c.answer, reading.Value)
		} else if err != nil && (reading != Reading{} || met) {
			t.Errorf("%s of %s in %s: refused with %+v", c.aggregation, c.metric, c.answer, reading)
		}
	}
}

func TestPercentChange(t *testing.T) {
	for name, c := range map[string]struct {
		labels string
		values []any
		want   float64
		ok     bool
	}{
		"days":     {"2026-07-01 2026-07-02", []any{int64(80), int64(100)}, 25, true},
		"months":   {"2026-07 2026-08", []any{int64(100), int64(75)}, -25, true},
		"quarters": {"2026-01-01 2026-04-01", []any{int64(100), int64(75)}, -25, true},
		// PHP only knew days when the label had one, and a model gives the months this way.
		"months as dates":       {"2026-06-01 2026-07-01 2026-08-01", []any{int64(1), int64(100), int64(75)}, -25, true},
		"weeks":                 {"2026-07-06 2026-07-13", []any{int64(100), int64(75)}, -25, true},
		"below zero":            {"2026-07-01 2026-07-02", []any{int64(-50), int64(-75)}, -50, true},
		"to zero":               {"2026-07-01 2026-07-02", []any{int64(50), int64(0)}, -100, true},
		"from zero":             {"2026-07-01 2026-07-02", []any{int64(0), int64(5)}, 0, false},
		"a day is missing":      {"2026-07-01 2026-07-02 2026-07-04", []any{int64(1), int64(2), int64(3)}, 0, false},
		"a month is missing":    {"2026-05-01 2026-06-01 2026-08-01", []any{int64(1), int64(2), int64(3)}, 0, false},
		"a gap long ago":        {"2026-07-01 2026-07-03 2026-07-04 2026-07-05", []any{int64(1), int64(2), int64(4), int64(8)}, 100, true},
		"backwards":             {"2026-07-02 2026-07-01", []any{int64(1), int64(2)}, 0, false},
		"the same day twice":    {"2026-07-01 2026-07-01", []any{int64(1), int64(2)}, 0, false},
		"one period":            {"2026-07-01", []any{int64(1)}, 0, false},
		"the last has nothing":  {"2026-07-01 2026-07-02 2026-07-03", []any{int64(1), int64(2), nil}, 0, false},
		"the first has nothing": {"2026-07-01 2026-07-02 2026-07-03", []any{nil, int64(2), int64(3)}, 50, true},
		"not dates":             {"Jan Feb", []any{int64(1), int64(2)}, 0, false},
		"no such day":           {"2026-02-29 2026-02-30", []any{int64(1), int64(2)}, 0, false},
		"months and days":       {"2026-07 2026-08-01", []any{int64(1), int64(2)}, 0, false},
	} {
		var data rows
		for i, label := range split(c.labels) {
			data = append(data, []any{label, c.values[i]})
		}
		for _, kind := range []widget.Type{widget.Line, widget.Area, widget.Bars, widget.Bar, widget.Table, widget.Trend} {
			if kind == widget.Bar && slices.Contains(c.values, nil) {
				continue // the bar is not drawn, and nobody can tell where it was
			}
			metric := "n"
			if kind == widget.Bar || kind == widget.Trend {
				metric = "value"
			}
			answer := draw(t, kind, []block.Column{date("day"), number("n")}, data)
			reading, met, err := Rule{metric, PercentChange, Equal, c.want}.Evaluate(answer, on("2026-09-01"))
			if (err == nil) != c.ok || met != c.ok || err != nil && Reason(err) != ChangeUnavailable {
				t.Errorf("%s in a %s: got %+v %v", name, kind, reading, err)
			}
		}
	}
}

func TestAChangeSaysWhatItCompared(t *testing.T) {
	answer := draw(t, widget.Line, []block.Column{date("month"), number("n")}, rows{{"2026-07", int64(100)}, {"2026-08", int64(75)}})
	reading, _, err := Rule{"n", PercentChange, Below, -10}.Evaluate(answer, on("2026-09-01"))
	const want = `{"value":-25,"comparison":{"previous":100,"current":75,"from":"2026-07","to":"2026-08"}}`
	if got, _ := json.Marshal(reading); err != nil || string(got) != want {
		t.Errorf("got %s %v", got, err)
	}
}

func TestAge(t *testing.T) {
	now := time.Date(2026, 9, 9, 12, 0, 0, 0, time.UTC)
	columns := []block.Column{text("updated_at"), number("value")}
	table := func(dates ...any) Answer {
		var data rows
		for _, date := range dates {
			data = append(data, []any{date, int64(1)})
		}

		return draw(t, widget.Table, columns, data)
	}
	for name, c := range map[string]struct {
		answer Answer
		hours  float64
		reason string
	}{
		"in any order":       {table("2026-09-08 06:00:00", "2026-09-07 12:00:00"), 30, ""},
		"with empty ones":    {table(nil, "", "2026-09-08T06:00:00Z"), 30, ""},
		"with an offset":     {table("2026-09-08 03:00:00-03:00"), 30, ""},
		"with a fraction":    {table("2026-09-09 11:59:59.500000"), 0.5 / 3600, ""},
		"only the day":       {table("2026-09-08"), 36, ""},
		"now":                {table("2026-09-09 12:00:00"), 0, ""},
		"in the future":      {table("2026-09-10", "2026-09-01"), 0, DateInTheFuture},
		"one is not a date":  {table("2026-09-08", "yesterday"), 0, DateUnavailable},
		"no such day":        {table("2026-02-30"), 0, DateUnavailable},
		"no such hour":       {table("2026-02-20 25:00:00"), 0, DateUnavailable},
		"a comma":            {table("2026-02-20 10:00:00,5"), 0, DateUnavailable},
		"all empty":          {table(nil, ""), 0, DateUnavailable},
		"no rows":            {table(), 0, DateUnavailable},
		"not a table":        {draw(t, widget.Line, columns, rows{{"2026-09-08", int64(1)}}), 0, DateUnavailable},
		"rows were left out": {Answer{Block: table("2026-09-08").Block, Truncated: true}, 0, DateMaybeTruncated},
		"cells were cut":     {Answer{Block: table("2026-09-08").Block, CellsCut: true}, 0, DateMaybeTruncated},
	} {
		reading, _, err := Rule{"Updated_At", AgeHours, Above, 24}.Evaluate(c.answer, now)
		if Reason(err) != c.reason || math.Abs(reading.Value-c.hours) > 1e-9 {
			t.Errorf("%s: got %v %v", name, reading.Value, err)
		}
	}

	reading, met, _ := Rule{"updated_at", AgeHours, Above, 24}.Evaluate(table("2026-09-08 06:00:00"), now)
	const want = `{"value":30,"freshness":{"latestAt":"2026-09-08T06:00:00.000000Z","evaluatedAt":"2026-09-09T12:00:00+00:00","unit":"hours"}}`
	if got, err := json.Marshal(reading); err != nil || string(got) != want || !met {
		t.Errorf("got %s %v", got, err)
	}
	if names := Dates(table("2026-09-08").Block); !slices.Equal(names, []string{"updated_at"}) {
		t.Errorf("the dates are %v", names)
	}
}

func TestOperators(t *testing.T) {
	for _, c := range []struct {
		value     float64
		operator  Operator
		threshold float64
		want      bool
	}{
		{11, Above, 10, true}, {10, Above, 10, false}, {10, AtLeast, 10, true}, {9.9, AtLeast, 10, false},
		{9, Below, 10, true}, {10, Below, 10, false}, {10, AtMost, 10, true}, {10.1, AtMost, 10, false},
		{10, Equal, 10, true}, {0.1 + 0.2, Equal, 0.3, true}, {10.1, Equal, 10, false},
	} {
		if met, err := (Rule{Operator: c.operator, Threshold: c.threshold}).isMet(c.value); met != c.want || err != nil {
			t.Errorf("%v %s %v: got %v %v", c.value, c.operator, c.threshold, met, err)
		}
	}
	answer := draw(t, widget.Table, []block.Column{number("n")}, rows{{int64(1)}})
	// PHP was silent for ever.
	for _, rule := range []Rule{{"n", First, "nonsense", 1}, {"n", "nonsense", Above, 0}} {
		if _, met, err := rule.Evaluate(answer, time.Time{}); met || err == nil {
			t.Errorf("%+v is a rule", rule)
		}
	}
}

func TestMetrics(t *testing.T) {
	two := []block.Column{text("m"), number("Revenue"), number("Cost")}
	one := []block.Column{text("m"), number("n")}
	for kind, c := range map[widget.Type]struct {
		columns []block.Column
		row     []any
		want    []string
	}{
		widget.Table:    {two, []any{"Jan", int64(10), int64(4)}, []string{"Cost", "Revenue"}},
		widget.Line:     {two, []any{"Jan", int64(10), int64(4)}, []string{"Cost", "Revenue"}},
		widget.Bars:     {two, []any{"Jan", int64(10), int64(4)}, []string{"Cost", "Revenue"}},
		widget.Combo:    {two, []any{"Jan", int64(10), int64(4)}, []string{"Cost", "Revenue"}}, // PHP had none
		widget.KPIs:     {two[1:], []any{int64(10), int64(4)}, []string{"Cost", "Revenue"}},
		widget.Bar:      {one, []any{"BR", int64(1)}, []string{"BR", "value"}},
		widget.Donut:    {one, []any{"BR", int64(1)}, []string{"BR", "value"}},
		widget.Funnel:   {one, []any{"BR", int64(1)}, []string{"BR", "value"}},
		widget.Stages:   {one, []any{"BR", int64(1)}, []string{"BR", "value"}},
		widget.Progress: {one, []any{"BR", int64(1)}, []string{"BR", "value"}},
		widget.Trend:    {one, []any{"2026-01-01", int64(1)}, []string{"value"}},
		widget.List:     {one, []any{"BR", int64(1)}, []string{"right"}},
	} {
		if names := Metrics(draw(t, kind, c.columns, rows{c.row}).Block); !slices.Equal(names, c.want) {
			t.Errorf("a %s has %v", kind, names)
		}
	}

	gauge := &block.Gauge{Value: 3, Max: 10}
	pivot := &block.Pivot{Measures: []block.Measure{{Label: "a"}, {Label: "b"}}, Cells: [][]block.Cell{{1, block.Cell(math.NaN())}, {3, 4}}}
	list := &block.List{Items: []block.ListItem{{Title: "BR", Right: "5"}}}
	for _, c := range []struct {
		block  block.Block
		metric string
		want   float64
	}{{gauge, "value", 3}, {pivot, "a", 4}, {pivot, "b", 4}, {list, "right", 5}} {
		if reading, _, err := (Rule{c.metric, Sum, Above, 0}).Evaluate(Answer{Block: c.block}, time.Time{}); err != nil || reading.Value != c.want {
			t.Errorf("%s of a %T: got %v %v", c.metric, c.block, reading.Value, err)
		}
	}
	if _, _, err := (Rule{"b", First, Above, 0}).Evaluate(Answer{Block: pivot}, time.Time{}); Reason(err) != NumberUnavailable {
		t.Errorf("an empty cell gave %v", err)
	}
}

func TestARuleOutlivesTheNameOfItsMetric(t *testing.T) {
	revenue := block.Column{Name: "revenue", Label: "Net sales", Type: result.Number}
	for kind, columns := range map[widget.Type][]block.Column{
		widget.Line: {date("month"), revenue},
		widget.Bars: {text("month"), revenue},
		widget.KPIs: {revenue},
	} {
		row := make([]any, len(columns))
		row[0], row[len(row)-1] = "2026-06-01", int64(7)
		answer := draw(t, kind, columns, rows{row})
		if names := Metrics(answer.Block); !slices.Equal(names, []string{"Net sales"}) {
			t.Errorf("%s offers %q", kind, names)
		}
		for _, name := range []string{"Net sales", "net sales", "revenue"} {
			if found, err := find(answer.Block, name); err != nil || found.values[0] != 7 {
				t.Errorf("%s, %s: %v", kind, name, err)
			}
		}
	}
}

func TestHowMuchOfItsGoalANumberIs(t *testing.T) {
	goals := []widget.GoalLine{{Value: new(40.0), Of: "b"}, {Value: new(80.0), Of: "a"}, {Value: new(1.0), Of: "a"}}
	build := func(kind widget.Type, columns []block.Column, style widget.Style, rows rows) Answer {
		b, err := block.Build(block.Data{Columns: columns, Rows: rows}, block.Spec{Type: kind, Style: style})
		if err != nil {
			t.Fatal(err)
		}

		return Answer{Block: b}
	}
	end := widget.Style{Goals: []widget.GoalLine{{Value: new(200.0)}}}
	numbers := build(widget.KPIs, []block.Column{number("a"), number("b"), number("c")}, widget.Style{Goals: goals}, rows{{60.0, 50.0, 1.0}})
	bars := build(widget.Progress, []block.Column{text("who"), number("n")}, end, rows{{"Ana", 100.0}, {"Bia", 250.0}})
	cut := bars
	cut.Truncated = true
	for name, c := range map[string]struct {
		answer Answer
		metric string
		want   float64
		reason string
	}{
		"a number":            {numbers, "a", 75, ""},
		"another one":         {numbers, "b", 125, ""},
		"without a goal":      {numbers, "c", 0, GoalUnavailable},
		"a gauge":             {build(widget.Gauge, []block.Column{number("n")}, end, rows{{50.0}}), "value", 25, ""},
		"a trend":             {build(widget.Trend, []block.Column{date("d"), number("n")}, end, rows{{"2026-01-01", 1.0}, {"2026-02-01", 150.0}}), "value", 75, ""},
		"one bar":             {bars, "Bia", 125, ""},
		"the farthest bar":    {bars, "value", 50, ""},
		"when some are gone":  {cut, "value", 0, ResultTruncated},
		"what takes no goals": {build(widget.Donut, []block.Column{text("who"), number("n")}, widget.Style{}, rows{{"Ana", 1.0}}), "Ana", 0, GoalUnavailable},
	} {
		reading, met, err := Rule{c.metric, OfGoal, Below, 100}.Evaluate(c.answer, time.Time{})
		if Reason(err) != c.reason || reading.Value != c.want || err == nil && met != (c.want < 100) {
			t.Errorf("%s: %v %v %v", name, reading.Value, met, err)
		}
	}
}
