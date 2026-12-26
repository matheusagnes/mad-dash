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
	"path/filepath"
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
}

type Reader struct {
	db    *sql.DB
	conns chan *sql.Conn
	open  int
	wait  time.Duration
	bytes int
	// folder is not shown to anybody.
	folder string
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
		wait: o.Wait, bytes: o.Bytes, folder: o.Folder,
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
	if err := run(ctx, first, append(limits(o),
		attach(o.Folder, "READ_ONLY"),
		// The list of folders cannot change after the access is closed.
		"SET allowed_directories = ["+quoted(o.Folder+"/")+"]",
		"SET enable_external_access = false",
	)...); err != nil {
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
		"LOAD sqlite",
		"LOAD ducklake",
	}
}

// attach opens the catalog of a folder. It keeps the whole path of where it was made, and the
// folder may have moved.
func attach(folder, options string) string {
	return "ATTACH " + quoted("ducklake:sqlite:"+filepath.Join(folder, "catalog.sqlite")) + " AS " + Catalog +
		" (DATA_PATH " + quoted(filepath.Join(folder, "files")+"/") + ", OVERRIDE_DATA_PATH true, " + options + ")"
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
func (r *Reader) Query(ctx context.Context, statement string, params []any, limit int) (*Answer, error) {
	var conn *sql.Conn
	select {
	case conn = <-r.conns:
		defer func() { r.conns <- conn }()
	case <-time.After(r.wait):
		return nil, ErrBusy
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	tx, err := ready(ctx, conn, statement)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	return r.read(ctx, tx, statement, params, limit)
}

// ready checks a statement, and begins a transaction where each table that it reads is a view
// with only the columns that were published. DuckDB adds others to a table, like the path of
// the file of each row, and gives them to whoever writes their names, to a USING, to a NATURAL
// JOIN and to a PIVOT. A view has none of them. Undoing the transaction undoes the views.
func ready(ctx context.Context, conn *sql.Conn, statement string) (*sql.Tx, error) {
	// With a context that ends, database/sql would undo it by itself, maybe after somebody else
	// has the connection.
	tx, err := conn.BeginTx(context.WithoutCancel(ctx), nil)
	if err != nil {
		return nil, err
	}
	if err := show(ctx, tx, statement); err != nil {
		tx.Rollback()

		return nil, err
	}

	return tx, nil
}

func show(ctx context.Context, tx *sql.Tx, statement string) error {
	published, err := publishedTables(ctx, tx)
	if err != nil {
		return err
	}
	read, err := check(ctx, tx, statement, published)
	if err != nil {
		return err
	}
	for _, one := range read {
		columns := make([]string, len(one.columns))
		for i, name := range one.columns {
			columns[i] = identifier(name)
		}
		if _, err := tx.ExecContext(ctx, "CREATE TEMP VIEW "+identifier(one.name)+" AS SELECT "+strings.Join(columns, ", ")+
			" FROM "+Catalog+".main."+identifier(one.name)); err != nil {
			return err
		}
	}

	return nil
}

func (r *Reader) read(ctx context.Context, db database, statement string, params []any, limit int) (*Answer, error) {
	rows, err := db.QueryContext(ctx, statement, params...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	types, err := rows.ColumnTypes()
	if err != nil {
		return nil, err
	}
	answer := &Answer{Columns: make([]Column, len(types)), Rows: [][]any{}}
	for i, one := range types {
		answer.Columns[i] = Column{one.Name(), one.DatabaseTypeName()}
	}
	size := 0
	for rows.Next() {
		if len(answer.Rows) == limit {
			answer.Truncated = true

			return answer, nil
		}
		row := make([]any, len(types))
		into := make([]any, len(types))
		for i := range row {
			into[i] = &row[i]
		}
		if err := rows.Scan(into...); err != nil {
			return nil, err
		}
		for i := range row {
			row[i] = plain(row[i])
			if text, ok := row[i].(string); ok {
				size += len(text)
			}
		}
		if size += 8 * len(row); size > r.bytes {
			return nil, ErrTooLarge
		}
		answer.Rows = append(answer.Rows, row)
	}

	return answer, rows.Err()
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

// hidden takes the folder out of a message of DuckDB.
func (r *Reader) hidden(message string) string {
	return strings.ReplaceAll(message, r.folder, "")
}

func identifier(name string) string { return `"` + strings.ReplaceAll(name, `"`, `""`) + `"` }

func quoted(text string) string {
	return "'" + strings.ReplaceAll(text, "'", "''") + "'"
}
