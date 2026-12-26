// Package sheet writes the numbers behind a chart as rows, and rows as files a
// spreadsheet opens.
package sheet

import (
	"cmp"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"app/engine/block"
	"app/engine/locale"
	"app/engine/model"
)

type Table struct {
	Name    string
	Headers []string
	Rows    [][]Cell
}

// Cell has a string, an int64 or a float64, or nil where there is nothing.
type Cell struct {
	Value  any
	Format *model.Format // for who shows it to a reader
}

// String is the value for a machine to read.
func (c Cell) String() string {
	switch value := c.Value.(type) {
	case string:
		return value
	case int64:
		return strconv.FormatInt(value, 10)
	case float64:
		return strconv.FormatFloat(value, 'f', -1, 64)
	}

	return ""
}

// Tabulate has the shape of blockToRows in frontend/src/shared/blocks, except that a
// number and its maximum are not one text. It is not ok when there is nothing to tabulate.
// The numbers that stand for a name, such as 1 for Monday, are written for the reader when
// there is one.
func Tabulate(b block.Block, reader *locale.Locale) (table Table, ok bool) {
	if pivot, isPivot := b.(*block.Pivot); isPivot && reader != nil {
		b = named(pivot, reader)
	}
	if table, ok = tabulate(b); !ok {
		return table, ok
	}
	switch b := b.(type) {
	case *block.KPIs: // each one counts something else
		for i := range table.Rows {
			one := Table{Rows: table.Rows[i : i+1]}
			one.even()
		}
	case *block.Table:
		table.even(totals(b)...)
	default:
		table.even()
	}
	if reader == nil {
		return table, ok
	}
	groups, across := block.LabelFormats(b)
	if across.IsName() {
		for i := range table.Headers[1:] {
			table.Headers[i+1] = reader.Name(table.Headers[i+1], across)
		}
	}
	for _, row := range table.Rows {
		for i, format := range groups {
			if format.IsName() && i < len(row) {
				row[i] = text(reader.Name(row[i].String(), format))
			}
		}
		for i, cell := range row {
			if cell.Format.IsName() {
				row[i] = text(reader.Name(cell.String(), cell.Format))
			}
		}
	}

	return table, true
}

// named is a pivot with the headers for a reader.
func named(b *block.Pivot, reader *locale.Locale) *block.Pivot {
	write := func(headers [][]string, formats []*model.Format) [][]string {
		if formats == nil {
			return headers
		}
		written := make([][]string, len(headers))
		for i, path := range headers {
			written[i] = slices.Clone(path)
			for depth, header := range path {
				written[i][depth] = reader.Name(header, formats[depth])
			}
		}

		return written
	}
	same := *b
	same.RowHeaders, same.ColHeaders = write(b.RowHeaders, b.RowFormats), write(b.ColHeaders, b.ColFormats)

	return &same
}

func tabulate(b block.Block) (table Table, ok bool) {
	switch b := b.(type) {
	case *block.Table:
		return cells(b), true
	case *block.KPIs:
		for _, item := range b.Items {
			table.add(item.Label, Cell{plain(item.Value), item.Format})
			for _, c := range item.Comparisons {
				table.add(item.Label+": "+cmp.Or(c.Label, "goal"), Cell{plain(c.Value), c.Format})
			}
		}
		table.Headers = []string{"", ""}
	case *block.Bar:
		return items(b.Data, b.Unit, b.Format), true
	case *block.Donut:
		return items(b.Data, "", b.Format), true
	case *block.Funnel:
		return items(b.Steps, b.Unit, b.Format), true
	case *block.Stages:
		return items(b.Steps, b.Unit, b.Format), true
	case *block.Progress:
		for _, item := range b.Items {
			most := Cell{Format: b.Format}
			if item.Max != nil {
				most.Value = *item.Max
			}
			table.add(item.Label, Cell{item.Value, b.Format}, most)
		}
		table.Headers = []string{"", "", "max"}
	case *block.Gauge:
		row := []Cell{{b.Value, b.Format}, {b.Max, b.Format}}
		table.Headers = []string{"", b.Unit, "max"}
		if b.Goal != nil {
			row = append(row, Cell{Value: b.Goal.From}, Cell{Value: b.Goal.To})
			table.Headers = append(table.Headers, "from", "to")
		}
		table.add(b.Label, row...)
	case *block.Bars:
		return columns(b.Categories, bars(b.Series)), true
	case *block.Line:
		return columns(b.XLabels, lines(b.Series)), true
	case *block.Combo:
		return columns(b.Categories, append(bars(b.Bars), lines(b.Lines)...)), true
	case *block.Trend:
		labels := slices.Clone(b.XLabels)
		for i := len(labels); i < len(b.Points); i++ {
			labels = append(labels, "#"+strconv.Itoa(i+1))
		}

		return columns(labels, []column{{b.Unit, b.Points, b.Missing, b.Format}}), true
	case *block.Scatter:
		for i, point := range b.Points {
			label := point.Label
			if label == "" {
				label = "#" + strconv.Itoa(i+1)
			}
			table.add(label, Cell{Value: point.X}, Cell{Value: point.Y})
		}
		table.Headers = []string{"", b.XLabel, b.YLabel}
	case *block.Waterfall:
		for _, step := range b.Steps {
			table.add(step.Label, Cell{step.Value, b.Format})
		}
		table.add(cmp.Or(b.TotalLabel, "Total"), Cell{b.Total, b.Format})
		table.Headers = []string{"", b.Unit}
	case *block.Radar:
		return columns(b.Categories, bars(b.Series)), true
	case *block.Heatmap:
		all := make([]column, len(b.XLabels))
		for i, label := range b.XLabels {
			all[i] = column{name: label, values: make([]float64, len(b.YLabels)), format: b.Format}
			for j := range b.YLabels {
				if n := float64(b.Values[j][i]); math.IsNaN(n) {
					all[i].missing = append(all[i].missing, j)
				} else {
					all[i].values[j] = n
				}
			}
		}

		return columns(b.YLabels, all), true
	case *block.Calendar:
		for _, day := range b.Days {
			table.add(day.Date, Cell{day.Value, b.Format})
		}
		table.Headers = []string{"", b.Unit}
	case *block.BrazilMap:
		for _, place := range b.Data {
			table.add(place.Label(), Cell{place.Value, b.Format})
		}
		table.Headers = []string{cmp.Or(b.Region, "UF"), b.Unit}
	case *block.PointsMap:
		for _, pin := range b.Pins {
			cell := Cell{Format: b.Format}
			if pin.Value != nil {
				cell.Value = *pin.Value
			} else if pin.Count > 0 {
				cell = Cell{Value: int64(pin.Count)}
			}
			table.add(pin.Label, cell)
		}
		table.Headers = []string{"", b.Unit}
	case *block.Tree:
		return tree(b), true
	case *block.Sankey:
		for _, link := range b.Links {
			table.add(link.From, text(link.To), Cell{link.Value, b.Format})
		}
		table.Headers = []string{"", "", b.Unit}
	case *block.BoxPlot:
		for _, box := range b.Boxes {
			table.add(box.Label, Cell{Value: int64(box.Count)}, Cell{box.Low, b.Format}, Cell{box.Q1, b.Format},
				Cell{box.Median, b.Format}, Cell{box.Q3, b.Format}, Cell{box.High, b.Format})
		}
		table.Headers = []string{"", "count", "low", "q1", "median", "q3", "high"}
	case *block.Gantt:
		for _, task := range b.Tasks {
			table.add(task.Label, text(task.Group), text(task.Start), text(task.End))
		}
		table.Headers = []string{"", "", "start", "end"}
	case *block.List:
		for _, item := range b.Items {
			table.add(item.Title, text(item.Sub), Cell{plain(item.Right), b.Format})
		}
		table.Headers = []string{"", "", ""}
	case *block.Pivot:
		return pivot(b), true
	default:
		return table, false
	}

	return table, true
}

func (t *Table) add(label string, cells ...Cell) {
	t.Rows = append(t.Rows, append([]Cell{text(label)}, cells...))
}

func text(value string) Cell {
	if value == "" {
		return Cell{}
	}

	return Cell{Value: value}
}

// number is one as a person or this product writes it. What starts with a zero is a code.
var number = regexp.MustCompile(`^-?(?:0|[1-9]\d*)(?:\.\d+)?(?:e[+-]\d\d+)?$`)

// plain reads a number that a block has as text. One with more digits than a spreadsheet
// keeps stays as text.
func plain(value string) any {
	if number.MatchString(value) && len(strings.Trim(value, "-0.")) <= 15 {
		if n, err := strconv.ParseFloat(value, 64); err == nil {
			return n
		}
	}
	if value == "" {
		return nil
	}

	return value
}

func cells(b *block.Table) Table {
	table := Table{Headers: make([]string, len(b.Columns)), Rows: make([][]Cell, len(b.Rows.Cells))}
	for i, column := range b.Columns {
		table.Headers[i] = column.Label
		if column.Label == "" {
			table.Headers[i] = column.Key
		}
	}
	for i, row := range b.Rows.Cells {
		table.Rows[i] = make([]Cell, len(row))
		for j, value := range row {
			if value != "" {
				table.Rows[i][j] = Cell{value, b.Columns[j].Format}
			}
		}
	}

	return table
}

func items(list []block.Item, unit string, format *model.Format) Table {
	table := Table{Headers: []string{"", unit}}
	for _, item := range list {
		table.add(item.Label, Cell{item.Value, format})
	}

	return table
}

// tree has a row for each of the smallest parts: the others are their sums.
func tree(b *block.Tree) Table {
	depth := 0
	for nodes := b.Nodes; len(nodes) > 0; nodes = nodes[0].Children {
		depth++
	}
	table := Table{Headers: append(make([]string, depth), b.Unit)}
	var walk func(nodes []*block.Node, path []Cell)
	walk = func(nodes []*block.Node, path []Cell) {
		for _, node := range nodes {
			row := append(slices.Clone(path), text(node.Label))
			if len(node.Children) > 0 {
				walk(node.Children, row)
				continue
			}
			table.Rows = append(table.Rows, append(row, Cell{node.Value, b.Format}))
		}
	}
	walk(b.Nodes, nil)

	return table
}

type column struct {
	name    string
	values  []float64
	missing []int
	format  *model.Format
}

func bars(series []block.ValueSeries) []column {
	all := make([]column, len(series))
	for i, s := range series {
		all[i] = column{s.Name, s.Values, s.Missing, s.Format}
	}

	return all
}

func lines(series []block.PointSeries) []column {
	all := make([]column, len(series))
	for i, s := range series {
		all[i] = column{s.Name, s.Points, s.Missing, s.Format}
	}

	return all
}

func columns(labels []string, all []column) Table {
	table := Table{Headers: []string{""}}
	for _, c := range all {
		table.Headers = append(table.Headers, c.name)
	}
	for i, label := range labels {
		row := make([]Cell, len(all))
		for j, c := range all {
			if !slices.Contains(c.missing, i) {
				row[j] = Cell{c.values[i], c.format}
			}
		}
		table.add(label, row...)
	}

	return table
}

// pivot has a column for each measure of each group. Subtotals are left out: whoever adds
// up the column would count them twice.
func pivot(b *block.Pivot) Table {
	table := Table{Headers: slices.Clone(b.RowFields)}
	groups := b.ColHeaders
	if len(groups) == 0 {
		groups = [][]string{nil}
	}
	name := func(group, measure string) string {
		switch {
		case group == "":
			return measure
		case len(b.Measures) == 1:
			return group
		}

		return group + " — " + measure
	}
	for _, path := range groups {
		for _, measure := range b.Measures {
			table.Headers = append(table.Headers, name(strings.Join(path, " / "), measure.Label))
		}
	}
	across := b.RowTotals != nil || b.GrandTotal != nil
	if across {
		for _, measure := range b.Measures {
			table.Headers = append(table.Headers, name("Total", measure.Label))
		}
	}

	formats := measures(b)
	values := func(row []Cell, cells []block.Cell, size int) []Cell {
		for i := range size {
			cell := Cell{Format: formats[i%len(formats)]}
			if i < len(cells) && !math.IsNaN(float64(cells[i])) {
				cell.Value = float64(cells[i])
			}
			row = append(row, cell)
		}

		return row
	}
	line := func(labels []string, cells, totals []block.Cell) {
		row := make([]Cell, len(labels))
		for i, label := range labels {
			row[i] = text(label)
		}
		row = values(row, cells, len(groups)*len(b.Measures))
		if across {
			row = values(row, totals, len(b.Measures))
		}
		table.Rows = append(table.Rows, row)
	}
	for i, labels := range b.RowHeaders {
		var totals []block.Cell
		if i < len(b.RowTotals) {
			totals = b.RowTotals[i]
		}
		line(labels, b.Cells[i], totals)
	}
	if b.ColTotals != nil || b.GrandTotal != nil {
		labels := make([]string, len(b.RowFields))
		if len(labels) > 0 {
			labels[0] = "Total"
		}
		line(labels, b.ColTotals, b.GrandTotal)
	}

	return table
}
