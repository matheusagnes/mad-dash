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
	const aKey = "CREATE SECRET another (TYPE s3, KEY_ID 'x', SECRET 'y')"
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
		"SELECT * FROM read_csv('https://example.com/x.csv')", "INSTALL httpfs", "LOAD httpfs", aKey, "INSTALL x FROM community",
		"SET memory_limit = '8GB'", "SET enable_external_access = true", "SET allowed_directories = ['/']", "RESET lock_configuration", "SET extension_directory = '/tmp'",
		"DELETE FROM lake.orders", "INSERT INTO lake.orders SELECT * FROM lake.orders", "DROP TABLE lake.orders", "CREATE TABLE lake.main.x AS SELECT 1",
	} {
		if (statement == "LOAD httpfs" || statement == aKey) && ofTests != nil {
			continue // it is there already, and only for the store
		}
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
	folder := folderWith(t, "CREATE TABLE orders AS SELECT range AS id FROM range(5)", "DELETE FROM orders WHERE id = 3")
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
	folder := folderWith(t, "CREATE TABLE first AS SELECT 1 AS n")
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
	if err := writeTo(folder, "CREATE TABLE second AS SELECT 2 AS n", "BEGIN", "DELETE FROM first", "INSERT INTO first SELECT range FROM range(5)", "COMMIT"); err != nil {
		t.Fatal(err)
	}
	if got := rows("SELECT count(*) FROM first, second"); got != int64(5) {
		t.Errorf("got %v", got)
	}
}

// folderWith makes a folder of published tables for one test.
func folderWith(t *testing.T, statements ...string) string {
	t.Helper()
	folder := filepath.Join(t.TempDir(), "published")
	if err := os.MkdirAll(filepath.Join(folder, "files"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeTo(folder, statements...); err != nil {
		t.Fatal(err)
	}

	return folder
}

func TestQueriesAtTheSameTimeHaveTheirOwnViews(t *testing.T) {
	reader := open(t)
	var all sync.WaitGroup
	for i := range 40 {
		all.Go(func() {
			statement, want := "SELECT count(*) FROM orders", int64(4999)
			if i%2 == 0 {
				statement, want = "WITH orders AS (SELECT * FROM customers) SELECT count(*) FROM orders", 8
			}
			if answer, err := reader.Query(t.Context(), statement, nil, 1); err != nil || answer.Rows[0][0] != want {
				t.Errorf("%s gave %v, %v", statement, answer, err)
			}
		})
	}
	all.Wait()
}

func TestAPublicationInTheMiddleOfAQueryIsNotSeen(t *testing.T) {
	folder := folderWith(t, "CREATE TABLE orders AS SELECT range AS id, 'old' AS gone FROM range(1000)")
	reader := open(t, func(o *Options) { o.Folder, o.Queries = folder, 2 })
	conn := reader.raw(t)
	const statement = "SELECT count(*) AS n, max(gone) AS gone FROM orders"
	tx, err := ready(t.Context(), conn, statement, nil)
	if err != nil {
		t.Fatal(err)
	}
	// It is published while the other one has its views, and has not read them yet.
	if err := writeTo(folder, "BEGIN", "ALTER TABLE orders DROP COLUMN gone", "ALTER TABLE orders ADD COLUMN fresh INTEGER", "DELETE FROM orders WHERE id < 400", "COMMIT"); err != nil {
		t.Fatal(err)
	}
	answer, err := reader.read(t.Context(), tx, statement, nil, 1)
	if err != nil || answer.Rows[0][0] != int64(1000) || answer.Rows[0][1] != "old" {
		t.Errorf("the one that had begun got %v, %v", answer, err)
	}
	tx.Rollback()
	answer, err = reader.Query(t.Context(), "SELECT * FROM orders ORDER BY id", nil, 1)
	if err != nil || len(answer.Columns) != 2 || answer.Columns[1].Name != "fresh" || answer.Rows[0][0] != int64(400) {
		t.Errorf("the next one got %v, %v", answer, err)
	}
}

func TestAConnectionComesBackClean(t *testing.T) {
	reader := open(t, func(o *Options) { o.Queries = 1 })
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	soon, stop := context.WithTimeout(t.Context(), limitOfATry)
	defer stop()
	for _, c := range []struct {
		ctx       context.Context
		statement string
	}{
		{t.Context(), "SELECT nothing FROM orders"},
		{t.Context(), "SELECT CAST(state AS INTEGER) FROM orders"},
		{t.Context(), "SELECT * FROM read_text('/etc/passwd')"},
		{cancelled, "SELECT count(*) FROM orders"},
		{soon, "SELECT count(*) FROM orders, range(1000000000000) WHERE md5(range::VARCHAR) = note"},
	} {
		if answer, err := reader.Query(c.ctx, c.statement, nil, 1); err == nil {
			t.Errorf("%s gave %v", c.statement, answer.Rows)
		}
		if answer, err := reader.Query(t.Context(), "SELECT count(*) FROM orders", nil, 1); err != nil || answer.Rows[0][0] != int64(4999) {
			t.Fatalf("after %s: %v, %v", c.statement, answer, err)
		}
	}
	var views int
	if err := reader.raw(t).QueryRowContext(t.Context(), "SELECT count(*) FROM duckdb_views() WHERE database_name = 'temp' AND NOT internal").Scan(&views); err != nil || views != 0 {
		t.Errorf("%d views were left (%v)", views, err)
	}
}

func TestNamesAreReadAsTheyWereWritten(t *testing.T) {
	folder := folderWith(t, `CREATE TABLE "Order ""lines""" ("Id" INTEGER, "with space" VARCHAR, "a ""quoted"" one" VARCHAR, "select" VARCHAR, "Preço" DECIMAL(10, 2))`,
		`INSERT INTO "Order ""lines""" VALUES (1, 'a', 'b', 'c', 9.9)`)
	reader := open(t, func(o *Options) { o.Folder = folder })
	for _, statement := range []string{
		`SELECT * FROM "Order ""lines"""`,
		`SELECT "Id", "with space", "a ""quoted"" one", "select", "Preço" FROM "order ""LINES""" WHERE "select" = 'c'`,
	} {
		answer, err := reader.Query(t.Context(), statement, nil, 10)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, column := range answer.Columns {
			names = append(names, column.Name)
		}
		if got := strings.Join(names, "|"); got != `Id|with space|a "quoted" one|select|Preço` || len(answer.Rows) != 1 {
			t.Errorf("%s gave %s, %v", statement, got, answer.Rows)
		}
	}
}

func TestAFolderOpensAfterItMoved(t *testing.T) {
	if ofTests != nil {
		t.Skip("in a store the files have the name of the lake")
	}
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
