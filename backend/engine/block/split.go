package block

import (
	"cmp"
	"math"
	"slices"

	"app/engine/result"
	"app/engine/widget"
)

// maxSplit is how many series a second group makes at most. More than this is a chart that
// nobody can read, and one that a browser takes long to draw.
const maxSplit = 50

// noGroup is the name of the series of the rows without a value in the second group.
const noGroup = "—"

// split puts each value of a second group in a series of its own: a line for each country,
// and not the same month once for each of them.
func (b *builder) split(label string, m *widget.Map) ([]widget.Series, error) {
	if m.SplitCol == "" || m.SplitCol == label {
		return m.Series, nil
	}
	x, by := b.find(label), b.find(m.SplitCol)
	if x < 0 || by < 0 {
		return nil, nothing()
	}
	var from []int // the columns with the numbers
	for _, s := range m.Series {
		column := b.find(s.Col)
		if column < 0 {
			return nil, nothing()
		}
		from = append(from, column)
	}
	labels, groups := b.labelsOf(x), b.groupsOf(by, from)

	at := func(list []string) map[string]int {
		places := map[string]int{}
		for i, name := range list {
			places[name] = i
		}

		return places
	}
	rowOf, groupOf := at(labels), at(groups)
	cells := make([][]Cell, len(labels))
	first := make([][]any, len(labels)) // the first row of each label
	values := map[string]any{}          // the ones that the groups are the text of
	for i := range cells {
		cells[i] = empty(len(from) * len(groups))
	}
	for _, row := range b.Rows {
		i := rowOf[text(row[x])]
		if first[i] == nil {
			first[i] = row
		}
		values[text(row[by])] = row[by]
		group, shown := groupOf[text(row[by])]
		if !shown {
			continue
		}
		for j, column := range from {
			if n, ok := number(row[column]); ok {
				cell := &cells[i][j*len(groups)+group]
				*cell = Cell(b.both(float64(*cell), n, b.Columns[column].Format))
			}
		}
	}

	columns := []Column{b.Columns[x]}
	var chosen []widget.Series
	for j, s := range m.Series {
		for _, group := range groups {
			own := b.Columns[from[j]]
			name := cmp.Or(group, noGroup)
			if len(m.Series) > 1 {
				name += " · " + cmp.Or(s.Name, own.Label, s.Col)
			}
			own.Name, own.Label, own.Format = s.Col+" "+group, name, b.format(from[j])
			columns = append(columns, own)
			chosen = append(chosen, widget.Series{Name: name, Col: own.Name, Dashed: s.Dashed, Area: s.Area})
			if as := b.point(by); as != "" {
				b.points[own.Name] = b.of(Keys{{as, values[group]}}, s.Col)
			}
		}
	}
	rows := make([][]any, len(labels))
	for i := range labels {
		rows[i] = []any{first[i][x]}
		for _, n := range cells[i] {
			var value any
			if n := float64(n); !math.IsNaN(n) {
				value = n
			}
			rows[i] = append(rows[i], value)
		}
	}
	// A goal that comes in a column is one for each label, so any of its rows has it.
	for _, goal := range b.style.Goals {
		if column := b.find(goal.Col); column >= 0 && !slices.Contains(from, column) {
			columns = append(columns, b.Columns[column])
			for i := range rows {
				rows[i] = append(rows[i], first[i][column])
			}
		}
	}
	b.header.SeriesFormat = b.labelFormat(by)
	// A click is on a label, which is in every series.
	emit := slices.DeleteFunc(slices.Clone(b.emit), func(e emitted) bool { return e.column != x })
	for i := range emit {
		emit[i].column = 0
	}
	b.Columns, b.Rows, b.emit = columns, rows, emit

	return chosen, nil
}

// groupsOf has the values of a second group, always in the same order, so that a filter does
// not change the colors. When there are too many, the largest stay.
func (b *builder) groupsOf(by int, numbers []int) []string {
	size := map[string]float64{}
	for _, row := range b.Rows {
		group := text(row[by])
		size[group] += 0
		for _, column := range numbers {
			if n, ok := number(row[column]); ok {
				size[group] += math.Abs(n)
			}
		}
	}
	groups := b.labelsOf(by)
	if !isDate(b.Columns[by]) && !b.Columns[by].Format.IsName() && len(b.style.Order) == 0 {
		slices.Sort(groups)
	}
	if len(groups) <= maxSplit {
		return groups
	}
	largest := slices.Clone(groups)
	slices.SortStableFunc(largest, func(one, other string) int { return cmp.Compare(size[other], size[one]) })
	for range largest[maxSplit:] {
		b.notice(ManySeries, "")
	}

	return slices.DeleteFunc(groups, func(group string) bool { return slices.Contains(largest[maxSplit:], group) })
}

// splitsOf are the label and the second group of a model with two of them: time goes along
// the axis, and the other one makes the series.
func splitsOf(columns []Column) (label, split string) {
	groups := slices.DeleteFunc(slices.Clone(columns), func(c Column) bool { return !c.Group })
	if len(groups) != 2 {
		return "", ""
	}
	along := func(c Column) bool { return isDate(c) || c.Type == result.Number && c.Format.IsName() }
	if along(groups[1]) && !along(groups[0]) {
		slices.Reverse(groups)
	}

	return groups[0].Name, groups[1].Name
}
