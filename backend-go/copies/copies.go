// Package copies keeps the tables of engine/rollup in the SQLite file of an organization.
// The files that people upload are in it too.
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

// Uploads cannot have these names.
var tableName = regexp.MustCompile(`\A(mat|rollup)_[a-z0-9]{1,40}\z`)

// CopyName and RollupName are the tables of a model and of a rollup, by their ULID.
func CopyName(id string) string   { return copyPrefix + strings.ToLower(id) }
func RollupName(id string) string { return rollupPrefix + strings.ToLower(id) }

// File is the database of one organization. It is opened for each operation, so any number
// of processes can use it.
type File struct{ Path string }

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

// Make writes a table again from its source. Until it ends, and when it fails, the table
// stays as it was.
func (f File) Make(ctx context.Context, name string, table Table, source Source, limits Limits) (Size, error) {
	query, err := table.Fill(limits.Rows, time.Now())
	if err != nil {
		return Size{}, err
	}

	return f.Write(ctx, name, table.Columns(), table.Cells(source(ctx, query)), limits)
}

// Write replaces a table with these rows.
func (f File) Write(ctx context.Context, name string, columns []rollup.Column, rows iter.Seq2[[]any, error], limits Limits) (Size, error) {
	if !tableName.MatchString(name) || len(columns) == 0 {
		return Size{}, fmt.Errorf("copies: cannot write %d columns in %q", len(columns), name)
	}
	if err := os.MkdirAll(filepath.Dir(f.Path), 0o755); err != nil {
		return Size{}, err
	}
	connection, done, err := f.open(ctx, "rwc")
	if err != nil {
		return Size{}, err
	}
	defer done()

	// Readers then see the old table while the new one is written. It fails when somebody
	// is reading, and works the same without it: they wait for the moment of the change.
	_, _ = connection.ExecContext(ctx, "pragma journal_mode = wal")

	// The source can be slow, and only one connection can write in the file. Its rows go to
	// a temporary table first, which SQLite deletes when the process ends in any way.
	definition, err := define(columns)
	if err != nil {
		return Size{}, err
	}
	size, err := stage(ctx, connection, definition, len(columns), rows, limits)
	if err != nil {
		return Size{}, err
	}

	return size, run(ctx, connection,
		"begin immediate",
		`drop table if exists main."`+name+`"`,
		`create table main."`+name+`" `+definition,
		`insert into main."`+name+`" select * from temp.staged`,
		"commit",
	)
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

// Drop deletes tables. It is not an error when one does not exist.
func (f File) Drop(ctx context.Context, tables ...string) error {
	_, err := f.drop(ctx, func(name string) bool { return slices.Contains(tables, name) })

	return err
}

// Keep deletes every copy and rollup but these, which have to be all the ones of the
// organization: its models share the file. It gives the ones it deleted.
func (f File) Keep(ctx context.Context, tables []string) ([]string, error) {
	return f.drop(ctx, func(name string) bool { return !slices.Contains(tables, name) })
}

func (f File) drop(ctx context.Context, unwanted func(string) bool) ([]string, error) {
	if !f.exists() {
		return nil, nil
	}
	connection, done, err := f.open(ctx, "rw")
	if err != nil {
		return nil, err
	}
	defer done()
	found, err := names(ctx, connection)
	if err != nil {
		return nil, err
	}
	var dropped []string
	for _, name := range found {
		if !unwanted(name) {
			continue
		}
		if err := run(ctx, connection, `drop table if exists "`+name+`"`); err != nil {
			return dropped, err
		}
		dropped = append(dropped, name)
	}

	return dropped, nil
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
	options := url.Values{"mode": {mode}, "_pragma": {fmt.Sprintf("busy_timeout(%d)", lockWait.Milliseconds())}}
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
