package pivot

import (
	"slices"
	"testing"

	"app/engine/ordered"
	"app/engine/sqlgen"
)

func TestAReaderPutsTheFieldsInOtherPlaces(t *testing.T) {
	no := false
	fields := func(names ...string) (list []sqlgen.Dimension) {
		for _, name := range names {
			list = append(list, sqlgen.Dimension{Field: name})
		}

		return list
	}
	table := Spec{Rows: fields("country", "city"), Columns: fields("month"), Totals: Totals{Rows: &no}}
	in := func(text string) (Spec, error) {
		written, err := ordered.Decode([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		order, err := ParseOrder(written)
		if err != nil {
			return Spec{}, err
		}

		return table.In(*order)
	}

	for text, want := range map[string]struct {
		rows         []sqlgen.Dimension
		rowTotals    bool
		columnTotals bool
	}{
		`{"rows": [1, 0], "cols": [2]}`: {fields("city", "country"), false, true},
		`{"rows": [2], "cols": [0, 1]}`: {fields("month"), true, false},    // they were the ones of the columns
		`{"rows": [0], "cols": [1, 2]}`: {fields("country"), false, false}, // nobody chose the total by city and month
	} {
		moved, err := in(text)
		if err != nil {
			t.Fatal(text, err)
		}
		if !slices.Equal(moved.Rows, want.rows) || len(moved.Rows)+len(moved.Columns) != 3 {
			t.Errorf("%s: got %v and %v", text, moved.Rows, moved.Columns)
		}
		if Shows(moved.Totals.Rows) != want.rowTotals || Shows(moved.Totals.Columns) != want.columnTotals {
			t.Errorf("%s: got the totals %v", text, moved.Totals)
		}
	}

	for _, wrong := range []string{
		`{"rows": [0, 1]}`, `{"rows": [0, 1], "cols": [1]}`, `{"rows": [0, 1], "cols": [3]}`, `{"rows": [], "cols": [0, 1, 2]}`,
		`{"rows": [0, 1], "cols": [-1]}`, `{"rows": ["country", "city"], "cols": ["month"]}`, `{"rows": 1}`, `[1]`, `"month"`,
	} {
		if _, err := in(wrong); err == nil {
			t.Errorf("%s was taken", wrong)
		}
	}
}
