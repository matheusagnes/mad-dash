// Package dbtest gives tests the databases that they ask the same questions to.
package dbtest

import (
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"app/engine/sqlgen"
	"app/engine/sqltext"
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
	// Old: its version has no windows, nor statistics.
	Old bool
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
	// The oldest and the newest of each, because an ERP stays for many years in the one it has.
	{Name: "oracle", Engine: sqlgen.Oracle, Variable: "MD_TEST_ORACLE",
		Boolean: "number(1)", Datetime: "timestamp", Moment: "timestamp with time zone", Tolerance: 1e-9},
	{Name: "oracle23", Engine: sqlgen.Oracle, Variable: "MD_TEST_ORACLE23",
		Boolean: "number(1)", Datetime: "date", Moment: "timestamp with time zone", Tolerance: 1e-9},
	{Name: "firebird25", Engine: sqlgen.Firebird, Variable: "MD_TEST_FIREBIRD25",
		Boolean: "smallint", Datetime: "timestamp", Moment: "timestamp", Tolerance: 1e-9, Old: true},
	{Name: "firebird", Engine: sqlgen.Firebird, Variable: "MD_TEST_FIREBIRD",
		Boolean: "boolean", Datetime: "timestamp", Moment: "timestamp", Tolerance: 1e-9},
	{Name: "firebird5", Engine: sqlgen.Firebird, Variable: "MD_TEST_FIREBIRD5",
		Boolean: "boolean", Datetime: "timestamp", Moment: "timestamp with time zone", Tolerance: 1e-9},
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
		Engine: d.Engine, Host: address.Hostname(), Port: port, Database: strings.TrimPrefix(address.Path, "/"),
		Username: address.User.Username(), Password: password,
		PlainText: address.Scheme == "http", AnyCertificate: d.Engine == sqlgen.SQLServer,
	}
}

// Create is the statement that makes a table. Where names are kept in upper case, these are
// in quotes to stay as the models have them.
func (d Database) Create(table string, columns ...[2]string) string {
	upper := d.Engine == sqlgen.Oracle || d.Engine == sqlgen.Firebird
	written := make([]string, len(columns))
	for i, column := range columns {
		name, kind := column[0], column[1]
		if upper {
			name = `"` + name + `"`
		} else {
			kind += " null"
		}
		written[i] = name + " " + kind
	}

	return "CREATE TABLE " + d.Table(table) + " (" + strings.Join(written, ", ") + ")" + d.Storage
}

// Table is its name in a statement.
func (d Database) Table(name string) string {
	if d.Engine == sqlgen.Oracle || d.Engine == sqlgen.Firebird {
		return `"` + name + `"`
	}

	return name
}

// Insert has a statement for each row where one cannot have many.
func (d Database) Insert(table string, rows [][]any) (statements []string, args [][]any) {
	if d.Engine == sqlgen.Oracle || d.Engine == sqlgen.Firebird {
		for _, row := range rows {
			if d.Datetime == "date" {
				row = withoutFractions(row)
			}
			statement, values := d.Native("INSERT INTO "+d.Table(table)+" VALUES (?"+strings.Repeat(", ?", len(row)-1)+")", row)
			if d.Engine == sqlgen.Oracle { // its driver takes the values of the bare statement for lists of them
				statement = "BEGIN " + statement + "; END;"
			}
			statements, args = append(statements, statement), append(args, values)
		}

		return statements, args
	}
	marks := "(?" + strings.Repeat(", ?", len(rows[0])-1) + ")"
	statement, values := d.Native("INSERT INTO "+table+" VALUES "+marks+strings.Repeat(", "+marks, len(rows)-1), slices.Concat(rows...))

	return []string{statement}, [][]any{values}
}

// withoutFractions is a row for the DATE of Oracle, which has whole seconds.
func withoutFractions(row []any) []any {
	row = slices.Clone(row)
	for i, value := range row {
		if text, ok := value.(string); ok {
			if at, err := time.Parse(time.DateTime, text); err == nil {
				row[i] = at.Format(time.DateTime)
			}
		}
	}

	return row
}

// Handwritten quotes the names of a statement that a person wrote, because the tables of the
// tests have names in lower case where nobody would have them.
func (d Database) Handwritten(query string) (string, error) {
	if d.Engine != sqlgen.Oracle && d.Engine != sqlgen.Firebird {
		return query, nil
	}
	pieces, err := sqltext.Split(query, d.Engine)
	if err != nil {
		return "", err
	}
	var written strings.Builder
	for _, piece := range pieces {
		if piece.Kind == sqltext.Code {
			// After a parenthesis it is the unit of a function.
			piece.Text = strings.ReplaceAll(names.ReplaceAllString(piece.Text, `$1"$2"`), `("day"`, "(day")
		}
		written.WriteString(piece.Text)
	}

	return written.String(), nil
}

var names = regexp.MustCompile(`(\b[a-z]\.)?\b(md[0-9a-z]+_[a-z]+|id|status|total|country|customer_id|day|sold_at)\b`)

// Drop is the statement that deletes a table. Only some can say that it may not be there.
func (d Database) Drop(table string) string {
	if d.Engine == sqlgen.Oracle || d.Engine == sqlgen.Firebird {
		return "DROP TABLE " + d.Table(table)
	}

	return "DROP TABLE IF EXISTS " + table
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
		case sqlgen.Oracle:
			mark = fmt.Sprintf(":%d", i+1)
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
