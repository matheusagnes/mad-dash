package transport

import (
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func lakehouse() Source {
	return Source{Engine: Databricks, Host: "https://adb-1.2.azuredatabricks.net/", Database: "main", Schema: "Shop", Warehouse: "abc123", Password: "dapi-secret", ReadOnly: true}
}

func TestTheProtocolOfDatabricks(t *testing.T) {
	pools, received := serve(t, func(n int, c call) (int, string) {
		switch n {
		case 0:
			return 200, `{"statement_id":"s1","status":{"state":"PENDING"}}`
		case 1:
			return 200, `{"statement_id":"s1","status":{"state":"SUCCEEDED"},"manifest":{"schema":{"columns":[
				{"name":"n","type_text":"BIGINT"},{"name":"d","type_text":"DECIMAL(10,2)"},{"name":"r","type_text":"DOUBLE"},
				{"name":"at","type_text":"TIMESTAMP"},{"name":"clock","type_text":"TIMESTAMP_NTZ"},{"name":"b","type_text":"BINARY"}]}},
				"result":{"next_chunk_index":1,"data_array":[["9007199254740993","1.10","2.5","2026-12-25T10:20:30.500Z","2026-12-25T10:20:30.000","b2k="]]}}`
		}

		return 200, `{"data_array":[["1",null,"NaN",null,null,null]]}`
	})
	got := run(t, pools, lakehouse(), "select :md_p1 as a, :md_p2, :md_p3 from t", "x'; --", int64(3), 2.5)
	want := [][]any{
		{int64(9007199254740993), "1.10", 2.5, "2026-12-25 10:20:30.5", "2026-12-25 10:20:30", "oi"}, {int64(1), nil, "NaN", nil, nil, nil},
	}
	if !reflect.DeepEqual(got.Rows, want) {
		t.Errorf("got %v", got.Rows)
	}
	var paths []string
	for _, c := range received.seen() {
		paths = append(paths, c.method+" "+c.path)
		if c.token != "dapi-secret" {
			t.Errorf("%s went with %q", c.path, c.token)
		}
	}
	if want := []string{"POST /api/2.0/sql/statements", "GET /api/2.0/sql/statements/s1", "GET /api/2.0/sql/statements/s1/result/chunks/1"}; !slices.Equal(paths, want) {
		t.Errorf("it was asked %v", paths)
	}
	for key, want := range map[string]any{
		"statement": "select :md_p1 as a, :md_p2, :md_p3 from t", "catalog": "main", "schema": "shop", "warehouse_id": "abc123",
		"parameters": []any{
			map[string]any{"name": "md_p1", "type": "STRING", "value": "x'; --"},
			map[string]any{"name": "md_p2", "type": "INT", "value": "3"},
			map[string]any{"name": "md_p3", "type": "DOUBLE", "value": "2.5"},
		},
	} {
		if got := received.seen()[0].body[key]; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v", key, got)
		}
	}
}

// The parts of a large answer are in a storage, whose address is the permission.
func TestTheTokenOfDatabricksOnlyGoesToTheWorkspace(t *testing.T) {
	pools, received := serve(t, func(_ int, c call) (int, string) {
		if c.host == "storage.example.com" {
			return 200, `[["1"],["2"]]`
		}

		return 200, `{"statement_id":"s1","status":{"state":"SUCCEEDED"},"manifest":{"schema":{"columns":[{"name":"n","type_text":"INT"}]}},
			"result":{"external_links":[{"external_link":"https://storage.example.com/x?sig=1"}]}}`
	})
	total := int64(0)
	_, err := pools.Stream(t.Context(), lakehouse(), "select n from t", nil, func(_ []Column, row []any) error {
		total += row[0].(int64)

		return nil
	})
	if err != nil || total != 3 {
		t.Errorf("got %d (%v)", total, err)
	}
	if last := received.seen()[len(received.seen())-1]; last.host != "storage.example.com" || last.header.Get("Authorization") != "" {
		t.Errorf("%s was asked with %q", last.host, last.header.Get("Authorization"))
	}
}

func TestAServicePrincipalOfDatabricksGetsAToken(t *testing.T) {
	refused := false
	pools, received := serve(t, func(_ int, c call) (int, string) {
		if c.path == "/oidc/v1/token" {
			return 200, `{"access_token":"fresh","expires_in":3600}`
		}
		if !refused {
			refused = true

			return 401, `{"error_code":"401","message":"expired"}`
		}

		return 200, `{"status":{"state":"SUCCEEDED"}}`
	})
	source := lakehouse()
	source.Username = "client"
	run(t, pools, source, "select 1")
	if len(received.seen()) != 4 || !strings.HasPrefix(received.seen()[0].header.Get("Authorization"), "Basic ") || received.seen()[3].header.Get("Authorization") != "Bearer fresh" {
		t.Errorf("got %v", received.seen())
	}
}

func TestWhatGoesWrongInDatabricks(t *testing.T) {
	for body, want := range map[string]Reason{
		`{"status":{"state":"FAILED","error":{"error_code":"BAD_REQUEST","message":"[UNRESOLVED_COLUMN.WITH_SUGGESTION] A column x"}}}`: UnknownColumn,
		`{"status":{"state":"FAILED","error":{"error_code":"BAD_REQUEST","message":"[PARSE_SYNTAX_ERROR] Syntax error"}}}`:              SyntaxError,
		`{"status":{"state":"FAILED","error":{"error_code":"BAD_REQUEST","message":"[INSUFFICIENT_PERMISSIONS] no"}}}`:                  PermissionDenied,
		`{"statement_id":"s1","status":{"state":"RUNNING"}}`:                                                                            TimedOut,
		`401`: AuthFailed,
	} {
		canceled := false
		pools, _ := serve(t, func(_ int, c call) (int, string) {
			canceled = canceled || strings.HasSuffix(c.path, "/s1/cancel")
			if body == "401" {
				return http.StatusUnauthorized, "{}"
			}

			return 200, body
		})
		pools.settings.Statement = 300 * time.Millisecond
		if _, err := pools.Run(t.Context(), lakehouse(), "select x from t"); err == nil || ReasonOf(err) != want || canceled != (want == TimedOut) {
			t.Errorf("%s: %v is %q, want %q (cancelled: %v)", body, err, ReasonOf(err), want, canceled)
		}
	}
	if _, err := open(t, quick).Run(t.Context(), lakehouse(), "DROP TABLE t"); ReasonOf(err) != PermissionDenied {
		t.Errorf("got %v", err)
	}
}

// Days are cut in the zone of the warehouse, and it cannot be chosen for one statement.
func TestAWarehouseInAnotherZoneIsRefusedByTheTest(t *testing.T) {
	for zone, fine := range map[string]bool{"Etc/UTC": true, "UTC": true, "America/Sao_Paulo": false} {
		pools, _ := serve(t, func(int, call) (int, string) {
			return 200, `{"status":{"state":"SUCCEEDED"},"manifest":{"schema":{"columns":[{"name":"v","type_text":"STRING"},{"name":"z","type_text":"STRING"},{"name":"n","type_text":"BIGINT"}]}},
				"result":{"data_array":[["4.0.0 abc","` + zone + `","2"]]}}`
		})
		status, err := pools.Ping(t.Context(), lakehouse())
		if fine != (err == nil) || fine && status.Version != "4.0.0" {
			t.Errorf("%s: %v (%v)", zone, status, err)
		}
	}
}
