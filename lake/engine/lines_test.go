package engine

import (
	"bufio"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// inLines asks for lines, and gives the first one, how many rows came and the end.
func inLines(t *testing.T, server *httptest.Server, statement string, limit int) (columns []Column, rows int, end *End) {
	t.Helper()
	body, err := json.Marshal(map[string]any{"sql": statement, "limit": limit, "lines": true, "seconds": 60})
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.Post(server.URL+"/query", "application/json", strings.NewReader(string(body)))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	lines := bufio.NewScanner(response.Body)
	for lines.Scan() {
		switch line := lines.Bytes(); {
		case columns == nil && line[0] == '[':
			err = json.Unmarshal(line, &columns)
		case line[0] == '[':
			rows++
		case response.StatusCode == http.StatusOK:
			end = new(End)
			err = json.Unmarshal(line, end)
		default:
			end = &End{Failure: new(Failure)}
			err = json.Unmarshal(line, end.Failure)
		}
		if err != nil {
			t.Fatalf("%s: %v", lines.Text(), err)
		}
	}

	return columns, rows, end
}

func TestAFileOfAMillionRowsDoesNotNeedMemory(t *testing.T) {
	server := httptest.NewServer(Handler(open(t), time.Minute, func() { t.Error("it was taken for stuck") }))
	defer server.Close()

	const wide = "SELECT range AS id, 'customer ' || range AS name, md5(range::VARCHAR) AS code, range / 7 AS share, DATE '2025-01-01' + (range % 365)::INTEGER AS day FROM range(1000001)"
	columns, rows, end := inLines(t, server, wide, 1_000_000)
	if len(columns) != 5 || columns[4].Name != "day" || rows != 1_000_000 || end == nil || end.Failure != nil || !end.Truncated {
		t.Errorf("got %v, %d rows and %+v", columns, rows, end)
	}
	if _, rows, end := inLines(t, server, "SELECT * FROM customers", 1000); rows != 8 || end == nil || end.Failure != nil || end.Truncated {
		t.Errorf("got %d rows and %+v", rows, end)
	}
	for statement, code := range map[string]string{
		"SELECT * FROM nothing":                      "refused",
		"DELETE FROM customers":                      "refused",
		"SELECT ('x' || id)::INTEGER FROM customers": "failed",
	} {
		if _, rows, end := inLines(t, server, statement, 1000); rows != 0 || end == nil || end.Failure == nil || end.Failure.Code != code {
			t.Errorf("%s gave %d rows and %+v", statement, rows, end)
		}
	}
}

// The server writes the days of the zone of an organization, and of nobody else.
func TestTheClocksOfAZone(t *testing.T) {
	reader := open(t)
	for statement, want := range map[string]string{
		"SELECT strftime(timezone('America/Sao_Paulo', to_timestamp(epoch(TIMESTAMP '2025-01-01 02:30:00'))), '%Y-%m-%d %H:%M')":      "2024-12-31 23:30",
		"SELECT strftime(timezone('America/Sao_Paulo', to_timestamp(epoch(TIMESTAMPTZ '2025-01-01 02:30:00+00'))), '%Y-%m-%d %H:%M')": "2024-12-31 23:30",
		"SELECT strftime(timezone('America/Sao_Paulo', to_timestamp(epoch(TIMESTAMP '2018-11-04 03:00:00'))), '%Y-%m-%d %H:%M')":      "2018-11-04 01:00",
		"SELECT strftime(date_trunc('day', TIMESTAMPTZ '2025-01-01 02:30:00+00'), '%Y-%m-%d %H:%M')":                                  "2025-01-01 00:00",
	} {
		answer, err := reader.Query(t.Context(), statement, nil, 1)
		if err != nil || answer.Rows[0][0] != want {
			t.Errorf("%s gave %v (%v)", statement, answer, err)
		}
	}
}
