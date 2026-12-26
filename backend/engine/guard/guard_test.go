package guard

import (
	"encoding/json/v2"
	"errors"
	"regexp"
	"strings"
	"testing"

	"app/engine/failure"
	"app/engine/reference"
	"app/engine/sqltext"
)

// Where the answer is not the recorded one, and why. All of them are refused.
var changed = map[reading]string{
	{"", "SELECT into, copy, merge, lock, call FROM t"}:      "INTO creates a table when the session is not read-only",
	{"", "SELECT $q$a;b$q$ FROM t"}:                          "for another reason: some versions of MySQL read a string there",
	{"snowflake", "select `delete`, `create` from `orders`"}: "Snowflake has no names in backticks",
}

type reading struct{ engine, sql string }

func TestEveryRecordedStatement(t *testing.T) {
	t.Run("Validate", func(t *testing.T) {
		reference.Each(t, "SqlGuard.validate", func(t *testing.T, c reference.Case) { compare(t, c, Validate) })
	})
	t.Run("AssertRead", func(t *testing.T) {
		reference.Each(t, "WarehouseReadGuard.assertRead", func(t *testing.T, c reference.Case) { compare(t, c, AssertRead) })
	})
}

func compare(t *testing.T, c reference.Case, check func(sql, engine string) error) {
	t.Helper()
	var sql, engine string
	if err := errors.Join(json.Unmarshal(c.In["sql"], &sql), json.Unmarshal(c.In["engine"], &engine)); err != nil {
		t.Fatal(err)
	}
	err := check(sql, engine)
	if changed[reading{engine, sql}] != "" {
		if err == nil {
			t.Errorf("%q was accepted", sql)
		}
		return
	}

	want := reference.Error{}
	if c.Error != nil {
		want = *c.Error
	}
	got := reference.Error{}
	if failed, ok := errors.AsType[*failure.Error](err); ok {
		details, _ := json.Marshal(failed.Details)
		got = reference.Error{Code: failed.Code, Status: failed.Status, Message: failed.Message, Details: details}
	} else if err != nil {
		got.Message = err.Error()
	}
	if got.Code != want.Code || got.Status != want.Status || got.Message != want.Message || string(got.Details) != string(want.Details) {
		t.Errorf("%q on %q:\n got %+v %s\nwant %+v %s", sql, engine, got, got.Details, want, want.Details)
	}
}

func TestAccepted(t *testing.T) {
	for _, c := range []struct{ engine, sql string }{
		{"mysql", `SELECT 'it\'s', "a\"b"`},
		{"mysql", "SELECT REPLACE(a, 'x', 'y'), TRUNCATE(b, 2), INSERT(c, 1, 2, 'z') FROM t"},
		{"bigquery", "SELECT * REPLACE (a / 2 AS a) FROM t"},
		{"pgsql", `SELECT "delete", "into", t.into FROM t`},
		{"pgsql", "SELECT sleep, benchmark FROM nights"},
		{"pgsql", "SELECT pg_get_viewdef('v'), pg_size_pretty(pg_total_relation_size('t')), pg_typeof(a) FROM t"},
		{"pgsql", "SELECT (a + b) * (c) FROM (SELECT 1 AS a) x;"},
		{"sqlsrv", "SELECT [merge], [open] FROM t"},
		{"clickhouse", "SELECT url, file FROM t ORDER BY a"},
		{"vertica", "SELECT add_months(a, 1), datediff('day', a, b), export FROM t"},
		{"druid", "SELECT TIME_FLOOR(__time, 'P1D'), lookup(a, 'b') FROM t"},
		{"sybase", "SELECT [use], str_replace(a, 'x', null) FROM t"},
		{"clickhouse", "SELECT format, a FROM t"},
		{"snowflake", "SELECT $1, $2 FROM t"},
		{"", "SELECT a FROM t WHERE b = :b"},
		{"oracle", "SELECT dbms_lob.substr(note, 100, 1), t.sys, v$name FROM t WHERE a = :1"},
		{"oracle", "SELECT t.htp FROM t, u WHERE t.id = u.owa (+)"},
		{"spark", "SELECT t.`cpf/cnpj`, transform_id, left(a, 2) FROM shop.t LATERAL VIEW explode(b) x AS c"},
		{"spark", "SELECT a, json.b, count(text.c) FROM (SELECT 1) json JOIN u text ON json.a = text.a WHERE json.b > 1 GROUP BY json.a"},
		{"databricks", "SELECT * FROM main.delta.orders"},
		{"databricks", `SELECT "it's", 'a\'b' FROM main.shop.t`},
		{"athena", "SELECT approx_distinct(a) FROM t"},
		{"firebird", "SELECT FIRST 10 a, next, t.value FROM t WITH LOCK"},
	} {
		if err := Validate(c.sql, c.engine); err != nil {
			t.Errorf("%s refused %q: %v", c.engine, c.sql, err)
		}
	}
}

func TestRefused(t *testing.T) {
	for _, c := range []struct{ engine, sql, keyword string }{
		{"pgsql", "SELECT 1 INTO t2", "into"},
		{"pgsql", "SELECT 1.INTO t2", "into"},
		{"pgsql", "SELECT 1into t2", "into"},
		{"sqlsrv", "SELECT 1.5e3into t2", "into"},
		{"sqlsrv", "SELECT 0xASHUTDOWN", "shutdown"},
		{"pgsql", `SELECT 1e'\'' , pg_sleep(1) -- '`, "pg_sleep"},
		{"pgsql", "SELECT a AS into FROM t", "into"},
		{"mysql", "SELECT a FROM t INTO outfile 'x'", "into outfile"},
		{"pgsql", "WITH x AS (SELECT 1) UPDATE t SET a = 1", "update"},
		{"pgsql", "WITH x AS (merge INTO t) SELECT 1", "merge"},
		{"sqlite", "WITH x AS (SELECT 1) REPLACE INTO t SELECT 1", "replace"},
		{"pgsql", "SELECT 1 FROM t WHERE ınsert = 1", "insert"},
		{"sqlsrv", "SELECT 1 EXEC p", "exec"},
		{"sqlsrv", "SELECT * FROM OPENQUERY(s, 'x')", "openquery"},
		{"snowflake", "SELECT SYSTEM$WAIT(1)", "system"},
		{"snowflake", "WITH p AS PROCEDURE () SELECT 1", "procedure"},
		{"bigquery", "SELECT * FROM EXTERNAL_QUERY('c', 'x')", "external_query"},
		{"clickhouse", "SELECT * FROM url('x')", "url"},
		{"clickhouse", "SELECT * FROM icebergS3('x')", "icebergs3"},
		{"clickhouse", "SELECT sleepEachRow(1)", "sleepeachrow"},
		{"clickhouse", "SELECT 1 FORMAT CSV SETTINGS a = 1", "format"},
		{"clickhouse", "SELECT 1 FORMAT `CSV`", "format"},
		{"pgsql", "SELECT dblink_connect('x')", "dblink_connect"},
		{"pgsql", "SELECT pg_ls_dir ('x')", "pg_ls_dir"},
		{"pgsql", "SELECT * FROM pgr_dijkstra('SELECT 1', 1, 2)", "pgr_dijkstra"},
		{"pgsql", "SELECT * FROM xpath_table('id', 'x', 't', '/a', 'true') AS t(id int)", "xpath_table"},
		{"pgsql", `SELECT "lo_import"('x')`, "lo_import"},
		{"pgsql", `SELECT u&"x"`, "u&"},
		{"oracle", "SELECT utl_http.request('http://x') FROM dual", "utl_http"},
		{"oracle", `SELECT "UTL_HTTP"."REQUEST"('http://x') FROM dual`, "utl_http"},
		{"oracle", "SELECT sys.utl_inaddr.get_host_address('x') FROM dual", "sys"},
		{"oracle", "SELECT httpuritype('http://x').getclob() FROM dual", "httpuritype"},
		{"oracle", "SELECT dbms_xmlgen.getxml('SELECT 1 FROM dual') FROM dual", "dbms_xmlgen"},
		{"oracle", "SELECT * FROM orders@other", "@"},
		{"oracle", "SELECT other.utl_http.request('http://x') FROM dual", "utl_http"},
		{"oracle", `SELECT other."DBMS_XMLGEN".getxml('SELECT 1 FROM dual') FROM dual`, "dbms_xmlgen"},
		{"oracle", "SELECT other.apex_web_service.make_rest_request('http://x') FROM dual", "apex_web_service"},
		{"oracle", "SELECT other.owa_util.get_cgi_env('x') FROM dual", "owa_util"},
		{"oracle", "SELECT other.htp.p('x') FROM dual", "htp"},
		{"oracle", "SELECT other.htf.bold('x') FROM dual", "htf"},
		{"oracle", "SELECT other.httpuritype('http://x').getclob() FROM dual", "httpuritype"},
		{"oracle", "SELECT xmlparse(document '<!DOCTYPE x SYSTEM \"http://x\"><x/>') FROM dual", "xmlparse"},
		{"oracle", "SELECT ids.nextval FROM dual", "nextval"},
		{"oracle", "WITH FUNCTION f RETURN NUMBER IS PRAGMA AUTONOMOUS_TRANSACTION", "function"},
		{"spark", "SELECT java_method('java.lang.Runtime', 'getRuntime')", "java_method"},
		{"spark", "SELECT TRANSFORM(a) USING 'cat' AS (b) FROM t", "transform"},
		{"spark", "SELECT * FROM parquet.`/etc/x`", "path"},
		{"spark", "SELECT * FROM t, (text.passwords)", "path"},
		{"spark", "SELECT * FROM t WHERE a IN (TABLE `csv`.x)", "path"},
		{"databricks", "SELECT * FROM t LEFT JOIN delta.`relative` d ON 1 = 1", "path"},
		{"motherduck", "SELECT * FROM 's3://a/b.parquet'", "path"},
		{"motherduck", `SELECT * FROM "https://a/b.csv"`, "path"},
		{"motherduck", "SELECT * FROM t, 'b.csv'", "path"},
		{"motherduck", "SELECT * FROM (t JOIN 'b.csv' ON true)", "path"},
		{"motherduck", "WITH a AS (SUMMARIZE 'b.csv') SELECT * FROM a", "path"},
		{"motherduck", "SELECT * FROM read_csv('https://a')", "read_csv"},
		{"motherduck", "SELECT getenv('HOME')", "getenv"},
		{"motherduck", `SELECT * FROM "postgres_scan"('host=a', 'b', 'c')`, "postgres_scan"},
		{"databricks", "SELECT * FROM `org.apache.spark.sql.parquet`.`s3://x/y`", "path"},
		{"databricks", "SELECT * FROM identifier('delta.`/x`')", "identifier"},
		{"databricks", "SELECT ai_query('model', secret('a', 'b'))", "ai_query"},
		{"athena", "WITH FUNCTION f() RETURNS int RETURN 1 SELECT f()", "function"},
		{"druid", `SELECT * FROM TABLE(EXTERN('{"type":"http"}', '{"type":"json"}')) EXTEND (a VARCHAR)`, "extern"},
		{"druid", "SELECT * FROM TABLE(HTTP(uris => ARRAY['http://10.0.0.1/']))", "http"},
		{"vertica", "SELECT drop_partitions('t', 1, 2)", "drop_partitions"},
		{"vertica", "SELECT set_config_parameter('a', 1)", "set_config_parameter"},
		{"vertica", "SELECT export_objects('/tmp/x', 'public')", "export_objects"},
		{"sybase", "SELECT 1 exec sp_who", "exec"},
		{"sybase", "SELECT 1 commit", "commit"},
		{"sybase", "SELECT 1 use master", "use"},
		{"firebird", "SELECT gen_id(ids, 1) FROM rdb$database", "gen_id"},
		{"firebird", "SELECT NEXT VALUE FOR ids FROM rdb$database", "next value for"},
		{"firebird", "SELECT rdb$set_context('USER_SESSION', 'a', 'b') FROM rdb$database", "set_context"},
	} {
		err := Validate(c.sql, c.engine)
		refused, ok := errors.AsType[*failure.Error](err)
		if !ok {
			t.Errorf("%s accepted %q (%v)", c.engine, c.sql, err)
			continue
		}
		if keyword, _ := refused.Details.Get("keyword"); keyword != c.keyword {
			t.Errorf("%s: %q was refused for %v, want %s", c.engine, c.sql, err, c.keyword)
		}
	}
	for _, sql := range []string{"SELECT 1)", "SELECT (1", "SELECT 1) AS a, (SELECT 2"} {
		if err := Validate(sql, "pgsql"); err == nil {
			t.Errorf("%q was accepted", sql)
		}
	}
	if err := AssertRead("SELECT 1", "mysql"); err == nil {
		t.Error("MySQL is not a warehouse")
	}
	if err := AssertRead("SELECT (1", "bigquery"); err == nil {
		t.Error("an open parenthesis was accepted")
	}
}

// The verdict is compared with a second, much simpler reading of the same text.
func FuzzValidate(f *testing.F) {
	for _, seed := range []string{
		"SELECT a, 'b;' FROM t; -- c", "WITH x AS (SELECT 1) SELECT * FROM x", "SELECT 1; DROP TABLE t",
		"SELECT /* a */ \"b\" INTO c", "SELECT E'a' $$b$$ [c] `d` # e\n", "SELECT insert(1), t.into",
	} {
		f.Add(seed)
	}
	write := regexp.MustCompile(`(?i)\b(update|delete|drop|alter|create|grant|revoke|vacuum|(insert|replace|truncate)\b\s*[^\s(]|into\s+(out|dump)file)\b`)
	f.Fuzz(func(t *testing.T, sql string) {
		for _, engine := range []string{"mysql", "pgsql", "sqlite", "sqlsrv", "clickhouse", "bigquery", "snowflake", "oracle", "firebird", "redshift", "trino", "spark", "druid", "vertica", "sybase", ""} {
			if Validate(sql, engine) != nil {
				continue
			}
			if limited, err := sqltext.Limited(sql, engine, 10); err != nil {
				t.Fatalf("%s accepted %q, which cannot be limited: %v", engine, sql, err)
			} else if err := Validate(limited, engine); err != nil && engine != "" && engine != "sqlsrv" {
				// SQL Server gets a SET before it, and an unknown engine has many ways to read.
				t.Fatalf("%s accepted %q, but not %q: %v", engine, sql, limited, err)
			}
			for _, dialect := range sqltext.Dialects(engine) {
				pieces, err := dialect.Split(sql)
				if err != nil {
					t.Fatalf("%s accepted %q, which it cannot read: %v", engine, sql, err)
				}
				var code strings.Builder
				for _, piece := range pieces {
					switch piece.Kind {
					case sqltext.Code:
						code.WriteString(piece.Text)
					case sqltext.Quoted:
						code.WriteString(" '' ")
					case sqltext.Comment:
						code.WriteByte(' ')
					}
				}
				text := strings.TrimSpace(code.String())
				if strings.Contains(strings.TrimSuffix(text, ";"), ";") {
					t.Fatalf("%s accepted two statements: %q", engine, sql)
				}
				if found := write.FindString(text); found != "" {
					t.Fatalf("%s accepted %q in %q", engine, found, sql)
				}
				if start := strings.ToLower(text[:min(6, len(text))]); start != "select" && !strings.HasPrefix(start, "with") {
					t.Fatalf("%s accepted %q", engine, sql)
				}
			}
		}
	})
}
