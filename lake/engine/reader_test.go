package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/duckdb/duckdb-go/v2"
)

const limitOfATry = 300 * time.Millisecond

// The guard is not the only thing between a query and the disk: all of this fails without it.
func TestTheLocksHoldWithoutTheGuard(t *testing.T) {
	conn := open(t).raw(t)
	internal, other, secret := filepath.Join(world.root, "one/internal"), filepath.Join(world.root, "two/published"), filepath.Join(world.root, "secret.csv")
	for _, statement := range []string{
		"SELECT * FROM " + quoted(secret),
		"SELECT * FROM read_text('/etc/passwd')",
		"SELECT * FROM read_csv(" + quoted(world.folder+"/../../secret.csv") + ")",
		"SELECT * FROM read_parquet(" + quoted(internal+"/files/**/*.parquet") + ")",
		"SELECT * FROM read_parquet(" + quoted(other+"/files/**/*.parquet") + ")",
		"ATTACH " + quoted("ducklake:sqlite:"+internal+"/catalog.sqlite") + " AS x (READ_ONLY)",
		"ATTACH " + quoted(other+"/catalog.sqlite") + " AS x (TYPE sqlite)",
		"COPY (SELECT 1) TO " + quoted(world.root+"/leak.csv"),
		"SELECT * FROM read_csv('https://example.com/x.csv')", "INSTALL httpfs", "LOAD httpfs", "INSTALL x FROM community",
		"SET memory_limit = '8GB'", "SET enable_external_access = true", "SET allowed_directories = ['/']", "RESET lock_configuration", "SET extension_directory = '/tmp'",
		"DELETE FROM lake.orders", "INSERT INTO lake.orders SELECT * FROM lake.orders", "DROP TABLE lake.orders", "CREATE TABLE lake.main.x AS SELECT 1",
	} {
		if _, err := conn.ExecContext(t.Context(), statement); err == nil {
			t.Errorf("passed: %s", statement)
		}
	}
	if _, err := os.Stat(filepath.Join(world.root, "leak.csv")); err == nil {
		t.Error("it wrote a file")
	}
}

// And this is why the guard is there. If a version of DuckDB closes one of these, the README
// has to say so.
func TestWhatTheLocksLeaveOpen(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "published")
	if err := os.MkdirAll(filepath.Join(folder, "files"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeTo(folder, "CREATE TABLE orders AS SELECT range AS id FROM range(5)", "DELETE FROM orders WHERE id = 3"); err != nil {
		t.Fatal(err)
	}
	conn := open(t, func(o *Options) { o.Folder = folder }).raw(t)
	for what, statement := range map[string]string{
		"rows that were deleted": "SELECT id FROM lake.orders AT (VERSION => 1) WHERE id = 3",
		"the path of a file":     "SELECT filename FROM lake.orders LIMIT 1",
		"the catalog":            "SELECT path FROM __ducklake_metadata_lake.ducklake_data_file LIMIT 1",
		"the settings":           "SELECT current_setting('temp_directory')",
		"a new file":             "COPY (SELECT 1) TO " + quoted(folder+"/leak.csv"),
	} {
		var found any
		if err := conn.QueryRowContext(t.Context(), statement).Scan(&found); err != nil {
			t.Errorf("DuckDB closed %s: %v", what, err)
		}
	}
	if _, err := conn.ExecContext(t.Context(), "ATTACH "+quoted(folder+"/other.db")+" AS other"); err != nil {
		t.Errorf("DuckDB closed another database: %v", err)
	}
}

func TestAPublicationIsSeenWithoutRestarting(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "published")
	if err := os.MkdirAll(filepath.Join(folder, "files"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(statements ...string) {
		t.Helper()
		if err := writeTo(folder, statements...); err != nil {
			t.Fatal(err)
		}
	}
	write("CREATE TABLE first AS SELECT 1 AS n")
	reader := open(t, func(o *Options) { o.Folder = folder })
	rows := func(statement string) any {
		t.Helper()
		answer, err := reader.Query(t.Context(), statement, nil, 10)
		if err != nil {
			t.Fatal(err)
		}

		return answer.Rows[0][0]
	}
	if got := rows("SELECT count(*) FROM first"); got != int64(1) {
		t.Errorf("got %v", got)
	}
	write("CREATE TABLE second AS SELECT 2 AS n", "BEGIN", "DELETE FROM first", "INSERT INTO first SELECT range FROM range(5)", "COMMIT")
	if got := rows("SELECT count(*) FROM first, second"); got != int64(5) {
		t.Errorf("got %v", got)
	}
}

func TestAFolderOpensAfterItMoved(t *testing.T) {
	root := t.TempDir()
	before, after := filepath.Join(root, "before"), filepath.Join(root, "another", "after")
	for _, folder := range []string{filepath.Join(before, "files"), filepath.Dir(after)} {
		if err := os.MkdirAll(folder, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := writeTo(before, "CREATE TABLE moved AS SELECT range AS n FROM range(100)", "DELETE FROM moved WHERE n < 10"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(before, after); err != nil {
		t.Fatal(err)
	}
	count := func(want int64) {
		t.Helper()
		answer, err := open(t, func(o *Options) { o.Folder = after }).Query(t.Context(), "SELECT count(*) FROM moved", nil, 1)
		if err != nil || answer.Rows[0][0] != want {
			t.Errorf("got %v, %v", answer, err)
		}
	}
	count(90)
	if err := writeTo(after, "INSERT INTO moved VALUES (1)"); err != nil {
		t.Fatal(err)
	}
	count(91)
	if _, err := os.Stat(before); err == nil {
		t.Error("the new rows went to the old place")
	}
}

func TestLimits(t *testing.T) {
	reader := open(t, func(o *Options) { o.Queries, o.Wait, o.Bytes = 1, 50*time.Millisecond, 1<<20 })
	query := func(ctx context.Context, statement string, params ...any) (*Answer, error) {
		return reader.Query(ctx, statement, params, 100)
	}

	answer, err := query(t.Context(), "SELECT id, total FROM orders WHERE id >= $1 ORDER BY id", int64(10))
	if err != nil || len(answer.Rows) != 100 || !answer.Truncated || answer.Rows[0][0] != int64(10) || answer.Columns[1].Name != "total" {
		t.Errorf("got %v, %v", answer, err)
	}
	if _, err := query(t.Context(), "SELECT lpad('x', 100000, 'x') FROM orders"); !errors.Is(err, ErrTooLarge) {
		t.Errorf("a large answer gave %v", err)
	}
	var failed *duckdb.Error
	if _, err := query(t.Context(), "SELECT list(a.id ORDER BY b.id) FROM orders a, orders b"); !errors.As(err, &failed) || failed.Type != duckdb.ErrorTypeOutOfMemory {
		t.Errorf("a query without enough memory gave %v", err)
	}

	const endless = "SELECT count(*) FROM range(1000000000000) WHERE md5(range::VARCHAR) = 'x'"
	ctx, cancel := context.WithTimeout(t.Context(), limitOfATry)
	defer cancel()
	started := time.Now()
	var both sync.WaitGroup
	both.Go(func() {
		if _, err := query(ctx, endless); err == nil {
			t.Error("the endless query ended")
		}
	})
	time.Sleep(50 * time.Millisecond)
	if _, err := query(t.Context(), "SELECT 1"); !errors.Is(err, ErrBusy) {
		t.Errorf("a second query gave %v", err)
	}
	both.Wait()
	if took := time.Since(started); took > 5*limitOfATry {
		t.Errorf("it stopped after %v", took)
	}
	if _, err := query(t.Context(), "SELECT 1"); err != nil {
		t.Errorf("after all that: %v", err)
	}
}

func TestAMessageDoesNotSayWhereTheFilesAre(t *testing.T) {
	reader := open(t)
	if got := reader.hidden("Cannot open " + world.folder + "/files/x.parquet"); strings.Contains(got, world.root) {
		t.Errorf("got %s", got)
	}
}
