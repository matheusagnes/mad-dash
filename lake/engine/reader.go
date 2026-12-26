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
	run := func(conn *sql.Conn, statements ...string) error {
		for _, statement := range statements {
			if _, err := conn.ExecContext(ctx, statement); err != nil {
				return fmt.Errorf("%s: %w", statement, err)
			}
		}

		return nil
	}
	if err := run(first,
		"SET extension_directory = "+quoted(o.Extensions),
		"SET autoinstall_known_extensions = false",
		"SET autoload_known_extensions = false",
		"SET allow_community_extensions = false",
		"SET threads = 2",
		"SET memory_limit = "+quoted(o.Memory),
		"SET temp_directory = "+quoted(o.Temporary),
		"SET max_temp_directory_size = "+quoted(o.Disk),
		"LOAD sqlite",
		"LOAD ducklake",
		// The catalog keeps the whole path of where it was made, and the folder may have moved.
		"ATTACH "+quoted("ducklake:sqlite:"+filepath.Join(o.Folder, "catalog.sqlite"))+" AS "+Catalog+
			" (READ_ONLY, DATA_PATH "+quoted(filepath.Join(o.Folder, "files")+"/")+", OVERRIDE_DATA_PATH true)",
		// The list of folders cannot change after the access is closed.
		"SET allowed_directories = ["+quoted(o.Folder+"/")+"]",
		"SET enable_external_access = false",
		"USE "+Catalog,
	); err != nil {
		return err
	}
	for range o.Queries - 1 {
		conn, err := r.db.Conn(ctx)
		if err != nil {
			return err
		}
		r.add(conn)
		if err := run(conn, "USE "+Catalog); err != nil {
			return err
		}
	}

	return run(first, "SET lock_configuration = true")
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
	published, err := publishedTables(ctx, conn)
	if err != nil {
		return nil, err
	}
	if err := check(ctx, conn, statement, published); err != nil {
		return nil, err
	}

	return r.read(ctx, conn, statement, params, limit)
}

func (r *Reader) read(ctx context.Context, conn *sql.Conn, statement string, params []any, limit int) (*Answer, error) {
	rows, err := conn.QueryContext(ctx, statement, params...)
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
func publishedTables(ctx context.Context, conn *sql.Conn) (tables, error) {
	rows, err := conn.QueryContext(ctx, `SELECT c.table_name, c.column_name FROM duckdb_columns() c
		JOIN duckdb_tables() t USING (database_name, schema_name, table_name)
		WHERE database_name = $1 AND schema_name = 'main'`, Catalog)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	published := tables{}
	for rows.Next() {
		var table, column string
		if err := rows.Scan(&table, &column); err != nil {
			return nil, err
		}
		published[fold(table)] = append(published[fold(table)], fold(column))
	}

	return published, rows.Err()
}

// hidden takes the folder out of a message of DuckDB.
func (r *Reader) hidden(message string) string {
	return strings.ReplaceAll(message, r.folder, "")
}

func quoted(text string) string {
	return "'" + strings.ReplaceAll(text, "'", "''") + "'"
}
