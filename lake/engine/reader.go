// Package engine reads the published tables of one organization with DuckDB.
//
// It is in a module of its own because DuckDB is written in C++: the server stays in plain Go,
// and a failure here only ends the process of one organization.
package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/duckdb/duckdb-go/v2"
)

var (
	ErrTooLarge = errors.New("the answer is too large")
	ErrBusy     = errors.New("the engine is busy")
)

type Options struct {
	// Folder has catalog.sqlite and files/, and nothing that is not published.
	Folder string
	// Extensions has the ones of DuckDB, which are never downloaded here.
	Extensions string
	// Temporary is where a query that does not fit in memory writes, and Disk how much: a
	// hostile one fills a gigabyte in a second.
	Temporary string
	Disk      string
	// Memory is what DuckDB may use, as in 256MB. The process needs more.
	Memory string
	// Queries is how many run at the same time, and Wait how long another one waits for them.
	Queries int
	Wait    time.Duration
	// Bytes is how large an answer may be.
	Bytes int
	// Store is where the files of new lakes go. Without one they are on the disk.
	Store *Store
}

type Reader struct {
	db    *sql.DB
	conns chan *sql.Conn
	open  int
	wait  time.Duration
	bytes int
	// away takes out of a message what nobody is shown.
	away func(string) string
	hide []Hidden
}

// Hidden is a column that does not exist for whoever asks.
type Hidden struct {
	Table  string `json:"table"`
	Column string `json:"column"`
}

// without gives the same reader for somebody who may not read some columns.
func (r *Reader) without(columns []Hidden) asker {
	other := *r
	other.hide = columns

	return &other
}

type Answer struct {
	Columns []Column `json:"columns"`
	Rows    [][]any  `json:"rows"`
	// Truncated is whether there were more rows than the ones asked for.
	Truncated bool `json:"truncated"`
}

type Column struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// Open leaves DuckDB without the rest of the disk, the network and its settings.
func Open(ctx context.Context, o Options) (*Reader, error) {
	connector, err := duckdb.NewConnector("", nil)
	if err != nil {
		return nil, err
	}
	reader := &Reader{
		db: sql.OpenDB(connector), conns: make(chan *sql.Conn, o.Queries),
		wait: o.Wait, bytes: o.Bytes,
	}
	if err := reader.lock(ctx, o); err != nil {
		reader.Close()

		return nil, err
	}

	return reader, nil
}

func (r *Reader) lock(ctx context.Context, o Options) error {
	first, err := r.db.Conn(ctx)
	if err != nil {
		return err
	}
	r.add(first)
	if err := run(ctx, first, limits(o)...); err != nil {
		return err
	}
	published, err := o.catalog(ctx, first, o.Folder, catalogFile)
	if err != nil {
		return err
	}
	r.away = o.away(o.Folder, published)
	places := []string{o.Folder + "/"}
	if published.remote() {
		places = append(places, published.files)
	}
	if err := o.trust(ctx, first, places[1:]); err != nil {
		return err
	}
	if err := run(ctx, first, published.attach(Catalog, "READ_ONLY"), only(places), "SET enable_external_access = false"); err != nil {
		return err
	}
	for range o.Queries - 1 {
		conn, err := r.db.Conn(ctx)
		if err != nil {
			return err
		}
		r.add(conn)
	}

	return run(ctx, first, "SET lock_configuration = true")
}

func limits(o Options) []string {
	return []string{
		"SET extension_directory = " + quoted(o.Extensions),
		"SET autoinstall_known_extensions = false",
		"SET autoload_known_extensions = false",
		"SET allow_community_extensions = false",
		"SET threads = 2",
		"SET memory_limit = " + quoted(o.Memory),
		"SET temp_directory = " + quoted(o.Temporary),
		"SET max_temp_directory_size = " + quoted(o.Disk),
		"SET TimeZone = 'UTC'",
		"LOAD sqlite",
		"LOAD ducklake",
	}
}

func run(ctx context.Context, conn *sql.Conn, statements ...string) error {
	for _, statement := range statements {
		if _, err := conn.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("%s: %w", statement, err)
		}
	}

	return nil
}

func (r *Reader) add(conn *sql.Conn) {
	r.conns <- conn
	r.open++
}

// Close waits for the queries that are running.
func (r *Reader) Close() error {
	for range r.open {
		(<-r.conns).Close()
	}

	return r.db.Close()
}

// Query runs one statement that only reads published tables, and gives up to limit rows. A
// context that ends stops it.
func (r *Reader) Query(ctx context.Context, statement string, params []any, limit int) (answer *Answer, err error) {
	err = r.with(ctx, statement, func(tx *sql.Tx) (err error) {
		answer, err = r.read(ctx, tx, statement, params, limit)

		return err
	})

	return answer, err
}

// Each is Query for an answer that does not fit in memory: it gives the columns, and then each
// row. It tells whether there were more than limit.
func (r *Reader) Each(ctx context.Context, statement string, params []any, limit int, begin func([]Column) error, give func([]any) error) (more bool, err error) {
	err = r.with(ctx, statement, func(tx *sql.Tx) (err error) {
		more, err = each(ctx, tx, statement, params, limit, begin, give)

		return err
	})

	return more, err
}

func (r *Reader) with(ctx context.Context, statement string, do func(*sql.Tx) error) error {
	var conn *sql.Conn
	select {
	case conn = <-r.conns:
		defer func() { r.conns <- conn }()
	case <-time.After(r.wait):
		return ErrBusy
	case <-ctx.Done():
		return ctx.Err()
	}
	tx, err := ready(ctx, conn, statement, r.hide)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	return do(tx)
}

// ready checks a statement, and begins a transaction where each table that it reads is a view
// with only the columns that were published. DuckDB adds others to a table, like the path of
// the file of each row, and gives them to whoever writes their names, to a USING, to a NATURAL
// JOIN and to a PIVOT. A view has none of them. Undoing the transaction undoes the views.
func ready(ctx context.Context, conn *sql.Conn, statement string, hide []Hidden) (*sql.Tx, error) {
	// With a context that ends, database/sql would undo it by itself, maybe after somebody else
	// has the connection.
	tx, err := conn.BeginTx(context.WithoutCancel(ctx), nil)
	if err != nil {
		return nil, err
	}
	if err := show(ctx, tx, statement, hide); err != nil {
		tx.Rollback()

		return nil, err
	}

	return tx, nil
}

func show(ctx context.Context, tx *sql.Tx, statement string, hide []Hidden) error {
	published, err := publishedTables(ctx, tx)
	if err != nil {
		return err
	}
	read, err := check(ctx, tx, statement, published)
	if err != nil {
		return err
	}
	for _, one := range read {
		var columns []string
		for _, name := range one.columns {
			if !slices.ContainsFunc(hide, func(h Hidden) bool { return fold(h.Table) == fold(one.name) && fold(h.Column) == fold(name) }) {
				columns = append(columns, identifier(name))
			}
		}
		if len(columns) == 0 {
			return refuse("The table %q has no column for you to read.", one.name)
		}
		if _, err := tx.ExecContext(ctx, "CREATE TEMP VIEW "+identifier(one.name)+" AS SELECT "+strings.Join(columns, ", ")+
			" FROM "+Catalog+".main."+identifier(one.name)); err != nil {
			return err
		}
	}

	return nil
}

func (r *Reader) read(ctx context.Context, db database, statement string, params []any, limit int) (*Answer, error) {
	answer, size := &Answer{Rows: [][]any{}}, 0
	more, err := each(ctx, db, statement, params, limit, func(columns []Column) error {
		answer.Columns = columns

		return nil
	}, func(row []any) error {
		for _, cell := range row {
			if text, ok := cell.(string); ok {
				size += len(text)
			}
		}
		if size += 8 * len(row); size > r.bytes {
			return ErrTooLarge
		}
		answer.Rows = append(answer.Rows, row)

		return nil
	})
	if err != nil {
		return nil, err
	}
	answer.Truncated = more

	return answer, nil
}

func each(ctx context.Context, db database, statement string, params []any, limit int, begin func([]Column) error, give func([]any) error) (more bool, err error) {
	rows, err := db.QueryContext(ctx, statement, params...)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	types, err := rows.ColumnTypes()
	if err != nil {
		return false, err
	}
	columns := make([]Column, len(types))
	for i, one := range types {
		columns[i] = Column{one.Name(), one.DatabaseTypeName()}
	}
	if err := begin(columns); err != nil {
		return false, err
	}
	for count := 0; rows.Next(); count++ {
		if count == limit {
			return true, nil
		}
		row := make([]any, len(types))
		into := make([]any, len(types))
		for i := range row {
			into[i] = &row[i]
		}
		if err := rows.Scan(into...); err != nil {
			return false, err
		}
		for i := range row {
			row[i] = plain(row[i])
		}
		if err := give(row); err != nil {
			return false, err
		}
	}

	return false, rows.Err()
}

// publishedTables is read for each query, because a publication does not restart the reader.
// The views of a catalog are left out: they could read anything.
func publishedTables(ctx context.Context, db database) (tables, error) {
	rows, err := db.QueryContext(ctx, `SELECT c.table_name, c.column_name FROM duckdb_columns() c
		JOIN duckdb_tables() t USING (database_name, schema_name, table_name)
		WHERE database_name = $1 AND schema_name = 'main' ORDER BY c.column_index`, Catalog)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	published := tables{}
	for rows.Next() {
		var name, column string
		if err := rows.Scan(&name, &column); err != nil {
			return nil, err
		}
		one := published[fold(name)]
		if one == nil {
			one = &table{name: name}
			published[fold(name)] = one
		}
		one.columns = append(one.columns, column)
	}

	return published, rows.Err()
}

// hidden takes the places of the files out of a message of DuckDB.
func (r *Reader) hidden(message string) string { return r.away(message) }

func (o Options) away(folder string, c catalog) func(string) string {
	return func(message string) string {
		return strings.NewReplacer(folder, "", c.files, "").Replace(o.Store.hidden(message))
	}
}

func identifier(name string) string { return `"` + strings.ReplaceAll(name, `"`, `""`) + `"` }

func quoted(text string) string {
	return "'" + strings.ReplaceAll(text, "'", "''") + "'"
}
