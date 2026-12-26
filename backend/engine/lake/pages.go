package lake

import (
	"encoding/json/v2"
	"slices"
	"strconv"
	"strings"
	"time"

	"app/engine/transport"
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

// Less compares two marks of the same column.
func (m Mark) Less(other Mark) bool {
	if m.IsText {
		return m.Text < other.Text
	}

	return m.Number < other.Number
}

// Value is the parameter of a query.
func (m Mark) Value() any {
	if m.IsText {
		return m.Text
	}

	return m.Number
}

// Back is a mark from before, to read again what was being written while the last copy read.
func (m Mark) Back(by time.Duration) Mark {
	for _, layout := range []string{"2006-01-02 15:04:05.999999999-07", "2006-01-02 15:04:05.999999999-07:00", "2006-01-02 15:04:05.999999999 -07:00", "2006-01-02 15:04:05.999999999", "2006-01-02T15:04:05.999999999"} {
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

func (m Mark) MarshalJSON() ([]byte, error) { return json.Marshal(m.Value()) }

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
	Reading
}

// Reading is what a database says about how a table is best read, where its key is not enforced.
type Reading struct {
	// Order are the columns that the rows are stored by. Many rows may have the same values there.
	Order []string `json:"order,omitzero"`
	// Final is for a table that has the old versions of a row too, until the database merges them.
	Final bool `json:"final,omitzero"`
}

// Range is the part of a table to read. Its limits are fixed before it begins: a table that is
// being written has no end.
type Range struct {
	// KeysOnly is to find out which rows are not there any more.
	KeysOnly bool `json:"keysOnly"`
	// Dated is for the keys to come with their date of change.
	Dated bool `json:"dated,omitzero"`
	// Since and Until are of the column that says what changed, both included. Without them it is
	// the whole table.
	Since *Mark `json:"since"`
	Until *Mark `json:"until"`
	// Only is for the rows of one owner, in a table that has the ones of others too.
	Only *Owner `json:"only,omitzero"`
	// Within is for the rows of some days, by any column that says one.
	Within *Period `json:"within,omitzero"`
}

type Owner struct {
	Column string `json:"column"`
	Value  string `json:"value"`
}

// order is how the rows come. No row has the same values as another one there, unless the key is free:
// then a page has all of the ones that are alike.
func (t *Table) order(r Range) []string {
	if r.Since != nil && len(t.Key) > 0 && !slices.Contains(t.Key, t.Changed) {
		return append([]string{t.Changed}, t.Key...)
	}
	if r.Since == nil && len(t.Order) > 0 {
		return t.Order
	}

	return t.Key
}

// Copied are the columns that go to the lake.
func (t *Table) Copied(r Range) []Column {
	var copied []Column
	for _, column := range t.Columns {
		if column.Treatment != LeaveOut && (!r.KeysOnly || slices.Contains(t.Key, column.Name) || r.Dated && column.Name == t.Changed) {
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
		columns = append(columns, t.mark(name))
		by = append(by, t.sql(name))
	}
	for _, column := range t.Copied(r) {
		columns = append(columns, read(t.Engine, column))
	}
	if r.Only != nil {
		where = append(where, t.sql(r.Only.Column)+" = "+t.param(r.Only.Column))
		args = append(args, r.Only.Value)
	}
	if r.Within != nil {
		day := t.sql(r.Within.Column)
		where = append(where, day+" >= "+t.param(r.Within.Column), day+" < "+t.param(r.Within.Column))
		args = append(args, r.Within.From, r.Within.To)
	}
	if r.Since != nil {
		changed := t.sql(t.Changed)
		cell := t.param(t.Changed)
		where = append(where, changed+" >= "+cell, changed+" <= "+cell)
		args = append(args, r.Since.Value(), r.Until.Value())
	}
	if len(after) > 0 {
		// The first condition says nothing new, but a database finds the index with it.
		where = append(where, by[0]+" >= "+t.param(order[0]))
		args = append(args, after[0].Value())
		var steps []string
		for i := range by {
			step := make([]string, 0, i+1)
			for j := range i {
				step = append(step, by[j]+" = "+t.param(order[j]))
				args = append(args, after[j].Value())
			}
			steps = append(steps, strings.Join(append(step, by[i]+" > "+t.param(order[i])), " AND "))
			args = append(args, after[i].Value())
		}
		where = append(where, "("+strings.Join(steps, " OR ")+")")
	}
	first, last := t.limit(limit, len(by) > 0)
	query = "SELECT " + first + strings.Join(columns, ", ") + " FROM " + t.from()
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	if len(by) > 0 {
		// With the table, because what comes out may have the same name: a type of PostgreSQL that
		// people make is copied as a text, which has another order.
		from := quoted(t.Engine, t.Name) + "."
		query += " ORDER BY " + from + strings.Join(by, ", "+from)
	}

	return query + last, args
}

// param is where the value of a column goes in a query. MySQL compares a number with a text as
// floating point, which has no room for the digits of the largest ones. It also takes what it
// casts to an integer for a signed one, unless it is a text first.
func (t *Table) param(name string) string {
	column := t.column(name)
	if own := dialects[t.Engine]; own != nil {
		return own.param(nativeOf(t.Engine, column.Native))
	}
	switch {
	case t.Engine != transport.MySQL || !strings.HasPrefix(column.Type, "DECIMAL"):
		return "?"
	case strings.HasPrefix(strings.ToLower(column.Native), "bigint"):
		return "CAST(CAST(? AS CHAR) AS UNSIGNED)"
	}

	return "CAST(? AS " + column.Type + ")"
}

// sql is a column as the database of the customer calls it.
func (t *Table) sql(name string) string { return quoted(t.Engine, t.column(name).Source()) }

func (t *Table) column(name string) Column {
	for _, column := range t.Columns {
		if column.Name == name {
			return column
		}
	}

	return Column{Name: name}
}

// All is a query for all the rows, from a database that keeps the answer while it is read. The
// cells are the ones of Copied.
func (t *Table) All(r Range) (query string, args []any) {
	whole := *t
	whole.Key, whole.Order = nil, nil
	if r.KeysOnly {
		whole.Columns = t.Copied(r)
		r.KeysOnly = false
	}

	return whole.Page(r, nil, 0)
}

// Rows is a query for the rows of some keys. The cells are the ones of Copied.
func (t *Table) Rows(keys [][]Mark) (query string, args []any) {
	var columns, where []string
	for _, column := range t.Copied(Range{}) {
		columns = append(columns, read(t.Engine, column))
	}
	for _, key := range keys {
		same := make([]string, len(key))
		for i, mark := range key {
			same[i] = t.sql(t.Key[i]) + " = " + t.copied(t.Key[i])
			args = append(args, mark.Value())
		}
		where = append(where, "("+strings.Join(same, " AND ")+")")
	}

	return "SELECT " + strings.Join(columns, ", ") + " FROM " + t.from() + " WHERE " + strings.Join(where, " OR "), args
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

// Walk is how far a copy got in the order of a table.
type Walk struct {
	After []Mark `json:"after"`
	// Seen is one of the places before. It changes after twice as many steps each time, so
	// whoever walks in a circle comes to it again, however large the circle is.
	Seen  []Mark `json:"seen"`
	Steps int    `json:"steps"`
	Next  int    `json:"next"`
}

// To goes on to the end of a page, or is false when that is not ahead: then the database does
// not order the key as it compares it, and the copy would never end.
func (w *Walk) To(marks []Mark) bool {
	if slices.Equal(marks, w.After) || slices.Equal(marks, w.Seen) {
		return false
	}
	if len(w.After) > 0 && !marks[0].IsText && !w.After[0].IsText && marks[0].Number < w.After[0].Number {
		return false
	}
	w.After = marks
	if w.Steps++; w.Steps >= w.Next {
		w.Seen, w.Next = marks, 2*w.Steps
	}

	return true
}

// Latest is the query for the last change of the table.
func (t *Table) Latest() string {
	if own := dialects[t.Engine]; own != nil {
		return own.latest(nativeOf(t.Engine, t.column(t.Changed).Native), t.sql(t.Changed), quoted(t.Engine, t.Name))
	}

	return "SELECT MAX(" + t.sql(t.Changed) + ") FROM " + quoted(t.Engine, t.Name)
}
