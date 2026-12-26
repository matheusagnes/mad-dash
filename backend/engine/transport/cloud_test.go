package transport

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json/v2"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/youmark/pkcs8"
)

// There is no BigQuery or Snowflake to run in a test. These are servers that answer as
// their documentation says.

var signer = sync.OnceValue(func() *rsa.PrivateKey {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}

	return key
})

func encoded(kind string, der []byte) string {
	return string(pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: der}))
}

func signerText(t *testing.T) string {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(signer())
	if err != nil {
		t.Fatal(err)
	}

	return encoded("PRIVATE KEY", der)
}

// call is a request that a cloud received.
type call struct {
	method, host, path, query, token string
	header                           http.Header
	body                             map[string]any
	form                             string
}

type cloud struct {
	mu    sync.Mutex
	calls []call
}

func (c *cloud) seen() []call {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.calls
}

// serve answers in the place of every address.
func serve(t *testing.T, answer func(n int, c call) (status int, body string)) (*Pools, *cloud) {
	t.Helper()
	received := &cloud{}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		text, _ := io.ReadAll(r.Body)
		c := call{
			method: r.Method, host: r.Host, path: r.URL.Path, query: r.URL.RawQuery, header: r.Header,
			token: strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), form: string(text),
		}
		if json.Unmarshal(text, &c.body) != nil {
			c.body = nil
		}
		received.mu.Lock()
		received.calls = append(received.calls, c)
		n := len(received.calls) - 1
		received.mu.Unlock()

		status, body := answer(n, c)
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(r.URL.RawQuery, "partition=") {
			w.Header().Set("Content-Encoding", "gzip")
			packed := gzip.NewWriter(w)
			defer packed.Close()
			io.WriteString(packed, body)

			return
		}
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)

	settings := quick
	settings.Dial = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	settings.certificates = &tls.Config{RootCAs: roots, ServerName: "example.com"}

	return open(t, settings), received
}

// claims checks who signed a token and reads it.
func claims(t *testing.T, token string) map[string]any {
	t.Helper()
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("%q is not a token", token)
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(&signer().PublicKey, crypto.SHA256, sum[:], signature); err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	text, _ := base64.RawURLEncoding.DecodeString(parts[1])
	if err := json.Unmarshal(text, &out); err != nil {
		t.Fatal(err)
	}
	if lasts := out["exp"].(float64) - out["iat"].(float64); lasts != 3600 {
		t.Errorf("the token lasts %v seconds", lasts)
	}
	delete(out, "exp")
	delete(out, "iat")

	return out
}

func same(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s:\n got %#v\nwant %#v", what, got, want)
	}
}

func warehouse(t *testing.T) Source {
	t.Helper()
	file, err := json.Marshal(map[string]string{
		"type": "service_account", "project_id": "from-the-file", "client_email": "reader@example.com",
		"private_key_id": "k1", "private_key": signerText(t), "token_uri": "https://elsewhere.example/token",
	})
	if err != nil {
		t.Fatal(err)
	}

	return Source{Engine: BigQuery, Database: "sales", Credentials: string(file), Location: "EU", MaxBytes: 1000, ReadOnly: true}
}

const (
	googleToken = `{"access_token": "token-%d", "expires_in": 3599}`
	oneCell     = `{"jobComplete": true, "schema": {"fields": [{"name": "n", "type": "INTEGER"}]}, "rows": [{"f": [{"v": "1"}]}]}`
)

func TestAJobOfBigQuery(t *testing.T) {
	pools, received := serve(t, func(n int, c call) (int, string) {
		switch {
		case c.host == "oauth2.googleapis.com":
			return 200, fmt.Sprintf(googleToken, n)
		case c.token == "token-0" && n == 2:
			return 401, `{"error": {"message": "revoked"}}`
		}

		return 200, oneCell
	})
	source := warehouse(t)
	for range 2 {
		got := run(t, pools, source, "SELECT ?, ?, ?, ?, ?", "x", 7, 0.1, true, nil).Rows
		same(t, "rows", got, [][]any{{int64(1)}})
	}

	calls := received.seen()
	if len(calls) != 5 { // token, query, query refused, token, query again
		t.Fatalf("%d calls: %+v", len(calls), calls)
	}
	same(t, "addresses", []string{calls[0].path, calls[1].host + calls[1].path},
		[]string{"/token", "bigquery.googleapis.com/bigquery/v2/projects/from-the-file/queries"})
	_, assertion, _ := strings.Cut(calls[0].form, "assertion=")
	assertion, _, _ = strings.Cut(assertion, "&")
	same(t, "claims", claims(t, assertion), map[string]any{
		"iss": "reader@example.com", "aud": "https://oauth2.googleapis.com/token", "scope": "https://www.googleapis.com/auth/bigquery",
	})
	same(t, "tokens", []string{calls[1].token, calls[2].token, calls[4].token}, []string{"token-0", "token-0", "token-3"})

	body := calls[1].body
	if id, _ := body["requestId"].(string); len(id) < 20 || len(id) > 36 || calls[4].body["requestId"] == id {
		t.Errorf("the queries go by %v and %v", id, calls[4].body["requestId"])
	}
	delete(body, "requestId")
	parameter := func(kind string, value any) any {
		return map[string]any{"parameterType": map[string]any{"type": kind}, "parameterValue": map[string]any{"value": value}}
	}
	same(t, "job", body, map[string]any{
		"query": "SELECT ?, ?, ?, ?, ?", "useLegacySql": false, "parameterMode": "POSITIONAL",
		"queryParameters": []any{
			parameter("STRING", "x"), parameter("INT64", "7"), parameter("FLOAT64", "0.1"), parameter("BOOL", "true"), parameter("STRING", nil),
		},
		"defaultDataset":     map[string]any{"projectId": "from-the-file", "datasetId": "sales"},
		"maximumBytesBilled": "1000", "timeoutMs": 2000.0, "jobTimeoutMs": "5000", "location": "EU",
		"formatOptions": map[string]any{"useInt64Timestamp": true}, "labels": map[string]any{"app": "mad-dash"},
	})
}

func TestBigQueryWithTheIdentityOfTheServer(t *testing.T) {
	pools, received := serve(t, func(int, call) (int, string) { return 200, oneCell })
	pools.settings.Enter = func(context.Context, Source) (string, time.Duration, error) { return "of the machine", time.Hour, nil }
	source := warehouse(t)
	source.Credentials, source.Identity, source.Project = "", "google", "who-pays"
	if _, err := pools.Run(t.Context(), source, "SELECT 1 AS n"); err != nil {
		t.Fatal(err)
	}
	if calls := received.seen(); len(calls) != 1 || calls[0].token != "of the machine" {
		t.Errorf("got %+v", calls)
	}
}

func TestTheCellsOfBigQuery(t *testing.T) {
	pools, _ := serve(t, func(_ int, c call) (int, string) {
		if c.path == "/token" {
			return 200, fmt.Sprintf(googleToken, 0)
		}

		return 200, `{"jobComplete": true, "schema": {"fields": [
			{"name": "a", "type": "INTEGER"}, {"name": "b", "type": "FLOAT"}, {"name": "c", "type": "FLOAT"},
			{"name": "d", "type": "BOOLEAN"}, {"name": "e", "type": "BIGNUMERIC"}, {"name": "f", "type": "TIMESTAMP"},
			{"name": "g", "type": "DATE"}, {"name": "h", "type": "BYTES"}, {"name": "i", "type": "STRING"},
			{"name": "j", "type": "INTEGER", "mode": "REPEATED"},
			{"name": "k", "type": "RECORD", "fields": [
				{"name": "z\"", "type": "STRING"}, {"name": "a", "type": "RECORD", "mode": "REPEATED", "fields": [{"name": "n", "type": "INTEGER"}]}]}
		]}, "rows": [{"f": [
			{"v": "9007199254740993"}, {"v": "0.1"}, {"v": "NaN"}, {"v": "true"}, {"v": "12345678901234567890.10"},
			{"v": "1735689600123456"}, {"v": "2026-12-25"}, {"v": "/wA="}, {"v": null},
			{"v": [{"v": "1"}, {"v": "2"}]},
			{"v": {"f": [{"v": "ção"}, {"v": [{"v": {"f": [{"v": "5"}]}}, {"v": {"f": [{"v": null}]}}]}]}}
		]}]}`
	})
	result := run(t, pools, warehouse(t), "SELECT *")
	kinds := []string{}
	for _, column := range result.Columns {
		kinds = append(kinds, column.Type)
	}
	same(t, "types", kinds, []string{
		"INT64", "FLOAT64", "FLOAT64", "BOOL", "BIGNUMERIC", "TIMESTAMP", "DATE", "BYTES", "STRING", "ARRAY", "STRUCT",
	})
	same(t, "cells", result.Rows, [][]any{{
		int64(9007199254740993), 0.1, "NaN", true, "12345678901234567890.10",
		"2025-01-01 00:00:00.123456", "2026-12-25", "\xff\x00", nil, "[1,2]", `{"z\"":"ção","a":[{"n":5},{"n":null}]}`,
	}})
}

// Each page fits, and all of them do not. Nor does one page that is far too large.
func TestAnAnswerOfACloudCannotTakeAllTheMemory(t *testing.T) {
	for _, letters := range []int{600 << 10, 4 << 20} {
		text := strings.Repeat("x", letters)
		google, asked := serve(t, func(_ int, c call) (int, string) {
			if c.path == "/token" {
				return 200, fmt.Sprintf(googleToken, 0)
			}

			return 200, `{"jobReference": {"jobId": "j"}, "jobComplete": true, "pageToken": "next",
				"schema": {"fields": [{"name": "a", "type": "STRING"}]}, "rows": [{"f": [{"v": "` + text + `"}]}]}`
		})
		google.settings.Answer = 1 << 20
		if result, err := google.Run(t.Context(), warehouse(t), "SELECT a"); !errors.Is(err, ErrTooLarge) || result != nil {
			t.Errorf("BigQuery with %d letters: %v", letters, err)
		}
		if n := len(asked.seen()); n > 3 {
			t.Errorf("BigQuery was asked %d times", n)
		}

		flakes, asked := serve(t, func(int, call) (int, string) {
			return 200, `{"statementHandle": "h", "resultSetMetaData": {"rowType": [{"name": "A", "type": "text"}],
				"partitionInfo": [{}, {}, {}, {}]}, "data": [["` + text + `"]]}`
		})
		flakes.settings.Answer = 1 << 20
		if result, err := flakes.Run(t.Context(), snow(t), "SELECT a"); !errors.Is(err, ErrTooLarge) || result != nil {
			t.Errorf("Snowflake with %d letters: %v", letters, err)
		}
		if n := len(asked.seen()); n > 2 {
			t.Errorf("Snowflake was asked %d times", n)
		}
	}
}

// A cell of two bytes takes many more in memory, so they are counted while they are read.
func TestTheRowsOfClickHouseAreReadOneAtATime(t *testing.T) {
	body := func(rows int) []byte {
		return []byte(`{"meta": [{"name": "a", "type": "Int8"}, {"name": "b", "type": "Array(Int8)"}],
			"data": [` + strings.Repeat(`[1, [2, 3]],`, rows) + `[1, [2, 3]]], "rows": 1, "exception": ""}`)
	}
	result, err := readClickHouse(body(3), 2, 100)
	if err != nil {
		t.Fatal(err)
	}
	same(t, "rows", result.Rows, [][]any{{int64(1), "[2,3]"}, {int64(1), "[2,3]"}})
	if _, err := readClickHouse(body(10), 0, 100); !errors.Is(err, ErrTooLarge) {
		t.Errorf("got %v", err)
	}
	for _, wrong := range []string{
		`{"data": [[1]], "meta": [{"name": "a", "type": "Int8"}]}`,
		`{"meta": [{"name": "a", "type": "Int8"}], "data": [[1, 2]]}`,
		`{"meta": [{"name": "a", "type": "Int8"}], "data": [[]]}`,
		`{"meta": [{"name": "a", "type": "Int8"}], "data": 1}`,
	} {
		if _, err := readClickHouse([]byte(wrong), 0, 0); err == nil || errors.Is(err, ErrTooLarge) {
			t.Errorf("%s: %v", wrong, err)
		}
	}
}

func TestALongJobOfBigQuery(t *testing.T) {
	pages := func(n int, c call) (int, string) {
		switch {
		case c.path == "/token":
			return 200, fmt.Sprintf(googleToken, 0)
		case c.method == "POST":
			return 200, `{"jobComplete": false, "jobReference": {"jobId": "job/1", "location": "EU"}}`
		case n == 2:
			return 200, `{"jobComplete": false}`
		case strings.Contains(c.query, "pageToken=more"):
			return 200, `{"jobComplete": true, "rows": [{"f": [{"v": "3"}]}, {"f": [{"v": "4"}]}], "pageToken": "last"}`
		case strings.Contains(c.query, "pageToken=last"):
			return 200, `{"jobComplete": true, "rows": [{"f": [{"v": "5"}]}]}`
		}

		return 200, `{"jobComplete": true, "schema": {"fields": [{"name": "n", "type": "INTEGER"}]},
			"rows": [{"f": [{"v": "1"}]}, {"f": [{"v": "2"}]}], "pageToken": "more"}`
	}
	pools, received := serve(t, pages)
	all := [][]any{{int64(1)}, {int64(2)}, {int64(3)}, {int64(4)}, {int64(5)}}
	same(t, "every page", run(t, pools, warehouse(t), "SELECT n").Rows, all)
	last := received.seen()[len(received.seen())-1]
	same(t, "the last page", last.path+"?"+last.query, "/bigquery/v2/projects/from-the-file/queries/job/1"+
		"?formatOptions.useInt64Timestamp=true&location=EU&pageToken=last&timeoutMs=10000")

	pools, received = serve(t, pages)
	pools.settings.Rows = 3
	same(t, "the first rows", run(t, pools, warehouse(t), "SELECT n").Rows, all[:3])
	if calls := received.seen(); len(calls) != 5 || calls[1].body["maxResults"] != 3.0 {
		t.Errorf("it went on after the limit: %+v", calls)
	}
}

func TestAJobNobodyWaitsForIsCanceled(t *testing.T) {
	pools, received := serve(t, func(_ int, c call) (int, string) {
		if c.path == "/token" {
			return 200, fmt.Sprintf(googleToken, 0)
		}
		if c.method == "GET" {
			time.Sleep(100 * time.Millisecond)
		}

		return 200, `{"jobComplete": false, "jobReference": {"jobId": "j", "location": "EU"}}`
	})
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	if _, err := pools.Run(ctx, warehouse(t), "SELECT 1"); err == nil || errors.Is(err, ErrTimeout) {
		t.Errorf("got %v", err)
	}
	calls := received.seen()
	last := calls[len(calls)-1]
	same(t, "the last call", last.method+" "+last.path+"?"+last.query, "POST /bigquery/v2/projects/from-the-file/jobs/j/cancel?location=EU")
}

func TestWhatBigQueryRefuses(t *testing.T) {
	status, answer := 0, ""
	pools, _ := serve(t, func(_ int, c call) (int, string) {
		if c.path == "/token" {
			return 200, fmt.Sprintf(googleToken, 0)
		}

		return status, answer
	})
	for _, c := range []struct {
		status        int
		answer        string
		code, message string
		timeout       bool
	}{
		{404, `{"error": {"code": 404, "message": "Not found: Table x", "errors": [{"reason": "notFound", "message": "y"}]}}`, "notFound", "Not found: Table x", false},
		{400, `{"error": {"message": "Syntax error", "errors": [{"reason": "invalidQuery"}]}}`, "invalidQuery", "Syntax error", false},
		{200, `{"jobComplete": true, "errors": [{"reason": "stopped", "message": "Job timed out"}]}`, "stopped", "Job timed out", true},
		{502, `<html>`, "", "Bad Gateway", false},
		{200, `<html>`, "", "this is not an answer of BigQuery", false},
	} {
		status, answer = c.status, c.answer
		_, err := pools.Run(t.Context(), warehouse(t), "SELECT 1")
		refused := (*ServerError)(nil)
		if !errors.As(err, &refused) {
			t.Errorf("%s gave %v", c.answer, err)
			continue
		}
		same(t, c.answer, *refused, ServerError{BigQuery, c.status, c.code, c.message})
		same(t, c.answer, errors.Is(err, ErrTimeout), c.timeout)
	}
}

func TestSourcesOfBigQueryThatCannotBeEntered(t *testing.T) {
	pools, _ := serve(t, func(int, call) (int, string) {
		return 400, `{"error": "invalid_grant", "error_description": "Invalid JWT Signature."}`
	})
	for what, change := range map[string]func(*Source){
		"Invalid JWT Signature.":        func(*Source) {},
		"not the key file":              func(s *Source) { s.Credentials = `{"type": "authorized_user"}` },
		"not a PEM file":                func(s *Source) { s.Credentials = `{"type": "service_account", "private_key": "x"}` },
		"not the name of a project":     func(s *Source) { s.Project = "a`b" },
		"not the name of a dataset":     func(s *Source) { s.Database = "a`.b" },
		"not a location":                func(s *Source) { s.Location = "EU`" },
		"BigQuery needs a limit":        func(s *Source) { s.MaxBytes = 0 },
		"cannot be behind an SSH tunne": func(s *Source) { s.SSH = &SSH{} },
	} {
		source := warehouse(t)
		change(&source)
		if _, err := pools.Ping(t.Context(), source); err == nil || !strings.Contains(err.Error(), what) {
			t.Errorf("got %v, want %s", err, what)
		}
	}
}

func TestTheCostOfAQueryInBigQuery(t *testing.T) {
	pools, received := serve(t, func(_ int, c call) (int, string) {
		if c.path == "/token" {
			return 200, fmt.Sprintf(googleToken, 0)
		}

		return 200, `{"jobComplete": true, "totalBytesProcessed": "1001", "cacheHit": false}`
	})
	source := warehouse(t)
	plan, err := pools.Explain(t.Context(), source, "SELECT 1")
	if err != nil {
		t.Fatal(err)
	}
	same(t, "plan", plan.Rows, [][]any{{int64(1001), int64(1000), false, false}})
	body := received.seen()[1].body
	if _, limited := body["maximumBytesBilled"]; limited || body["dryRun"] != true {
		t.Errorf("sent %v", body)
	}
	status, err := pools.Ping(t.Context(), source)
	if err != nil || status.Version != "BigQuery, as reader@example.com" {
		t.Errorf("%+v, %v", status, err)
	}
}

func TestTheSchemaOfBigQuery(t *testing.T) {
	pools, received := serve(t, func(_ int, c call) (int, string) {
		if c.path == "/token" {
			return 200, fmt.Sprintf(googleToken, 0)
		}
		rows := func(kinds string, rows ...string) string {
			fields := []string{}
			for i, kind := range strings.Fields(kinds) {
				fields = append(fields, fmt.Sprintf(`{"name": "c%d", "type": "%s"}`, i, kind))
			}

			return `{"jobComplete": true, "schema": {"fields": [` + strings.Join(fields, ",") + `]}, "rows": [` + strings.Join(rows, ",") + `]}`
		}
		switch query := c.body["query"].(string); {
		case strings.Contains(query, ".TABLES"):
			return 200, rows("STRING BOOLEAN INTEGER",
				`{"f": [{"v": "orders"}, {"v": "false"}, {"v": null}]}`, `{"f": [{"v": "paid"}, {"v": "true"}, {"v": null}]}`)
		case strings.Contains(query, ".COLUMNS"):
			return 200, rows("STRING STRING STRING BOOLEAN",
				`{"f": [{"v": "orders"}, {"v": "items"}, {"v": "ARRAY<STRUCT<id INT64>>"}, {"v": "false"}]}`)
		}

		return 200, rows("STRING INTEGER", `{"f": [{"v": "orders"}, {"v": "42"}]}`)
	})
	pools.settings.Rows = 1
	schema, err := pools.Schema(t.Context(), warehouse(t), true)
	if err != nil {
		t.Fatal(err)
	}
	rows := int64(42)
	same(t, "schema", schema.Tables, []Table{
		{Name: "orders", Type: "table", RowCount: &rows, Columns: []Field{{Name: "items", Type: "ARRAY<STRUCT<id INT64>>"}}, Indexes: []Index{}},
		{Name: "paid", Type: "view", Columns: []Field{}, Indexes: []Index{}},
	})
	last := received.seen()[len(received.seen())-1].body["query"].(string)
	if !strings.Contains(last, "FROM `from-the-file`.`region-eu`.INFORMATION_SCHEMA.TABLE_STORAGE WHERE table_schema = 'sales'") {
		t.Errorf("asked %s", last)
	}
}

func snow(t *testing.T) Source {
	t.Helper()

	return Source{
		Engine: Snowflake, Host: "xy12345.sa-east-1.aws", Username: "reader", Credentials: signerText(t),
		Database: "analytics", Schema: `"My ""own"""`, Warehouse: "bi_wh", ReadOnly: true,
	}
}

const oneFlake = `{"statementHandle": "h", "resultSetMetaData": {"rowType": [{"name": "N", "type": "fixed", "scale": 0}], "partitionInfo": [{}]}, "data": [["1"]]}`

func TestAStatementOfSnowflake(t *testing.T) {
	pools, received := serve(t, func(n int, _ call) (int, string) {
		if n == 1 {
			return 401, `{"code": "390144", "message": "JWT token is invalid."}`
		}

		return 200, oneFlake
	})
	source := snow(t)
	for range 2 {
		same(t, "rows", run(t, pools, source, "select ?, ?, ?, ?, ?", "x", 7, 0.1, true, nil).Rows, [][]any{{int64(1)}})
	}

	calls := received.seen()
	if len(calls) != 3 {
		t.Fatalf("%d calls", len(calls))
	}
	same(t, "address", calls[0].host+calls[0].path, "xy12345.sa-east-1.aws.snowflakecomputing.com/api/v2/statements")
	same(t, "kind of token", calls[0].header.Get("X-Snowflake-Authorization-Token-Type"), "KEYPAIR_JWT")
	public, err := x509.MarshalPKIXPublicKey(&signer().PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(public)
	same(t, "claims", claims(t, calls[0].token), map[string]any{
		"iss": "XY12345.READER.SHA256:" + base64.StdEncoding.EncodeToString(sum[:]), "sub": "XY12345.READER",
	})
	bound := func(kind string, value any) any { return map[string]any{"type": kind, "value": value} }
	same(t, "statement", calls[0].body, map[string]any{
		"statement": "select ?, ?, ?, ?, ?", "timeout": 5.0,
		"database": "ANALYTICS", "schema": `My "own"`, "warehouse": "BI_WH",
		"parameters": map[string]any{"multi_statement_count": "1", "timezone": "UTC", "binary_output_format": "HEX"},
		"bindings": map[string]any{
			"1": bound("TEXT", "x"), "2": bound("FIXED", "7"), "3": bound("REAL", "0.1"), "4": bound("BOOLEAN", "true"), "5": bound("TEXT", nil),
		},
	})
}

func TestTheCellsOfSnowflake(t *testing.T) {
	cells := []struct {
		kind, sent string
		want       any
	}{
		{`"fixed", "scale": 0`, "9007199254740993", int64(9007199254740993)},
		{`"fixed", "scale": 0`, "12345678901234567890123", "12345678901234567890123"},
		{`"fixed", "scale": 2`, "10.50", "10.50"},
		{`"real"`, "0.1", 0.1},
		{`"boolean"`, "true", true},
		{`"date"`, "20812", "2026-12-25"},
		{`"date"`, "-1", "1969-12-31"},
		{`"time"`, "45296.500000000", "12:34:56.5"},
		{`"timestamp_ntz"`, "1735689600.123456789", "2025-01-01 00:00:00.123456789"},
		{`"timestamp_ltz"`, "-1.500000000", "1969-12-31 23:59:58.5"},
		{`"timestamp_tz"`, "1616173619.000000000 1500", "2021-03-19 18:06:59 +01:00"},
		{`"binary"`, "FF00", "\xff\x00"},
		{`"variant"`, `{"a":1}`, `{"a":1}`},
		{`"text"`, "ção", "ção"},
		{`"date"`, "soon", "soon"},
	}
	kinds, sent, want := []string{}, []string{}, []any{}
	for _, cell := range cells {
		kinds = append(kinds, `{"name": "c", "type": `+cell.kind+`}`)
		text, _ := json.Marshal(cell.sent)
		sent = append(sent, string(text))
		want = append(want, cell.want)
	}
	pools, _ := serve(t, func(int, call) (int, string) {
		return 200, `{"resultSetMetaData": {"rowType": [` + strings.Join(kinds, ",") + `]}, "data": [[` + strings.Join(sent, ",") + `], [null]]}`
	})
	result := run(t, pools, snow(t), "select 1")
	for i := range cells {
		same(t, cells[i].kind+" "+cells[i].sent, result.Rows[0][i], want[i])
	}
	same(t, "nulls", result.Rows[1], make([]any, len(cells)))
	same(t, "type", result.Columns[8].Type, "TIMESTAMP_NTZ")
}

func TestALongStatementOfSnowflake(t *testing.T) {
	parts := func(n int, c call) (int, string) {
		switch {
		case n == 0:
			return 202, `{"code": "333334", "message": "Asynchronous execution in progress.", "statementHandle": "h"}`
		case n == 1:
			return 429, ``
		case c.query == "partition=1":
			return 200, `{"data": [["2"], ["3"]]}`
		case c.query == "partition=2":
			return 200, `{"data": [["4"]]}`
		}

		return 200, strings.Replace(oneFlake, "[{}]", "[{}, {}, {}]", 1)
	}
	pools, received := serve(t, parts)
	all := [][]any{{int64(1)}, {int64(2)}, {int64(3)}, {int64(4)}}
	same(t, "every part", run(t, pools, snow(t), "select n").Rows, all)
	same(t, "address", received.seen()[2].method+" "+received.seen()[2].path, "GET /api/v2/statements/h")

	pools, received = serve(t, parts)
	pools.settings.Rows = 3
	same(t, "the first rows", run(t, pools, snow(t), "select n").Rows, all[:3])
	calls := received.seen()
	if limit := calls[0].body["parameters"].(map[string]any)["rows_per_resultset"]; len(calls) != 4 || limit != "3" {
		t.Errorf("%d calls, with a limit of %v", len(calls), limit)
	}
}

func TestAStatementNobodyWaitsForIsCanceled(t *testing.T) {
	pools, received := serve(t, func(int, call) (int, string) { return 202, `{"statementHandle": "h"}` })
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if _, err := pools.Run(ctx, snow(t), "select 1"); err == nil || errors.Is(err, ErrTimeout) {
		t.Errorf("got %v", err)
	}
	calls := received.seen()
	last := calls[len(calls)-1]
	same(t, "the last call", last.method+" "+last.path, "POST /api/v2/statements/h/cancel")
}

func TestWhatSnowflakeRefuses(t *testing.T) {
	status, answer := 0, ""
	pools, _ := serve(t, func(int, call) (int, string) { return status, answer })
	for _, c := range []struct {
		status           int
		answer           string
		want             ServerError
		timeout, connect bool
	}{
		{422, `{"code": "002003", "message": "SQL compilation error", "sqlState": "42S02"}`, ServerError{Snowflake, 422, "002003", "SQL compilation error"}, false, false},
		{408, `{"code": "000630", "message": "Statement reached its timeout"}`, ServerError{Snowflake, 408, "000630", "Statement reached its timeout"}, true, false},
		{401, `{"code": "390144", "message": "JWT token is invalid."}`, ServerError{Snowflake, 401, "390144", "JWT token is invalid."}, false, true},
		{503, `<html>`, ServerError{Snowflake, 503, "", "Service Unavailable"}, false, false},
	} {
		status, answer = c.status, c.answer
		_, err := pools.Run(t.Context(), snow(t), "select 1")
		refused, entering := (*ServerError)(nil), (*ConnectError)(nil)
		if !errors.As(err, &refused) {
			t.Errorf("%s gave %v", c.answer, err)
			continue
		}
		same(t, c.answer, *refused, c.want)
		same(t, c.answer, []bool{errors.Is(err, ErrTimeout), errors.As(err, &entering)}, []bool{c.timeout, c.connect})
	}
}

func TestTheKeysOfSnowflake(t *testing.T) {
	pools, _ := serve(t, func(int, call) (int, string) { return 200, oneFlake })
	locked, err := pkcs8.MarshalPrivateKey(signer(), []byte("open sesame"), nil)
	if err != nil {
		t.Fatal(err)
	}
	public, err := x509.MarshalPKIXPublicKey(&signer().PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ credentials, password, want string }{
		{encoded("ENCRYPTED PRIVATE KEY", locked), "open sesame", ""},
		{encoded("RSA PRIVATE KEY", x509.MarshalPKCS1PrivateKey(signer())), "", ""},
		{encoded("ENCRYPTED PRIVATE KEY", locked), "wrong", "the passphrase does not open"},
		{encoded("ENCRYPTED PRIVATE KEY", locked), "", "needs its passphrase"},
		{encoded("PUBLIC KEY", public), "", "this is the public key"},
		{encoded("CERTIFICATE", public), "", "a certificate is not a private key"},
		{"", "", "not a PEM file"},
	} {
		source := snow(t)
		source.Credentials, source.Password = c.credentials, c.password
		_, err := pools.Run(t.Context(), source, "select 1")
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("got %v, want %q", err, c.want)
		}
	}
	for _, change := range []func(*Source){
		func(s *Source) { s.Host = "evil.example/x?" }, func(s *Source) { s.Host = "" },
		func(s *Source) { s.Database = "a b" }, func(s *Source) { s.Role = `"` },
	} {
		source := snow(t)
		change(&source)
		if _, err := pools.Run(t.Context(), source, "select 1"); err == nil {
			t.Errorf("%+v was accepted", source)
		}
	}
}

func TestTheSchemaOfSnowflake(t *testing.T) {
	pools, received := serve(t, func(_ int, c call) (int, string) {
		if strings.Contains(c.body["statement"].(string), ".TABLES") {
			return 200, `{"resultSetMetaData": {"rowType": [{"name": "TABLE_NAME", "type": "text"}, {"name": "V", "type": "boolean"}, {"name": "ROW_COUNT", "type": "fixed", "scale": 0}]},
				"data": [["ORDERS", "false", "42"], ["PAID", "true", null]]}`
		}

		return 200, `{"resultSetMetaData": {"rowType": [{"name": "TABLE_NAME", "type": "text"}, {"name": "COLUMN_NAME", "type": "text"}, {"name": "DATA_TYPE", "type": "text"}, {"name": "N", "type": "boolean"}]},
			"data": [["ORDERS", "ID", "NUMBER", "false"]]}`
	})
	source := snow(t)
	source.Schema = `"it's"`
	schema, err := pools.Schema(t.Context(), source, true)
	if err != nil {
		t.Fatal(err)
	}
	rows := int64(42)
	same(t, "schema", schema.Tables, []Table{
		{Name: "ORDERS", Type: "table", RowCount: &rows, Columns: []Field{{Name: "ID", Type: "NUMBER"}}, Indexes: []Index{}},
		{Name: "PAID", Type: "view", Columns: []Field{}, Indexes: []Index{}},
	})
	asked := received.seen()[0].body["statement"].(string)
	if !strings.Contains(asked, `FROM "ANALYTICS".INFORMATION_SCHEMA.TABLES WHERE table_schema = 'it''s'`) {
		t.Errorf("asked %s", asked)
	}
}

func TestACloudThatIsNotThere(t *testing.T) {
	settings := quick
	settings.Dial = func(context.Context, string, string) (net.Conn, error) { return nil, errors.New("no way there") }
	pools := open(t, settings)
	house := Source{Engine: ClickHouse, Host: "example.com", Password: "secret-password"}
	for _, source := range []Source{warehouse(t), snow(t), house} {
		_, err := pools.Run(t.Context(), source, "select 1")
		if failure := (*ConnectError)(nil); !errors.As(err, &failure) || !strings.Contains(err.Error(), "no way there") {
			t.Errorf("%s gave %v", source.Engine, err)
		}
	}
}

func readClickHouse(body []byte, rows, most int) (*Result, error) {
	result := &Result{}

	return result, result.readClickHouse(bytes.NewReader(body), rows, most)
}
