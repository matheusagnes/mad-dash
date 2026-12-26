package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Where the files of a lake may be moved to.
const (
	Disk    = "disk"
	InStore = "store"
)

// Moved is what was copied to the other place.
type Moved struct {
	Moved  bool  `json:"moved"` // or it was there already
	Tables int   `json:"tables"`
	Rows   int64 `json:"rows"`
}

// Move copies the tables as they are now, without the versions from before, to a new catalog with
// its files in the other place, and reads them back. The lake is still the old one until Switch:
// a process that dies here changed nothing, and the next one begins again. The writer can do
// nothing else after it.
func (w *Writer) Move(ctx context.Context, to string) (*Moved, error) {
	target := catalog{path: filepath.Join(w.lake.Published(), movingFile), files: filepath.Join(w.lake.Published(), "files") + "/"}
	switch {
	case to == InStore && w.options.Store == nil:
		return nil, refuse("There is no store to move to: MD_LAKE_S3_BUCKET is empty.")
	case to == InStore:
		target.files = w.options.Store.files(filepath.Base(w.lake.Folder))
	case to != Disk:
		return nil, refuse("There is no place called %q.", to)
	}
	if target.files == w.catalog.files {
		return &Moved{}, nil
	}
	if _, err := w.Lost(ctx); err != nil {
		return nil, err
	}
	if err := errors.Join(w.leave(ctx), w.rest()); err != nil {
		return nil, err
	}
	if target.remote() {
		if err := w.lake.write(0); err != nil {
			return nil, err
		}
	} else if err := os.MkdirAll(target.files, 0o750); err != nil {
		return nil, err
	}
	var err error
	if w.session, err = begin(ctx, w.options); err != nil {
		return nil, err
	}
	if err := w.session.open(ctx, w.options, w.lake.Folder, map[string]catalog{Catalog: w.catalog, "moved": target}); err != nil {
		return nil, err
	}
	// They would be deleted as files of nobody, and they may be the ones of another installation.
	strange, err := count(ctx, w.conn, "SELECT count(*) FROM glob("+quoted(target.files+"**")+")")
	if err != nil {
		return nil, err
	}
	if strange > 0 {
		return nil, refuse("There are %d files in the other place already, and they are not of this lake.", strange)
	}

	tables, err := w.every(ctx)
	if err != nil {
		return nil, err
	}
	if err := w.run(ctx, "CREATE SCHEMA moved.mad"); err != nil {
		return nil, err
	}
	done := &Moved{Moved: true}
	for _, table := range tables {
		if err := w.run(ctx, "CREATE TABLE moved."+table.full()+" AS SELECT * FROM lake."+table.full()); err != nil {
			return nil, err
		}
		had, rows, err := w.sum(ctx, "lake."+table.full())
		if err != nil {
			return nil, err
		}
		has, _, err := w.sum(ctx, "moved."+table.full())
		if err != nil {
			return nil, err
		}
		if had != has {
			return nil, errors.New("a table is not the same after it was copied")
		}
		if table.schema == "main" {
			done.Tables, done.Rows = done.Tables+1, done.Rows+rows
		}
	}

	return done, w.rest()
}

type tableName struct{ schema, table string }

func (n tableName) full() string { return identifier(n.schema) + "." + identifier(n.table) }

// every table of the lake, and the ones beside the published ones.
func (w *session) every(ctx context.Context) ([]tableName, error) {
	rows, err := w.conn.QueryContext(ctx, "SELECT schema_name, table_name FROM duckdb_tables() WHERE database_name = 'lake' ORDER BY ALL")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tables []tableName
	for rows.Next() {
		var one tableName
		if err := rows.Scan(&one.schema, &one.table); err != nil {
			return nil, err
		}
		tables = append(tables, one)
	}

	return tables, rows.Err()
}

// sum is the same for two tables with the same rows, in any order.
func (w *session) sum(ctx context.Context, table string) (sum string, rows int64, err error) {
	err = w.conn.QueryRowContext(ctx, `SELECT concat(count(*), ' ', sum(hash(" row"))), count(*) FROM `+table+` AS " row"`).Scan(&sum, &rows)

	return sum, rows, err
}

// Switch puts the catalog that Move made in the place of the other one. Nobody may be reading the
// lake: SQLite would mix the logs of the two.
func (l Lake) Switch(ctx context.Context) error {
	lock, err := l.lock(ctx)
	if err != nil {
		return err
	}
	defer lock.Close()
	at := func(name string) string { return filepath.Join(l.Published(), name) }
	for _, name := range []string{catalogFile, movingFile} {
		if err := settle(ctx, at(name)); err != nil {
			return err
		}
		if _, err := os.Stat(at(name) + "-wal"); err == nil {
			return ErrBusy // somebody still has it open
		}
	}
	// The name of the lake always has one of the two, whole.
	if err := os.Link(at(catalogFile), at(leftFile)); err != nil {
		return err
	}
	if err := os.Rename(at(movingFile), at(catalogFile)); err != nil {
		return err
	}
	folder, err := os.Open(l.Published())
	if err != nil {
		return err
	}

	if err := errors.Join(folder.Sync(), folder.Close()); err != nil {
		return err
	}
	db, err := plainly(at(catalogFile))
	if err != nil {
		return err
	}
	defer db.Close()
	var files string
	if err := db.QueryRowContext(ctx, place+"ducklake_metadata"+ofPlace).Scan(&files); err != nil {
		return err
	}

	return l.note(ctx, db, "", strings.HasPrefix(files, remote))
}

// leave deletes what a move left behind: the files of the place where the lake was, or the ones of
// a copy that did not finish.
func (w *Writer) leave(ctx context.Context) error {
	for _, name := range []string{leftFile, movingFile} {
		path := filepath.Join(w.lake.Published(), name)
		other, err := os.Stat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		mine, err := os.Stat(w.catalog.path)
		if err != nil {
			return err
		}
		// A process that died in Switch may have left another name of the same file.
		if !os.SameFile(mine, other) {
			if err := w.wipe(ctx, name); err != nil {
				return err
			}
		}
		for _, end := range []string{"-wal", "-shm", ""} {
			if err := ignoreMissing(os.Remove(path + end)); err != nil {
				return err
			}
		}
	}

	return nil
}

func (w *Writer) wipe(ctx context.Context, name string) error {
	s, err := begin(ctx, w.options)
	if err != nil {
		return err
	}
	defer s.Close()
	old, err := w.options.catalog(ctx, s.conn, w.lake.Published(), name)
	if err != nil {
		return err
	}
	// In a folder that came from a backup, it may be of the same place.
	if !old.made || old.files == w.catalog.files {
		return nil
	}
	if !old.remote() {
		return os.RemoveAll(old.files)
	}
	if err := s.open(ctx, w.options, w.lake.Folder, map[string]catalog{Catalog: old}); err != nil {
		return err
	}

	return s.empty(ctx)
}

// Empty deletes every file, for a lake whose folder is going to be deleted.
func (w *Writer) Empty(ctx context.Context) error {
	return errors.Join(w.leave(ctx), w.empty(ctx))
}

func (w *session) empty(ctx context.Context) error {
	tables, err := w.every(ctx)
	if err != nil {
		return err
	}
	for _, table := range tables {
		if err := run(ctx, w.conn, "DROP TABLE lake."+table.full()); err != nil {
			return err
		}
	}

	return run(ctx, w.conn, append([]string{"CALL ducklake_expire_snapshots('lake', older_than => now())"}, sweep...)...)
}
