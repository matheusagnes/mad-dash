package block

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"app/engine/model"
	"app/engine/result"
	"app/engine/widget"
)

// byTwo is what a model answers to a question with two groups.
func byTwo(first, second Column, metrics string, rows ...[]any) Data {
	data := Data{Columns: []Column{first, second}, Rows: rows}
	data.Columns[0].Group, data.Columns[1].Group = true, true
	for _, name := range strings.Fields(metrics) {
		data.Columns = append(data.Columns, Column{Name: name, Type: result.Number})
	}

	return data
}

// seen writes the labels and the series of a chart in one line for each.
func seen(t *testing.T, block Block) []string {
	t.Helper()
	line := func(name string, numbers []float64, missing []int) string {
		words := []string{name + ":"}
		for i, n := range numbers {
			if slices.Contains(missing, i) {
				words = append(words, "_")
			} else {
				words = append(words, fmt.Sprint(n))
			}
		}

		return strings.Join(words, " ")
	}
	var lines []string
	switch block := block.(type) {
	case *Bars:
		lines = append(lines, strings.Join(block.Categories, " "))
		for _, s := range block.Series {
			lines = append(lines, line(s.Name, s.Values, s.Missing))
		}
	case *Radar:
		lines = append(lines, strings.Join(block.Categories, " "))
		for _, s := range block.Series {
			lines = append(lines, line(s.Name, s.Values, s.Missing))
		}
	case *Line:
		lines = append(lines, strings.Join(block.XLabels, " "))
		for _, s := range block.Series {
			lines = append(lines, line(s.Name, s.Points, s.Missing))
		}
	default:
		t.Fatalf("no series in %T", block)
	}

	return lines
}

func TestASecondGroupMakesTheSeries(t *testing.T) {
	month := Column{Name: "at", Type: result.Date, Bucket: "month"}
	status := Column{Name: "status", Type: result.String}
	weekday := Column{Name: "day", Type: result.Number, Format: &model.Format{Kind: model.Weekday}}
	average := func(data Data) Data {
		data.Columns[2].Format = &model.Format{Kind: "number", NoSum: true}

		return data
	}
	sales := [][]any{
		{"2026-02-01", "paid", 5.0}, {"2026-01-01", "pending", 2.0}, {"2026-01-01", "paid", 4.0}, {"2026-02-01", nil, 1.0},
	}
	for name, c := range map[string]struct {
		kind  widget.Type
		data  Data
		style widget.Style
		cols  *widget.Map
		want  []string
	}{
		"dates in order, and a gap where there is nothing": {
			kind: widget.Line, data: byTwo(month, status, "n", sales...),
			want: []string{"2026-01-01 2026-02-01", "—: _ 1", "paid: 4 5", "pending: 2 _"},
		},
		"time goes along the axis, whichever comes first": {
			kind: widget.Bars, data: byTwo(status, month, "n", []any{"paid", "2026-01-01", 4.0}, []any{"open", "2026-02-01", 1.0}),
			want: []string{"2026-01-01 2026-02-01", "open: _ 1", "paid: 4 _"},
		},
		"days of the week too": {
			kind: widget.Radar, data: byTwo(status, weekday, "n", []any{"paid", int64(3), 4.0}, []any{"paid", int64(1), 1.0}),
			want: []string{"1 3", "paid: 1 4"},
		},
		"without time, the first one is the axis": {
			kind: widget.Bars, data: byTwo(Column{Name: "country", Type: result.String}, status, "n", []any{"US", "paid", 1.0}, []any{"BR", "paid", 2.0}),
			want: []string{"US BR", "paid: 1 2"},
		},
		"each metric has its series": {
			kind: widget.Bars, data: byTwo(month, status, "n total", []any{"2026-01-01", "paid", 1.0, 10.0}, []any{"2026-01-01", "open", 2.0, 20.0}),
			want: []string{"2026-01-01", "open · n: 2", "paid · n: 1", "open · total: 20", "paid · total: 10"},
		},
		"a group that is a number is not one more series": {
			kind: widget.Bars, data: byTwo(month, Column{Name: "store", Type: result.Number}, "n", []any{"2026-01-01", int64(7), 1.0}),
			want: []string{"2026-01-01", "7: 1"},
		},
		"years after the groups": {
			kind: widget.Line, style: widget.Style{ByYear: true},
			data: byTwo(month, status, "n", []any{"2025-01-01", "paid", 1.0}, []any{"2026-01-01", "open", 2.0}),
			want: []string{"01", "open · 2025: _", "open · 2026: 2", "paid · 2025: 1", "paid · 2026: _"},
		},
		"a query without a model says which column": {
			kind: widget.Line, data: answer("at:string kind:string n", []any{"a", "x", 1.0}, []any{"b", "y", 2.0}, []any{"b", "y", 3.0}),
			cols: &widget.Map{XCol: "at", SplitCol: "kind", Series: []widget.Series{{Col: "n"}}},
			want: []string{"a b", "x: 1 _", "y: _ 5"},
		},
		"averages are not added": {
			kind: widget.Bars, data: average(byTwo(month, status, "n", []any{"2026-01-01", "paid", 1.0}, []any{"2026-01-01", "paid", 3.0})),
			want: []string{"2026-01-01", "paid: 1"},
		},
	} {
		block, err := Build(c.data, Spec{Type: c.kind, Style: c.style, Map: c.cols})
		if err != nil {
			t.Errorf("%s: %v", name, err)

			continue
		}
		if got := seen(t, block); !slices.Equal(got, c.want) {
			t.Errorf("%s:\n got %q\nwant %q", name, got, c.want)
		}
	}
}

func TestSeriesSayHowToWriteTheirNames(t *testing.T) {
	weekday := Column{Name: "day", Type: result.Number, Format: &model.Format{Kind: model.Weekday}}
	month := Column{Name: "at", Type: result.Date, Bucket: "month"}
	block, err := Build(byTwo(month, weekday, "n", []any{"2026-01-01", int64(1), 4.0}), Spec{Type: widget.Bars})
	if err != nil {
		t.Fatal(err)
	}
	if got := string(marshal(t, block)); !strings.Contains(got, `"seriesFormat":{"kind":"weekday"}`) || !strings.Contains(got, `"name":"1"`) {
		t.Error(got)
	}
}

func TestAClickOnASplitChartFiltersByItsLabel(t *testing.T) {
	data := byTwo(Column{Name: "country", Type: result.String}, Column{Name: "status", Type: result.String}, "n",
		[]any{"BR", "paid", 1.0}, []any{"BR", "open", 1.0}, []any{"US", "open", 1.0})
	block, err := Build(data, Spec{Type: widget.Bars, Emit: []widget.Emit{{From: "status", As: "s"}, {From: "country", As: "c"}}})
	if err != nil {
		t.Fatal(err)
	}
	if got := string(marshal(t, block.(*Bars).K)); got != `[{"c":"BR"},{"c":"US"}]` {
		t.Error(got)
	}
}

func TestAGoalInAColumnStaysWithItsLabel(t *testing.T) {
	data := byTwo(Column{Name: "at", Type: result.Date}, Column{Name: "status", Type: result.String}, "n goal",
		[]any{"2026-02-01", "paid", 1.0, 20.0}, []any{"2026-01-01", "paid", 1.0, 10.0}, []any{"2026-01-01", "open", 1.0, 10.0})
	block, err := Build(data, Spec{Type: widget.Line, Style: widget.Style{Goals: []widget.GoalLine{{Col: "goal"}}}})
	if err != nil {
		t.Fatal(err)
	}
	line := block.(*Line)
	if len(line.Series) != 2 || len(line.Goals) != 1 || !slices.Equal(line.Goals[0].Values, []float64{10, 20}) {
		t.Errorf("%s", marshal(t, block))
	}
}

func TestTooManySeriesLeaveTheSmallestOut(t *testing.T) {
	var rows [][]any
	for i := range maxSplit + 3 {
		rows = append(rows, []any{"BR", fmt.Sprintf("%03d", i), float64(i)})
	}
	block, err := Build(byTwo(Column{Name: "country", Type: result.String}, Column{Name: "store", Type: result.String}, "n", rows...), Spec{Type: widget.Bars})
	if err != nil {
		t.Fatal(err)
	}
	bars := block.(*Bars)
	if len(bars.Series) != maxSplit || bars.Series[0].Name != "003" {
		t.Errorf("%d series from %s", len(bars.Series), bars.Series[0].Name)
	}
	if len(bars.Notices) != 1 || bars.Notices[0].Reason != ManySeries || bars.Notices[0].Count != 3 {
		t.Errorf("%+v", bars.Notices)
	}
}
