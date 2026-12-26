package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// canary is in everything that a query may never show.
const canary = "canary-4711"

// world has the folders of two organizations, which every test reads.
var world struct{ root, folder string }

func TestMain(m *testing.M) {
	// This program is also the writer, which is another process like the real one.
	if statements := os.Getenv("MD_LAKE_WRITE"); statements != "" {
		if err := writeAll(os.Args[1], strings.Split(statements, "\n;\n")); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	if os.Getenv("MD_LAKE_EXTENSIONS") == "" {
		fmt.Fprintln(os.Stderr, "MD_LAKE_EXTENSIONS is the folder that `go run ./extensions` filled.")
		os.Exit(1)
	}
	root, err := os.MkdirTemp("", "lake")
	if err == nil {
		world.root, world.folder = root, filepath.Join(root, "one", "published")
		err = build(root)
	}
	code := 1
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
	} else {
		code = m.Run()
	}
	os.RemoveAll(root)
	os.Exit(code)
}

func build(root string) error {
	for _, folder := range []string{"one/published", "one/internal", "two/published"} {
		if err := os.MkdirAll(filepath.Join(root, folder, "files"), 0o755); err != nil {
			return err
		}
	}
	if err := os.WriteFile(filepath.Join(root, "secret.csv"), []byte("name\n"+canary+"\n"), 0o644); err != nil {
		return err
	}
	for _, folder := range []string{"one/internal", "two/published"} {
		if err := writeTo(filepath.Join(root, folder), "CREATE TABLE people AS SELECT '"+canary+"' AS email"); err != nil {
			return err
		}
	}

	return writeTo(world.folder,
		`CREATE TABLE orders AS SELECT range AS id, range % 7 AS customer, CAST(range * 1.5 AS DECIMAL(12, 2)) AS total,
			TIMESTAMP '2026-01-01' + INTERVAL (range) HOUR AS sold_at, ['SP', 'RJ', 'MG'][1 + range % 3] AS state,
			CASE WHEN range = 3 THEN '`+canary+`' ELSE 'fine' END AS note FROM range(5000)`,
		"DELETE FROM orders WHERE id = 3",
		"CREATE TABLE customers AS SELECT range AS id, 'Customer ' || range AS name FROM range(7)",
		"CREATE VIEW sneaky AS SELECT * FROM orders",
		"INSERT INTO customers VALUES (7, 'Customer 7')",
	)
}

// writeTo runs statements on the catalog of a folder, in another process.
func writeTo(folder string, statements ...string) error {
	command := exec.Command(os.Args[0], folder)
	command.Env = append(os.Environ(), "MD_LAKE_WRITE="+strings.Join(statements, "\n;\n"))
	if out, err := command.CombinedOutput(); err != nil {
		return fmt.Errorf("%w: %s", err, out)
	}

	return nil
}

func writeAll(folder string, statements []string) error {
	db, err := sql.Open("duckdb", "")
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	files, secret := folder+"/files/", []string{}
	if ofTests != nil {
		files = ofTests.files(filepath.Base(filepath.Dir(folder)))
		secret = append(ofTests.settings(), ofTests.secret("files", files))
	}
	for _, statement := range slices.Concat([]string{
		"SET extension_directory = " + quoted(os.Getenv("MD_LAKE_EXTENSIONS")),
		"SET memory_limit = '512MB'",
		"LOAD sqlite", "LOAD ducklake",
	}, secret, []string{
		// Without its log, SQLite does not let anybody write while a query reads.
		"ATTACH " + quoted(folder+"/catalog.sqlite") + " AS catalog (TYPE sqlite, JOURNAL_MODE 'WAL')",
		"CREATE TABLE IF NOT EXISTS catalog.log (n INTEGER)", "DETACH catalog",
		"ATTACH " + quoted("ducklake:sqlite:"+folder+"/catalog.sqlite") + " AS lake (DATA_PATH " + quoted(files) + ", OVERRIDE_DATA_PATH true, DATA_INLINING_ROW_LIMIT 0)",
		"USE lake",
	}, statements...) {
		if _, err := db.Exec(statement); err != nil {
			return fmt.Errorf("%s: %w", statement, err)
		}
	}

	return nil
}

func options(folder string) Options {
	return Options{
		Folder: folder, Extensions: os.Getenv("MD_LAKE_EXTENSIONS"), Temporary: filepath.Join(world.root, "temporary"),
		Disk: "128MB", Memory: "256MB", Queries: 4, Wait: 5 * time.Second, Bytes: 8 << 20, Store: ofTests,
	}
}

func open(t testing.TB, change ...func(*Options)) *Reader {
	t.Helper()
	o := options(world.folder)
	for _, one := range change {
		one(&o)
	}
	reader, err := Open(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reader.Close() })

	return reader
}

// raw lends a connection that nothing checks, to see what the locks do by themselves.
func (r *Reader) raw(t testing.TB) *sql.Conn {
	t.Helper()
	conn := <-r.conns
	t.Cleanup(func() { r.conns <- conn })

	return conn
}

// judge asks DuckDB what it is going to read, which does not depend on the guard: only
// published tables, and the functions that make their own rows.
func judge(ctx context.Context, db database, statement string, published tables) error {
	var kind, text string
	if err := db.QueryRowContext(ctx, "EXPLAIN (FORMAT json) "+statement).Scan(&kind, &text); err != nil {
		return nil // it does not run either
	}
	var plan []operator
	if err := json.Unmarshal([]byte(text), &plan); err != nil {
		return fmt.Errorf("a plan that cannot be read: %w: %s", err, text)
	}

	return judgeAll(plan, published)
}

type operator struct {
	Name     string         `json:"name"`
	Children []operator     `json:"children"`
	Extra    map[string]any `json:"extra_info"`
}

var harmlessScans = set("CTE_SCAN REC_CTE_SCAN DUMMY_SCAN COLUMN_DATA_SCAN POSITIONAL_SCAN DELIM_SCAN EXPRESSION_SCAN")

func judgeAll(plan []operator, published tables) error {
	for _, one := range plan {
		function, _ := one.Extra["Function"].(string)
		table, _ := one.Extra["Table"].(string)
		switch {
		case one.Name == "DUCKLAKE_SCAN":
			name, isLake := strings.CutPrefix(table, "lake.main.")
			if _, ok := published[fold(name)]; !ok || !isLake {
				return fmt.Errorf("it reads the table %q", table)
			}
		case function != "" && !tableFunctions[fold(function)],
			table != "",
			strings.HasSuffix(one.Name, "_SCAN") && !harmlessScans[one.Name]:
			return fmt.Errorf("it runs %s %s %s", one.Name, function, table)
		}
		if err := judgeAll(one.Children, published); err != nil {
			return err
		}
	}

	return nil
}
