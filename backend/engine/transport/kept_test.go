package transport

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestAnAnswerThatBigQueryKeeps(t *testing.T) {
	gone := false
	pools, received := serve(t, func(n int, c call) (int, string) {
		const head = `{"jobReference": {"jobId": "j/1", "location": "EU"}, "jobComplete": %t, "schema": {"fields": [{"name": "n", "type": "INTEGER"}]}`
		switch {
		case c.path == "/token":
			return 200, fmt.Sprintf(googleToken, n)
		case strings.HasSuffix(c.path, "/data"):
			return 200, `{"rows": [{"f": [{"v": "1"}, {"v": null}, {"v": [{"v": "a"}]}]}]}`
		case gone:
			return 404, `{"error": {"message": "Not found: Table", "errors": [{"reason": "notFound"}]}}`
		case c.method == "POST" || n == 3:
			return 200, fmt.Sprintf(head, false) + "}"
		case strings.Contains(c.query, "pageToken=second"):
			return 200, fmt.Sprintf(head, true) + `, "rows": [{"f": [{"v": "3"}]}]}`
		}

		return 200, fmt.Sprintf(head, true) + `, "rows": [{"f": [{"v": "1"}]}, {"f": [{"v": "2"}]}], "pageToken": "second"}`
	})
	source := warehouse(t)
	kept, err := pools.Keep(t.Context(), source, "SELECT n FROM t", nil, "run-0")
	if err != nil {
		t.Fatal(err)
	}
	if again, err := pools.Keep(t.Context(), source, "SELECT n FROM t", nil, "run-0"); err != nil || again.ID != kept.ID {
		t.Fatal(again, err)
	}
	calls := received.seen()
	first, second := calls[1].body, calls[2].body
	if first["requestId"] != second["requestId"] || len(first["requestId"].(string)) != 36 || first["maximumBytesBilled"] != "1000" {
		t.Errorf("the same query goes by %v and %v", first, second["requestId"])
	}

	var got []any
	take := func(_ []Column, row []any) error {
		got = append(got, row...)

		return nil
	}
	next, more, err := pools.Part(t.Context(), source, kept, take)
	if err != nil || !more {
		t.Fatal(more, err)
	}
	if last, more, err := pools.Part(t.Context(), source, next, take); err != nil || more || last.Next != "" {
		t.Fatal(last, more, err)
	}
	same(t, "rows", got, []any{int64(1), int64(2), int64(3)})
	if query := received.seen()[3]; query.path != "/bigquery/v2/projects/from-the-file/queries/j/1" || !strings.Contains(query.query, "location=EU") {
		t.Errorf("it asked %+v", query)
	}
	stop := errors.New("no room")
	if _, _, err := pools.Part(t.Context(), source, kept, func([]Column, []any) error { return stop }); err != stop {
		t.Errorf("who takes the rows said %v", err)
	}
	gone = true
	if _, _, err := pools.Part(t.Context(), source, next, take); !errors.Is(err, ErrExpired) {
		t.Errorf("got %v", err)
	}

	rows, err := pools.Peek(t.Context(), source, "t", []string{"a", "b", "c"}, 5)
	if err != nil {
		t.Fatal(err)
	}
	same(t, "a look", rows, [][]any{{"1", nil, `[{"v": "a"}]`}})
}

func TestAnAnswerThatSnowflakeKeeps(t *testing.T) {
	gone := false
	pools, received := serve(t, func(n int, c call) (int, string) {
		switch {
		case gone:
			return 404, `{"code": "000709", "message": "Statement h not found"}`
		case c.method == "POST" || n == 1:
			return 202, `{"statementHandle": "h"}`
		case c.query == "partition=1":
			return 200, `{"data": [["3"]]}`
		}

		return 200, `{"statementHandle": "h", "resultSetMetaData": {"rowType": [{"name": "N", "type": "fixed", "scale": 0}], "partitionInfo": [{}, {}]}, "data": [["1"], ["2"]]}`
	})
	source := snow(t)
	kept, err := pools.Keep(t.Context(), source, "SELECT N FROM T", nil, "run-0")
	if err != nil {
		t.Fatal(err)
	}
	if query := received.seen()[0].query; !strings.Contains(query, "async=true") || !strings.Contains(query, "retry=true&requestId=") {
		t.Errorf("it asked with %s", query)
	}
	var got []any
	take := func(_ []Column, row []any) error {
		got = append(got, row...)

		return nil
	}
	next, more, err := pools.Part(t.Context(), source, kept, take)
	if err != nil || !more {
		t.Fatal(more, err)
	}
	if _, more, err = pools.Part(t.Context(), source, next, take); err != nil || more {
		t.Fatal(more, err)
	}
	same(t, "rows", got, []any{int64(1), int64(2), int64(3)})
	gone = true
	if _, _, err := pools.Part(t.Context(), source, kept, take); !errors.Is(err, ErrExpired) {
		t.Errorf("got %v", err)
	}
}

func TestOnlySomeKeepTheirAnswers(t *testing.T) {
	pools := open(t, quick)
	for _, engine := range []string{SQLite, Postgres, ClickHouse} {
		if Keeps(engine) {
			t.Errorf("%s keeps them", engine)
		}
	}
	if _, err := pools.Keep(t.Context(), Source{Engine: SQLite, Database: ":memory:"}, "SELECT 1", nil, "a"); err == nil {
		t.Error("SQLite kept an answer")
	}
}
