package exports

import (
	"slices"

	"app/engine/block"
	"app/engine/sheet"
	"app/engine/widget"
)

// total is the last row of a table, when it has one.
type total struct {
	columns []widget.Column
	chosen  []string
	sums    []float64
}

func (t *total) add(some *block.Table, rows [][]sheet.Cell) {
	if t.sums == nil {
		t.columns, t.sums = some.Columns, make([]float64, len(some.Columns))
		if some.GrandTotal == nil || *some.GrandTotal {
			t.chosen = some.Totals
		}
	}
	for _, row := range rows {
		for i, cell := range row {
			switch value := cell.Value.(type) {
			case int64:
				t.sums[i] += float64(value)
			case float64:
				t.sums[i] += value
			}
		}
	}
}

// write asks for the known totals only when some column does not add up, and tells when even so
// one of them stays blank.
func (t *total) write(to func([]sheet.Cell) error, known func() (block.Keys, error)) (blank bool, err error) {
	if len(t.chosen) == 0 {
		return false, nil
	}
	row := make([]sheet.Cell, len(t.columns))
	var asked block.Keys
	for i, column := range t.columns {
		if !slices.Contains(t.chosen, column.Key) {
			continue
		}
		row[i] = sheet.Cell{Value: t.sums[i], Format: column.Format}
		if column.Format == nil || !column.Format.NoSum {
			continue
		}
		if asked == nil {
			if asked, err = known(); err != nil {
				return false, err
			}
			asked = append(block.Keys{}, asked...) // not nil: it was asked
		}
		row[i].Value = nil
		if at := slices.IndexFunc(asked, func(key block.Key) bool { return key.Name == column.Key }); at >= 0 {
			row[i].Value = asked[at].Value
		} else {
			blank = true
		}
	}
	row[0] = sheet.Cell{Value: "Total"}

	return blank, to(row)
}
