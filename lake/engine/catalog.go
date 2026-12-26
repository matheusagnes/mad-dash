package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/duckdb/duckdb-go/v2"
	_ "modernc.org/sqlite"
)

const (
	catalogFile = "catalog.sqlite"
	movingFile  = "moving.sqlite" // of a move that did not finish
	leftFile    = "left.sqlite"   // of before a move, until its files are deleted
	// storedFile is beside the published tables, and has how many bytes are in the store.
	storedFile = "stored"
)

// catalog is the file that knows the tables of a lake. It says itself where the files of them are:
// choosing a store does not change the lakes that are on the disk until each one is moved.
type catalog struct {
	path  string
	files string // a folder, or a place in the store. It ends with a slash
	made  bool   // or it is about to be
}

func (c catalog) remote() bool { return strings.HasPrefix(c.files, remote) }

// attach opens it with a name. It keeps the whole path of where it was made, and the folder may
// have moved.
func (c catalog) attach(name, options string) string {
	return "ATTACH " + quoted("ducklake:sqlite:"+c.path) + " AS " + name + " (DATA_PATH " + quoted(c.files) + ", OVERRIDE_DATA_PATH true, " + options + ")"
}

// catalog reads one of a folder of published tables, before DuckDB is closed.
func (o Options) catalog(ctx context.Context, conn *sql.Conn, folder, name string) (catalog, error) {
	c := catalog{path: filepath.Join(folder, name), files: filepath.Join(folder, "files") + "/"}
	written, err := whereOf(ctx, conn, c.path)
	if err != nil {
		return c, err
	}
	c.made = written != ""
	if c.made && !strings.HasPrefix(written, remote) || !c.made && o.Store == nil {
		return c, nil
	}
	if o.Store == nil {
		return c, errors.New("the files of this lake are in a store, and MD_LAKE_S3_BUCKET does not say which")
	}
	c.files = o.Store.files(filepath.Base(filepath.Dir(folder)))
	if c.made && strings.TrimSuffix(written, "/")+"/" != c.files {
		return c, errors.New("the files of this lake are in another bucket or prefix than the ones of MD_LAKE_S3_BUCKET and MD_LAKE_S3_PREFIX")
	}

	return c, nil
}

// whereOf is where a catalog says that its files are, and empty when it does not know any yet. It is
// not asked to another SQLite: in the same process, closing one takes away the locks of the other.
func whereOf(ctx context.Context, conn *sql.Conn, path string) (files string, err error) {
	if _, err := os.Stat(path); err != nil {
		return "", ignoreMissing(err)
	}
	if err := run(ctx, conn, "ATTACH "+quoted(path)+" AS catalog (TYPE sqlite, READ_ONLY)"); err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, run(ctx, conn, "DETACH catalog")) }()
	ready, err := count(ctx, conn, "SELECT count(*) FROM duckdb_tables() WHERE database_name = 'catalog' AND table_name = 'ducklake_metadata'")
	if err != nil || ready == 0 {
		return "", err
	}
	err = conn.QueryRowContext(ctx, place+"catalog.ducklake_metadata"+ofPlace).Scan(&files)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}

	return files, err
}

const (
	place   = "SELECT value FROM "
	ofPlace = " WHERE key = 'data_path'"
)

// plainly opens a catalog without DuckDB.
func plainly(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(30000)")
	if err == nil {
		db.SetMaxOpenConns(1)
	}

	return db, err
}

// settle runs statements of SQLite in a catalog, and leaves nothing of it in its log.
func settle(ctx context.Context, path string, statements ...string) error {
	db, err := plainly(path)
	if err != nil {
		return err
	}
	defer db.Close()
	for _, statement := range append(statements, "PRAGMA wal_checkpoint(TRUNCATE)") {
		var busy, pages, moved int
		if err := db.QueryRowContext(ctx, statement).Scan(&busy, &pages, &moved); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%s: %w", statement, err)
		}
		if busy != 0 {
			return ErrBusy
		}
	}

	return db.Close()
}

// session is DuckDB, and the only connection to it.
type session struct {
	db   *sql.DB
	conn *sql.Conn
}

func (s *session) Close() error {
	if s == nil {
		return nil
	}

	return errors.Join(s.conn.Close(), s.db.Close())
}

// begin opens DuckDB with its limits, and still with the disk and the network.
func begin(ctx context.Context, o Options) (*session, error) {
	connector, err := duckdb.NewConnector("", nil)
	if err != nil {
		return nil, err
	}
	s := &session{db: sql.OpenDB(connector)}
	if s.conn, err = s.db.Conn(ctx); err != nil {
		return nil, errors.Join(err, s.db.Close())
	}
	if err := run(ctx, s.conn, limits(o)...); err != nil {
		return nil, errors.Join(err, s.Close())
	}

	return s, nil
}

// open leaves it with the catalogs, by the names of the map, and with nothing else.
func (s *session) open(ctx context.Context, o Options, folder string, catalogs map[string]catalog) error {
	names := slices.Sorted(maps.Keys(catalogs))
	places := []string{folder + "/"}
	for _, name := range names {
		if catalogs[name].remote() {
			places = append(places, catalogs[name].files)
		}
	}
	if err := o.trust(ctx, s.conn, places[1:]); err != nil {
		return err
	}
	for _, name := range names {
		c, options := catalogs[name], "DATA_INLINING_ROW_LIMIT 0"
		if c.remote() {
			// The key of each file is in the catalog, which stays here.
			options += ", ENCRYPTED"
		}
		if err := run(ctx, s.conn,
			// Without the log of SQLite, nobody can write while a query reads.
			"ATTACH "+quoted(c.path)+" AS catalog (TYPE sqlite, JOURNAL_MODE 'WAL')",
			"CREATE TABLE IF NOT EXISTS catalog.mad_dash (format INTEGER)",
			"DETACH catalog",
			c.attach(name, options),
		); err != nil {
			return err
		}
	}
	statements := []string{only(places), "SET enable_external_access = false", "SET lock_configuration = true"}
	for _, name := range names {
		// A third of the disk, and about as fast to read.
		statements = append(statements, "CALL "+name+".set_option('parquet_compression', 'zstd')")
	}

	return run(ctx, s.conn, statements...)
}

// trust gives DuckDB the key of the store, for the places of a lake that are there.
func (o Options) trust(ctx context.Context, conn *sql.Conn, stored []string) error {
	if len(stored) == 0 {
		return nil
	}
	if err := run(ctx, conn, o.Store.settings()...); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, o.Store.secret(stored[0])); err != nil {
		// DuckDB repeats a part of the statement.
		kind := "unknown"
		if failed, ok := errors.AsType[*duckdb.Error](err); ok {
			kind = fmt.Sprint(failed.Type)
		}

		return fmt.Errorf("DuckDB did not take the key of the store (error of type %s)", kind)
	}

	return nil
}

// only is the setting with the places that DuckDB may open. They cannot change after the access
// is closed.
func only(places []string) string {
	list := make([]string, len(places))
	for i, place := range places {
		list[i] = quoted(place)
	}

	return "SET allowed_directories = [" + strings.Join(list, ", ") + "]"
}

// note leaves how much of a lake is in the store, for whoever counts what an organization has. There
// is no such file when nothing ever was. The tables of the catalog are in schema.
func (l Lake) note(ctx context.Context, db database, schema string, stored bool) error {
	if !stored {
		for _, name := range []string{leftFile, movingFile} {
			if _, err := os.Stat(filepath.Join(l.Published(), name)); err == nil {
				return l.write(0)
			}
		}

		return ignoreMissing(os.Remove(filepath.Join(l.Folder, storedFile)))
	}
	var bytes int64
	if err := db.QueryRowContext(ctx, "SELECT CAST(coalesce(sum(size), 0) AS BIGINT) FROM (SELECT file_size_bytes AS size FROM "+schema+
		"ducklake_data_file UNION ALL SELECT file_size_bytes FROM "+schema+"ducklake_delete_file) AS files").Scan(&bytes); err != nil {
		return err
	}

	return l.write(bytes)
}

func (l Lake) write(bytes int64) error {
	path := filepath.Join(l.Folder, storedFile)
	if err := os.WriteFile(path+".new", []byte(strconv.FormatInt(bytes, 10)), 0o640); err != nil {
		return err
	}

	return os.Rename(path+".new", path)
}

func ignoreMissing(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}

	return err
}
