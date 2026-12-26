package transport

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// coordinator is a server that answers as Trino does.
func coordinator(t *testing.T, answer http.HandlerFunc) Source {
	t.Helper()
	server := httptest.NewServer(answer)
	t.Cleanup(server.Close)
	host, port, _ := net.SplitHostPort(server.Listener.Addr().String())
	number, _ := strconv.Atoi(port)

	return Source{Engine: Trino, Host: host, Port: number, Database: "hive", Schema: "Sales", Username: "ana", PlainText: true, ReadOnly: true}
}

func TestTheProtocolOfTrino(t *testing.T) {
	busy := true
	source := coordinator(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch r.Method + " " + r.URL.RequestURI() {
		case "POST /v1/statement":
			if want := `EXECUTE IMMEDIATE 'select ? as a, ''x'' from t where b = ?' USING '''; DROP TABLE x; -- \', NULL`; string(body) != want {
				t.Errorf("it was asked %s", body)
			}
			for name, want := range map[string]string{"User": "ana", "Catalog": "hive", "Schema": "sales", "Time-Zone": "UTC"} {
				if got := r.Header.Get("X-Trino-" + name); got != want {
					t.Errorf("%s is %q", name, got)
				}
			}
			// The name that it has inside is not the one that we reach it by.
			io.WriteString(w, `{"id":"q","nextUri":"http://coordinator.internal:9999/v1/statement/queued/q/1?slug=a"}`)
		case "GET /v1/statement/queued/q/1?slug=a":
			if busy {
				busy = false
				w.WriteHeader(http.StatusServiceUnavailable)

				return
			}
			io.WriteString(w, `{"nextUri":"http://coordinator.internal:9999/v1/statement/executing/q/2","columns":[
				{"name":"n","type":"bigint"},{"name":"d","type":"decimal(20,2)"},{"name":"r","type":"double"},{"name":"at","type":"timestamp(6) with time zone"},
				{"name":"clock","type":"timestamp(3)"},{"name":"b","type":"varbinary"},{"name":"list","type":"array(bigint)"}],
				"data":[[9007199254740993,"1.10",2,"2026-12-25 10:20:30.500000 America/Sao_Paulo","2026-12-25 10:20:30.000","b2k=",[1, 2]]]}`)
		case "GET /v1/statement/executing/q/2":
			io.WriteString(w, `{"data":[[1,null,"NaN","2026-12-25 10:20:30.000000 +05:30",null,null,null]]}`)
		default:
			t.Errorf("it was asked %s %s", r.Method, r.URL)
		}
	})
	got := run(t, open(t, quick), source, "select ? as a, 'x' from t where b = ?", `'; DROP TABLE x; -- \`, nil)
	want := [][]any{
		{int64(9007199254740993), "1.10", 2.0, "2026-12-25 10:20:30.5 -03:00", "2026-12-25 10:20:30", "oi", "[1,2]"},
		{int64(1), nil, "NaN", "2026-12-25 10:20:30 +05:30", nil, nil, nil},
	}
	if !reflect.DeepEqual(got.Rows, want) || got.Columns[1].Type != "DECIMAL(20,2)" {
		t.Errorf("got %v of %v", got.Rows, got.Columns)
	}
}

func TestAnAnswerOfTrinoThatNobodyWantsIsStopped(t *testing.T) {
	var stopped atomic.Int32
	source := coordinator(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			stopped.Add(1)

			return
		}
		if r.Method == http.MethodGet {
			time.Sleep(50 * time.Millisecond)
		}
		io.WriteString(w, `{"nextUri":"http://x/v1/statement/executing/q/2","columns":[{"name":"n","type":"bigint"}],"data":[[1],[2],[3]]}`)
	})
	settings := quick
	settings.Rows, settings.Statement = 2, 200*time.Millisecond
	pools := open(t, settings)
	if got := len(run(t, pools, source, "select n from t").Rows); got != 2 || stopped.Load() != 1 {
		t.Errorf("%d rows, and it was stopped %d times", got, stopped.Load())
	}
	_, err := pools.Stream(t.Context(), source, "select n from t", nil, func([]Column, []any) error { return nil })
	if !errors.Is(err, ErrTimeout) || stopped.Load() != 2 {
		t.Errorf("%v, and it was stopped %d times", err, stopped.Load())
	}
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Millisecond)
	defer cancel()
	_, err = pools.Stream(ctx, source, "select n from t", nil, func([]Column, []any) error { return nil })
	if err == nil || errors.Is(err, ErrTimeout) || stopped.Load() != 3 {
		t.Errorf("%v, and it was stopped %d times", err, stopped.Load())
	}
}

func TestWhatGoesWrongInTrino(t *testing.T) {
	for body, want := range map[string]Reason{
		`{"error":{"message":"line 1:8: Column 'x' cannot be resolved","errorName":"COLUMN_NOT_FOUND"}}`: UnknownColumn,
		`{"error":{"message":"mismatched input","errorName":"SYNTAX_ERROR"}}`:                            SyntaxError,
		`{"error":{"message":"Access Denied","errorName":"PERMISSION_DENIED"}}`:                          PermissionDenied,
		`{"error":{"message":"Catalog 'x' not found","errorName":"CATALOG_NOT_FOUND"}}`:                  UnknownDatabase,
		`{"error":{"message":"too long","errorName":"EXCEEDED_TIME_LIMIT"}}`:                             TimedOut,
		`{"nextUri":"http://x/v1/query/other"}`:                                                          "",
		`<html>`:                                                                                         "",
		"401":                                                                                            AuthFailed,
	} {
		source := coordinator(t, func(w http.ResponseWriter, r *http.Request) {
			if body == "401" {
				w.WriteHeader(http.StatusUnauthorized)
			}
			io.WriteString(w, body)
		})
		_, err := open(t, quick).Run(t.Context(), source, "select x from t")
		if err == nil || ReasonOf(err) != want {
			t.Errorf("%s: %v is %q, want %q", body, err, ReasonOf(err), want)
		}
	}
}

func TestTrinoNeverSendsAWriteNorAPasswordInTheClear(t *testing.T) {
	asked := 0
	source := coordinator(t, func(w http.ResponseWriter, _ *http.Request) { asked++; io.WriteString(w, `{}`) })
	for _, write := range []string{
		"INSERT INTO t VALUES (1)", "CALL system.runtime.kill_query('x')",
		"SELECT * FROM TABLE(shop.system.query(query => 'DELETE FROM t RETURNING *'))",
		"EXPLAIN ANALYZE INSERT INTO t VALUES (1)", "EXPLAIN ANALYZE SELECT 1", "EXPLAIN DROP TABLE t",
		"WITH FUNCTION f() RETURNS int LANGUAGE PYTHON AS $$ x $$ SELECT f()",
	} {
		if _, err := open(t, quick).Run(t.Context(), source, write); ReasonOf(err) != PermissionDenied {
			t.Errorf("%s: %v", write, err)
		}
	}
	source.Password = "secret"
	if _, err := open(t, quick).Run(t.Context(), source, "SELECT 1"); err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("got %v", err)
	}
	if asked != 0 {
		t.Errorf("the server was asked %d times", asked)
	}
}
