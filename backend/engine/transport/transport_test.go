package transport

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgproto3"
)

var quick = Settings{Connect: 5 * time.Second, Tunnel: 5 * time.Second, Statement: 5 * time.Second, Open: 3, Idle: time.Minute}

// servers returns the databases to test with. SQLite needs none; the others are named
// in the environment as scheme://user:password@host:port/database.
func servers(t *testing.T) map[string]Source {
	t.Helper()
	found := map[string]Source{"sqlite": file(t)}
	for name, server := range map[string]struct{ engine, variable string }{
		"postgres": {Postgres, "MD_TEST_POSTGRES"}, "mysql": {MySQL, "MD_TEST_MYSQL"},
		"mariadb": {MySQL, "MD_TEST_MARIADB"}, "sqlserver": {SQLServer, "MD_TEST_SQLSERVER"},
		"clickhouse": {ClickHouse, "MD_TEST_CLICKHOUSE"},
		"oracle":     {Oracle, "MD_TEST_ORACLE"}, "oracle23": {Oracle, "MD_TEST_ORACLE23"},
		"redshift": {Redshift, "MD_TEST_REDSHIFT"}, "trino": {Trino, "MD_TEST_TRINO"}, "spark": {Spark, "MD_TEST_SPARK"},
		"mongodb": {MongoDB, "MD_TEST_MONGODB"},
		"druid":   {Druid, "MD_TEST_DRUID"}, "vertica": {Vertica, "MD_TEST_VERTICA"}, "sybase": {Sybase, "MD_TEST_SYBASE"},
		"firebird25": {Firebird, "MD_TEST_FIREBIRD25"},
		"firebird":   {Firebird, "MD_TEST_FIREBIRD"}, "firebird5": {Firebird, "MD_TEST_FIREBIRD5"},
	} {
		text := os.Getenv(server.variable)
		if text == "" {
			continue
		}
		address, err := url.Parse(text)
		if err != nil {
			t.Fatal(err)
		}
		source := Source{
			Engine: server.engine, Host: address.Hostname(), Database: strings.Trim(address.Path, "/"),
			Username: address.User.Username(), AnyCertificate: server.engine == SQLServer,
			PlainText: address.Scheme == "http",
		}
		source.Password, _ = address.User.Password()
		source.Port, _ = strconv.Atoi(address.Port())
		found[name] = source
	}

	return found
}

func file(t *testing.T) Source {
	t.Helper()
	path := filepath.Join(t.TempDir(), "a file?100%.sqlite")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	return Source{Engine: SQLite, Database: path}
}

func open(t *testing.T, settings Settings) *Pools {
	t.Helper()
	pools := NewPools(settings)
	t.Cleanup(pools.Close)

	return pools
}

func run(t *testing.T, pools *Pools, source Source, query string, args ...any) *Result {
	t.Helper()
	result, err := pools.Run(t.Context(), source, query, args...)
	if err != nil {
		t.Fatalf("%s: %v", query, err)
	}

	return result
}

// table creates one with a name nobody else uses, since the tests share a server.
func table(t *testing.T, pools *Pools, source Source, columns string) string {
	t.Helper()
	if source.Engine == MongoDB || source.Engine == Druid {
		t.Skip("nothing can be written in it, and it has tests of its own")
	}
	if source.Engine == Sybase {
		columns = strings.ReplaceAll(columns, ", ", " NULL, ") + " NULL"
	}
	name := "t" + strconv.FormatInt(time.Now().UnixNano(), 36)
	create := "CREATE TABLE " + name + " (" + columns + ")"
	if source.Engine == ClickHouse {
		create += " ENGINE = MergeTree ORDER BY tuple()"
	}
	run(t, pools, source, create)
	t.Cleanup(func() { NewPools(quick).Run(context.Background(), source, "DROP TABLE "+name) })

	return name
}

// numbered writes the parameters the way the engine names them.
func numbered(engine, query string) string {
	prefix := map[string]string{Postgres: "$", Redshift: "$", SQLServer: "@p", Oracle: ":", Spark: ":md_p"}[engine]
	for i := 1; prefix != "" && strings.Contains(query, "?"); i++ {
		query = strings.Replace(query, "?", prefix+strconv.Itoa(i), 1)
	}

	return query
}

// one is the smallest statement of an engine.
func one(engine string) string {
	switch engine {
	case Oracle:
		return "SELECT 1 FROM dual"
	case Firebird:
		return "SELECT 1 FROM rdb$database"
	}

	return "SELECT 1"
}

func each(t *testing.T, test func(t *testing.T, source Source)) {
	for name, source := range servers(t) {
		t.Run(name, func(t *testing.T) { test(t, source) })
	}
}

func TestCellsKeepWhatTheDatabaseWrote(t *testing.T) {
	type cell struct {
		expression string
		kind       string
		want       any
	}
	cells := map[string][]cell{
		"postgres": {
			{"9007199254740993::int8", "INT8", int64(9007199254740993)},
			{"12345678901234567890.10::numeric(30,2)", "NUMERIC", "12345678901234567890.10"},
			{"0.1::float4", "FLOAT4", 0.1},
			{"0.1::float8", "FLOAT8", 0.1},
			{"'NaN'::float8", "FLOAT8", "NaN"},
			{"true", "BOOL", true},
			{"'ção'::text", "TEXT", "ção"},
			{"'2026-12-25'::date", "DATE", "2026-12-25"},
			{"'2026-12-25 10:20:30.5'::timestamp", "TIMESTAMP", "2026-12-25 10:20:30.5"},
			{"'infinity'::timestamp", "TIMESTAMP", "infinity"},
			{"'2026-12-25 10:20:30+00'::timestamptz AT TIME ZONE 'UTC'", "TIMESTAMP", "2026-12-25 10:20:30"},
			{`'{"b": 1, "a": 2}'::json`, "JSON", `{"b": 1, "a": 2}`},
			{"NULL::int4", "INT4", nil},
			{"'{1,2}'::int4[]", "_INT4", "{1,2}"},
		},
		"mysql": {
			{"CAST(9007199254740993 AS SIGNED)", "BIGINT", int64(9007199254740993)},
			{"CAST(18446744073709551615 AS UNSIGNED)", "UNSIGNED BIGINT", "18446744073709551615"},
			{"CAST('12345678901234567890.10' AS DECIMAL(30,2))", "DECIMAL", "12345678901234567890.10"},
			{"CAST(0.1 AS FLOAT)", "FLOAT", 0.1},
			{"CAST(0.1 AS DOUBLE)", "DOUBLE", 0.1},
			{"CAST('ção' AS CHAR(5))", "VARCHAR", "ção"},
			{"CAST('2026-12-25' AS DATE)", "DATE", "2026-12-25"},
			{"CAST('2026-12-25 10:20:30.5' AS DATETIME(1))", "DATETIME", "2026-12-25 10:20:30.5"},
			{"CAST(NULL AS DATE)", "DATE", nil},
		},
		"sqlserver": {
			{"CAST(9007199254740993 AS bigint)", "BIGINT", int64(9007199254740993)},
			{"CAST('12345678901234567890.10' AS decimal(30,2))", "DECIMAL", "12345678901234567890.10"},
			{"CAST(0.1 AS float)", "FLOAT", 0.1},
			{"CAST(1 AS bit)", "BIT", true},
			{"N'ção'", "NVARCHAR", "ção"},
			{"CAST('2026-12-25' AS date)", "DATE", "2026-12-25"},
			{"CAST('2026-12-25 10:20:30.5' AS datetime2)", "DATETIME2", "2026-12-25 10:20:30.5"},
			{"CAST('6F9619FF-8B86-D011-B42D-00C04FC964FF' AS uniqueidentifier)", "UNIQUEIDENTIFIER", "6F9619FF-8B86-D011-B42D-00C04FC964FF"},
			{"CAST(NULL AS date)", "DATE", nil},
		},
		"clickhouse": {
			{"toInt64(9007199254740993)", "Int64", int64(9007199254740993)},
			{"toUInt64(18446744073709551615)", "UInt64", "18446744073709551615"},
			{"toDecimal128('12345678901234567890.12', 2)", "Decimal(38, 2)", "12345678901234567890.12"},
			{"toFloat32(0.1)", "Float32", 0.1},
			{"toFloat64(2)", "Float64", 2.0},
			{"nan", "Float64", "NaN"},
			{"true", "Bool", true},
			{"toLowCardinality(toNullable('ção'))", "LowCardinality(Nullable(String))", "ção"},
			{"toDate('2026-12-25')", "Date", "2026-12-25"},
			{"toDateTime64('2026-12-25 10:20:30.5', 1, 'UTC')", "DateTime64(1, 'UTC')", "2026-12-25 10:20:30.5"},
			{"CAST(NULL, 'Nullable(Int8)')", "Nullable(Int8)", nil},
			{"[1, 2]", "Array(UInt8)", "[1,2]"},
			{"map('a', [1.5])", "Map(String, Array(Float64))", `{"a":[1.5]}`},
		},
		"oracle": {
			{"9007199254740993", "NUMBER", int64(9007199254740993)},
			{"12345678901234567890.1", "NUMBER", "12345678901234567890.1"},
			{"CAST(0.1 AS BINARY_DOUBLE)", "BINARY_DOUBLE", 0.1},
			{"CAST('ção' AS VARCHAR2(10))", "VARCHAR2", "ção"},
			{"TO_CLOB('ção')", "CLOB", "ção"},
			{"DATE '2026-12-25'", "DATE", "2026-12-25"},
			{"TO_DATE('2026-12-25 10:20:30', 'YYYY-MM-DD HH24:MI:SS')", "DATE", "2026-12-25 10:20:30"},
			{"TIMESTAMP '2026-12-25 10:20:30.5'", "TIMESTAMP", "2026-12-25 10:20:30.5"},
			{"TIMESTAMP '2026-12-25 10:20:30 -03:00'", "TIMESTAMP WITH TIME ZONE", "2026-12-25 10:20:30 -03:00"},
			{"CAST(NULL AS NUMBER)", "NUMBER", nil},
		},
		"firebird": {
			{"CAST(9007199254740993 AS BIGINT)", "BIGINT", int64(9007199254740993)},
			{"CAST('1234567890123456.10' AS NUMERIC(18,2))", "BIGINT", "1234567890123456.10"},
			{"CAST(0.1 AS DOUBLE PRECISION)", "DOUBLE PRECISION", 0.1},
			{"CAST(1 AS INTEGER)", "INTEGER", int64(1)},
			{"TRUE", "BOOLEAN", true},
			{"CAST('ção' AS VARCHAR(5))", "VARCHAR", "ção"},
			{"CAST('ção' AS BLOB SUB_TYPE TEXT CHARACTER SET UTF8)", "BLOB", "ção"},
			{"DATE '2026-12-25'", "DATE", "2026-12-25"},
			{"TIME '10:20:30'", "TIME", "10:20:30"},
			{"TIMESTAMP '2026-12-25 10:20:30.5'", "TIMESTAMP", "2026-12-25 10:20:30.5"},
			{"CAST(NULL AS DATE)", "DATE", nil},
		},
		"trino": {
			{"9007199254740993", "BIGINT", int64(9007199254740993)},
			{"CAST('12345678901234567890.10' AS DECIMAL(30,2))", "DECIMAL(30, 2)", "12345678901234567890.10"},
			{"REAL '0.1'", "REAL", 0.1},
			{"DOUBLE '2'", "DOUBLE", 2.0},
			{"nan()", "DOUBLE", "NaN"},
			{"true", "BOOLEAN", true},
			{"CAST('ção' AS VARCHAR)", "VARCHAR", "ção"},
			{"DATE '2026-12-25'", "DATE", "2026-12-25"},
			{"TIMESTAMP '2026-12-25 10:20:30.5'", "TIMESTAMP(1)", "2026-12-25 10:20:30.5"},
			{"TIMESTAMP '2026-12-25 10:20:30 America/Sao_Paulo'", "TIMESTAMP(0) WITH TIME ZONE", "2026-12-25 10:20:30 -03:00"},
			{"X'6f69'", "VARBINARY", "oi"},
			{"CAST(NULL AS INTEGER)", "INTEGER", nil},
			{"ARRAY[1, 2]", "ARRAY(INTEGER)", "[1,2]"},
		},
		"spark": {
			{"9007199254740993", "BIGINT", int64(9007199254740993)},
			{"CAST('12345678901234567890.10' AS DECIMAL(30,2))", "DECIMAL(30,2)", "12345678901234567890.10"},
			{"CAST(0.1 AS FLOAT)", "FLOAT", 0.1},
			{"CAST(2 AS DOUBLE)", "DOUBLE", 2.0},
			{"CAST('NaN' AS DOUBLE)", "DOUBLE", "NaN"},
			{"true", "BOOLEAN", true},
			{"'ção'", "STRING", "ção"},
			{"DATE '2026-12-25'", "DATE", "2026-12-25"},
			{"TIMESTAMP '2026-12-25 10:20:30.5'", "TIMESTAMP", "2026-12-25 10:20:30.5"},
			{"TIMESTAMP '2026-12-25 10:20:30 America/Sao_Paulo'", "TIMESTAMP", "2026-12-25 13:20:30"},
			{"X'6f69'", "BINARY", "oi"},
			{"CAST(NULL AS INT)", "INT", nil},
			{"array(1, 2)", "ARRAY", "[1,2]"},
		},
		"vertica": {
			{"9007199254740993", "INTEGER", int64(9007199254740993)},
			{"CAST('12345678901234567890.10' AS NUMERIC(30,2))", "NUMERIC", "12345678901234567890.10"},
			{"CAST(0.1 AS FLOAT)", "FLOAT", 0.1},
			{"CAST('NaN' AS FLOAT)", "FLOAT", "NaN"},
			{"true", "BOOLEAN", true},
			{"CAST('ção' AS VARCHAR(10))", "VARCHAR", "ção"},
			{"DATE '2026-12-25'", "DATE", "2026-12-25"},
			{"TIMESTAMP '2026-12-25 10:20:30.5'", "TIMESTAMP", "2026-12-25 10:20:30.5"},
			{"CAST('6f9619ff-8b86-d011-b42d-00c04fc964ff' AS UUID)", "UUID", "6f9619ff-8b86-d011-b42d-00c04fc964ff"},
			{"CAST(NULL AS DATE)", "DATE", nil},
		},
		"sybase": {
			{"CAST(9007199254740993 AS bigint)", "BIGINT", int64(9007199254740993)},
			{"CAST(12345678901234567890.10 AS numeric(30,2))", "NUMERIC", "12345678901234567890.10"},
			{"CAST(-1.05 AS money)", "MONEY", "-1.0500"},
			{"CAST(0.1 AS float)", "FLOAT", 0.1},
			{"CAST(0.1 AS real)", "REAL", 0.1},
			{"CAST(1 AS bit)", "BIT", true},
			{"CAST(200 AS tinyint)", "TINYINT", int64(200)},
			{"'ção'", "VARCHAR", "ção"},
			{"CAST('ção' AS univarchar(5))", "UNIVARCHAR", "ção"},
			{"CAST('2026-12-25' AS date)", "DATE", "2026-12-25"},
			{"CAST('1899-12-25' AS date)", "DATE", "1899-12-25"},
			{"CAST('10:20:30' AS time)", "TIME", "10:20:30"},
			{"CAST('2026-12-25 10:20:30.5' AS datetime)", "DATETIME", "2026-12-25 10:20:30.5"},
			{"CAST('2026-12-25 10:20:00' AS smalldatetime)", "SMALLDATETIME", "2026-12-25 10:20:00"},
			{"CAST('2026-12-25 10:20:30.123456' AS bigdatetime)", "BIGDATETIME", "2026-12-25 10:20:30.123456"},
			{"CAST(NULL AS date)", "DATE", nil},
		},
		"druid": {
			{"9007199254740993", "BIGINT", int64(9007199254740993)},
			{"CAST(2 AS DOUBLE)", "DOUBLE", 2.0},
			{"true", "BOOLEAN", true},
			{"'ção'", "CHAR", "ção"},
			{"CAST('ção' AS VARCHAR)", "VARCHAR", "ção"},
			{"DATE '2026-12-25'", "DATE", "2026-12-25"},
			{"TIMESTAMP '2026-12-25 10:20:30.5'", "TIMESTAMP", "2026-12-25 10:20:30.5"},
			{"CAST(NULL AS BIGINT)", "BIGINT", nil},
		},
		"sqlite": {
			{"9007199254740993", "", int64(9007199254740993)},
			{"0.1", "", 0.1},
			{"'ção'", "", "ção"},
			{"x'6f69'", "", "oi"},
			{"NULL", "", nil},
		},
	}
	cells["mariadb"], cells["oracle23"], cells["firebird5"] = cells["mysql"], cells["oracle"], cells["firebird"]
	cells["redshift"] = cells["postgres"]
	cells["firebird25"] = slices.DeleteFunc(slices.Clone(cells["firebird"]), func(c cell) bool { return c.kind == "BOOLEAN" })

	for name, source := range servers(t) {
		t.Run(name, func(t *testing.T) {
			pools, as := open(t, quick), ` AS "v"`
			if name == "spark" {
				as = " AS v"
			}
			for _, c := range cells[name] {
				result := run(t, pools, source, strings.Replace(one(source.Engine), "1", c.expression+as, 1))
				if got := result.Rows[0][0]; !reflect.DeepEqual(got, c.want) {
					t.Errorf("%s gave %#v, want %#v", c.expression, got, c.want)
				}
				if got := result.Columns[0]; got.Name != "v" || got.Type != c.kind {
					t.Errorf("%s is a column %+v, want the type %s", c.expression, got, c.kind)
				}
			}
		})
	}
}

func TestADateInSQLiteStaysAsItWasWritten(t *testing.T) {
	source, pools := file(t), open(t, quick)
	name := table(t, pools, source, "d DATE, dt DATETIME, n NUMERIC")
	run(t, pools, source, "INSERT INTO "+name+" VALUES ('2026-12-25', '2026-12-25 10:20:30', 1.5), ('2026-12-25 08:00:00', 'soon', 'x')")

	want := [][]any{{"2026-12-25", "2026-12-25 10:20:30", 1.5}, {"2026-12-25 08:00:00", "soon", "x"}}
	if got := run(t, pools, source, "SELECT * FROM "+name).Rows; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestAValueInSQLiteCannotTakeAllTheMemory(t *testing.T) {
	source, pools := file(t), open(t, Settings{
		Connect: 5 * time.Second, Statement: 30 * time.Second, Open: 1, Size: Size{Value: 64 << 20, Columns: 100},
	})
	for _, large := range []string{
		"SELECT length(randomblob(67108865))",
		"SELECT length(replace(hex(zeroblob(1000000)), '00', hex(zeroblob(1000))))",
		"SELECT '" + strings.Repeat("a", 4<<20) + "'",
		"SELECT 1" + strings.Repeat(", 1", 100),
	} {
		_, err := pools.Run(t.Context(), source, large)
		if err == nil || !strings.Contains(err.Error(), "too big") && !strings.Contains(err.Error(), "too long") && !strings.Contains(err.Error(), "too large") && !strings.Contains(err.Error(), "too many columns") {
			t.Errorf("%.80s: %v", large, err)
		}
		if _, entering := errors.AsType[*ConnectError](err); entering {
			t.Errorf("%.80s: the connection is to blame", large)
		}
		// The only connection there is goes on.
		if got := run(t, pools, source, "SELECT length(randomblob(1000000))").Rows; !reflect.DeepEqual(got, [][]any{{int64(1000000)}}) {
			t.Errorf("then it answered %v", got)
		}
	}
}

// texts answers with some rows of ten thousand letters.
func texts(engine string, rows int) string {
	of := map[string]string{
		SQLite: "replace(hex(zeroblob(5000)), '0', 'x')", MongoDB: "replace(hex(zeroblob(5000)), '0', 'x')", SQLServer: "REPLICATE(CAST('x' AS VARCHAR(MAX)), 10000)",
	}
	text := cmp.Or(of[engine], "repeat('x', 10000)")
	if engine == ClickHouse {
		return fmt.Sprintf("SELECT %s FROM numbers(%d)", text, rows)
	}
	switch engine {
	case Oracle:
		return fmt.Sprintf("SELECT rpad('x', 4000, 'x'), rpad('x', 4000, 'x'), rpad('x', 2000, 'x') FROM dual CONNECT BY LEVEL <= %d", rows)
	case Trino:
		return fmt.Sprintf("SELECT lpad('x', 10000, 'x') FROM UNNEST(sequence(1, %d))", rows)
	case Spark:
		return fmt.Sprintf("SELECT %s FROM range(%d)", text, rows)
	case Vertica:
		return fmt.Sprintf("SELECT %s FROM (SELECT 1 FROM system_columns a CROSS JOIN system_columns b LIMIT %d) z", text, rows)
	case Sybase:
		return fmt.Sprintf("SELECT TOP %d replicate('x', 5000), replicate('x', 5000) FROM syscolumns a, syscolumns b", rows)
	case Firebird:
		return fmt.Sprintf("SELECT FIRST %d rpad('x', 8000, 'x') FROM rdb$types a, rdb$types b", rows)
	}
	recursive, end := "RECURSIVE ", ""
	if engine == SQLServer {
		recursive, end = "", " OPTION (MAXRECURSION 0)"
	}

	return fmt.Sprintf("WITH %sn(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < %d) SELECT %s FROM n%s", recursive, rows, text, end)
}

// SQLite counts the columns of the tables too, and refused the whole file.
func TestAWideTableDoesNotCloseItsFile(t *testing.T) {
	source := file(t)
	db, err := sql.Open("sqlite", "file:"+(&url.URL{Path: source.Database}).EscapedPath())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("CREATE TABLE narrow (id INTEGER); INSERT INTO narrow VALUES (1); CREATE TABLE wide (id INTEGER" + columns(600) + "); INSERT INTO wide (id) VALUES (2)"); err != nil {
		t.Fatal(err)
	}
	settings := quick
	settings.Columns = 500
	pools := open(t, settings)
	for query, want := range map[string]int64{"SELECT id FROM narrow": 1, "SELECT id FROM wide": 2} {
		if got := run(t, pools, source, query).Rows; !reflect.DeepEqual(got, [][]any{{want}}) {
			t.Errorf("%s: %v", query, got)
		}
	}
	if _, err := pools.Run(t.Context(), source, "SELECT * FROM wide"); ReasonOf(err) != AnswerTooLarge {
		t.Errorf("got %v", err)
	}
}

func columns(count int) string {
	var list strings.Builder
	for i := range count {
		fmt.Fprintf(&list, ", c%d INTEGER", i)
	}

	return list.String()
}

func TestAnAnswerCannotTakeAllTheMemory(t *testing.T) {
	each(t, func(t *testing.T, source Source) {
		if source.Engine == Druid {
			t.Skip("it has nothing to make rows of, and a test of its own")
		}
		settings := quick
		settings.Open, settings.Answer = 1, 1<<20
		source.ReadOnly = true // ClickHouse only stops what does not write
		pools := open(t, settings)
		many := 900
		if source.Engine == Postgres || source.Engine == SQLite || source.Engine == MongoDB {
			many = 1 << 30 // nobody can wait for all of them
		}
		one := "SELECT repeat('x', 5000000)"
		switch source.Engine {
		case SQLite, MongoDB:
			one = "SELECT hex(zeroblob(2500000))"
		case ClickHouse:
			one = "SELECT repeat(repeat('x', 1000000), 5)" // no more than a million at a time
		case SQLServer:
			one = "SELECT REPLICATE(CAST('x' AS VARCHAR(MAX)), 5000000)"
		case Oracle:
			one = "SELECT XMLSERIALIZE(CONTENT XMLAGG(XMLELEMENT(x, rpad('x', 4000, 'x'))) AS CLOB) FROM dual CONNECT BY LEVEL <= 1200"
		case Trino:
			one = "SELECT array_join(transform(sequence(1, 5), n -> lpad('x', 1000000, 'x')), '')"
		case Firebird:
			one = "SELECT LIST(rpad('x', 4000, 'x')) FROM (SELECT FIRST 1200 1 AS n FROM rdb$types a, rdb$types b) z"
		}
		if source.Engine == Vertica {
			one = "SELECT repeat(CAST('x' AS LONG VARCHAR), 5000000)"
		}
		for name, large := range map[string]string{"rows": texts(source.Engine, many), "one value": one} {
			if source.Engine == Sybase && name == "one value" {
				continue // nothing there makes a text that large
			}
			started := time.Now()
			result, err := pools.Run(t.Context(), source, large)
			if took := time.Since(started); took > 3*time.Second {
				t.Errorf("%s: it took %v", name, took)
			}
			if !errors.Is(err, ErrTooLarge) || errors.Is(err, ErrTimeout) || result != nil {
				t.Errorf("%s: %v, and an answer: %t", name, err, result != nil)
			}
			if ReasonOf(err) != AnswerTooLarge {
				t.Errorf("%s: the reason is %q", name, ReasonOf(err))
			}
			if _, unread := errors.AsType[*pgproto3.ExceededMaxBodyLenErr](err); source.Engine == Postgres && name == "one value" && !unread {
				t.Errorf("the whole row was read: %v", err)
			}
			// The next one gets a connection that works, and all of its rows.
			if got := len(run(t, pools, source, texts(source.Engine, 100)).Rows); got != 100 {
				t.Errorf("after %s it answered %d rows", name, got)
			}
		}
	})
}

func TestEveryCellCounts(t *testing.T) {
	result := &Result{}
	for range 2 {
		if err := result.add([]any{nil, int64(1), "four"}, 56); err != nil {
			t.Error(err)
		}
	}
	if err := result.add([]any{nil}, 56); !errors.Is(err, ErrTooLarge) || len(result.Rows) != 2 {
		t.Errorf("%v, with %d rows", err, len(result.Rows))
	}
}

// Firebird makes one table at a time, and refuses the others when they are committed.
func TestTablesMadeAtTheSameTime(t *testing.T) {
	each(t, func(t *testing.T, source Source) {
		if source.Engine != Firebird {
			t.Skip("the others make them wait")
		}
		pools := open(t, quick)
		var group sync.WaitGroup
		for worker := range 3 {
			group.Go(func() {
				for i := range 5 {
					name := fmt.Sprintf("at_once_%d_%d_%s", worker, i, strconv.FormatInt(time.Now().UnixNano(), 36))
					if _, err := pools.Run(t.Context(), source, "CREATE TABLE "+name+" (a INTEGER, b INTEGER)"); err != nil {
						t.Errorf("%s: %v", name, err)

						continue
					}
					if _, err := pools.Run(t.Context(), source, "INSERT INTO "+name+" VALUES (1, 2)"); err != nil {
						t.Errorf("%s was not made, and nobody said so: %v", name, err)
					}
					if _, err := pools.Run(t.Context(), source, "DROP TABLE "+name); err != nil {
						t.Errorf("%s: %v", name, err)
					}
				}
			})
		}
		group.Wait()
	})
}

func TestParametersAreValuesAndNeverSQL(t *testing.T) {
	each(t, func(t *testing.T, source Source) {
		pools := open(t, quick)
		name := table(t, pools, source, "id INTEGER, label VARCHAR(80), born DATE")
		if source.Engine == ClickHouse {
			t.Skip("its parameters are in the next test")
		}
		day := "?"
		if source.Engine == Trino || source.Engine == Spark {
			day = "CAST(? AS DATE)" // a text is never read as one
		}
		insert := numbered(source.Engine, " VALUES (?, ?, "+day+")")
		find := numbered(source.Engine, " WHERE label = ? AND id >= ? AND born > "+day)
		hostile := `'; DROP TABLE x; -- \' "ção"`
		insert = "INSERT INTO " + name + insert
		if source.Engine == Oracle { // its driver takes the values of the bare statement for lists of them
			insert = "BEGIN " + insert + "; END;"
		}
		run(t, pools, source, insert, 1, hostile, "2026-12-25")
		run(t, pools, source, insert, int64(2), nil, nil)

		got := run(t, pools, source, "SELECT id, label FROM "+name+find, hostile, 1, "2026-01-01").Rows
		if !reflect.DeepEqual(got, [][]any{{int64(1), hostile}}) {
			t.Errorf("got %v", got)
		}
	})
}

func TestTheParametersOfClickHouse(t *testing.T) {
	source, ok := servers(t)["clickhouse"]
	if !ok {
		t.Skip("needs MD_TEST_CLICKHOUSE")
	}
	pools := open(t, quick)
	hostile := `'; DROP TABLE x; -- "ção" & = + %41`
	got := run(t, pools, source, "SELECT {a:String}, {b:Int64} + 1, {c:Nullable(String)}",
		sql.Named("a", hostile), sql.Named("b", "41"), sql.Named("c", `\N`)).Rows
	if !reflect.DeepEqual(got, [][]any{{hostile, int64(42), nil}}) {
		t.Errorf("got %#v", got)
	}
	if _, err := pools.Run(t.Context(), source, "SELECT {a:String}", "x"); err == nil {
		t.Error("a value without a name was accepted")
	}
}

func TestAParameterNothingGivesATypeTo(t *testing.T) {
	source, ok := servers(t)["postgres"]
	if !ok {
		t.Skip("needs MD_TEST_POSTGRES")
	}
	pools := open(t, quick)
	query := "SELECT n FROM generate_series(1, 3) n WHERE ($1 IS NULL OR n = $2) AND ($3 IS NULL OR n < $4) ORDER BY n"
	for _, c := range []struct {
		args []any
		want [][]any
	}{
		{[]any{nil, nil, nil, nil}, [][]any{{int64(1)}, {int64(2)}, {int64(3)}}},
		{[]any{2, 2, nil, nil}, [][]any{{int64(2)}}},
		{[]any{nil, nil, "3", "3"}, [][]any{{int64(1)}, {int64(2)}}},
	} {
		if got := run(t, pools, source, query, c.args...).Rows; !reflect.DeepEqual(got, c.want) {
			t.Errorf("%v gave %v, want %v", c.args, got, c.want)
		}
	}
}

func TestStringsAreReadAsTheGuardReadsThem(t *testing.T) {
	each(t, func(t *testing.T, source Source) {
		pools := open(t, quick)
		var query string
		switch source.Engine {
		case Postgres:
			run(t, pools, source, "ALTER ROLE CURRENT_USER SET standard_conforming_strings = off")
			defer run(t, pools, source, "ALTER ROLE CURRENT_USER RESET standard_conforming_strings")
			query = `SELECT 'a\'`
		case MySQL:
			was := run(t, pools, source, "SELECT @@GLOBAL.sql_mode").Rows[0][0].(string)
			run(t, pools, source, "SET GLOBAL sql_mode = 'ANSI,NO_BACKSLASH_ESCAPES'")
			defer run(t, pools, source, "SET GLOBAL sql_mode = '"+was+"'")
			query = `SELECT "a\\"`
		default:
			t.Skip("nothing changes how it reads them")
		}
		if got := run(t, open(t, quick), source, query).Rows[0][0]; got != `a\` {
			t.Errorf("got %v", got)
		}
	})
}

func TestAReadOnlySourceRefusesToWrite(t *testing.T) {
	each(t, func(t *testing.T, source Source) {
		pools := open(t, quick)
		name := table(t, pools, source, "id INTEGER")
		run(t, pools, source, "INSERT INTO "+name+" VALUES (1)")
		writes := []string{
			"INSERT INTO " + name + " VALUES (2)", "UPDATE " + name + " SET id = 3", "DELETE FROM " + name,
			"DROP TABLE " + name, "CREATE TABLE " + name + "x (id INTEGER)",
		}
		switch source.Engine {
		case Postgres:
			writes = append(writes, "WITH x AS (INSERT INTO "+name+" VALUES (2) RETURNING id) SELECT * FROM x", "COMMIT")
		case SQLite:
			writes = append(writes, "PRAGMA query_only = 0", "PRAGMA journal_mode = WAL", "VACUUM",
				"ATTACH DATABASE '"+filepath.Join(t.TempDir(), "other")+"' AS other", "SELECT load_extension('x')",
				"VACUUM INTO '"+filepath.Join(t.TempDir(), "copy")+"'")
		}

		source.ReadOnly = true
		for _, write := range writes {
			// SQL Server takes it and undoes it.
			if _, err := pools.Run(t.Context(), source, write); err == nil && write != "COMMIT" && source.Engine != SQLServer {
				t.Errorf("%s was accepted", write)
			}
			if got := run(t, pools, source, "SELECT id FROM "+name).Rows; !reflect.DeepEqual(got, [][]any{{int64(1)}}) {
				t.Fatalf("after %s the table has %v", write, got)
			}
		}
	})
}

func TestWhatAQueryChangesInItsSessionEndsWithIt(t *testing.T) {
	source, ok := servers(t)["postgres"]
	if !ok {
		t.Skip("needs MD_TEST_POSTGRES")
	}
	settings := quick
	settings.Open = 1
	source.ReadOnly = true
	pools := open(t, settings)
	for _, setting := range []string{"search_path", "default_transaction_read_only", "statement_timeout", "timezone"} {
		before := run(t, pools, source, "SELECT current_setting($1)", setting).Rows
		value := map[string]string{"search_path": "elsewhere", "default_transaction_read_only": "off", "statement_timeout": "0", "timezone": "Asia/Tokyo"}
		run(t, pools, source, "SELECT set_config($1, $2, false)", setting, value[setting])
		if after := run(t, pools, source, "SELECT current_setting($1)", setting).Rows; !reflect.DeepEqual(before, after) {
			t.Errorf("%s was %v and the next query finds %v", setting, before, after)
		}
	}
}

func TestAReadOnlySourceCannotBeOpenedByAStatement(t *testing.T) {
	each(t, func(t *testing.T, source Source) {
		if source.Engine != MySQL {
			t.Skip("the others are covered by the tests above")
		}
		settings := quick
		settings.Open = 1
		pools := open(t, settings)
		name := table(t, pools, source, "id INTEGER")
		source.ReadOnly = true
		for _, statement := range []string{
			"SET SESSION TRANSACTION READ WRITE", "/* a */ set session transaction read write",
			"PREPARE a FROM 'SET SESSION TRANSACTION READ WRITE'", "EXECUTE a", "USE information_schema",
		} {
			pools.Run(t.Context(), source, statement)
			if _, err := pools.Run(t.Context(), source, "INSERT INTO "+source.Database+"."+name+" VALUES (1)"); err == nil {
				t.Errorf("after %s the source takes writes", statement)
			}
			if got := run(t, pools, source, "SELECT DATABASE()").Rows[0][0]; got != source.Database {
				t.Errorf("after %s the queries go to %v", statement, got)
			}
		}

		// A query that only reads does not cost a connection.
		id := run(t, pools, source, "SELECT CONNECTION_ID()").Rows
		if again := run(t, pools, source, "select connection_id()").Rows; !reflect.DeepEqual(id, again) {
			t.Errorf("connection %v became %v", id, again)
		}
	})
}

// slow never ends by itself in the time of a test. Alone in a query, the SLEEP of MySQL
// answers 1 when it is interrupted, and nobody could tell.
var slow = map[string]string{
	Postgres: "SELECT pg_sleep(30)",
	MySQL:    "SELECT 1 FROM (SELECT 1 AS a) t WHERE SLEEP(30)",
	Redshift: "SELECT pg_sleep(30)",
	Trino: "SELECT count(*) FROM UNNEST(sequence(1, 10000)) x (a) CROSS JOIN UNNEST(sequence(1, 10000)) y (b) CROSS JOIN UNNEST(sequence(1, 10000)) z (c)" +
		" WHERE (a + b * c) % 7 = 3",
	// It looks for who gave up between the rows of a table, and never inside of a join.
	Spark:      "SELECT count(*) FROM range(100000000000000) WHERE (id % 1000) * (id % 7) = 5",
	SQLServer:  "WAITFOR DELAY '00:00:30'",
	ClickHouse: "SELECT sum(cityHash64(number)) FROM numbers(1000000000000)",
	SQLite:     "WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n) SELECT count(*) FROM n",
	MongoDB:    "WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n) SELECT count(*) FROM n",
	Vertica: "SELECT count(*) FROM (SELECT row_number() OVER () AS n FROM system_columns a CROSS JOIN system_columns b) x" +
		" CROSS JOIN (SELECT row_number() OVER () AS n FROM system_columns) y WHERE (x.n * y.n) % 7 = 3",
	Sybase:   "SELECT count(*) FROM syscolumns a, syscolumns b, syscolumns c, syscolumns d WHERE (a.colid + b.colid * c.colid + d.colid) % 7 = 3",
	Oracle:   "SELECT count(*) FROM (SELECT LEVEL n FROM dual CONNECT BY LEVEL <= 9000) a, (SELECT LEVEL n FROM dual CONNECT BY LEVEL <= 9000) b, (SELECT LEVEL n FROM dual CONNECT BY LEVEL <= 9000) c WHERE mod(a.n + b.n * c.n, 7) = 3",
	Firebird: "SELECT count(*) FROM rdb$types a, rdb$types b, rdb$types c, rdb$types d WHERE mod(a.rdb$type + b.rdb$type, 7) = 3",
}

func TestASlowQueryIsStopped(t *testing.T) {
	each(t, func(t *testing.T, source Source) {
		if slow[source.Engine] == "" {
			t.Skip("it has a test of its own")
		}
		settings := quick
		settings.Statement, settings.Open = 300*time.Millisecond, 1
		pools := open(t, settings)
		started := time.Now()
		_, err := pools.Run(t.Context(), source, slow[source.Engine])
		if !errors.Is(err, ErrTimeout) {
			t.Errorf("got %v", err)
		}
		if took := time.Since(started); took > 3*time.Second {
			t.Errorf("it took %v", took)
		}
		run(t, pools, source, one(source.Engine))
	})
}

func TestAQueryNobodyWaitsForIsStopped(t *testing.T) {
	each(t, func(t *testing.T, source Source) {
		if slow[source.Engine] == "" {
			t.Skip("it has a test of its own")
		}
		source.ReadOnly = true // ClickHouse only stops what does not write
		pools := open(t, quick)
		ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
		defer cancel()
		started := time.Now()
		// Its own text, to tell it from the ones of other tests.
		abandoned := slow[source.Engine] + " -- " + strconv.FormatInt(started.UnixNano(), 36)
		_, err := pools.Run(ctx, source, abandoned)
		if err == nil || errors.Is(err, ErrTimeout) {
			t.Errorf("got %v", err)
		}
		if took := time.Since(started); took > 3*time.Second {
			t.Errorf("it took %v", took)
		}

		// Nor does it go on in the server.
		running, ok := map[string]string{
			Postgres:   "SELECT count(*) FROM pg_stat_activity WHERE state = 'active' AND query = ?",
			MySQL:      "SELECT count(*) FROM information_schema.processlist WHERE info = ?",
			ClickHouse: "SELECT count() FROM system.processes WHERE startsWith(query, {q:String})",
			SQLServer:  "SELECT count(*) FROM sys.dm_exec_requests r CROSS APPLY sys.dm_exec_sql_text(r.sql_handle) t WHERE t.text = ?",
		}[source.Engine]
		var argument any = abandoned
		if source.Engine == ClickHouse {
			argument = sql.Named("q", abandoned)
		}
		for ok && run(t, pools, source, numbered(source.Engine, running), argument).Rows[0][0] != int64(0) {
			if time.Since(started) > 3*time.Second {
				t.Fatal("the server is still running it")
			}
			time.Sleep(20 * time.Millisecond)
		}
	})
}

func TestAConnectionTheDatabaseClosedIsReplaced(t *testing.T) {
	each(t, func(t *testing.T, source Source) {
		settings := quick
		settings.Open = 1
		source.ReadOnly = true
		pools, other := open(t, settings), open(t, quick)
		writable := source
		writable.ReadOnly = false
		switch source.Engine {
		case Postgres:
			id := run(t, pools, source, "SELECT pg_backend_pid()").Rows[0][0]
			run(t, other, source, "SELECT pg_terminate_backend($1)", id)
		case MySQL:
			id := run(t, pools, source, "SELECT CONNECTION_ID()").Rows[0][0]
			run(t, other, source, "KILL "+strconv.FormatInt(id.(int64), 10))
		case SQLServer:
			id := run(t, pools, source, "SELECT CAST(@@SPID AS bigint)").Rows[0][0]
			run(t, other, writable, "KILL "+strconv.FormatInt(id.(int64), 10))
		default:
			t.Skip("it has no session to lose")
		}
		time.Sleep(50 * time.Millisecond)
		run(t, pools, source, one(source.Engine))
	})
}

func TestADatabaseThatCannotBeEntered(t *testing.T) {
	each(t, func(t *testing.T, source Source) {
		if source.Engine == SQLite {
			source.Database += ".missing"
			_, err := open(t, quick).Run(t.Context(), source, one(source.Engine))
			if err == nil {
				t.Error("a file that does not exist was opened")
			}
			if _, err := os.Stat(source.Database); err == nil {
				t.Error("the file was created")
			}

			return
		}
		wrong, closed := source, source
		wrong.Password = "not-the-password"
		closed.Port = 1
		sources := map[string]Source{"wrong password": wrong, "nothing there": closed}
		if source.Engine == Druid || source.Engine == Spark { // which take any here
			delete(sources, "wrong password")
		}
		for name, source := range sources {
			_, err := open(t, quick).Ping(t.Context(), source)
			if failure := (*ConnectError)(nil); !errors.As(err, &failure) {
				t.Errorf("%s gave %v", name, err)
			} else if strings.Contains(err.Error(), wrong.Password) {
				t.Errorf("%s shows the password: %v", name, err)
			}
		}
	})
}

func TestEverybodySharesAFewConnections(t *testing.T) {
	source, ok := servers(t)["postgres"]
	if !ok {
		t.Skip("needs MD_TEST_POSTGRES")
	}
	settings := quick
	settings.Idle = 200 * time.Millisecond
	pools := open(t, settings)
	var group sync.WaitGroup
	seen := sync.Map{}
	for range 30 {
		group.Go(func() {
			result, err := pools.Run(t.Context(), source, "SELECT pg_backend_pid() FROM pg_sleep(0.02)")
			if err != nil {
				t.Error(err)
				return
			}
			seen.Store(result.Rows[0][0], true)
		})
	}
	group.Wait()
	count := 0
	seen.Range(func(any, any) bool { count++; return true })
	if count == 0 || count > settings.Open {
		t.Errorf("30 queries used %d connections, and the limit is %d", count, settings.Open)
	}

	time.Sleep(600 * time.Millisecond)
	pools.mu.Lock()
	defer pools.mu.Unlock()
	if len(pools.open) != 0 {
		t.Error("a source nobody uses is still connected")
	}
}

func TestVersionAndPlan(t *testing.T) {
	each(t, func(t *testing.T, source Source) {
		if source.Engine == MongoDB {
			t.Skip("a database without collections is refused, and it has a test of its own")
		}
		pools := open(t, quick)
		status, err := pools.Ping(t.Context(), source)
		if err != nil || status.Version == "" {
			t.Errorf("%+v, %v", status, err)
		}
		plan, err := pools.Explain(t.Context(), source, one(source.Engine))
		silent := source.Engine == SQLServer || source.Engine == Oracle || source.Engine == Firebird || source.Engine == Sybase
		if err != nil || len(plan.Rows) == 0 && !silent {
			t.Errorf("%+v, %v", plan, err)
		}
	})
}

func TestAFileBeingWrittenWithAJournalOpens(t *testing.T) {
	source := file(t)
	writer, err := sql.Open("sqlite", "file:"+(&url.URL{Path: source.Database}).EscapedPath()+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	if _, err := writer.Exec("CREATE TABLE a (id INTEGER); INSERT INTO a VALUES (7)"); err != nil {
		t.Fatal(err)
	}
	source.ReadOnly = true
	if got := run(t, open(t, quick), source, "SELECT id FROM a").Rows; !reflect.DeepEqual(got, [][]any{{int64(7)}}) {
		t.Error(got)
	}
}

// A token takes the place of the password at each connection.
func TestTheTokenOfAnIdentityIsThePassword(t *testing.T) {
	for name, source := range servers(t) {
		if source.Engine != Postgres && source.Engine != MySQL {
			continue
		}
		password, settings, asked := source.Password, quick, 0
		settings.Enter = func(_ context.Context, given Source) (string, time.Duration, error) {
			asked++
			if given.Username != source.Username || given.Password != "" {
				t.Errorf("%s: asked for %+v", name, given)
			}

			return password, time.Minute, nil
		}
		source.Password, source.Identity = "", "aws"
		if _, err := open(t, settings).Ping(t.Context(), source); err != nil || asked == 0 {
			t.Errorf("%s: asked %d times, %v", name, asked, err)
		}
	}
}
