package boards

import (
	"context"
	"slices"

	"app/engine/block"
	"app/engine/locale"
	"app/engine/outline"
	"app/engine/sheet"
	"app/engine/sqlgen"
	"app/engine/widget"
)

// Paged is what a report shows besides its lines.
type Paged struct {
	Headers []string // without the ones of the groups
	Levels  []string // what each group is, from the outside
	Lead    int      // the column where the name of a total fits
}

// Report gives the lines of a table with its rows in groups and the total of each one, written
// for a reader. Begin comes once, before the lines. Each total is asked of the database again,
// for the rows of its group, because an average or a count of different people is not the sum
// of the ones below. The numbers are the ones of now, all from the same place.
func (c *Card) Report(ctx context.Context, request *Request, most int, reader *locale.Locale, begin func(Paged) error, give func([]outline.Line) error) (more bool, err error) {
	live := *request
	live.Live, live.Fresh = true, true
	if ctx, err = c.reading(ctx, request.Dashboard); err != nil {
		return false, err
	}
	d, err := c.begin(ctx, &live)
	if err != nil {
		return false, err
	}
	report := d.Spec.Display.Report
	if report == nil {
		report = &widget.Report{}
	}
	groups := report.Groups
	listing, err := d.inGroups(groups)
	if err != nil {
		return false, err
	}
	d.show(groups)
	var totals *levels
	if len(d.Spec.Display.Style.Totals) > 0 && d.Kind == widget.Model {
		if totals, err = d.totaled(ctx, groups); err != nil {
			return false, err
		}
	}

	var lines *outline.Outline
	var left []int // the columns that are not a group
	written := func(some []outline.Line) []outline.Line {
		for i := range some {
			some[i].Name = said(some[i].Name, reader)
			cells := make([]sheet.Cell, len(left))
			for j, column := range left {
				cells[j] = said(some[i].Cells[column], reader)
			}
			some[i].Cells = cells
		}

		return some
	}
	more, err = d.every(ctx, listing, most, func(some *block.Table) error {
		table, _ := sheet.Tabulate(some, nil)
		if lines == nil {
			lines = outlined(some, groups, totals)
			paged := Paged{}
			left = nil
			for i, header := range table.Headers {
				if !slices.ContainsFunc(lines.Levels, func(level outline.Level) bool { return level.Column == i }) {
					left, paged.Headers = append(left, i), append(paged.Headers, header)
				}
			}
			for _, level := range lines.Levels {
				paged.Levels = append(paged.Levels, table.Headers[level.Column])
			}
			paged.Lead = max(slices.IndexFunc(left, func(column int) bool {
				return !slices.ContainsFunc(lines.Sums, func(sum outline.Sum) bool { return sum.Column == column })
			}), 0)
			if err := begin(paged); err != nil {
				return err
			}
		}
		for _, row := range table.Rows {
			if err := give(written(lines.Row(row))); err != nil {
				return err
			}
		}

		return nil
	})
	if err != nil || more || lines == nil {
		return more, err // the total of only some rows would not be the one of the table
	}
	grand := d.Spec.Display.Style.GrandTotal

	return false, give(written(lines.End(grand == nil || *grand)))
}

// inGroups keeps the rows of each group together, in the order of whoever reads the table or
// else in the one of the question.
func (d *drawer) inGroups(groups []widget.ReportGroup) (*sqlgen.Listing, error) {
	if len(groups) == 0 {
		return d.table.listing(d.Spec.Display.Style.GroupBy)
	}
	listing, err := d.table.listing("")
	if err != nil {
		return nil, err
	}
	order := listing.Sort
	if len(order) == 0 {
		for _, by := range d.Spec.Query.OrderBy {
			if at, err := d.table.find(by.Ref); err == nil {
				order = append(order, sqlgen.Sort{Column: at, Descending: by.Descending})
			}
		}
	}
	listing.Sort = nil
	for _, group := range groups {
		at, err := d.table.find(group.Col)
		if err != nil {
			return nil, err
		}
		of := func(sort sqlgen.Sort) bool { return sort.Column == at }
		sort := sqlgen.Sort{Column: at}
		if own := slices.IndexFunc(order, of); own >= 0 {
			sort = order[own]
		}
		listing.Sort, order = append(listing.Sort, sort), slices.DeleteFunc(order, of)
	}
	listing.Sort = append(listing.Sort, order...)

	return listing, nil
}

// show puts in the answer the columns of the groups, which the author may not show as columns,
// and gives a total to every metric when nobody chose the ones that have it.
func (d *drawer) show(groups []widget.ReportGroup) {
	if len(groups) == 0 {
		return
	}
	spec, card := *d.Spec, *d.Card
	if spec.Map != nil && len(spec.Map.Columns) > 0 {
		shown := *spec.Map
		shown.Columns = slices.Clone(shown.Columns)
		for _, group := range groups {
			if !slices.ContainsFunc(shown.Columns, func(column widget.Column) bool { return column.Key == group.Col }) {
				shown.Columns = append(shown.Columns, widget.Column{Key: group.Col, Label: d.Model.Field(group.Col).Label})
			}
		}
		spec.Map = &shown
	}
	if style := &spec.Display.Style; len(style.Totals) == 0 {
		style.Totals = slices.Clone(spec.Query.Metrics)
		for _, c := range spec.Query.Calculations {
			if c.Kind != sqlgen.Rank {
				style.Totals = append(style.Totals, c.Name)
			}
		}
	}
	card.Spec, d.Card = &spec, &card
}

// levels are the totals of each level as the database gave them, with the names of their
// columns. The last one is the total of everything.
type levels struct {
	keys [][]string
	rows [][][]sheet.Cell
}

// totaled is nil when the totals cannot be asked: then only what adds up has one.
func (d *drawer) totaled(ctx context.Context, groups []widget.ReportGroup) (*levels, error) {
	question, err := d.question()
	if err != nil {
		return nil, err
	}
	if question.Limit > 0 {
		row, err := d.sums(ctx, nil)
		if err != nil {
			return nil, err
		}
		if whole(row[0]) >= int64(question.Limit) {
			return nil, nil // the groups may have more rows than the ones in the table
		}
	}
	question, ok := d.whole(question)
	if !ok {
		return nil, nil
	}
	by := make([]sqlgen.Dimension, len(groups))
	for i, group := range groups {
		at, err := d.table.find(group.Col)
		if err != nil {
			return nil, err
		}
		by[i] = question.Dimensions[at]
	}
	answers, err := together(ctx, len(groups)+1, func(ctx context.Context, i int) (*answered, error) {
		if i < len(groups) && groups[i].NoTotal {
			return nil, nil
		}

		return d.grouped(ctx, question, by[:(i+1)%(len(groups)+1)])
	})
	if err != nil {
		return nil, err
	}
	found := &levels{make([][]string, len(answers)), make([][][]sheet.Cell, len(answers))}
	for i, answer := range answers {
		if answer == nil {
			continue
		}
		asked := sqlgen.Question{Dimensions: by[:(i+1)%(len(groups)+1)], Metrics: question.Metrics, Calculations: question.Calculations}
		data := modeled(answer.query, answer.Rows, asked)
		built, err := block.Build(data, block.Spec{Type: widget.Table, Style: widget.Style{Totals: d.Spec.Display.Style.Totals}})
		if err != nil {
			return nil, err
		}
		table, isTable := built.(*block.Table)
		if !isTable {
			continue
		}
		for _, column := range table.Columns {
			found.keys[i] = append(found.keys[i], column.Key)
		}
		rows, _ := sheet.Tabulate(table, nil)
		found.rows[i] = rows.Rows
	}

	return found, nil
}

// outlined knows where each column is, once there are rows.
func outlined(table *block.Table, groups []widget.ReportGroup, totals *levels) *outline.Outline {
	at := func(key string) int {
		return slices.IndexFunc(table.Columns, func(column widget.Column) bool { return column.Key == key })
	}
	lines := &outline.Outline{}
	for _, group := range groups {
		if column := at(group.Col); column >= 0 {
			lines.Levels = append(lines.Levels, outline.Level{Column: column, NoTotal: group.NoTotal, Break: group.Break})
		}
	}
	for _, key := range table.Totals {
		column := at(key)
		lines.Sums = append(lines.Sums, outline.Sum{Column: column, Format: table.Columns[column].Format})
	}
	if totals == nil {
		return lines
	}
	lines.Totals = &outline.Totals{Levels: make([][][]sheet.Cell, len(groups))}
	for i, rows := range totals.rows {
		placed := make([][]sheet.Cell, len(rows))
		for r, row := range rows {
			placed[r] = make([]sheet.Cell, len(table.Columns))
			for j, key := range totals.keys[i] {
				if column := at(key); column >= 0 {
					placed[r][column] = row[j]
				}
			}
		}
		switch {
		case i < len(groups):
			lines.Totals.Levels[i] = placed
		case len(placed) == 1:
			lines.Totals.All = placed[0]
		}
	}

	return lines
}

// said is a cell with its name or its date in the words of the reader. The numbers stay
// numbers: each kind of file writes them in its own way.
func said(cell sheet.Cell, reader *locale.Locale) sheet.Cell {
	switch format := cell.Format; {
	case format == nil:
	case format.IsName():
		return sheet.Cell{Value: reader.Name(cell.String(), format)}
	case format.Kind == "date":
		if _, isText := cell.Value.(string); isText {
			return sheet.Cell{Value: cell.Read(reader)}
		}
	}

	return cell
}
