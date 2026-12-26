package contract

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json/v2"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"go.laravel.com/db"

	"app/engine/ordered"
	"app/models"
	"app/tests"
)

// The cases were recorded on SQLite. PostgreSQL has types SQLite lacks, so there each
// value is written and read as SQLite would show it.

func fingerprint(path string) []byte { return fmt.Appendf(nil, "%x", sha256.Sum256([]byte(path))) }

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
func (c *recorded) fill(t *testing.T, ctx context.Context) error {
	t.Helper()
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
	today := tablesOf(all)
	types := map[[2]string]string{}
	for _, column := range all {
		types[[2]string{column.Table, column.Name}] = column.Type
	}

	tables, err := ordered.Decode(c.Before)
	if err != nil {
		return err
	}
	last := c.usedIDs()
	for table, rows := range ordered.Entries(tables) {
		for _, row := range ordered.Entries(rows) {
			if row = today.now(t, table, row); row.(*ordered.Map) == nil {
				continue
			}
			modern(t, table, row, plain)
			switch table {
			case "personal_access_tokens":
				row.(*ordered.Map).Set("method", string(models.ByPassword))
			case "sql_snippets":
				row.(*ordered.Map).Set("params_json", "[]")
			case "widgets", "timelines":
				// Their name in files, which is the ULID until somebody gives another.
				ulid, _ := row.(*ordered.Map).Get("ulid")
				row.(*ordered.Map).Set("slug", ulid)
			}
			var names, marks []string
			var values []any
			for name, value := range ordered.Entries(row) {
				if id, ok := value.(int64); ok && name == "id" {
					last[table] = max(last[table], id)
				}
				mark := "?"
				if tests.Server() != "" {
					mark = "CAST(CAST(? AS text) AS " + types[[2]string{table, name}] + ")"
					value = text(value)
				}
				names, marks, values = append(names, `"`+name+`"`), append(marks, mark), append(values, value)
			}
			insert := fmt.Sprintf(`INSERT INTO "%s" (%s) VALUES (%s)`, table, strings.Join(names, ", "), strings.Join(marks, ", "))
			if _, err := db.Exec(ctx, insert, values...); err != nil {
				return fmt.Errorf("%s: %w", table, err)
			}
		}
	}

	c.last = last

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
		added := slices.DeleteFunc(change.Added, func(r row) bool { return slices.Contains(change.Removed, r) })
		if len(added) == 0 {
			continue
		}
		first := slices.MinFunc(added, func(a, b row) int { return cmp.Compare(a.ID, b.ID) })
		if first.ID > 1 {
			last[table] = first.ID - 1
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
		if isNew(c) || isMore(t, c) {
			continue
		}
		value := `"` + c.Name + `"`
		if tests.Server() == "" {
			selected[c.Table] = append(selected[c.Table], "'"+c.Name+"', "+value)
			continue
		}
		switch {
		case c.Type == "boolean":
			value += "::int"
		case strings.HasPrefix(c.Type, "numeric"):
			value = "trim_scale(" + value + ")"
		case strings.HasPrefix(c.Type, "character("): // filled with spaces
			value = "rtrim(" + value + ")"
		case strings.HasPrefix(c.Type, "timestamp"):
			value = "to_char(" + value + ", 'YYYY-MM-DD HH24:MI:SS')"
		case strings.HasPrefix(c.Type, "json"):
			value += "::text"
		case c.Type == "numeric":
			value = "trim_scale(" + value + ")"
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
			if documents[table] != nil || copied[table] {
				row, err := ordered.Decode([]byte(text.Row))
				if err != nil {
					t.Fatal(err)
				}
				modern(t, table, row, ordered.Canonical)
				place(table, row.(*ordered.Map))
				written, err := plain(row)
				if err != nil {
					t.Fatal(err)
				}
				text.Row = string(written)
			}
			found[table] = append(found[table], text.Row)
		}
	}

	return found
}

// placing has a lock for each folder: the cases of one recorded test share it.
var placing sync.Map

// placeDatabases puts the files of customers where they were when recorded. The path is
// part of what was reviewed by an administrator, so it cannot change.
func (c *recorded) placeDatabases(t *testing.T) {
	t.Helper()
	root := strings.Trim(string(c.Config["mad-dash.security.sqlite_root"]), `"`)
	homes := map[string]bool{} // each recorded test had a folder for itself
	for path := range c.Databases {
		homes[home(path)] = true
	}
	if root != "" {
		homes[home(root)] = true
	}
	for _, path := range slices.Sorted(maps.Keys(homes)) { // in order, or two cases wait for each other
		lock, _ := placing.LoadOrStore(path, &sync.Mutex{})
		lock.(*sync.Mutex).Lock()
		t.Cleanup(lock.(*sync.Mutex).Unlock)
	}
	if strings.HasPrefix(root, "/tmp/md-") {
		// What people send is kept there.
		clear := func() {
			os.RemoveAll(filepath.Join(root, "uploads"))
			os.RemoveAll(filepath.Join(root, "samples"))
		}
		clear()
		t.Cleanup(clear)
	}
	for _, path := range slices.Sorted(maps.Keys(c.Databases)) {
		copied := c.Databases[path]
		content, err := os.ReadFile(filepath.Join(c.dir, filepath.FromSlash(copied)))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Skip("recorded in a folder that only the CI has:", err)
		}
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Remove(path) })
		// On a Mac /tmp is a link, and an import is known by the real path of its file.
		real, err := filepath.EvalSymlinks(path)
		if err != nil {
			t.Fatal(err)
		}
		c.Before = bytes.ReplaceAll(c.Before, fingerprint(path), fingerprint(real))
		c.Changes = bytes.ReplaceAll(c.Changes, fingerprint(path), fingerprint(real))
	}
}

func home(path string) string {
	if parts := strings.SplitN(path, "/", 4); len(parts) > 3 && strings.HasPrefix(path, "/tmp/md-") {
		return strings.Join(parts[:3], "/")
	}

	return path
}
