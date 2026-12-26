package outline

import (
	"slices"
	"strings"
	"testing"

	"app/engine/model"
	"app/engine/sheet"
)

func row(values ...any) []sheet.Cell {
	cells := make([]sheet.Cell, len(values))
	for i, value := range values {
		cells[i].Value = value
	}

	return cells
}

func written(lines []Line) string {
	var out []string
	for _, line := range lines {
		text := strings.Repeat(" ", line.Level) + map[Kind]string{Row: "-", Group: "+", Total: "=", Grand: "=="}[line.Kind] + line.Name.String()
		if line.Kind != Group {
			for _, cell := range line.Cells {
				text += "|" + cell.String()
			}
		}
		if line.Break {
			text += " (page)"
		}
		out = append(out, text)
	}

	return strings.Join(out, "\n")
}

func all(o *Outline, rows ...[]sheet.Cell) string {
	var lines []Line
	for _, row := range rows {
		lines = append(lines, o.Row(row)...)
	}

	return written(append(lines, o.End(true)...))
}

func TestTheTotalsAreTheOnesOfTheDatabase(t *testing.T) {
	// An average, which no sum of the rows gives.
	o := &Outline{
		Levels: []Level{{Column: 0, Break: true}, {Column: 1}}, Sums: []Sum{{Column: 3}},
		Totals: &Totals{
			Levels: [][][]sheet.Cell{{row("N", nil, nil, 2.5), row("S", nil, nil, 9.0)}, {row("N", "a", nil, 2.0), row("N", "b", nil, 4.0), row("S", "a", nil, 9.0)}},
			All:    row(nil, nil, nil, 5.5),
		},
	}
	got := all(o, row("N", "a", "x", 1.0), row("N", "a", "y", 3.0), row("N", "b", "x", 4.0), row("S", "a", "x", 9.0))
	want := `+N (page)
 +a
-|N|a|x|1
-|N|a|y|3
 =a||||2
 +b
-|N|b|x|4
 =b||||4
=N||||2.5
+S (page)
 +a
-|S|a|x|9
 =a||||9
=S||||9
==||||5.5`
	if got != want {
		t.Errorf("%s", got)
	}
}

func TestWhatAddsUpIsAddedWhenNobodyCouldAsk(t *testing.T) {
	first, second := row("N", 0.1, 0.5), row("N", 0.2, 0.5)
	o := &Outline{Levels: []Level{{Column: 0}}, Sums: []Sum{{Column: 1}, {2, &model.Format{NoSum: true}}}}
	if got := all(o, first, second); !strings.HasSuffix(got, "=N||0.3|\n==||0.3|") {
		t.Errorf("%s", got)
	}
}

func TestALevelMayBeOnlyAHeading(t *testing.T) {
	o := &Outline{Levels: []Level{{Column: 0, NoTotal: true}}, Sums: []Sum{{Column: 1}}}
	if got := all(o, row("N", int64(1)), row(nil, int64(2)), row(nil, int64(3))); got != "+N\n-|N|1\n+\n-||2\n-||3\n==||6" {
		t.Errorf("%s", got)
	}
	if lines := (&Outline{Levels: o.Levels}).End(true); lines != nil {
		t.Error("a table without rows has a total:", written(lines))
	}
	flat := &Outline{Sums: []Sum{{Column: 0}}}
	if got := all(flat, row(int64(1)), row(int64(2))); !slices.Equal(strings.Split(got, "\n"), []string{"-|1", "-|2", "==|3"}) {
		t.Errorf("%s", got)
	}
}

func TestTwoGroupsWithTheSameNameHaveNoTotalOfTheDatabase(t *testing.T) {
	o := &Outline{
		Levels: []Level{{Column: 0}}, Sums: []Sum{{Column: 1}},
		Totals: &Totals{Levels: [][][]sheet.Cell{{row(nil, 1.0), row("", 2.0)}}, All: row(nil, 3.0)},
	}
	if got := all(o, row(nil, 1.0), row("", 2.0)); got != "+\n-||1\n-||2\n=||3\n==||3" {
		t.Errorf("%s", got)
	}
}
