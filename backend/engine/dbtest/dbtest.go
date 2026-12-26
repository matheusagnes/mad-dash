// Package dbtest gives tests the databases that they ask the same questions to.
package dbtest

import (
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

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
