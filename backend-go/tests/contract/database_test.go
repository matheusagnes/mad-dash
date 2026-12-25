package contract

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/db"

	"app/engine/phpjson"
	"app/tests"
)

// The cases were recorded on SQLite. PostgreSQL has types SQLite lacks, so there each
// value is written and read as SQLite would show it.

type column struct{ Table, Name, Type string }

func columns(ctx context.Context) ([]column, error) {
	if tests.Server() == "" {
		return db.Select[column](ctx, `
			SELECT m.name AS "table", p.name, p.type FROM sqlite_master m JOIN pragma_table_info(m.name) p
			WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite_%' AND m.name <> 'migrations' ORDER BY m.name, p.cid`)
	}

	return db.Select[column](ctx, `
		SELECT c.relname AS "table", a.attname AS name, format_type(a.atttypid, a.atttypmod) AS type
		FROM pg_attribute a JOIN pg_class c ON c.oid = a.attrelid
		WHERE c.relnamespace = 'public'::regnamespace AND c.relkind = 'r' AND c.relname <> 'migrations'
			AND a.attnum > 0 AND NOT a.attisdropped ORDER BY c.relname, a.attnum`)
}

// fill writes the rows the database had, in any order, and moves the counters of ids to
// where they were.
func (c *recorded) fill(ctx context.Context) error {
	unordered := "PRAGMA defer_foreign_keys = ON"
	if tests.Server() != "" {
		unordered = "SET LOCAL session_replication_role = replica"
	}
	if _, err := db.Exec(ctx, unordered); err != nil {
		return err
	}
	all, err := columns(ctx)
	if err != nil {
		return err
	}
	types := map[[2]string]string{}
	for _, column := range all {
		types[[2]string{column.Table, column.Name}] = column.Type
	}

	tables, err := phpjson.Decode(c.Before)
	if err != nil {
		return err
	}
	last := c.usedIDs()
	for table, rows := range phpjson.Entries(tables) {
		for _, row := range phpjson.Entries(rows) {
			var names, marks []string
			var values []any
			for name, value := range phpjson.Entries(row) {
				mark := "?"
				if tests.Server() != "" {
					mark = "CAST(CAST(? AS text) AS " + types[[2]string{table, name}] + ")"
					value = text(value)
				}
				names, marks, values = append(names, `"`+name+`"`), append(marks, mark), append(values, value)
				if id, ok := value.(int64); ok && name == "id" {
					last[table] = max(last[table], id)
				}
			}
			insert := fmt.Sprintf(`INSERT INTO "%s" (%s) VALUES (%s)`, table, strings.Join(names, ", "), strings.Join(marks, ", "))
			if _, err := db.Exec(ctx, insert, values...); err != nil {
				return fmt.Errorf("%s: %w", table, err)
			}
		}
	}

	return setCounters(ctx, last)
}

func text(value any) any {
	if value == nil {
		return nil
	}
	if s, ok := value.(string); ok {
		return s
	}

	return fmt.Sprint(value)
}

func setCounters(ctx context.Context, last map[string]int64) error {
	for table, id := range last {
		var err error
		if tests.Server() == "" {
			err = db.Table("sqlite_sequence").UpdateOrInsert(ctx, db.Values{"name": table}, db.Values{"seq": id})
		} else {
			_, err = db.Exec(ctx, "SELECT setval(pg_get_serial_sequence(?, 'id'), ?)", table, id)
		}
		if err != nil {
			return fmt.Errorf("the counter of %s: %w", table, err)
		}
	}

	return nil
}

// usedIDs returns, for each table that got a new row, the id before it. The recorded
// test may have deleted rows, whose ids are not used again.
func (c *recorded) usedIDs() map[string]int64 {
	type row struct {
		ID int64 `json:"id"`
	}
	var changes map[string]struct {
		Added   []row `json:"added"`
		Removed []row `json:"removed"`
	}
	last := map[string]int64{}
	if err := json.Unmarshal(c.Changes, &changes); err != nil {
		return last // [] when nothing changed.
	}
	for table, change := range changes {
		for _, row := range change.Added {
			if row.ID > 1 && !slices.Contains(change.Removed, row) && (last[table] == 0 || row.ID <= last[table]) {
				last[table] = row.ID - 1
			}
		}
	}

	return last
}

// rows returns every row of the database as text, by table.
func rows(t *testing.T, ctx context.Context) map[string][]string {
	t.Helper()
	all, err := columns(ctx)
	if err != nil {
		t.Fatal(err)
	}
	selected := map[string][]string{}
	for _, c := range all {
		value := `"` + c.Name + `"`
		if tests.Server() == "" {
			selected[c.Table] = append(selected[c.Table], "'"+c.Name+"', "+value)
			continue
		}
		switch {
		case c.Type == "boolean":
			value += "::int"
		case strings.HasPrefix(c.Type, "timestamp"):
			value = "to_char(" + value + ", 'YYYY-MM-DD HH24:MI:SS')"
		case strings.HasPrefix(c.Type, "json"):
			value += "::text"
		}
		selected[c.Table] = append(selected[c.Table], value+` AS "`+c.Name+`"`)
	}

	found := map[string][]string{}
	for table, columns := range selected {
		query := `SELECT json_object(` + strings.Join(columns, ", ") + `) AS "row" FROM "` + table + `"`
		if tests.Server() != "" {
			query = `SELECT row_to_json(r)::text AS "row" FROM (SELECT ` + strings.Join(columns, ", ") + ` FROM "` + table + `") r`
		}
		texts, err := db.Select[struct{ Row string }](ctx, query)
		if err != nil {
			t.Fatalf("%s: %v", table, err)
		}
		for _, text := range texts {
			found[table] = append(found[table], text.Row)
		}
	}

	return found
}
