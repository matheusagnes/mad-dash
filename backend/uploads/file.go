// Package uploads makes tables of the spreadsheets that people send. They are in one SQLite
// file for each organization, with nothing else in it.
package uploads

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"iter"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"

	"app/engine/intake"
	"app/rowaccess"
)

// Column of a table. Its label is what the file says, and only the name goes in SQL.
type Column struct {
	Name  string      `json:"name"`
	Label string      `json:"label"`
	Type  intake.Type `json:"type"`
}

// Existing is a table before it is replaced.
type Existing struct {
	Columns []ExistingColumn `json:"columns"`
	Rows    int              `json:"rowCount"`
}

type ExistingColumn struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

type file struct{ path string }

// existing gives nil when there is no such table.
func (f file) existing(ctx context.Context, table string) (*Existing, error) {
	if _, err := os.Stat(f.path); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	connection, done, err := f.open(ctx, "rw")
	if err != nil {
		return nil, err
	}
	defer done()
	found := &Existing{}
	rows, err := connection.QueryContext(ctx, "select name, type from pragma_table_info(?)", table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var column ExistingColumn
		if err := rows.Scan(&column.Name, &column.Type); err != nil {
			return nil, err
		}
		found.Columns = append(found.Columns, column)
	}
	if rows.Err() != nil || found.Columns == nil {
		return nil, rows.Err()
	}

	return found, connection.QueryRowContext(ctx, "select count(*) from "+quoted(table)).Scan(&found.Rows)
}

// staged has the rows of a table, in a place where nobody sees them.
type staged struct {
	connection *sql.Conn
	done       func()
	columns    []Column
	definition string
}

// stage writes the rows apart, for that is slow and only one can write in the file.
func (f file) stage(ctx context.Context, columns []Column, rows iter.Seq2[[]any, error]) (*staged, error) {
	return f.stageAs(ctx, columns, define(columns), rows)
}

func (f file) stageAs(ctx context.Context, columns []Column, definition string, rows iter.Seq2[[]any, error]) (*staged, error) {
	const (
		batchRows  = 200
		batchCells = 30_000 // SQLite takes 32766
	)

	if err := os.MkdirAll(filepath.Dir(f.path), 0o755); err != nil {
		return nil, err
	}
	connection, done, err := f.open(ctx, "rwc")
	if err != nil {
		return nil, err
	}
	s := &staged{connection, done, columns, definition}
	fill := func() error {
		if err := run(ctx, connection, "create temp table staged "+definition, "begin"); err != nil {
			return err
		}
		marks := "(?" + strings.Repeat(", ?", len(columns)-1) + ")"
		cells := make([]any, 0, max(1, min(batchRows, batchCells/len(columns)))*len(columns))
		insert := func() error {
			if len(cells) == 0 {
				return nil
			}
			all := marks + strings.Repeat(", "+marks, len(cells)/len(columns)-1)
			_, err := connection.ExecContext(ctx, "insert into temp.staged values "+all, cells...)
			cells = cells[:0]

			return err
		}
		for row, err := range rows {
			if err != nil {
				return err
			}
			if cells = append(cells, row...); len(cells) == cap(cells) {
				if err := insert(); err != nil {
					return err
				}
			}
		}
		if err := insert(); err != nil {
			return err
		}

		return run(ctx, connection, "commit")
	}
	if err := fill(); err != nil {
		done()

		return nil, err
	}

	return s, nil
}

// swap puts the rows in the place of the table. Nothing else in the file changes, and nobody
// sees it before the commit.
func (s *staged) swap(ctx context.Context, table string) error {
	if !rowaccess.CanImport(table) {
		return fmt.Errorf("uploads: the table %q is not of an import", table)
	}
	// Whoever reads then goes on with the table of before. It works the same without it.
	_, _ = s.connection.ExecContext(ctx, "pragma journal_mode = wal")

	return run(ctx, s.connection,
		"begin immediate",
		"drop table if exists main."+quoted(table),
		"create table main."+quoted(table)+" "+s.definition,
		"insert into main."+quoted(table)+" select * from temp.staged",
	)
}

// add puts the rows after the ones of the table, whose columns may be in another order.
func (s *staged) add(ctx context.Context, table string) error {
	if !rowaccess.CanImport(table) {
		return fmt.Errorf("uploads: the table %q is not of an import", table)
	}
	names := make([]string, len(s.columns))
	for i, column := range s.columns {
		names[i] = quoted(column.Name)
	}

	return run(ctx, s.connection,
		"begin immediate",
		"insert into main."+quoted(table)+" ("+strings.Join(names, ", ")+") select * from temp.staged",
	)
}

func (s *staged) commit(ctx context.Context) error { return run(ctx, s.connection, "commit") }

var types = map[intake.Type]string{intake.Integer: "INTEGER", intake.Real: "REAL", intake.Date: "DATE", intake.Text: "TEXT"}

func typeNamed(stored string) intake.Type {
	for name, is := range types {
		if is == stored {
			return name
		}
	}

	return intake.Text
}

func define(columns []Column) string {
	parts := make([]string, len(columns))
	for i, column := range columns {
		parts[i] = quoted(column.Name) + " " + types[column.Type]
	}

	return "(" + strings.Join(parts, ", ") + ")"
}

func quoted(name string) string { return `"` + strings.ReplaceAll(name, `"`, `""`) + `"` }

// open gives one connection. Closing it undoes what it did not commit.
func (f file) open(ctx context.Context, mode string) (*sql.Conn, func(), error) {
	options := url.Values{"mode": {mode}, "_pragma": {"busy_timeout(30000)"}}
	address := url.URL{Scheme: "file", Opaque: (&url.URL{Path: f.path}).EscapedPath(), RawQuery: options.Encode()}
	db, err := sql.Open("sqlite", address.String())
	if err != nil {
		return nil, nil, err
	}
	connection, err := db.Conn(ctx)
	if err != nil {
		db.Close()

		return nil, nil, err
	}

	return connection, func() {
		connection.Close()
		db.Close()
	}, nil
}

func run(ctx context.Context, connection *sql.Conn, statements ...string) error {
	for _, statement := range statements {
		if _, err := connection.ExecContext(ctx, statement); err != nil {
			return err
		}
	}

	return nil
}
