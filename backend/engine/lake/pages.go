package lake

import (
	"encoding/json/v2"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Mark is the value of a row where a page ended. A number stays one: the largest ones lose
// digits as JSON usually has them.
type Mark struct {
	Text   string
	Number int64
	IsText bool
}

// MarkOf is false for a cell that cannot be one, as an empty one.
func MarkOf(cell any) (Mark, bool) {
	switch cell := cell.(type) {
	case int64:
		return Mark{Number: cell}, true
	case string:
		return Mark{Text: cell, IsText: true}, true
	}

	return Mark{}, false
}

func (m Mark) value() any {
	if m.IsText {
		return m.Text
	}

	return m.Number
}

// Back is a mark from before, to read again what was being written while the last copy read.
func (m Mark) Back(by time.Duration) Mark {
	for _, layout := range []string{"2006-01-02 15:04:05.999999999-07", "2006-01-02 15:04:05.999999999-07:00", "2006-01-02 15:04:05.999999999 -07:00", "2006-01-02 15:04:05.999999999"} {
		if at, err := time.Parse(layout, m.Text); err == nil {
			m.Text = at.Add(-by).Format(layout)

			return m
		}
	}
	if day, err := time.Parse(time.DateOnly, m.Text); err == nil {
		m.Text = day.AddDate(0, 0, -max(1, int(by.Hours()/24))).Format(time.DateOnly)
	}

	return m
}

func (m Mark) MarshalJSON() ([]byte, error) { return json.Marshal(m.value()) }

func (m *Mark) UnmarshalJSON(text []byte) error {
	if m.IsText = len(text) > 0 && text[0] == '"'; m.IsText {
		return json.Unmarshal(text, &m.Text)
	}
	var err error
	m.Number, err = strconv.ParseInt(string(text), 10, 64)

	return err
}

// Table is what is read from the database of a customer.
type Table struct {
	Engine  string
	Name    string
	Columns []Column
	Key     []string
	// Changed is the column that says when a row was written for the last time.
	Changed string
}

// Range is the part of a table to read. Its limits are fixed before it begins: a table that is
// being written has no end.
type Range struct {
	// KeysOnly is to find out which rows are not there any more.
	KeysOnly bool `json:"keysOnly"`
	// Since and Until are of the column that says what changed, both included. Without them it is
	// the whole table.
	Since *Mark `json:"since"`
	Until *Mark `json:"until"`
}

// order is how the rows come. No row has the same values as another one there.
func (t *Table) order(r Range) []string {
	if r.Since != nil && !slices.Contains(t.Key, t.Changed) {
		return append([]string{t.Changed}, t.Key...)
	}

	return t.Key
}

// Copied are the columns that go to the lake.
func (t *Table) Copied(r Range) []Column {
	var copied []Column
	for _, column := range t.Columns {
		if column.Treatment != LeaveOut && (!r.KeysOnly || slices.Contains(t.Key, column.Name)) {
			copied = append(copied, column)
		}
	}

	return copied
}

// Page is a query for some rows after the last one of the page before. It never skips rows by
// counting them: that reads them all again, and misses the ones that move. The cells of the
// marks come first, and then the ones of Copied.
func (t *Table) Page(r Range, after []Mark, limit int) (query string, args []any) {
	order := t.order(r)
	var columns, by, where []string
	for _, name := range order {
		columns = append(columns, quoted(t.Engine, name))
		by = append(by, quoted(t.Engine, name))
	}
	for _, column := range t.Copied(r) {
		columns = append(columns, read(t.Engine, column))
	}
	if r.Since != nil {
		changed := quoted(t.Engine, t.Changed)
		where = append(where, changed+" >= ?", changed+" <= ?")
		args = append(args, r.Since.value(), r.Until.value())
	}
	if len(after) > 0 {
		// The first condition says nothing new, but a database finds the index with it.
		where = append(where, by[0]+" >= ?")
		args = append(args, after[0].value())
		var steps []string
		for i := range by {
			step := make([]string, 0, i+1)
			for j := range i {
				step = append(step, by[j]+" = ?")
				args = append(args, after[j].value())
			}
			steps = append(steps, strings.Join(append(step, by[i]+" > ?"), " AND "))
			args = append(args, after[i].value())
		}
		where = append(where, "("+strings.Join(steps, " OR ")+")")
	}
	query = "SELECT " + strings.Join(columns, ", ") + " FROM " + quoted(t.Engine, t.Name)
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	if len(by) > 0 {
		query += " ORDER BY " + strings.Join(by, ", ")
	}
	if limit > 0 {
		query += " LIMIT " + strconv.Itoa(limit)
	}

	return query, args
}

// Marks are how many cells of a row of Page come before the ones that are copied.
func (t *Table) Marks(r Range) int { return len(t.order(r)) }

// MarksOf takes them out of a row.
func (t *Table) MarksOf(r Range, row []any) ([]Mark, bool) {
	marks := make([]Mark, t.Marks(r))
	for i := range marks {
		var ok bool
		if marks[i], ok = MarkOf(row[i]); !ok {
			return nil, false
		}
	}

	return marks, true
}

// Latest is the query for the last change of the table.
func (t *Table) Latest() string {
	return "SELECT MAX(" + quoted(t.Engine, t.Changed) + ") FROM " + quoted(t.Engine, t.Name)
}
