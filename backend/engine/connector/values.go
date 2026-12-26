package connector

import (
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"app/engine/ordered"
)

// At finds a value in an answer. The path has the names with dots between them, and a number
// for the place in a list. An empty path is the answer itself.
func At(value any, path string) any {
	if path == "" {
		return value
	}
	for name := range strings.SplitSeq(path, ".") {
		switch in := value.(type) {
		case *ordered.Map:
			value, _ = in.Get(name)
		case []any:
			place, err := strconv.Atoi(name)
			if err != nil || place < 0 || place >= len(in) {
				return nil
			}
			value = in[place]
		default:
			return nil
		}
	}

	return value
}

// List is what a path leads to, when it is a list of records. One record alone is a list of one.
func List(value any, path string) ([]any, bool) {
	switch found := At(value, path).(type) {
	case []any:
		return found, true
	case *ordered.Map:
		return []any{found}, true
	}

	return nil, false
}

// plain writes a value as text. What is not one value has none.
func plain(value any) string {
	switch value := value.(type) {
	case string:
		return value
	case int64:
		return strconv.FormatInt(value, 10)
	case float64:
		return strconv.FormatFloat(value, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(value)
	}

	return ""
}

// Plain writes a value of an answer as text.
func Plain(value any) string { return plain(value) }

// The ways that services write a day or a moment.
var moments = []string{
	time.RFC3339Nano, "2006-01-02T15:04:05.999999999", "2006-01-02 15:04:05.999999999Z07:00", "2006-01-02 15:04:05.999999999", "2006-01-02T15:04:05-0700",
	"2006-01-02T15:04:05.999-0700", "2006-01-02 15:04:05 -0700 MST", "2006-01-02 15:04", "2006-01-02T15:04", "2006-01-02", "20060102", "2006-01", "2006/01/02",
	"02/01/2006 15:04:05", "02/01/2006 15:04", "02/01/2006",
}

const (
	dayText    = "2006-01-02"
	momentText = "2006-01-02 15:04:05"
)

// Day writes a date as the tables have it.
func Day(t time.Time) string { return t.Format(dayText) }

// ParseMoment reads a moment. The ones without a zone are in the zone given.
func ParseMoment(text string, zone *time.Location) (time.Time, bool) {
	text = strings.TrimSpace(text)
	for _, layout := range moments {
		if at, err := time.ParseInLocation(layout, text, zone); err == nil {
			return at, true
		}
	}

	return time.Time{}, false
}

// unix takes seconds or milliseconds, whichever gives a year of our time.
func unix(n float64) (time.Time, bool) {
	switch {
	case n >= 1e8 && n < 1e11:
		return time.Unix(int64(n), 0), true
	case n >= 1e11 && n < 1e14:
		return time.UnixMilli(int64(n)), true
	}

	return time.Time{}, false
}

// Cast gives a value of an answer as its column keeps it, and false when it does not fit.
// Nothing is nil, and never zero.
func Cast(value any, to Type, zone *time.Location) (any, bool) {
	if text, ok := value.(string); ok && to != Text {
		if text = strings.TrimSpace(text); text == "" {
			return nil, true
		}
		value = text
	}
	if value == nil {
		return nil, true
	}
	switch to {
	case Text:
		if text := plain(value); text != "" || value == "" {
			return text, true
		}
		written, err := ordered.Canonical(value)

		return string(written), err == nil
	case Integer:
		switch value := value.(type) {
		case int64:
			return value, true
		case float64:
			if value == math.Trunc(value) && math.Abs(value) < 1<<53 {
				return int64(value), true
			}
		case bool:
			if value {
				return int64(1), true
			}

			return int64(0), true
		case string:
			if n, err := strconv.ParseInt(value, 10, 64); err == nil {
				return n, true
			}
			if f, err := strconv.ParseFloat(value, 64); err == nil && f == math.Trunc(f) && math.Abs(f) < 1<<53 {
				return int64(f), true
			}
		}
	case Number:
		switch value := value.(type) {
		case int64:
			return float64(value), true
		case float64:
			return value, true
		case string:
			f, err := strconv.ParseFloat(value, 64)

			return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
		}
	case Boolean:
		switch text := strings.ToLower(plain(value)); text {
		case "true", "1", "yes", "sim", "y", "s":
			return true, true
		case "false", "0", "no", "não", "nao", "n":
			return false, true
		}
	case Date, Moment:
		at, ok := momentOf(value, zone)
		if !ok {
			return nil, false
		}
		if to == Date {
			// A day that came with a zone is the one of the account.
			return at.In(zone).Format(dayText), true
		}

		return at.UTC().Format(momentText), true
	}

	return nil, false
}

func momentOf(value any, zone *time.Location) (time.Time, bool) {
	switch value := value.(type) {
	case int64:
		if at, ok := ParseMoment(strconv.FormatInt(value, 10), zone); ok {
			return at, true // 20260131
		}

		return unix(float64(value))
	case float64:
		return unix(value)
	case string:
		if at, ok := ParseMoment(value, zone); ok {
			return at, true
		}
		if n, err := strconv.ParseFloat(value, 64); err == nil {
			return unix(n)
		}
	}

	return time.Time{}, false
}

// Mapper turns records into rows.
type Mapper struct {
	Columns []Column
	Zone    *time.Location
	// Fixed are the values that every row has, by column.
	Fixed map[string]any

	records int
	found   map[string]bool
	seen    map[string]bool
}

// Row fails when a value does not fit in its column: a wrong number is worse than none.
func (m *Mapper) Row(record any) ([]any, error) {
	if m.seen == nil {
		m.seen = map[string]bool{}
	}
	for name := range ordered.Entries(record) {
		if len(m.seen) < 1000 {
			m.seen[name] = true
		}
	}

	return m.RowOf(func(column Column) any {
		if column.From == "" {
			return At(record, column.Name)
		}

		return At(record, column.From)
	})
}

// RowOf is for a record whose values are not at the end of a path.
func (m *Mapper) RowOf(find func(Column) any) ([]any, error) {
	m.records++

	return m.cells(find)
}

// each gives the rows of many records.
func (m *Mapper) each(records []any, row func([]any) error) error {
	for _, record := range records {
		cells, err := m.Row(record)
		if err == nil {
			err = row(cells)
		}
		if err != nil {
			return err
		}
	}

	return nil
}

func (m *Mapper) cells(find func(Column) any) ([]any, error) {
	if m.found == nil {
		m.found = map[string]bool{}
	}
	row := make([]any, len(m.Columns))
	for i, column := range m.Columns {
		if value, ok := m.Fixed[column.Name]; ok {
			row[i], m.found[column.Name] = value, true

			continue
		}
		value := find(column)
		if value != nil {
			m.found[column.Name] = true
		}
		if text, ok := value.(string); ok && column.Comma {
			value = unComma(text)
		}
		cell, ok := Cast(value, column.Type, m.zone())
		if !ok {
			return nil, fail(Values, column.Name)
		}
		if number, ok := cell.(float64); ok && column.Divide != 0 {
			cell = number / column.Divide
		}
		row[i] = cell
	}

	return row, nil
}

// saw is for a column that the service has, with nothing in it.
func (m *Mapper) saw(column string) {
	if m.found == nil {
		m.found = map[string]bool{}
	}
	m.found[column] = true
}

func (m *Mapper) zone() *time.Location {
	if m.Zone == nil {
		return time.UTC
	}

	return m.Zone
}

// Missing are the columns that no record had.
func (m *Mapper) Missing() []string {
	var missing []string
	for _, column := range m.Columns {
		if m.records > 0 && !m.found[column.Name] && !column.Rare {
			missing = append(missing, column.Name)
		}
	}

	return missing
}

// New are the names of the first level that nobody knew.
func (m *Mapper) New(known []string) []string {
	var found []string
	for _, name := range slices.Sorted(maps.Keys(m.seen)) {
		if len(known) > 0 && !slices.Contains(known, name) && len(found) < 20 {
			found = append(found, name)
		}
	}

	return found
}

func entriesOf(value any) func(func(string, any) bool) { return ordered.Entries(value) }

func isRecord(value any) bool {
	_, ok := value.(*ordered.Map)

	return ok
}

// Zone is the one of the account, or UTC.
func (a *Account) Zone() *time.Location {
	if zone, err := time.LoadLocation(a.Timezone); err == nil && a.Timezone != "" && a.Timezone != "Local" {
		return zone
	}

	return time.UTC
}
