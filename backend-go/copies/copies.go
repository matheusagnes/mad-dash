// Package copies keeps the tables of engine/rollup in a SQLite file for each organization.
// Nobody connects to it as a data source: whoever could would read there the rows of every
// other source.
package copies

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
	"regexp"
	"slices"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"app/engine/failure"
	"app/engine/model"
	"app/engine/rollup"
	"app/engine/sqlgen"
)

const (
	copyPrefix   = "mat_"
	rollupPrefix = "rollup_"
	batchRows    = 200
	batchCells   = 30_000 // SQLite takes 32766
	lockWait     = 30 * time.Second
)

var tableName = regexp.MustCompile(`\A(mat|rollup)_[a-z0-9]{1,40}\z`)

// CopyName and RollupName are the tables of a copy and of a rollup. A table made again has
// another version, and so another name: a query is always about the rows it was written for.
func CopyName(version string) string   { return copyPrefix + strings.ToLower(version) }
func RollupName(version string) string { return rollupPrefix + strings.ToLower(version) }

// File is the database of one organization. It is opened for each operation, so any number
// of processes can use it.
type File struct{ Path string }

// Of is the file of an organization, by its ULID, in the directory for all of them.
func Of(directory, organization string) File {
	return File{filepath.Join(directory, "org_"+strings.ToLower(organization)+".sqlite")}
}

type Limits struct{ Rows, Bytes int }

// Size counts the bytes of the texts, and eight for every other cell.
type Size struct{ Rows, Bytes int }

// Table is a *rollup.Copy or a *rollup.Rollup.
type Table interface {
	Fill(rows int, now time.Time) (*sqlgen.Query, error)
	Columns() []rollup.Column
	Cells(rows iter.Seq2[[]any, error]) iter.Seq2[[]any, error]
}

// Source runs a query on the database of the model. It has to give every row up to the
// limit of the query and the one after, or an error: a result cut before that would be
// taken for all of it.
type Source func(context.Context, *sqlgen.Query) iter.Seq2[[]any, error]

// Make writes a table from its source.
func (f File) Make(ctx context.Context, name string, table Table, source Source, limits Limits, record Record) error {
	query, err := table.Fill(limits.Rows, time.Now())
	if err != nil {
		return err
	}

	return f.Write(ctx, name, table.Columns(), table.Cells(source(ctx, query)), limits, record)
}

// Record stores that a table exists. Keep waits for it, so it does not take the table for
// one that nobody wants, and an error of it leaves no table.
type Record func(context.Context, Size) error

// Write replaces a table with these rows. Until it ends, and when it fails, the file stays
// as it was.
func (f File) Write(ctx context.Context, name string, columns []rollup.Column, rows iter.Seq2[[]any, error], limits Limits, record Record) error {
	if !tableName.MatchString(name) || len(columns) == 0 {
		return fmt.Errorf("copies: cannot write %d columns in %q", len(columns), name)
	}
	if err := os.MkdirAll(filepath.Dir(f.Path), 0o755); err != nil {
		return err
	}
	connection, done, err := f.open(ctx, "rwc")
	if err != nil {
		return err
	}
	defer done()

	// Readers then see the old table while the new one is written. It fails when somebody
	// is reading, and works the same without it: they wait for the moment of the change.
	_, _ = connection.ExecContext(ctx, "pragma journal_mode = wal")

	// The source can be slow, and only one connection can write in the file. Its rows go to
	// a temporary table first, which SQLite deletes when the process ends in any way.
	definition, err := define(columns)
	if err != nil {
		return err
	}
	size, err := stage(ctx, connection, definition, len(columns), rows, limits)
	if err != nil {
		return err
	}

	if err := run(ctx, connection,
		"begin immediate",
		`drop table if exists main."`+name+`"`,
		`create table main."`+name+`" `+definition,
		`insert into main."`+name+`" select * from temp.staged`,
	); err != nil {
		return err
	}
	if err := record(ctx, size); err != nil {
		return err
	}

	return run(ctx, connection, "commit")
}

func define(columns []rollup.Column) (string, error) {
	types := map[model.FieldType]string{model.Number: "numeric", model.Boolean: "boolean", model.Date: "date"}
	parts := make([]string, len(columns))
	for i, column := range columns {
		if !model.IsIdentifier(column.Name) {
			return "", fmt.Errorf("copies: cannot name a column %q", column.Name)
		}
		kind := types[column.Type]
		if kind == "" {
			kind = "text"
		}
		parts[i] = `"` + column.Name + `" ` + kind
	}

	return "(" + strings.Join(parts, ", ") + ")", nil
}

func stage(ctx context.Context, connection *sql.Conn, definition string, columns int, rows iter.Seq2[[]any, error], limits Limits) (Size, error) {
	var size Size
	if err := run(ctx, connection, "create temp table staged "+definition, "begin"); err != nil {
		return size, err
	}
	marks := "(?" + strings.Repeat(", ?", columns-1) + ")"
	insert := func(cells []any) error {
		if len(cells) == 0 {
			return nil
		}
		all := marks + strings.Repeat(", "+marks, len(cells)/columns-1)
		_, err := connection.ExecContext(ctx, "insert into temp.staged values "+all, cells...)

		return err
	}

	batch := min(batchRows, batchCells/columns) * columns
	cells := make([]any, 0, batch)
	for row, err := range rows {
		if err != nil {
			return size, err
		}
		if len(row) != columns {
			return size, fmt.Errorf("copies: a row of %d cells for %d columns", len(row), columns)
		}
		if size.Rows++; size.Rows > limits.Rows {
			return size, failure.New(failure.CopyTooLarge, fmt.Sprintf("The dataset produced more than %d rows.", limits.Rows),
				failure.Details("rows", size.Rows, "limit", limits.Rows, "axis", "rows"))
		}
		for _, cell := range row {
			if text, ok := cell.(string); ok {
				size.Bytes += len(text)
			} else {
				size.Bytes += 8
			}
		}
		if size.Bytes > limits.Bytes {
			return size, failure.New(failure.CopyTooLarge, fmt.Sprintf("The dataset produced more than %d KB of data.", limits.Bytes/1024),
				failure.Details("bytes", size.Bytes, "limit", limits.Bytes, "axis", "bytes"))
		}
		if cells = append(cells, row...); len(cells) == batch {
			if err := insert(cells); err != nil {
				return size, err
			}
			cells = cells[:0]
		}
	}
	if err := insert(cells); err != nil {
		return size, err
	}

	return size, run(ctx, connection, "commit")
}

// Names are the copies and rollups in the file. There are none without a file.
func (f File) Names(ctx context.Context) ([]string, error) {
	if !f.exists() {
		return nil, nil
	}
	connection, done, err := f.open(ctx, "rw")
	if err != nil {
		return nil, err
	}
	defer done()

	return names(ctx, connection)
}

// Keep deletes every table but the ones that wanted lists. No table is written while it
// works, so the list has to be read then. It gives the ones it deleted.
func (f File) Keep(ctx context.Context, wanted func(context.Context) ([]string, error)) ([]string, error) {
	if !f.exists() {
		return nil, nil
	}
	connection, done, err := f.open(ctx, "rw")
	if err != nil {
		return nil, err
	}
	defer done()
	if err := run(ctx, connection, "begin immediate"); err != nil {
		return nil, err
	}
	found, err := names(ctx, connection)
	if err != nil {
		return nil, err
	}
	tables, err := wanted(ctx)
	if err != nil {
		return nil, err
	}
	dropped := slices.DeleteFunc(found, func(name string) bool { return slices.Contains(tables, name) })
	for _, name := range dropped {
		if err := run(ctx, connection, `drop table "`+name+`"`); err != nil {
			return nil, err
		}
	}

	if err := run(ctx, connection, "commit"); err != nil || len(dropped) == 0 {
		return nil, err
	}

	// Only now do the rows leave the disk. Somebody who reads for long leaves it for the
	// next time.
	_ = run(ctx, connection, "pragma busy_timeout(500)", "pragma wal_checkpoint(truncate)")

	return dropped, nil
}

// Remove deletes the file, for an organization that is erased.
func (f File) Remove() error {
	var failed error
	for _, part := range []string{"", "-wal", "-shm", "-journal"} {
		if err := os.Remove(f.Path + part); err != nil && !errors.Is(err, fs.ErrNotExist) {
			failed = errors.Join(failed, err)
		}
	}

	return failed
}

func names(ctx context.Context, connection *sql.Conn) ([]string, error) {
	rows, err := connection.QueryContext(ctx, "select name from main.sqlite_master where type = 'table' order by name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		if tableName.MatchString(name) {
			out = append(out, name)
		}
	}

	return out, rows.Err()
}

func (f File) exists() bool {
	_, err := os.Stat(f.Path)

	return !errors.Is(err, fs.ErrNotExist)
}

// open gives one connection. Closing it undoes what it did not commit.
func (f File) open(ctx context.Context, mode string) (*sql.Conn, func(), error) {
	options := url.Values{"mode": {mode}, "_pragma": {
		fmt.Sprintf("busy_timeout(%d)", lockWait.Milliseconds()),
		// The rows of a table that was deleted leave the file too.
		"auto_vacuum(full)",
	}}
	address := url.URL{Scheme: "file", Opaque: (&url.URL{Path: f.Path}).EscapedPath(), RawQuery: options.Encode()}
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
