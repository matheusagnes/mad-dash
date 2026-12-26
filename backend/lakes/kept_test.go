package lakes_test

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json/v2"
	"encoding/pem"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.laravel.com/model"

	"app/lakes"
	"app/models"
	"app/services"
)

// warehouse answers as the documentation of BigQuery says. There is none to run in a test, and no
// real account was asked.
type warehouse struct {
	t    *testing.T
	rows [][]string // id, city and the microseconds of the change, where "" is empty
	jobs map[string][][]string
	// queries are the ones that were charged for, and names the ones that Google knows them by.
	queries []string
	names   map[string]string
	lost    bool // the answers that it kept
	fails   int  // so many pages
	pages   int  // that were read
}

var (
	selected = regexp.MustCompile("^SELECT (.*) FROM `visits`")
	fields   = map[string]string{"id": "INTEGER", "city": "STRING", "at": "TIMESTAMP"}
	places   = map[string]int{"id": 0, "city": 1, "at": 2}
)

func (w *warehouse) ServeHTTP(to http.ResponseWriter, r *http.Request) {
	say := func(status int, answer any) {
		to.WriteHeader(status)
		json.MarshalWrite(to, answer)
	}
	missing := map[string]any{"error": map[string]any{"message": "Not found", "errors": []any{map[string]any{"reason": "notFound"}}}}
	project, path, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/api/"), "/")
	switch {
	case r.URL.Path == "/token":
		say(200, map[string]any{"access_token": "t", "expires_in": 3600})
	case project != "acme-data":
		say(404, missing)
	case path == "datasets/sales/tables/visits/data":
		rows := []any{}
		for _, row := range w.rows {
			rows = append(rows, cells(row, strings.Split(r.URL.Query().Get("selectedFields"), ",")))
		}
		say(200, map[string]any{"rows": rows})
	case path == "queries":
		var asked struct {
			Query  string `json:"query"`
			Name   string `json:"requestId"`
			Dry    bool   `json:"dryRun"`
			Most   string `json:"maximumBytesBilled"`
			Values []struct {
				Value struct {
					Value string `json:"value"`
				} `json:"parameterValue"`
			} `json:"queryParameters"`
		}
		if err := json.UnmarshalRead(r.Body, &asked); err != nil {
			w.t.Error(err)
		}
		if asked.Dry {
			say(200, map[string]any{"jobComplete": true, "totalBytesProcessed": "1000", "schema": schemaOf("id")})

			return
		}
		if answer := catalogOf(asked.Query); answer != nil {
			say(200, answer)

			return
		}
		if strings.Contains(asked.Query, "MAX(") {
			latest := ""
			for _, row := range w.rows {
				latest = max(latest, row[2])
			}
			say(200, map[string]any{"jobComplete": true, "schema": schemaOf("at"), "rows": []any{cells([]string{"", "", latest}, []string{"at"})}})

			return
		}
		job, known := w.names[asked.Name]
		if !known {
			job = "job" + strconv.Itoa(len(w.queries))
			w.names[asked.Name] = job
			w.queries = append(w.queries, asked.Query)
			rows := slices.Clone(w.rows)
			if len(asked.Values) == 2 {
				micros := func(i int) string {
					at, err := time.Parse(time.DateTime, asked.Values[i].Value.Value)
					if err != nil {
						w.t.Error(err)
					}

					return strconv.FormatInt(at.UnixMicro(), 10)
				}
				rows = slices.DeleteFunc(rows, func(row []string) bool { return row[2] < micros(0) || row[2] > micros(1) })
			}
			w.jobs[job] = rows
		}
		say(200, map[string]any{"jobComplete": false, "jobReference": map[string]any{"jobId": job, "location": "EU"}})
	default:
		job := strings.TrimPrefix(path, "queries/")
		number, _ := strconv.Atoi(strings.TrimPrefix(job, "job"))
		rows, ok := w.jobs[job]
		switch {
		case !ok || w.lost:
			say(404, missing)

			return
		case w.fails > 0:
			w.fails--
			say(503, map[string]any{})

			return
		}
		w.pages++
		from, _ := strconv.Atoi(r.URL.Query().Get("pageToken"))
		names := strings.Split(strings.ReplaceAll(selected.FindStringSubmatch(w.queries[number])[1], "`", ""), ", ")
		answer := map[string]any{"jobComplete": true, "schema": schemaOf(names...)}
		page := []any{}
		for _, row := range rows[from:min(from+2, len(rows))] {
			page = append(page, cells(row, names))
		}
		if answer["rows"] = page; from+2 < len(rows) {
			answer["pageToken"] = strconv.Itoa(from + 2)
		}
		say(200, answer)
	}
}

func schemaOf(names ...string) any {
	made := []any{}
	for _, name := range names {
		made = append(made, map[string]any{"name": name, "type": fields[name]})
	}

	return map[string]any{"fields": made}
}

func cells(row, names []string) any {
	made := []any{}
	for _, name := range names {
		if value := row[places[name]]; value != "" {
			made = append(made, map[string]any{"v": value})
		} else {
			made = append(made, map[string]any{"v": nil})
		}
	}

	return map[string]any{"f": made}
}

func catalogOf(query string) any {
	text := func(rows ...[]any) any {
		shown, columns := []any{}, []any{}
		for _, row := range rows {
			line := []any{}
			for _, cell := range row {
				if number, ok := cell.(int); ok {
					cell = strconv.Itoa(number)
				}
				line = append(line, map[string]any{"v": cell})
			}
			shown = append(shown, map[string]any{"f": line})
		}
		for i := range rows[0] {
			kind := "STRING"
			if text := fmt.Sprint(rows[0][i]); text == "true" || text == "false" {
				kind = "BOOLEAN"
			} else if _, ok := rows[0][i].(int); ok {
				kind = "INTEGER"
			}
			columns = append(columns, map[string]any{"name": strconv.Itoa(i), "type": kind})
		}

		return map[string]any{"jobComplete": true, "schema": map[string]any{"fields": columns}, "rows": shown}
	}
	switch {
	case strings.Contains(query, "INFORMATION_SCHEMA.TABLES"):
		return text([]any{"visits", "false", nil})
	case strings.Contains(query, "INFORMATION_SCHEMA.TABLE_STORAGE"): // the numbers of rows that it keeps
		return text([]any{"visits", 5})
	case strings.Contains(query, "INFORMATION_SCHEMA.COLUMNS"):
		return text([]any{"visits", "id", "INT64", "true"}, []any{"visits", "city", "STRING", "true"}, []any{"visits", "at", "TIMESTAMP", "true"})
	}

	return nil
}

func micros(text string) string {
	at, _ := time.Parse(time.DateTime, text)

	return strconv.FormatInt(at.UnixMicro(), 10)
}

// inBigQuery is a shop whose source is there.
func inBigQuery(t *testing.T, variables map[string]string) (*shop, *warehouse) {
	t.Helper()
	s := open(t, variables)
	w := &warehouse{t: t, jobs: map[string][][]string{}, names: map[string]string{}, rows: [][]string{
		{"1", "Recife", micros("2026-01-01 10:00:00")}, {"2", "Natal", micros("2026-01-02 10:00:00")}, {"3", "", micros("2026-01-03 10:00:00")},
		{"4", "Olinda", micros("2026-01-04 10:00:00")}, {"5", "Belém", micros("2026-01-05 10:00:00")},
	}}
	server := httptest.NewServer(w)
	t.Cleanup(server.Close)
	in := services.From(s.client.Context())
	in.Databases = in.Databases.Elsewhere(map[string]string{
		"https://oauth2.googleapis.com/token": server.URL + "/token", "https://bigquery.googleapis.com/bigquery/v2/projects/": server.URL + "/api/",
	})
	t.Cleanup(in.Databases.Close)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	file, err := json.Marshal(map[string]string{
		"type": "service_account", "project_id": "acme-data", "client_email": "reader@acme-data.iam.gserviceaccount.com",
		"private_key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})),
	})
	if err != nil {
		t.Fatal(err)
	}
	made := s.as(s.ana).PostJSON("/api/v1/datasources", map[string]any{
		"name": "Warehouse", "engine": "bigquery", "mode": "direct", "database": "sales", "credentials": string(file), "options": map[string]any{"location": "EU"},
	}).AssertStatus(http.StatusCreated)
	ulid := data[models.DataSourceSummary](t, made).ULID
	if s.source, err = model.Query[models.DataSource]().WhereEq("ulid", ulid).First(s.client.Context()); err != nil {
		t.Fatal(err)
	}

	return s, w
}

func visits(s *shop, change map[string]any) map[string]any {
	wish := map[string]any{"dataSourceUlid": s.source.ULID, "sourceTable": "visits", "label": "Visits", "mode": "whole", "key": []string{"id"}, "columns": []any{
		map[string]any{"name": "id", "treatment": "keep"}, map[string]any{"name": "city", "treatment": "keep"}, map[string]any{"name": "at", "treatment": "keep"},
	}}
	maps.Copy(wish, change)

	return wish
}

func (s *shop) visits(change map[string]any) models.LakeTableSummary {
	s.t.Helper()

	return data[models.LakeTableSummary](s.t, s.as(s.ana).PostJSON(tables, visits(s, change)).AssertStatus(http.StatusCreated))
}

func (s *shop) finish(table models.LakeTableSummary) models.LakeTableSummary {
	s.t.Helper()
	for range 50 {
		if table = s.show(table); last(table) != "reading" {
			break
		}
		s.wake()
	}

	return table
}

func (s *shop) lake(table, column string) string {
	return s.engine.has(s.ana.Organization.ULID, table, column)
}

func TestATableIsAskedForOnceWhereItIsCharged(t *testing.T) {
	s, w := inBigQuery(t, map[string]string{"MD_LAKE_PART_ROWS": "2"})
	offer := data[lakes.Offer](t, s.as(s.ana).Get("/api/v1/lake/datasources/"+s.source.ULID+"/table?table="+url.QueryEscape("visits")).AssertOK())
	if offer.Rows == nil || *offer.Rows != 5 || !slices.Equal(offer.KeyChoices, []string{"id", "city", "at"}) || len(offer.Key) != 0 || offer.Charge == nil || offer.Charge.Bytes != 1000 || offer.Charge.Most != 20<<30 || len(w.queries) != 0 {
		t.Fatalf("%+v, after %v", offer, w.queries)
	}

	table := s.visits(nil)
	s.wake() // the first page, and it says where it is
	w.fails = 1
	s.wake()
	if got := last(s.show(table)); !strings.HasPrefix(got, "reading ") {
		t.Fatalf("a page that failed gives %q", got)
	}
	s.client.Travel(time.Minute)
	s.wake()
	w.rows = append(w.rows, []string{"6", "Late", micros("2026-01-06 10:00:00")})
	if table = s.finish(table); last(table) != "published" || s.lake("visits", "id") != "1 2 3 4 5" {
		t.Fatalf("%s with %s", last(table), s.lake("visits", "id"))
	}
	if len(w.queries) != 1 || table.LastRun.Charged != 1000 || table.LastRun.RowsRead != 5 {
		t.Errorf("%d queries and %+v", len(w.queries), table.LastRun)
	}
	if got := s.lake("visits", "at"); !strings.HasPrefix(got, "2026-01-01 10:00:00+00:00 ") {
		t.Errorf("a moment is %q", got)
	}
}

func TestAKeyThatSomebodyChoseIsProved(t *testing.T) {
	s, w := inBigQuery(t, nil)
	if table := s.finish(s.visits(map[string]any{"key": []string{"city"}})); last(table) != "failed lake.key_repeated" {
		t.Errorf("a key that is empty in a row gives %q", last(table)) // of the third
	}
	w.rows = append(w.rows, []string{"1", "Again", ""})
	if table := s.finish(s.visits(nil)); last(table) != "failed lake.key_repeated" {
		t.Errorf("a key of two rows gives %q", last(table))
	}
	if table := s.finish(s.visits(map[string]any{"key": []string{}})); last(table) != "published" || *table.Rows != 6 {
		t.Errorf("without a key it is %q", last(table))
	}
	for _, key := range [][]string{{"nothing"}, {"id", "id"}} {
		s.as(s.ana).PostJSON(tables, visits(s, map[string]any{"key": key})).AssertStatus(http.StatusUnprocessableEntity)
	}
}

func TestOnlyWhatChangedWhereNoKeyIsEnforced(t *testing.T) {
	s, w := inBigQuery(t, nil)
	table := s.finish(s.visits(map[string]any{"mode": "changed", "changedColumn": "at"}))
	if last(table) != "published" {
		t.Fatal(last(table))
	}
	w.rows[0] = []string{"1", "Caruaru", micros("2026-01-07 10:00:00")}
	table = s.finish(s.copy(table, nil))
	if got := s.lake("visits", "city"); last(table) != "published" || !strings.Contains(got, "Caruaru") || strings.Contains(got, "Recife") {
		t.Fatalf("%s with %s", last(table), got)
	}
	if query := w.queries[len(w.queries)-1]; !strings.Contains(query, "WHERE `at` >= CAST(? AS TIMESTAMP) AND `at` <= CAST(? AS TIMESTAMP)") || strings.Contains(query, "ORDER BY") {
		t.Errorf("it asked for %s", query)
	}

	// After a week, 2 is gone, 7 says when it changed and comes the next time, and 8 does not: then
	// everything is copied, because asking for it alone costs the same.
	w.rows = append(slices.Delete(w.rows, 1, 2), []string{"7", "New", micros("2026-01-18 10:00:00")})
	s.client.Travel(8 * 24 * time.Hour)
	table = s.finish(s.copy(table, nil))
	if got := s.lake("visits", "id"); got != "1 3 4 5 7" {
		t.Errorf("after a week the lake has %s, and the last run is %s", got, last(table))
	}
	w.rows = append(w.rows, []string{"8", "Silent", ""})
	s.client.Travel(8 * 24 * time.Hour)
	table = s.finish(s.copy(table, nil))
	if got := s.lake("visits", "id"); got != "1 3 4 5 7 8" {
		t.Errorf("a row without a date did not come: %s, and the last run is %s", got, last(table))
	}
}

func TestNothingIsReadAboveTheLimitOfWhatIsCharged(t *testing.T) {
	s, w := inBigQuery(t, nil)
	pace := "/api/v1/lake/datasources/" + s.source.ULID + "/pace"
	s.as(s.ana).PutJSON(pace, map[string]any{"rowsPerSecond": 0, "maxBytes": 999}).AssertOK()
	table := s.finish(s.visits(nil))
	if last(table) != "failed lake.too_costly" || len(w.queries) != 0 {
		t.Errorf("%q after %v", last(table), w.queries)
	}
	s.as(s.ana).PutJSON(pace, map[string]any{"rowsPerSecond": 0, "maxBytes": 1000}).AssertOK()
	if table = s.finish(s.copy(table, nil)); last(table) != "published" {
		t.Error(last(table))
	}
}

func TestAnAnswerThatIsNotKeptAnyMore(t *testing.T) {
	s, w := inBigQuery(t, map[string]string{"MD_LAKE_PART_ROWS": "2"})
	table := s.visits(nil)
	s.wake()
	w.lost = true
	s.wake()
	s.is(table, "failed lake.answer_expired") // too early to be true, so it is not asked again
	if len(w.queries) != 1 {
		t.Errorf("it was charged %d times", len(w.queries))
	}

	w.lost = false
	table = s.copy(table, nil)
	s.wake()
	s.client.Travel(25 * time.Hour)
	w.lost = true
	s.wake()
	w.lost = false
	if table = s.finish(table); last(table) != "published" || s.lake("visits", "id") != "1 2 3 4 5" || len(w.queries) != 3 {
		t.Errorf("%s with %s, after %d queries", last(table), s.lake("visits", "id"), len(w.queries))
	}
}
