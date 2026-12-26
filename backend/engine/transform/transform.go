// Package transform is about tables that are made of a query: what the query reads, in which order
// they are made, and how to ask only for what changed.
package transform

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"app/engine/lineage"
	"app/engine/sqltext"
)

// SinceParam is the :name of the value that Since compares with.
const SinceParam = "md_since"

// Since gives a statement for the rows of another one from a value of a column on. The column is
// one that the statement answers with.
func Since(sql, engine, column string) (string, error) {
	with, body, err := sqltext.Inside(sql, engine)
	if err != nil {
		return "", err
	}

	return strings.TrimSpace(fmt.Sprintf("%s\nSELECT * FROM (%s\n) AS md_rows WHERE %s >= :%s", with, body, quoted(engine, column), SinceParam)), nil
}

// Column is a column of an answer, and what it is called in a table.
type Column struct{ Name, As string }

// Named gives a statement with some columns of another one under the names that they have in a table.
func Named(sql, engine string, columns []Column) (string, error) {
	with, body, err := sqltext.Inside(sql, engine)
	if err != nil {
		return "", err
	}
	named := make([]string, len(columns))
	for i, column := range columns {
		named[i] = quoted(engine, column.Name) + " AS " + quoted(engine, column.As)
	}

	return strings.TrimSpace(fmt.Sprintf("%s\nSELECT %s FROM (%s\n) AS md_rows", with, strings.Join(named, ", "), body)), nil
}

func quoted(engine, name string) string {
	switch engine {
	case "mysql", "bigquery", "clickhouse":
		return "`" + strings.ReplaceAll(name, "`", "``") + "`"
	case "sqlsrv":
		return "[" + strings.ReplaceAll(name, "]", "]]") + "]"
	}

	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// Reads are the tables, among the ones that are known, that a statement reads. It may miss one,
// so it is for the order of things and never for who may see them.
func Reads(sql, engine string, known []string) []string {
	var found []string
	for _, path := range lineage.Tables(sql, engine) {
		name := path[strings.LastIndex(path, ".")+1:]
		if slices.Contains(known, name) && !slices.Contains(found, name) {
			found = append(found, name)
		}
	}
	slices.Sort(found)

	return found
}

// Mentions are the known tables whose name is anywhere in a statement. It may give one that the
// statement does not read, and never misses one that it does.
func Mentions(sql, engine string, known []string) ([]string, error) {
	tokens, err := sqltext.Dialects(engine)[0].Tokens(sql)
	if err != nil {
		return nil, err
	}
	var found []string
	for _, name := range known {
		lower := strings.ToLower(name)
		if slices.ContainsFunc(tokens, func(token sqltext.Token) bool {
			return token.Lower == lower || token.Kind == sqltext.Quoted && strings.Contains(token.Lower, lower)
		}) {
			found = append(found, name)
		}
	}

	return found, nil
}

// ErrCycle is for tables that would be made of each other.
var ErrCycle = errors.New("transform: a table would be made of itself")

// Order puts each table after the ones that it reads. What is not a key of reads is there already.
func Order(reads map[string][]string) ([]string, error) {
	var ordered []string
	state := map[string]int{} // 1 while what it reads is being looked at, 2 when it is in its place
	var place func(name string) error
	place = func(name string) error {
		from, made := reads[name]
		if !made || state[name] == 2 {
			return nil
		}
		if state[name] == 1 {
			return fmt.Errorf("%w: %s", ErrCycle, name)
		}
		state[name] = 1
		for _, other := range from {
			if err := place(other); err != nil {
				return err
			}
		}
		state[name] = 2
		ordered = append(ordered, name)

		return nil
	}
	for _, name := range slices.Sorted(maps.Keys(reads)) {
		if err := place(name); err != nil {
			return nil, err
		}
	}

	return ordered, nil
}
