// Package outline puts the rows of a table under the names of their groups, one group inside of
// the other, and gives each group its total.
package outline

import (
	"slices"
	"strings"

	"app/engine/model"
	"app/engine/result"
	"app/engine/sheet"
)

type Kind int

const (
	Row Kind = iota
	Group
	Total // of the group of its level
	Grand // of everything
)

// Line is one line of the report. The Cells of a Group are the ones of its first row.
type Line struct {
	Kind  Kind
	Level int
	Name  sheet.Cell // of a Group and of a Total: what its rows have in common
	Cells []sheet.Cell
	Break bool
	Blank bool // for a total without the number of some column, which nobody could ask for
}

// Level is one of the groups, from the outside.
type Level struct {
	Column  int // of the rows
	NoTotal bool
	Break   bool
}

// Sum is a column with a total.
type Sum struct {
	Column int
	Format *model.Format
}

// Totals are rows of the same table: each has the names of its groups in their columns, and
// the numbers of all of their rows, which the database gave. Without them, when nobody could
// ask, the ones that add up are added from the rows, whose numbers are as the database gave them.
type Totals struct {
	Levels [][][]sheet.Cell // by level
	All    []sheet.Cell
}

// Outline takes the rows in order, with the ones of a group together.
type Outline struct {
	Levels []Level
	Sums   []Sum
	Totals *Totals

	of      []map[string][]sheet.Cell
	now     []sheet.Cell // the last row
	started bool
	added   [][]float64 // by level, and then of everything
}

// Row gives the lines that a row brings: the totals of the groups that ended, the names of
// the ones that begin, and itself.
func (o *Outline) Row(cells []sheet.Cell) []Line {
	var lines []Line
	from := 0
	if o.started {
		from = slices.IndexFunc(o.Levels, func(level Level) bool { return !same(o.now[level.Column], cells[level.Column]) })
		if from < 0 {
			from = len(o.Levels)
		}
		lines = o.close(from)
	} else {
		o.begin()
	}
	for i := from; i < len(o.Levels); i++ {
		level := o.Levels[i]
		o.added[i] = make([]float64, len(cells))
		lines = append(lines, Line{Kind: Group, Level: i, Name: cells[level.Column], Cells: cells, Break: level.Break})
	}
	o.started, o.now = true, cells
	if o.added[len(o.Levels)] == nil {
		o.added[len(o.Levels)] = make([]float64, len(cells))
	}
	for i := range o.added {
		for _, sum := range o.Sums {
			o.added[i][sum.Column] += number(cells[sum.Column])
		}
	}

	return append(lines, Line{Kind: Row, Cells: cells})
}

// End gives the totals of the groups that are open, and the one of everything if it is wanted.
func (o *Outline) End(grand bool) []Line {
	if !o.started || len(o.Sums) == 0 {
		return nil
	}
	lines := o.close(0)
	if grand {
		cells, blank := o.total(len(o.Levels), nil)
		lines = append(lines, Line{Kind: Grand, Cells: cells, Blank: blank})
	}

	return lines
}

func (o *Outline) begin() {
	o.added = make([][]float64, len(o.Levels)+1)
	if o.Totals == nil {
		return
	}
	o.of = make([]map[string][]sheet.Cell, len(o.Levels))
	for i, rows := range o.Totals.Levels {
		if rows == nil {
			continue
		}
		o.of[i] = make(map[string][]sheet.Cell, len(rows))
		for _, row := range rows {
			path := o.path(i, row)
			if _, isTwice := o.of[i][path]; isTwice {
				row = nil // nothing and an empty text have the same name, and neither is the total
			}
			o.of[i][path] = row
		}
	}
}

// close ends the groups from a level on, the inner ones first.
func (o *Outline) close(from int) []Line {
	var lines []Line
	if len(o.Sums) == 0 {
		return nil
	}
	for i := len(o.Levels) - 1; i >= from; i-- {
		if o.Levels[i].NoTotal {
			continue
		}
		cells, blank := o.total(i, o.now)
		lines = append(lines, Line{Kind: Total, Level: i, Name: o.now[o.Levels[i].Column], Cells: cells, Blank: blank})
	}

	return lines
}

// total has only the columns with one, and tells when nobody knows the one of some column.
func (o *Outline) total(level int, row []sheet.Cell) (cells []sheet.Cell, blank bool) {
	var known []sheet.Cell
	switch {
	case o.Totals == nil:
	case level == len(o.Levels):
		known = o.Totals.All
	case o.of[level] != nil:
		known = o.of[level][o.path(level, row)]
	}
	cells = make([]sheet.Cell, len(o.now))
	for _, sum := range o.Sums {
		switch {
		case known != nil:
			cells[sum.Column] = sheet.Cell{Value: known[sum.Column].Value, Format: sum.Format}
		case sum.Format == nil || !sum.Format.NoSum:
			cells[sum.Column] = sheet.Cell{Value: result.Tidy(o.added[level][sum.Column]), Format: sum.Format}
		default:
			blank = true
		}
	}

	return cells, blank
}

func (o *Outline) path(level int, row []sheet.Cell) string {
	names := make([]string, level+1)
	for i := range names {
		names[i] = row[o.Levels[i].Column].String()
	}

	return strings.Join(names, "\x00")
}

func same(a, b sheet.Cell) bool { return a.String() == b.String() }

func number(cell sheet.Cell) float64 {
	switch value := cell.Value.(type) {
	case int64:
		return float64(value)
	case float64:
		return value
	}

	return 0
}
