// Package dbtest gives tests the databases that they ask the same questions to.
package dbtest

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"app/engine/lake"
	"app/engine/sqlgen"
	"app/engine/transport"
)

// Database is one to ask the same questions to.
type Database struct {
	Name, Engine, Variable string
	// Types of the columns that are not spelled the same everywhere.
	Boolean, Datetime, Moment string
	Storage                   string // after the columns of a table
	// Tolerance is for divisions and averages only. MySQL gives them four decimals more
	// than the dividend has, so 2 / 3 is 0.6667.
	Tolerance float64
}

// All starts with the one the others are compared to. The variables hold
// scheme://user:password@host:port/database, and one without its variable is left out.
var All = []Database{
	{Name: "sqlite", Engine: sqlgen.SQLite, Boolean: "boolean", Datetime: "datetime", Moment: "datetime", Tolerance: 1e-9},
	{Name: "postgres", Engine: sqlgen.PostgreSQL, Variable: "MD_TEST_POSTGRES",
		Boolean: "boolean", Datetime: "timestamp", Moment: "timestamptz", Tolerance: 1e-9},
	{Name: "mysql", Engine: sqlgen.MySQL, Variable: "MD_TEST_MYSQL",
		Boolean: "boolean", Datetime: "datetime(6)", Moment: "datetime(6)", Tolerance: 1e-4},
	{Name: "mariadb", Engine: sqlgen.MySQL, Variable: "MD_TEST_MARIADB",
		Boolean: "boolean", Datetime: "datetime(6)", Moment: "datetime(6)", Tolerance: 1e-4},
	{Name: "clickhouse", Engine: sqlgen.ClickHouse, Variable: "MD_TEST_CLICKHOUSE", Storage: " engine = Memory",
		Boolean: "boolean", Datetime: "DateTime64(6, 'UTC')", Moment: "DateTime64(6, 'UTC')", Tolerance: 1e-9},
	{Name: "sqlserver", Engine: sqlgen.SQLServer, Variable: "MD_TEST_SQLSERVER",
		Boolean: "bit", Datetime: "datetime2", Moment: "datetime2", Tolerance: 1e-5},
	// The variable has the folder of an engine that is running, with its socket in engine.sock.
	{Name: "lake", Engine: sqlgen.Lake, Variable: "MD_TEST_LAKE",
		Boolean: "boolean", Datetime: "timestamp", Moment: "timestamptz", Tolerance: 1e-9},
}

// Source is how to reach it. The one of SQLite is an empty file.
func (d Database) Source(t *testing.T) transport.Source {
	t.Helper()
	if d.Variable == "" {
		path := filepath.Join(t.TempDir(), "shop.sqlite")
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}

		return transport.Source{Engine: d.Engine, Database: path}
	}
	text := os.Getenv(d.Variable)
	if text == "" {
		t.Skip("needs " + d.Variable)
	}
	if d.Engine == sqlgen.Lake {
		return transport.Source{Engine: d.Engine, Host: filepath.Join(text, "engine.sock"), Database: fmt.Sprintf("%026d", time.Now().UnixNano()), ReadOnly: true}
	}
	address, err := url.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	port, _ := strconv.Atoi(address.Port())
	password, _ := address.User.Password()

	return transport.Source{
		Engine: d.Engine, Host: address.Hostname(), Port: port, Database: strings.Trim(address.Path, "/"),
		Username: address.User.Username(), Password: password,
		PlainText: address.Scheme == "http", AnyCertificate: d.Engine == sqlgen.SQLServer,
	}
}

// Table makes one that is gone after the test. The columns are as in SQL, and each one says that
// it takes null, which ClickHouse leaves out otherwise.
func (d Database) Table(t *testing.T, pools *transport.Pools, source transport.Source, name, columns string, rows [][]any) {
	t.Helper()
	types := d.types(columns)
	rows = slices.Clone(rows)
	for i := range rows {
		rows[i] = slices.Clone(rows[i])
		for j, cell := range rows[i] {
			if cell != nil && types[j] == "timestamptz" {
				rows[i][j] = fmt.Sprint(cell, "+00") // whatever the zone of the session is
			}
		}
	}
	if d.Engine == sqlgen.Lake {
		d.deliver(t, source, name, columns, rows)

		return
	}
	run := func(ctx context.Context, query string, args ...any) {
		query, args = d.Native(query, args)
		if _, err := pools.Run(ctx, source, query, args...); err != nil {
			t.Fatalf("%v\n%s\n%v", err, query, args)
		}
	}
	t.Cleanup(func() {
		if _, err := pools.Run(context.Background(), source, "DROP TABLE IF EXISTS "+name); err != nil {
			t.Errorf("the table %s stays behind: %v", name, err)
		}
	})
	run(t.Context(), "CREATE TABLE "+name+" ("+columns+")"+d.Storage)
	marks := "(?" + strings.Repeat(", ?", len(rows[0])-1) + ")"
	for part := range slices.Chunk(rows, 50) {
		run(t.Context(), "INSERT INTO "+name+" VALUES "+marks+strings.Repeat(", "+marks, len(part)-1), slices.Concat(part...)...)
	}
}

func (d Database) types(columns string) []string {
	types := strings.Split(strings.TrimSuffix(columns, " null"), " null, ")
	for i, column := range types {
		_, types[i], _ = strings.Cut(column, " ")
	}

	return types
}

// deliver is for the lake, where no query can write.
func (d Database) deliver(t *testing.T, source transport.Source, name, columns string, rows [][]any) {
	t.Helper()
	const run, part = "test", "part.json.gz"
	root := filepath.Dir(source.Host)
	client := lake.Dial(root, source.Host)
	t.Cleanup(func() {
		if err := client.Delete(source.Database); err != nil {
			t.Errorf("the lake of %s stays behind: %v", name, err)
		}
	})
	folder := client.Arrivals(source.Database, run+name)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	delivery := &lake.Delivery{Run: run + name, Table: name, Mode: lake.ModeReplace, Files: []string{part}, Key: []string{}, Checks: []lake.Check{}}
	names := strings.Split(columns, " null")
	var kept []lake.Column
	for i, native := range d.types(columns) {
		kind, _ := lake.TypeOf(transport.Postgres, native)
		column, _, _ := strings.Cut(strings.TrimPrefix(names[i], ", "), " ")
		kept = append(kept, lake.Column{Name: column, Type: kind, Treatment: lake.Keep})
		delivery.Columns = append(delivery.Columns, lake.Field{Name: column, Type: kind})
	}
	file, err := lake.Create(filepath.Join(folder, part), kept, &lake.Hider{})
	if err != nil {
		t.Fatal(err)
	}
	defer file.Discard()
	for _, row := range rows {
		for i, cell := range row {
			if number, ok := cell.(int); ok {
				row[i] = int64(number)
			}
		}
		if err := file.Add(row); err != nil {
			t.Fatal(err)
		}
	}
	if err := file.Done(); err != nil {
		t.Fatal(err)
	}
	if receipt, err := client.Deliver(t.Context(), source.Database, delivery); err != nil || !receipt.Published {
		t.Fatalf("the table %s: %+v, %v", name, receipt, err)
	}
}

// Native writes the ? marks and their values the way the transport wants them.
func (d Database) Native(query string, args []any) (string, []any) {
	parts := strings.Split(query, "?")
	named := make([]any, len(args))
	for i, arg := range args {
		mark := "?"
		named[i] = arg
		switch d.Engine {
		case sqlgen.PostgreSQL:
			mark = fmt.Sprintf("$%d", i+1)
		case sqlgen.SQLServer:
			mark = fmt.Sprintf("@p%d", i+1)
		case sqlgen.ClickHouse:
			kind, text := "Nullable(String)", fmt.Sprint(arg)
			switch arg := arg.(type) {
			case nil:
				text = `\N`
			case string:
				kind, text = "String", strings.ReplaceAll(arg, `\`, `\\`)
			case bool:
				kind = "Bool"
			case int, int64:
				kind = "Int64"
			case float64:
				kind = "Float64"
			}
			mark, named[i] = fmt.Sprintf("{p%d:%s}", i+1, kind), sql.Named(fmt.Sprintf("p%d", i+1), text)
		}
		parts[i] += mark
	}

	return strings.Join(parts, ""), named
}
