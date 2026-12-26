package transport

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

// broker is a server that answers as Druid does.
func broker(t *testing.T, answer http.HandlerFunc) Source {
	t.Helper()
	server := httptest.NewServer(answer)
	t.Cleanup(server.Close)
	host, port, _ := net.SplitHostPort(server.Listener.Addr().String())
	number, _ := strconv.Atoi(port)

	return Source{Engine: Druid, Host: host, Port: number, PlainText: true, ReadOnly: true}
}

func TestDruidIsAskedWithTypes(t *testing.T) {
	var asked struct {
		Query      string           `json:"query"`
		Parameters []map[string]any `json:"parameters"`
		Context    map[string]any   `json:"context"`
	}
	source := broker(t, func(w http.ResponseWriter, r *http.Request) {
		if err := json.UnmarshalRead(r.Body, &asked); err != nil || r.URL.Path != druidSQL {
			t.Errorf("%s: %v", r.URL.Path, err)
		}
		io.WriteString(w, `[["a","b","c","d","__MD_ROW"],["LONG","DOUBLE","STRING","LONG","LONG"],["BIGINT","DOUBLE","VARCHAR","TIMESTAMP","BIGINT"],`+
			`[9007199254740993,2,"ção","2026-01-05T10:20:30.123Z",1],[null,"NaN",null,null,2]]`)
	})
	result, err := open(t, quick).Run(t.Context(), source, "SELECT ?, ?, ?, ?", int64(1), 0.5, "x", true)
	if err != nil {
		t.Fatal(err)
	}
	want := [][]any{{int64(9007199254740993), 2.0, "ção", "2026-01-05 10:20:30.123"}, {nil, "NaN", nil, nil}}
	if !reflect.DeepEqual(result.Rows, want) || len(result.Columns) != 4 || result.Columns[3] != (Column{"d", "TIMESTAMP"}) {
		t.Errorf("%v %v", result.Columns, result.Rows)
	}
	var types []any
	for _, parameter := range asked.Parameters {
		types = append(types, parameter["type"], parameter["value"])
	}
	if want := []any{"BIGINT", 1.0, "DOUBLE", 0.5, "VARCHAR", "x", "BIGINT", 1.0}; !reflect.DeepEqual(types, want) {
		t.Errorf("the parameters are %v", types)
	}
	if asked.Context["useApproximateCountDistinct"] != false || asked.Context["sqlTimeZone"] != "UTC" {
		t.Errorf("the context is %v", asked.Context)
	}
	for _, write := range []string{"INSERT INTO t SELECT 1 PARTITIONED BY ALL", "SELECT * FROM TABLE(EXTERN('{}', '{}'))"} {
		if _, err := open(t, quick).Run(t.Context(), source, write); ReasonOf(err) != PermissionDenied {
			t.Errorf("%s: %v", write, err)
		}
	}
}

func TestAQueryOfDruidIsStopped(t *testing.T) {
	stopped := make(chan string, 1)
	source := broker(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			stopped <- strings.TrimPrefix(r.URL.Path, druidSQL+"/")
			w.WriteHeader(http.StatusAccepted)

			return
		}
		io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
	})
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if _, err := open(t, quick).Run(ctx, source, "SELECT 1"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("got %v", err)
	}
	select {
	case id := <-stopped:
		if id == "" {
			t.Error("nobody can tell which query ended")
		}
	case <-time.After(5 * time.Second):
		t.Error("it goes on in the server")
	}
}

func TestWhatDruidSaysIsWrong(t *testing.T) {
	for body, want := range map[string]struct {
		status int
		reason Reason
	}{
		`{"error":"druidException","errorCode":"invalidInput","persona":"USER","category":"INVALID_INPUT","errorMessage":"Column 'x' not found in any table"}`: {400, UnknownColumn},
		`{"error":"druidException","category":"TIMEOUT","errorMessage":"Query timed out"}`:                                                                     {504, TimedOut},
		`{"error":"Query timeout","errorMessage":"Query timed out"}`:                                                                                           {504, TimedOut},
		`<html>`: {401, AuthFailed},
	} {
		source := broker(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(want.status)
			io.WriteString(w, body)
		})
		if _, err := open(t, quick).Run(t.Context(), source, "SELECT 1"); ReasonOf(err) != want.reason {
			t.Errorf("%s is %q (%v), want %q", body, ReasonOf(err), err, want.reason)
		}
	}
	// Half of an answer is not one.
	source := broker(t, func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `[["a"],["LONG"],["BIGINT"],[1],`)
	})
	if result, err := open(t, quick).Run(t.Context(), source, "SELECT 1"); err == nil {
		t.Errorf("got %v", result.Rows)
	}
}

func TestAPasswordOfDruidIsNotSentInTheOpen(t *testing.T) {
	source := broker(t, func(http.ResponseWriter, *http.Request) { t.Error("it was asked") })
	source.Username, source.Password = "ana", "secret"
	if _, err := open(t, quick).Run(t.Context(), source, "SELECT 1"); err == nil {
		t.Error("it was accepted")
	}
}
