package transport

import (
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
)

// amazon answers to the actions of Athena.
func amazon(t *testing.T, answer func(action string, ask map[string]any) (status int, body string)) (*Pools, Source) {
	t.Helper()
	pools, _ := serve(t, func(_ int, c call) (int, string) {
		if c.host != "athena.sa-east-1.amazonaws.com" || c.method != http.MethodPost {
			t.Errorf("it was asked %s %s", c.method, c.host)
		}
		_, action, _ := strings.Cut(c.header.Get("X-Amz-Target"), ".")

		return answer(action, c.body)
	})

	return pools, Source{
		Engine: Athena, Location: "sa-east-1", Database: "Shop", Username: "AKIDEXAMPLE", Password: "secret", Warehouse: "bi", Results: "s3://answers/", ReadOnly: true,
	}
}

func TestTheProtocolOfAthena(t *testing.T) {
	waited := false
	pools, source := amazon(t, func(action string, ask map[string]any) (int, string) {
		switch action {
		case "StartQueryExecution":
			delete(ask, "ClientRequestToken")
			want := map[string]any{
				"QueryString": "select ? as a from t", "WorkGroup": "bi", "ExecutionParameters": []any{"'it''s'"},
				"QueryExecutionContext": map[string]any{"Database": "Shop"}, "ResultConfiguration": map[string]any{"OutputLocation": "s3://answers/"},
			}
			if !reflect.DeepEqual(ask, want) {
				t.Errorf("it was asked %v", ask)
			}

			return 200, `{"QueryExecutionId":"q"}`
		case "GetQueryExecution":
			if !waited {
				waited = true

				return 200, `{"QueryExecution":{"Status":{"State":"RUNNING"}}}`
			}

			return 200, `{"QueryExecution":{"StatementType":"DML","Status":{"State":"SUCCEEDED"}}}`
		case "GetQueryResults":
			if ask["NextToken"] == "more" {
				return 200, `{"ResultSet":{"ResultSetMetadata":{"ColumnInfo":[]},"Rows":[{"Data":[{"VarCharValue":"2"},{},{},{},{}]}]}}`
			}

			return 200, `{"NextToken":"more","ResultSet":{"ResultSetMetadata":{"ColumnInfo":[{"Label":"n","Type":"bigint"},{"Label":"d","Type":"decimal","Precision":10,"Scale":2},
				{"Label":"at","Type":"timestamp with time zone"},{"Label":"b","Type":"varbinary"},{"Label":"ok","Type":"boolean"}]},
				"Rows":[{"Data":[{"VarCharValue":"n"},{"VarCharValue":"d"},{"VarCharValue":"at"},{"VarCharValue":"b"},{"VarCharValue":"ok"}]},
				{"Data":[{"VarCharValue":"9007199254740993"},{"VarCharValue":"1.10"},{"VarCharValue":"2026-12-25 10:20:30.000 UTC"},{"VarCharValue":"6f 69"},{"VarCharValue":"true"}]}]}}`
		}
		t.Errorf("it was asked to %s", action)

		return 400, "{}"
	})
	got := run(t, pools, source, "select ? as a from t", "it's")
	want := [][]any{{int64(9007199254740993), "1.10", "2026-12-25 10:20:30 +00:00", "oi", true}, {int64(2), nil, nil, nil, nil}}
	if !reflect.DeepEqual(got.Rows, want) || got.Columns[1] != (Column{"d", "DECIMAL(10,2)"}) {
		t.Errorf("got %v of %v", got.Rows, got.Columns)
	}
	if _, err := pools.Run(t.Context(), source, "select ?", strings.Repeat("a", 1023)); err == nil || strings.Contains(err.Error(), "aaa") {
		t.Errorf("a text that Athena does not take: %v", err)
	}
}

func TestWhatGoesWrongInAthena(t *testing.T) {
	stopped := 0
	for reason, want := range map[string]Reason{
		"COLUMN_NOT_FOUND: line 1:8: Column 'x' cannot be resolved":      UnknownColumn,
		"SYNTAX_ERROR: line 1:8: mismatched input":                       SyntaxError,
		"Query cancelled! : Bytes scanned limit was exceeded":            CostLimit,
		"HIVE_BAD_DATA: Field a's type INT96 in parquet is incompatible": "",
		"RUNNING":                     TimedOut,
		"UnrecognizedClientException": AuthFailed,
		"AccessDeniedException":       PermissionDenied,
	} {
		pools, source := amazon(t, func(action string, _ map[string]any) (int, string) {
			switch {
			case action == "StopQueryExecution":
				stopped++
			case strings.HasSuffix(reason, "Exception"):
				return 400, `{"__type":"com.amazon.coral.service#` + reason + `","message":"no"}`
			case action == "StartQueryExecution":
				return 200, `{"QueryExecutionId":"q"}`
			case reason == "RUNNING":
				return 200, `{"QueryExecution":{"Status":{"State":"RUNNING"}}}`
			}

			return 200, `{"QueryExecution":{"Status":{"State":"FAILED","StateChangeReason":"` + reason + `"}}}`
		})
		pools.settings.Statement = 300 * time.Millisecond
		if _, err := pools.Run(t.Context(), source, "select x from t"); err == nil || ReasonOf(err) != want {
			t.Errorf("%s: %v is %q, want %q", reason, err, ReasonOf(err), want)
		}
	}
	if stopped != 1 {
		t.Errorf("%d queries were stopped", stopped)
	}
}

func TestARegionOfAWSCannotNameAnotherServer(t *testing.T) {
	for _, region := range []string{"", "x.example.com/", "us-east-1.example.com#", "us-east-1\n"} {
		_, err := open(t, quick).Run(t.Context(), Source{Engine: Athena, Location: region, Username: "a", Password: "b"}, "select 1")
		if _, ok := errors.AsType[*ConnectError](err); !ok {
			t.Errorf("%q: %v", region, err)
		}
	}
}

// The signature was calculated apart, in Python, by the steps of the documentation of AWS and with
// the key of its examples.
func TestTheSignatureOfAWS(t *testing.T) {
	request, _ := http.NewRequest(http.MethodPost, "https://athena.us-east-1.amazonaws.com/", nil)
	request.Header.Set("Content-Type", "application/x-amz-json-1.1")
	request.Header.Set("X-Amz-Target", "AmazonAthena.ListWorkGroups")
	signAWS(request, []byte("{}"), "athena", "us-east-1", "AKIDEXAMPLE", "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY", time.Date(2015, 8, 30, 12, 36, 0, 0, time.UTC))
	want := "AWS4-HMAC-SHA256 Credential=AKIDEXAMPLE/20150830/us-east-1/athena/aws4_request, SignedHeaders=content-type;host;x-amz-date;x-amz-target, Signature=9c1492fd3cdfdd6ea0cd587ad188e652b82a6b3ba8e8ecd0ca540e416e071923"
	if got := request.Header.Get("Authorization"); got != want {
		t.Errorf("got %s", got)
	}
}
