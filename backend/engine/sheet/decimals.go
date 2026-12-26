package sheet

import (
	"math"
	"slices"

	"app/engine/block"
	"app/engine/locale"
	"app/engine/model"
)

// Decimals gives all the numbers of a column as many decimals as the one that needs the most:
// 3.583 under 4.414,98 is read as three and a half. The screen does the same (columnFormat in
// frontend/src/shared/blocks/format.ts).
//
// The rows may come in parts. A column only gains decimals.
type Decimals []decimals

type decimals struct {
	most     int
	from, to *model.Format // the last one that was changed, for the rows that follow
}

// See counts the ones of a row.
func (d *Decimals) See(row []Cell) {
	for len(*d) < len(row) {
		*d = append(*d, decimals{})
	}
	for i, cell := range row {
		(*d)[i].see(cell)
	}
}

func (d *decimals) see(cell Cell) {
	if value, ok := float(cell.Value); ok {
		if n, ok := locale.Decimals(value, cell.Format); ok && n > d.most {
			*d = decimals{most: n}
		}
	}
}

// Set changes the formats of a row.
func (d Decimals) Set(row []Cell) {
	for i, cell := range row {
		if _, ok := float(cell.Value); ok {
			row[i].Format = d[i].of(cell.Format)
		}
	}
}

// of is the format of a number in this column.
func (d *decimals) of(format *model.Format) *model.Format {
	if d.to != nil && d.from == format {
		return d.to
	}
	n, ok := locale.Decimals(0, format)
	if !ok || n >= d.most {
		return format
	}
	same := model.Format{Kind: "number"}
	if format != nil {
		same = *format
	}
	same.Decimals = new(d.most)
	d.from, d.to = format, &same

	return d.to
}

func float(value any) (float64, bool) {
	switch value := value.(type) {
	case int64:
		return float64(value), true
	case float64:
		return value, true
	}

	return 0, false
}

// even is for a whole table. The others are rows that are read with it.
func (t *Table) even(others ...[]Cell) {
	var all Decimals
	for _, row := range slices.Concat(t.Rows, others) {
		all.See(row)
	}
	for _, row := range t.Rows {
		all.Set(row)
	}
}

// totals are the ones that a table knows without having all of its rows.
func totals(b *block.Table) [][]Cell {
	known := []func(key string) any{func(key string) any { return b.Sums[key] }, keyed(b.TotalRow)}
	for _, row := range b.SubtotalRows {
		known = append(known, keyed(row.Values))
	}
	rows := make([][]Cell, len(known))
	for i, value := range known {
		for _, column := range b.Columns {
			rows[i] = append(rows[i], Cell{value(column.Key), column.Format})
		}
	}

	return rows
}

func keyed(keys block.Keys) func(string) any {
	return func(name string) any {
		for _, key := range keys {
			if key.Name == name {
				return key.Value
			}
		}

		return nil
	}
}

// measures are the formats of the numbers of a pivot. All the ones of a measure are written in
// the same way, in whatever column they are.
func measures(b *block.Pivot) []*model.Format {
	formats := make([]*model.Format, len(b.Measures))
	rows := append([][]block.Cell{b.ColTotals, b.GrandTotal}, b.Cells...)
	rows = append(rows, b.RowTotals...)
	for _, subtotal := range b.RowSubtotals {
		rows = append(rows, subtotal.Cells, subtotal.Total)
	}
	for i, measure := range b.Measures {
		var all decimals
		for _, row := range rows {
			for at := i; at < len(row); at += len(b.Measures) {
				if value := float64(row[at]); !math.IsNaN(value) {
					all.see(Cell{value, measure.Format})
				}
			}
		}
		formats[i] = all.of(measure.Format)
	}

	return formats
}
