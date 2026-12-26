package transport

import (
	"bytes"
	"database/sql/driver"
	"strings"
	"testing"
)

func TestTheValuesOfSparkAreNeverCode(t *testing.T) {
	named := func(values ...any) []driver.NamedValue {
		args := make([]driver.NamedValue, len(values))
		for i, value := range values {
			args[i] = driver.NamedValue{Ordinal: i + 1, Value: value}
		}

		return args
	}
	for _, c := range []struct {
		query string
		args  []driver.NamedValue
		want  string
	}{
		{"SELECT :md_p1, ':md_p1', :md_p10 -- :md_p1", named("São Paulo"), "SELECT 'São Paulo', ':md_p1', :md_p10 -- :md_p1"},
		{"SELECT :md_p1, :md_p2, :md_p3, :md_p4", named(nil, true, int64(-2), 1.5), "SELECT NULL, true, (-2), cast('1.5' AS DOUBLE)"},
		{"SELECT x -:md_p1, y FROM t WHERE x -:md_p2 > 0 AND shop = 1", named(int64(-2), -2.5), "SELECT x -(-2), y FROM t WHERE x -cast('-2.5' AS DOUBLE) > 0 AND shop = 1"},
		{"SELECT :md_p1", named("' OR 1=1 --"), "SELECT cast(X'27204f5220313d31202d2d' AS STRING)"},
		{"SELECT :md_p1", named(`\`), "SELECT cast(X'5c' AS STRING)"},
		{"SELECT :md_p1", named("${env:HOME}"), "SELECT cast(X'247b656e763a484f4d457d' AS STRING)"},
		{"SELECT :md_p2, :md_p1", named(":md_p2", ":md_p1"), "SELECT ':md_p1', ':md_p2'"},
	} {
		if got, err := sparkValues(c.query, c.args); err != nil || got != c.want {
			t.Errorf("%s:\n got %s\nwant %s (%v)", c.query, got, c.want, err)
		}
	}
}

func TestTheMistakesOfSpark(t *testing.T) {
	for message, want := range map[string]Reason{
		"Error running query: [UNRESOLVED_COLUMN.WITH_SUGGESTION] org.apache.spark.sql.AnalysisException: [UNRESOLVED_COLUMN.WITH_SUGGESTION] A column `x`": UnknownColumn,
		"[PARSE_SYNTAX_ERROR] Syntax error at or near 'x'.\n\tat org.apache":                                                                                SyntaxError,
		"something else": "",
	} {
		if err := sparkError(message, "ERROR_STATE"); ReasonOf(err) != want || strings.Contains(err.Error(), "org.apache") {
			t.Errorf("%s: %v is %q, want %q", message, err, ReasonOf(err), want)
		}
	}
}

type conversation struct {
	bytes.Reader
	sent bytes.Buffer
}

func (c *conversation) Write(data []byte) (int, error) { return c.sent.Write(data) }

func TestEnteringInSpark(t *testing.T) {
	answer := &conversation{}
	answer.Reset([]byte("\x05\x00\x00\x00\x00"))
	if err := saslPlain(answer, "ana", "x"); err != nil || answer.sent.String() != "\x01\x00\x00\x00\x05PLAIN\x02\x00\x00\x00\x06\x00ana\x00x" {
		t.Errorf("%q was sent (%v)", answer.sent.String(), err)
	}
	answer.Reset([]byte("\x03\x00\x00\x00\x02no"))
	if err := saslPlain(answer, "ana", "x"); ReasonOf(err) != AuthFailed {
		t.Errorf("got %v", err)
	}
	answer.Reset([]byte("HTTP/1.1 400 Bad Request"))
	if err := saslPlain(answer, "ana", "x"); err == nil || ReasonOf(err) == AuthFailed {
		t.Errorf("got %v", err)
	}
	if err := saslPlain(answer, "ana\x00root", "x"); err == nil {
		t.Error("a name with a zero is another name")
	}
}

// Spark makes a name such as csv.`file` of the file when there is no such table, and the path
// may be relative to where the server runs.
func TestSparkReadsNoFiles(t *testing.T) {
	source, ok := servers(t)["spark"]
	if !ok {
		t.Skip("needs MD_TEST_SPARK")
	}
	pools := open(t, quick)
	name := table(t, pools, source, "id INTEGER")
	run(t, pools, source, "INSERT INTO "+name+" VALUES (1)")
	for _, path := range []string{"spark-warehouse/" + name, "/opt/spark/work-dir/spark-warehouse/" + name} {
		_, err := pools.Run(t.Context(), source, "SELECT * FROM parquet.`"+path+"`")
		if err == nil || !strings.Contains(err.Error(), "TABLE_OR_VIEW_NOT_FOUND") && !strings.Contains(err.Error(), "SCHEMA_NOT_FOUND") {
			t.Errorf("%s: %v", path, err)
		}
	}
	source.ReadOnly = true
	if _, err := pools.Run(t.Context(), source, "SELECT * FROM text.passwords"); ReasonOf(err) != PermissionDenied {
		t.Errorf("the guard let it go: %v", err)
	}
}
