package sqlgen

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"app/engine/model"
	"app/engine/ordered"
)

const (
	maxScopedTables = 256
	maxScopedValues = 1000
	maxScopedBytes  = 4096
)

// TableRows is what a person may read of one table: all of it, or the rows where Column
// has one of Values. With no values they read none.
type TableRows struct {
	Schema, Name string
	All          bool
	Column       string
	Values       []any // string, int64, float64 or bool
}

// RowScope is what a person may read of each table. A table that is not in it cannot be
// read. Tables go by their own name, so an alias or a second join does not avoid it.
type RowScope struct {
	tables map[[2]string]TableRows
	every  bool
}

// EveryRow is the scope of who may read everything. It has to be written out: a scope
// that somebody forgot is nil, and nil is an error.
var EveryRow = &RowScope{every: true}

var errNoScope = errors.New("sqlgen: a query needs a row scope, or EveryRow")

func NewRowScope(tables []TableRows) (*RowScope, error) {
	if len(tables) > maxScopedTables {
		return nil, fmt.Errorf("sqlgen: a row scope has at most %d tables", maxScopedTables)
	}
	scope := &RowScope{tables: map[[2]string]TableRows{}}
	for _, table := range tables {
		if !model.IsIdentifier(table.Name) || table.Schema != "" && !model.IsIdentifier(table.Schema) {
			return nil, fmt.Errorf("sqlgen: a row scope cannot name the table %q.%q", table.Schema, table.Name)
		}
		key := [2]string{table.Schema, table.Name}
		if _, repeated := scope.tables[key]; repeated {
			return nil, fmt.Errorf("sqlgen: table %q is twice in a row scope", table.Name)
		}
		if table.All && (table.Column != "" || table.Values != nil) {
			return nil, fmt.Errorf("sqlgen: a row scope both opens and restricts table %q", table.Name)
		}
		if !table.All {
			if !model.IsIdentifier(table.Column) {
				return nil, fmt.Errorf("sqlgen: a row scope cannot restrict by the column %q", table.Column)
			}
			var err error
			if table.Values, err = distinct(table.Values); err != nil {
				return nil, err
			}
		}
		scope.tables[key] = table
	}

	return scope, nil
}

// Key is the same for two scopes only when they open the same rows.
func (s *RowScope) Key() (string, error) {
	if s.every {
		return "every", nil
	}
	tables := []any{}
	for _, name := range slices.SortedFunc(maps.Keys(s.tables), func(a, b [2]string) int { return slices.Compare(a[:], b[:]) }) {
		table := s.tables[name]
		tables = append(tables, []any{table.Schema, table.Name, table.All, table.Column, append([]any{}, table.Values...)})
	}
	key, err := ordered.Canonical(tables)

	return string(key), err
}

// distinct sorts the values, so that the same scope always gives the same query, and
// keeps "1", 1 and true apart.
func distinct(values []any) ([]any, error) {
	if len(values) > maxScopedValues {
		return nil, fmt.Errorf("sqlgen: a row scope has at most %d values", maxScopedValues)
	}
	type keyed struct {
		key   string
		value any
	}
	sorted := make([]keyed, len(values))
	for i, value := range values {
		switch value := value.(type) {
		case string:
			if len(value) > maxScopedBytes {
				return nil, errors.New("sqlgen: a value of a row scope is too long")
			}
		case float64:
			if math.IsNaN(value) || math.IsInf(value, 0) {
				return nil, errors.New("sqlgen: a value of a row scope is not a number")
			}
		case int64, bool:
		default:
			return nil, fmt.Errorf("sqlgen: a row scope cannot hold a %T", value)
		}
		text, err := ordered.Canonical([]any{value})
		if err != nil {
			return nil, err
		}
		sorted[i] = keyed{fmt.Sprintf("%T %s", value, text), value}
	}
	slices.SortFunc(sorted, func(a, b keyed) int { return strings.Compare(a.key, b.key) })
	sorted = slices.CompactFunc(sorted, func(a, b keyed) bool { return a.key == b.key })
	out := make([]any, len(sorted))
	for i, item := range sorted {
		out[i] = item.value
	}

	return out, nil
}

func (s *RowScope) selection(d *dialect, schema, name string) (selection, error) {
	rows := selection{from: raw(d.path(schema, name))}
	if s.every {
		return rows, nil
	}
	table, ok := s.tables[[2]string{schema, name}]
	if !ok {
		return selection{}, forbidden("The query reads a table without a resolved row scope.", "row_scope_table_missing")
	}
	if !table.All {
		rows.where = []fragment{d.in(table.Column, table.Values)}
	}

	return rows, nil
}
