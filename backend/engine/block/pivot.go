package block

import (
	"cmp"
	"math"
	"slices"
	"strings"

	"app/engine/failure"
	"app/engine/model"
	"app/engine/pivot"
	"app/engine/result"
	"app/engine/sqlgen"
	"app/engine/widget"
)

// Limits are how large a pivot may be: beyond them nobody can read it, and the browser
// takes long to draw it.
type Limits struct{ Rows, Columns, Cells int }

// NewPivot folds the answer to the query of a plan into a matrix with its totals. The
// totals that cannot be made from the cells come in asked, with one answer for each
// question of the plan. The warnings are for the reader: they say why a total is missing.
func NewPivot(plan *pivot.Plan, rows [][]any, asked [][][]any, style *widget.Style, emit []widget.Emit, limits Limits) (Block, []string, error) {
	if len(rows) == 0 {
		return NoResults(), nil, nil
	}
	if limit := plan.Query.Limit; len(rows) > limit {
		// Groups left out would look like zeros.
		return nil, nil, tooLarge("cells", len(rows), limit)
	}

	down, across := newAxis(plan.Rows), newAxis(plan.Columns)
	places := make([][2]int, len(rows))
	for i, row := range rows {
		places[i] = [2]int{down.place(row[:plan.Rows]), across.place(row[plan.Rows : plan.Rows+plan.Columns])}
		if count := len(down.headers); count > limits.Rows {
			return nil, nil, tooLarge("rows", count, limits.Rows)
		}
		if count := len(across.headers); count > limits.Columns {
			return nil, nil, tooLarge("cols", count, limits.Columns)
		}
	}
	if count := len(down.headers) * len(across.headers) * len(plan.Measures); count > limits.Cells {
		return nil, nil, tooLarge("cells", count, limits.Cells)
	}

	// The rows came in order. The columns did not: a row may lack the first ones.
	moved := across.sort(plan.Query.Columns[plan.Rows:])
	for i := range places {
		places[i][1] = moved[places[i][1]]
	}

	block := &Pivot{Header: Header{Type: PivotType}, Title: style.Title, RowHeaders: down.headers, ColHeaders: across.headers}
	block.RowFields, block.KRowKeys = labels(plan, 0, plan.Rows, emit)
	block.ColFields, block.KColKeys = labels(plan, plan.Rows, plan.Columns, emit)
	for _, m := range plan.Measures {
		block.Measures = append(block.Measures, Measure{m.Key, m.Label, chosen(cmp.Or(style.Formats[m.Key], m.Format), m.Format)})
	}
	block.RowFormats = headerFormats(plan.Query.Columns[:plan.Rows], style)
	block.ColFormats = headerFormats(plan.Query.Columns[plan.Rows:plan.Rows+plan.Columns], style)

	f := folder{plan: plan, measures: len(plan.Measures)}
	if len(plan.Asked) > 0 {
		f.given = given{[2]int{plan.Rows, plan.Columns}: byPath(rows, plan.Rows+plan.Columns)}
		for i, group := range plan.Asked {
			f.given[[2]int{group.Rows, group.Columns}] = byPath(asked[i], group.Rows+group.Columns)
		}
	}
	width := len(across.headers) * f.measures
	block.Cells = make([][]Cell, len(down.headers))
	for i := range block.Cells {
		block.Cells[i] = empty(width)
	}
	everywhere := newAxis(0)
	everywhere.place(nil)
	byRow, byColumn, all := f.totals(down, everywhere), f.totals(everywhere, across), f.totals(everywhere, everywhere)
	for i, row := range rows {
		r, c := places[i][0], places[i][1]
		var calculated []any
		if len(plan.Asked) > 0 {
			calculated = f.given[[2]int{plan.Rows, plan.Columns}][pathOf(row[:plan.Rows+plan.Columns])]
		}
		for m, measure := range plan.Measures {
			var value any
			if measure.Value >= 0 {
				value = row[measure.Value]
			} else if m < len(calculated) {
				value = calculated[m]
			}
			if n, ok := number(value); ok {
				block.Cells[r][c*f.measures+m] = Cell(n)
			}
		}
		byRow.add(r, 0, row)
		byColumn.add(0, c, row)
		all.add(0, 0, row)
	}

	block.paint(style.Conditions)

	shown := plan.Totals
	if pivot.Shows(shown.Rows) {
		block.RowTotals = byRow.lines()
	}
	if pivot.Shows(shown.Columns) {
		block.ColTotals = byColumn.lines()[0]
	}
	if pivot.Shows(shown.Grand) {
		block.GrandTotal = all.lines()[0]
	}
	if shown.Subtotals != nil && *shown.Subtotals {
		block.RowSubtotals = f.subtotals(rows, places, across)
	}
	if plan.Incomplete {
		return block, []string{"totals_unavailable"}, nil
	}

	return block, nil, nil
}

// headerFormats are the ones of the dimensions with dates, or with numbers that stand for a
// name, or nil when there is none.
func headerFormats(columns []sqlgen.Column, style *widget.Style) []*model.Format {
	formats, some := make([]*model.Format, len(columns)), false
	for i, c := range columns {
		column := dated([]Column{{Name: c.Ref, Type: result.Type(c.Type), Bucket: c.Bucket}})[0]
		formats[i] = cmp.Or(style.Formats[c.Ref], column.Format)
		if c.Format.IsName() {
			formats[i] = c.Format
		}
		some = some || formats[i] != nil
	}
	if !some {
		return nil
	}

	return formats
}

// paint colors the cells of each measure, and leaves the totals: they are of another size.
func (p *Pivot) paint(conditions []widget.Condition) {
	measures := len(p.Measures)
	cellsOf := func(measure int) []any {
		var cells []any
		for _, line := range p.Cells {
			for i := measure; i < len(line); i += measures {
				if math.IsNaN(float64(line[i])) {
					cells = append(cells, nil)
				} else {
					cells = append(cells, float64(line[i]))
				}
			}
		}

		return cells
	}
	for m, measure := range p.Measures {
		looks := paint(conditions, measure.Key, cellsOf(m), func(other string) []any {
			if i := slices.IndexFunc(p.Measures, func(m Measure) bool { return m.Key == other }); i >= 0 {
				return cellsOf(i)
			}

			return nil
		})
		if looks == nil {
			continue
		}
		if p.Looks == nil {
			for _, line := range p.Cells {
				p.Looks = append(p.Looks, make([]*Look, len(line)))
			}
		}
		groups := len(p.ColHeaders)
		for i, look := range looks {
			p.Looks[i/groups][i%groups*measures+m] = look
		}
	}
}

// TooManyCells refuses the answer of a pivot that did not come whole.
func TooManyCells(limit int) error { return tooLarge("cells", limit+1, limit) }

func tooLarge(axis string, count, limit int) error {
	return failure.New(failure.PivotTooLarge, "The pivot result exceeds the configured size limits.",
		failure.Details("axis", axis, "count", count, "max", limit, "hint", "Add a filter or remove a row/column dimension."))
}

// axis numbers the distinct headers. They are told apart by the values, since a missing
// one is written like a text could be.
type axis struct {
	depth   int
	places  map[path]int
	paths   []path
	headers [][]string
}

// path is long enough for the rows of a pivot, which has three of them at most.
type path [3]any

func newAxis(depth int) *axis {
	return &axis{depth: depth, places: map[path]int{}}
}

func (a *axis) place(values []any) int {
	var key path
	copy(key[:], comparables(values))
	place, ok := a.places[key]
	if !ok {
		place = len(a.places)
		a.places[key] = place
		header := make([]string, a.depth)
		for i, value := range values {
			if header[i] = text(value); value == nil {
				header[i] = missing
			}
		}
		a.paths, a.headers = append(a.paths, key), append(a.headers, header)
	}

	return place
}

// comparables are values that can be the key of a map.
func comparables(values []any) []any {
	out := make([]any, len(values))
	for i, value := range values {
		if binary, ok := value.(result.Binary); ok {
			value = [1]string{string(binary)} // unlike any text
		}
		out[i] = value
	}

	return out
}

// sort puts numbers and dates in order, and the same text together. Only the database
// knows the order of its texts, so they stay as they appeared. It returns where each
// place went.
func (a *axis) sort(columns []sqlgen.Column) []int {
	appeared := make([]map[any]int, a.depth)
	for depth := range appeared {
		appeared[depth] = map[any]int{}
		for i, key := range a.paths {
			if _, ok := appeared[depth][key[depth]]; !ok {
				appeared[depth][key[depth]] = i
			}
		}
	}
	order := make([]int, len(a.paths))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(i, j int) int {
		for depth := range a.depth {
			x, y := a.paths[i][depth], a.paths[j][depth]
			if x == y {
				continue
			}
			t := columns[depth].Type
			m, isNumber := number(x)
			n, areNumbers := number(y)
			switch {
			case x == nil:
				return -1
			case y == nil:
				return 1
			case t == model.Date || t == model.Datetime:
				return strings.Compare(text(x), text(y))
			case t == model.Number && isNumber && areNumbers:
				return cmp.Compare(m, n)
			}

			return appeared[depth][x] - appeared[depth][y]
		}

		return 0
	})

	moved, headers, paths := make([]int, len(order)), make([][]string, len(order)), make([]path, len(order))
	for to, from := range order {
		moved[from], headers[to], paths[to] = to, a.headers[from], a.paths[from]
	}
	a.headers, a.paths = headers, paths

	return moved
}

// missing is the header of the rows without a value. The studio knows that a click on it
// cannot filter: frontend/src/shared/blocks/drill.ts.
const missing = "∅"

// labels names the dimensions of an axis and the filters they fill, nil when there are none.
func labels(plan *pivot.Plan, from, count int, emit []widget.Emit) (names []string, keys []*string) {
	names, keys = make([]string, count), make([]*string, count)
	emits := false
	for i, column := range plan.Query.Columns[from : from+count] {
		names[i] = column.Label
		if at := slices.IndexFunc(emit, func(e widget.Emit) bool { return e.From == column.Ref }); at >= 0 {
			keys[i], emits = &emit[at].As, true
		}
	}
	if !emits {
		keys = nil
	}

	return names, keys
}

func empty(size int) []Cell {
	cells := make([]Cell, size)
	for i := range cells {
		cells[i] = Cell(math.NaN())
	}

	return cells
}

type folder struct {
	plan     *pivot.Plan
	measures int
	given    given // what is not made from the cells
}

// given are the answers of the database by how many fields they are grouped by, down the
// table and across it, and then by the values of those fields.
type given map[[2]int]map[[5]any][]any

// byPath takes the first fields of each row for its group.
func byPath(rows [][]any, fields int) map[[5]any][]any {
	groups := make(map[[5]any][]any, len(rows))
	for _, row := range rows {
		groups[pathOf(row[:fields])] = row[fields:]
	}

	return groups
}

func pathOf(values []any) (key [5]any) {
	copy(key[:], comparables(values))

	return key
}

// totals has one total of each measure for each group down the table and across it.
type totals struct {
	folder
	down, across *axis
	sums         []sum
}

type sum struct {
	value, weight float64
	found         bool
}

func (f folder) totals(down, across *axis) *totals {
	return &totals{f, down, across, make([]sum, len(down.headers)*len(across.headers)*f.measures)}
}

func (t *totals) add(r, c int, row []any) {
	group := r*len(t.across.headers) + c
	for m, measure := range t.plan.Measures {
		if !measure.Folds {
			continue
		}
		total := &t.sums[group*t.measures+m]
		if measure.Agg == model.Avg {
			value, _ := number(row[measure.Weights.Sum])
			weight, _ := number(row[measure.Weights.Count])
			total.value += value
			total.weight += weight
			total.found = total.weight > 0
			continue
		}
		n, ok := number(row[measure.Value])
		if !ok {
			continue
		}
		switch {
		case measure.Agg == model.Sum || measure.Agg == model.Count:
			total.value += n
			total.found = true
		case measure.Agg == model.Min && (!total.found || n < total.value),
			measure.Agg == model.Max && (!total.found || n > total.value):
			total.value, total.found = n, true
		}
	}
}

// lines has one for each group down the table.
func (t *totals) lines() [][]Cell {
	cells := empty(len(t.sums))
	for i, total := range t.sums {
		switch {
		case total.found && t.plan.Measures[i%t.measures].Agg == model.Avg:
			cells[i] = Cell(total.value / total.weight)
		case total.found:
			cells[i] = Cell(total.value)
		}
	}
	if t.given != nil {
		groups := t.given[[2]int{t.down.depth, t.across.depth}]
		for r, down := range t.down.paths {
			for c, across := range t.across.paths {
				var key [5]any
				copy(key[:], down[:t.down.depth])
				copy(key[t.down.depth:], across[:t.across.depth])
				for m, value := range groups[key] {
					if n, ok := number(value); ok && m < t.measures { // the weights follow
						cells[(r*len(t.across.paths)+c)*t.measures+m] = Cell(n)
					}
				}
			}
		}
	}

	return slices.Collect(slices.Chunk(cells, len(t.across.headers)*t.measures))
}

// subtotals has one for each group of rows that share the first headers, and then the
// first two.
func (f folder) subtotals(rows [][]any, places [][2]int, across *axis) []Subtotal {
	everywhere := newAxis(0)
	everywhere.place(nil)
	var all []Subtotal
	for depth := 1; depth < f.plan.Rows; depth++ {
		groups := newAxis(depth)
		group := make([]int, len(rows))
		for i, row := range rows {
			group[i] = groups.place(row[:depth])
		}
		cells, total := f.totals(groups, across), f.totals(groups, everywhere)
		for i, row := range rows {
			cells.add(group[i], places[i][1], row)
			total.add(group[i], 0, row)
		}
		cellLines, totalLines := cells.lines(), total.lines()
		for i, header := range groups.headers {
			all = append(all, Subtotal{header, cellLines[i], totalLines[i]})
		}
	}

	return all
}
