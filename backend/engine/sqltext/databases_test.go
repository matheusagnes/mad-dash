package sqltext_test

import (
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"app/engine/sqltext"
	"app/engine/transport"
)

// databases are SQLite and the ones named in the environment, as for the tests of the
// transport.
func databases(t *testing.T) map[string]transport.Source {
	t.Helper()
	path := filepath.Join(t.TempDir(), "limit.sqlite")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	found := map[string]transport.Source{"sqlite": {Engine: transport.SQLite, Database: path}}
	for name, engine := range map[string]string{
		"postgres": transport.Postgres, "mysql": transport.MySQL, "mariadb": transport.MySQL,
		"clickhouse": transport.ClickHouse, "sqlserver": transport.SQLServer,
		"redshift": transport.Redshift, "trino": transport.Trino, "spark": transport.Spark, "vertica": transport.Vertica, "sybase": transport.Sybase,
		"oracle": transport.Oracle, "oracle23": transport.Oracle, "firebird25": transport.Firebird, "firebird": transport.Firebird, "firebird5": transport.Firebird,
	} {
		address, err := url.Parse(os.Getenv("MD_TEST_" + strings.ToUpper(name)))
		if err != nil {
			t.Fatal(err)
		}
		if address.Host == "" {
			continue
		}
		source := transport.Source{
			Engine: engine, Host: address.Hostname(), Database: strings.Trim(address.Path, "/"),
			Username: address.User.Username(), PlainText: address.Scheme == "http", AnyCertificate: engine == transport.SQLServer,
		}
		source.Password, _ = address.User.Password()
		source.Port, _ = strconv.Atoi(address.Port())
		found[name] = source
	}

	return found
}

func TestALimitedStatementGivesTheSameFirstRows(t *testing.T) {
	const limit = 3
	const many = "sqlite postgres redshift trino spark vertica mysql mariadb clickhouse sqlserver"
	const modern = many + " oracle oracle23 firebird25 firebird firebird5"
	const all = modern + " sybase" // which has no WITH
	// In the table, a is 1 to 12, b repeats every 5 and is in no order, and c every 3.
	statements := []struct{ databases, sql string }{
		{all, "SELECT a, b FROM T ORDER BY b DESC, a"},
		{all, "SELECT a, b FROM T ORDER BY b, a DESC; -- the end;"},
		{all, "SELECT a FROM T WHERE a < 3 ORDER BY a DESC"},
		{all, "SELECT a FROM T WHERE a < 5 ORDER BY a DESC"},
		{all, "SELECT a FROM T WHERE a > 99"},
		{all, "SELECT DISTINCT b FROM T ORDER BY b DESC"},
		{all, "SELECT c, count(*) AS n, sum(b) AS s FROM T GROUP BY c ORDER BY s DESC, c"},
		{all, "SELECT b, count(*) AS n FROM T GROUP BY b HAVING count(*) > 1 ORDER BY b DESC"},
		{many + " firebird25 firebird firebird5 sybase", "SELECT x.a, y.a, x.b FROM T x JOIN T y ON x.a = y.a ORDER BY x.b DESC, x.a"},
		{modern, "WITH z AS (SELECT a, b FROM T WHERE a > 2) SELECT b, a FROM z ORDER BY b DESC, a"},
		{all, "SELECT a, b FROM (SELECT a, b FROM T) z ORDER BY b DESC, a -- LIMIT 1"},
		{many + " oracle oracle23 firebird firebird5", "SELECT a, sum(b) OVER (ORDER BY a) AS s FROM T ORDER BY s DESC, a"},
		{many + " sybase", "SELECT 1 AS a UNION ALL SELECT 1"}, // the two in any order
		{"oracle23", "SELECT a, b FROM T ORDER BY b DESC, a FETCH FIRST 10 ROWS ONLY"},
		{"firebird25 firebird firebird5", "SELECT FIRST 10 a, b FROM T ORDER BY b DESC, a"},
		{"firebird25 firebird firebird5", "SELECT FIRST 10 SKIP 2 a, b FROM T ORDER BY b DESC, a"},
		{"firebird25 firebird firebird5", "SELECT a, b FROM T ORDER BY b DESC, a ROWS 2 TO 9"},
		{"firebird firebird5", "SELECT a, b FROM T ORDER BY b DESC, a OFFSET 1 ROWS FETCH NEXT 10 ROWS ONLY"},
		{"firebird25 firebird firebird5", "SELECT a, count(*) FROM T GROUP BY a ORDER BY a DESC"},
		{"sqlite postgres redshift trino spark vertica mysql mariadb sqlserver sybase oracle oracle23", "SELECT a FROM T WHERE a < 5 UNION SELECT a + 20 FROM T ORDER BY a DESC"},
		{"clickhouse", "SELECT a FROM (SELECT a FROM T WHERE a < 5 UNION ALL SELECT a + 20 FROM T) ORDER BY a DESC"},
		{"sqlite postgres trino spark mysql mariadb", "SELECT a, sum(b) OVER w AS s FROM T WINDOW w AS (ORDER BY a) ORDER BY s DESC, a"},

		{"sqlite postgres redshift trino spark vertica mysql mariadb clickhouse", "SELECT a, b FROM T ORDER BY b DESC, a LIMIT 2"},
		{"sqlite postgres redshift trino spark vertica mysql mariadb clickhouse", "SELECT a, b FROM T ORDER BY b DESC, a LIMIT 10"},
		{"sqlite postgres spark vertica mysql mariadb clickhouse", "SELECT a, b FROM T ORDER BY b DESC, a LIMIT 10 OFFSET 2"},
		{"sqlite postgres spark mysql mariadb clickhouse", "SELECT x.a, y.a FROM T x JOIN T y ON x.a = y.a ORDER BY x.b DESC, x.a LIMIT 10"},
		{"sqlite mysql mariadb clickhouse", "SELECT a, b FROM T ORDER BY b DESC, a LIMIT 2, 10"},
		{"postgres clickhouse", "SELECT a, b FROM T ORDER BY b DESC, a OFFSET 2"},
		{"postgres redshift trino", "SELECT a, b FROM T ORDER BY b DESC, a OFFSET 2 LIMIT 10"},
		{"postgres mariadb trino", "SELECT a, b FROM T ORDER BY b DESC, a FETCH FIRST 10 ROWS ONLY"},
		{"postgres mariadb", "SELECT a, b FROM T ORDER BY b DESC, a OFFSET 1 ROWS FETCH NEXT 10 ROWS ONLY"},
		{"sqlite postgres spark clickhouse", "SELECT a, b FROM T ORDER BY b DESC, a LIMIT (4 + 4)"},
		{"postgres mysql", "SELECT a, b FROM T ORDER BY b DESC, a FOR SHARE"},
		{"mysql mariadb", "SELECT a, b FROM T ORDER BY b DESC, a LOCK IN SHARE MODE"},
		{"mysql mariadb", "SELECT a, b FROM T ORDER BY b DESC, a LIMIT 10 LOCK IN SHARE MODE"},
		{"mysql mariadb", "SELECT a, T.b FROM T IGNORE INDEX FOR ORDER BY (i) ORDER BY b DESC, a # the end"},
		{"clickhouse", "SELECT a, b FROM T ORDER BY b DESC, a SETTINGS max_threads = 1"},
		{"clickhouse", "SELECT a, b FROM T ORDER BY b DESC, a LIMIT 1 BY b"},
		{"clickhouse", "SELECT TOP 10 a, b FROM T ORDER BY b DESC, a"},
		{"clickhouse", "SELECT a, b FROM T ORDER BY b DESC, a LIMIT 4 WITH TIES"},
		{"sqlserver", "SELECT TOP 10 a, b FROM T ORDER BY b DESC, a"},
		{"sqlserver", "SELECT a, b FROM T ORDER BY b DESC, a OFFSET 2 ROWS FETCH NEXT 10 ROWS ONLY"},
	}

	for name, source := range databases(t) {
		t.Run(name, func(t *testing.T) {
			pools := transport.NewPools(transport.Settings{
				Connect: 5 * time.Second, Statement: 5 * time.Second, Open: 1, Idle: time.Minute,
			})
			t.Cleanup(pools.Close)
			run := func(sql string) *transport.Result {
				t.Helper()
				result, err := pools.Run(t.Context(), source, sql)
				if err != nil {
					t.Fatalf("%s: %v", sql, err)
				}

				return result
			}

			table := "limited" + strconv.FormatInt(time.Now().UnixNano(), 36)
			options := map[string]string{"clickhouse": " ENGINE = MergeTree ORDER BY a"}[name]
			run("CREATE TABLE " + table + " (a int, b int, c int)" + options)
			defer run("DROP TABLE " + table)
			var rows []string
			for a := 1; a <= 12; a++ {
				rows = append(rows, "("+strconv.Itoa(a)+","+strconv.Itoa(a*7%5)+","+strconv.Itoa(a%3)+")")
			}
			if slices.Contains([]string{transport.Oracle, transport.Firebird, transport.Vertica, transport.Sybase}, source.Engine) {
				for _, row := range rows {
					run("INSERT INTO " + table + " VALUES " + row)
				}
			} else {
				run("INSERT INTO " + table + " VALUES " + strings.Join(rows, ","))
			}
			if source.Engine == transport.MySQL {
				run("CREATE INDEX i ON " + table + " (a)")
			}

			for _, statement := range statements {
				if !slices.Contains(strings.Fields(statement.databases), name) {
					continue
				}
				sql := strings.NewReplacer("T.", table+".", "FROM T", "FROM "+table, "JOIN T", "JOIN "+table).Replace(statement.sql)
				limited, err := sqltext.Limited(sql, source.Engine, limit)
				if err != nil {
					t.Fatal(err)
				}
				bare := sql
				if source.Engine == transport.Oracle || source.Engine == transport.Sybase {
					if bare, err = sqltext.TrimSemicolon(sql, source.Engine); err != nil {
						t.Fatal(err)
					}
				}
				whole, got := run(bare), run(limited)
				if want := whole.Rows[:min(len(whole.Rows), limit+1)]; len(got.Rows) != len(want) || len(want) > 0 && !reflect.DeepEqual(got.Rows, want) {
					t.Errorf("%s\ngave %v, want %v", limited, got.Rows, want)
				}
				if !reflect.DeepEqual(got.Columns, whole.Columns) {
					t.Errorf("%s\nhas the columns %v, want %v", limited, got.Columns, whole.Columns)
				}

				const from = 2
				paged, err := sqltext.Paged(sql, source.Engine, from, limit)
				if err != nil {
					t.Fatal(err)
				}
				got = run(paged)
				if want := whole.Rows[min(len(whole.Rows), from):min(len(whole.Rows), from+limit+1)]; len(got.Rows) != len(want) || len(want) > 0 && !reflect.DeepEqual(got.Rows, want) {
					t.Errorf("%s\ngave %v, want %v", paged, got.Rows, want)
				}

				if strings.Contains(sql, "x.a, y.a") || strings.Contains(sql, "count(*) FROM") {
					continue // two columns with the same name cannot be read by another statement, nor one without
				}
				with, body, err := sqltext.Inside(sql, source.Engine)
				if err != nil {
					t.Fatal(err)
				}
				named := ") AS z"
				if source.Engine == transport.Oracle {
					named = ") z"
				}
				around := with + "SELECT count(*) AS n FROM (" + body + "\n" + named
				if got = run(around); !reflect.DeepEqual(got.Rows, [][]any{{int64(len(whole.Rows))}}) {
					t.Errorf("%s\ngave %v, want %d", around, got.Rows, len(whole.Rows))
				}
			}
			// The limit of one query is not the one of the next.
			if result := run("SELECT a FROM " + table); len(result.Rows) != 12 {
				t.Errorf("then a query without a limit gave %d rows", len(result.Rows))
			}
		})
	}
}
