package feature_test

import (
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/engine/failure"
	"app/engine/sqlgen"
	"app/engine/transport"
	"app/models"
	"app/services"
	"app/sources"
	"app/tenant"
	"app/tests"
)

// stock is an organization where Ana owns everything and Eva edits, with a model that may
// be copied.
type stock struct {
	t          *testing.T
	client     *laraveltest.Client
	ana, eva   tests.Person
	source     models.DataSource
	dataset    models.Dataset
	url        string // of the model
	root       string // where this server keeps files, and reads SQLite
	owner, mid *laraveltest.Client
}

var daily = map[string]any{"kind": "daily", "hour": 4, "timezone": "UTC"}

func keep(t *testing.T, variables map[string]string) *stock {
	t.Helper()
	settings := map[string]string{"MD_SQLITE_ROOT": filepath.Dir(t.TempDir())}
	for name, value := range variables {
		settings[name] = value
	}
	client := tests.New(t, settings)
	client.TravelTo(time.Date(2027, 1, 13, 10, 30, 0, 0, time.UTC))
	s := &stock{t: t, client: client, root: settings["MD_SQLITE_ROOT"]}
	s.ana = tests.Join(t, client, "ana@example.com", models.Owner, nil)
	s.eva = tests.Join(t, client, "eva@example.com", models.Editor, &s.ana.Organization)
	s.owner, s.mid = client.WithToken(s.ana.Token), client.WithToken(s.eva.Token)
	s.source = connect(t, client, s.ana, nil)
	s.exec(`ALTER TABLE orders ADD COLUMN day DATE; ALTER TABLE orders ADD COLUMN paid INTEGER;
		UPDATE orders SET day = '2026-01-0' || id, paid = id = 2;
		INSERT INTO orders (region, total, day, paid) VALUES (NULL, NULL, NULL, NULL), ('', 0.1, '2026-02-01', 1), ('SOUTH', 0.2, '2026-02-02', 0)`)
	s.url, s.dataset = modeled(t, client, s.ana, s.source, stocked())

	return s
}

func stocked() map[string]any {
	definition := sales()
	definition["fields"] = append(definition["fields"].([]any),
		map[string]any{"name": "id", "type": "number", "table": "o", "column": "id"},
		map[string]any{"name": "day", "type": "date", "table": "o", "column": "day"},
		map[string]any{"name": "paid", "type": "boolean", "table": "o", "column": "paid"},
	)
	definition["metrics"] = append(definition["metrics"].([]any),
		map[string]any{"name": "orders", "agg": "count", "field": "id"},
		map[string]any{"name": "average", "agg": "avg", "field": "total"},
		map[string]any{"name": "last", "agg": "max", "field": "day"},
	)

	return definition
}

func (s *stock) exec(statement string) {
	s.t.Helper()
	run(s.t, *s.source.Database, statement)
}

func run(t *testing.T, path, statement string) {
	t.Helper()
	file, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err := file.Exec(statement); err != nil {
		t.Fatal(err)
	}
}

func (s *stock) file() string {
	return services.From(s.client.Context()).Databases.Copies(&s.ana.Organization).Path
}

// tables are the ones in the file of the copies.
func (s *stock) tables(want int) {
	s.t.Helper()
	file, err := sql.Open("sqlite", "file:"+s.file()+"?mode=ro")
	if err != nil {
		s.t.Fatal(err)
	}
	defer file.Close()
	count := 0
	if err := file.QueryRow("SELECT count(*) FROM sqlite_master WHERE type = 'table'").Scan(&count); err != nil {
		s.t.Fatal(err)
	}
	if count != want {
		s.t.Errorf("%d tables in the file, want %d", count, want)
	}
}

func (s *stock) copied() {
	s.t.Helper()
	s.owner.PutJSON(s.url+"/materialization", map[string]any{"mode": "table", "schedule": daily}).AssertOK()
	contains(s.t, s.owner.PostJSON(s.url+"/materialize", nil).AssertOK().Body, `"status":"ok"`)
}

// rolled creates a rollup by these dimensions, makes it and returns its URL.
func (s *stock) rolled(name string, dimensions ...string) string {
	s.t.Helper()
	url := s.url + "/rollups/" + ulidOf(s.t, s.owner.PostJSON(s.url+"/rollups", map[string]any{
		"name": name, "schedule": daily, "definition": map[string]any{
			"dimensions": dimensions, "metrics": []string{"revenue", "orders", "average"}, "timeDimension": nil, "filters": []any{},
		},
	}).AssertStatus(http.StatusCreated).Body)
	contains(s.t, s.owner.PostJSON(url+"/refresh", nil).AssertOK().Body, `"status":"ok"`)

	return url
}

type shownData struct {
	Data struct {
		Block   any `json:"block"`
		Columns any `json:"columns"`
	} `json:"data"`
	Meta struct {
		DataSource, Cache string
		Rollup            struct{ Name string }
	} `json:"meta"`
}

func answered(t *testing.T, body string) (from, numbers string) {
	t.Helper()
	var answer shownData
	if err := json.Unmarshal([]byte(body), &answer, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err, body)
	}
	from = answer.Meta.DataSource
	if answer.Meta.Rollup.Name != "" {
		from = answer.Meta.Rollup.Name
	}
	written, err := json.Marshal(answer.Data, json.Deterministic(true))
	if err != nil {
		t.Fatal(err)
	}

	return from, string(written)
}

func (s *stock) ask(as *laraveltest.Client, kind string, spec any) (from, numbers string) {
	s.t.Helper()
	s.client.Travel(2 * time.Second) // there is a limit of requests

	return answered(s.t, as.PostJSON(widgets+"/preview", map[string]any{
		"kind": kind, "datasetUlid": s.dataset.ULID, "spec": spec,
	}).AssertOK().Body)
}

func TestACopyAnswersLikeItsSource(t *testing.T) {
	s := keep(t, nil)
	table := map[string]any{"type": "table"}
	field := func(name string, more ...string) map[string]any {
		asked := map[string]any{"field": name}
		if len(more) > 0 {
			asked["grain"] = more[0]
		}

		return asked
	}
	query := func(metrics []string, filters []any, dimensions ...any) any {
		order := []any{}
		for _, dimension := range dimensions {
			order = append(order, map[string]any{"ref": dimension.(map[string]any)["field"]})
		}

		return map[string]any{"display": table, "query": map[string]any{
			"dimensions": dimensions, "metrics": metrics, "orderBy": order, "filters": filters,
		}}
	}
	where := func(name, op string, value any) []any {
		return []any{map[string]any{"field": name, "op": op, "value": value}}
	}
	all := []string{"revenue", "orders", "average", "last"}
	questions := map[string]any{
		"region":    query(all, nil, field("region")),
		"paid":      query(all, nil, field("paid")),
		"day":       query(all, nil, field("day")),
		"month":     query(all, nil, field("day", "month")),
		"total":     query(all, nil),
		"rows":      query(nil, nil, field("region"), field("day"), field("paid")),
		"yes":       query(all, where("paid", "=", true), field("region")),
		"day from":  query(all, where("day", ">=", "2026-01-02"), field("region")),
		"text":      query(all, where("region", "=", "south"), field("region")),
		"any":       query(all, where("region", "in", []string{"south", "north"}), field("region")),
		"nothing":   query(all, where("region", "=", "west"), field("region")),
		"no region": query(all, []any{map[string]any{"field": "region", "op": "is_null"}}),
	}
	before := map[string]string{}
	for name, question := range questions {
		from := ""
		if from, before[name] = s.ask(s.owner, "model", question); from != "" {
			t.Fatal(name, "came from", from)
		}
	}
	pivot := map[string]any{"pivot": map[string]any{
		"rows": []any{field("region")}, "cols": []any{field("paid")}, "values": []any{map[string]any{"metric": "revenue"}},
	}}
	_, crossed := s.ask(s.owner, "pivot", pivot)

	s.copied()
	s.rolled("By region and payment", "region", "paid")
	s.rolled("By region", "region")
	used := map[string]string{
		"region": "materialized", "paid": "materialized", "text": "materialized",
		"day": "materialized", "month": "materialized", "rows": "materialized",
	}
	for name, question := range questions {
		from, numbers := s.ask(s.owner, "model", question)
		if numbers != before[name] {
			t.Errorf("%s from %s\n%s\nand not\n%s", name, from, numbers, before[name])
		}
		if from == "" || used[name] != "" && from != used[name] {
			t.Errorf("%s came from %q", name, from)
		}
	}
	if from, numbers := s.ask(s.owner, "pivot", pivot); from != "By region and payment" || numbers != crossed {
		t.Errorf("the pivot from %q\n%s\nand not\n%s", from, numbers, crossed)
	}

	// Of two that can answer, the one with fewer rows does.
	small := query([]string{"revenue", "average"}, nil, field("region"))
	if from, _ := s.ask(s.owner, "model", small); from != "By region" {
		t.Errorf("came from %q", from)
	}
	small = query([]string{"revenue"}, nil, field("paid"))
	if from, _ := s.ask(s.owner, "model", small); from != "By region and payment" {
		t.Errorf("came from %q", from)
	}
}

// outside is every way to the numbers of a published dashboard.
type outside struct {
	s             *stock
	board, widget string
	token, link   string // of an embed, and of the public address
}

func (s *stock) published() outside {
	s.t.Helper()
	o := outside{s: s}
	o.board, o.widget = shown(s.t, s.client, s.ana, s.dataset)
	o.token, _ = issued(s.t, s.client, s.ana, o.board, map[string]any{})
	var answer struct {
		Data struct{ Token string } `json:"data"`
	}
	link := s.owner.PostJSON(dashboards+"/"+o.board+"/public-link", nil).AssertStatus(http.StatusCreated).Body
	if err := json.Unmarshal([]byte(link), &answer, json.MatchCaseInsensitiveNames(true)); err != nil {
		s.t.Fatal(err)
	}
	o.link = answer.Data.Token

	return o
}

func (o outside) studio(as *laraveltest.Client) (from, numbers string) {
	o.s.t.Helper()
	o.s.client.Travel(2 * time.Second)

	return answered(o.s.t, as.Get(rendered(o.widget, dashboards+"/"+o.board)).AssertOK().Body)
}

func TestAnOldOrLostCopyLeavesItToTheSource(t *testing.T) {
	s := keep(t, map[string]string{"MD_MATERIALIZE_MAX_AGE_S": "7200", "MD_CACHE_TTL": "3600"})
	o := s.published()
	is := func(when, from, number string) {
		t.Helper()
		got, numbers := o.studio(s.owner)
		if got != from || !strings.Contains(numbers, number) {
			t.Errorf("%s: from %q, %s", when, got, numbers)
		}
	}
	is("at first", "", "30")
	s.copied()
	is("with a copy", "materialized", "30")
	s.exec("UPDATE orders SET total = 100 WHERE id = 1")
	is("rows that changed since", "materialized", "30")
	s.owner.PostJSON(s.url+"/materialize", nil).AssertOK()
	is("made again", "materialized", "120")
	s.tables(1)

	s.client.Travel(3 * time.Hour)
	is("too old", "", "120")
	s.owner.PostJSON(s.url+"/materialize", nil).AssertOK()
	is("new", "materialized", "120")

	for _, part := range []string{"", "-wal", "-shm"} {
		_ = os.Remove(s.file() + part)
	}
	s.client.Travel(90 * time.Minute) // what was kept of the copy expires
	is("without the file", "", "120")
	s.copied()
	s.exec("ALTER TABLE orders RENAME TO moved")
	s.owner.PostJSON(s.url+"/materialize", nil).AssertStatus(http.StatusUnprocessableEntity)
	contains(t, s.owner.Get(s.url+"/materialization").AssertOK().Body, `"status":"error"`)
	s.exec("ALTER TABLE moved RENAME TO orders; UPDATE orders SET total = 1000 WHERE id = 1")
	s.client.Travel(90 * time.Minute)
	is("after one that failed", "", "1020")
	s.tables(0)
}

func TestWhatChangesUnderACopyDeletesIt(t *testing.T) {
	s := keep(t, nil)
	source := "/api/v1/datasources/" + s.source.ULID
	s.tablesAfter("another definition", 0, func() {
		s.owner.PatchJSON(s.url, map[string]any{"definition": sales()}).AssertOK()
	})
	s.owner.PatchJSON(s.url, map[string]any{"definition": stocked()}).AssertOK()
	s.tablesAfter("another name", 2, func() { s.owner.PatchJSON(s.url, map[string]any{"name": "Shop"}).AssertOK() })
	s.tablesAfter("switched off", 1, func() {
		s.owner.PutJSON(s.url+"/materialization", map[string]any{"mode": "off"}).AssertOK()
	})
	s.tablesAfter("the model in the trash", 0, func() { s.owner.Delete(s.url).AssertNoContent() })
	s.owner.Post(binned("dataset", s.url)+"/restore", nil).AssertOK()
	contains(t, s.owner.Get(s.url+"/materialization").AssertOK().Body, `"status":"idle"`)
	s.tablesAfter("another name of the source", 2, func() { s.owner.PatchJSON(source, map[string]any{"name": "Old shop"}).AssertOK() })
	s.tablesAfter("another database", 0, func() { s.owner.PatchJSON(source, map[string]any{"database": shop(t)}).AssertOK() })
	s.owner.PatchJSON(source, map[string]any{"database": *s.source.Database}).AssertOK()
	s.tablesAfter("the source in the trash", 0, func() { s.owner.Delete(source).AssertNoContent() })
	s.owner.Post(binned("datasource", source)+"/restore", nil).AssertOK()
	contains(t, s.owner.Get(s.url+"/materialization").AssertOK().Body, `"status":"idle"`)
	s.tablesAfter("the rollup deleted", 1, func() {
		s.owner.Delete(s.url + "/rollups/" + onlyOne(t, s.owner.Get(s.url+"/rollups").AssertOK().Body)).AssertOK()
	})
}

// onlyOne is the ULID of the first of a list.
func onlyOne(t *testing.T, body string) string {
	t.Helper()
	var list struct {
		Data []struct{ ULID string } `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &list, json.MatchCaseInsensitiveNames(true)); err != nil || len(list.Data) != 1 {
		t.Fatal(err, body)
	}

	return list.Data[0].ULID
}

func (s *stock) tablesAfter(what string, want int, change func()) {
	s.t.Helper()
	s.t.Log(what)
	s.client.Travel(time.Minute)
	s.copied()
	if rollups := s.owner.Get(s.url + "/rollups").AssertOK().Body; strings.Contains(rollups, `"data":[]`) {
		s.rolled("By region", "region")
	} else {
		s.owner.PostJSON(s.url+"/rollups/"+onlyOne(s.t, rollups)+"/refresh", nil).AssertOK()
	}
	s.tables(2)
	change()
	s.tables(want)
}

// protect turns on the rules about the rows of a source, with none that opens it.
func (s *stock) protect(source models.DataSource) {
	s.t.Helper()
	if _, err := db.Table("data_sources").WhereEq("id", source.ID).
		Update(s.client.Context(), db.Values{"row_security_enabled": true}); err != nil {
		s.t.Fatal(err)
	}
}

// delivered looks at the alert as the schedule does, and gives the SQL of that.
func (s *stock) delivered(alert string) string {
	s.t.Helper()
	s.client.Travel(2 * time.Hour)
	ctx := s.client.Context()
	if _, err := db.Table("widget_alerts").WhereEq("ulid", ulidOf(s.t, alert)).Update(ctx, db.Values{"last_triggered_at": nil}); err != nil {
		s.t.Fatal(err)
	}
	last, err := db.Table("query_runs").Count(ctx)
	if err != nil {
		s.t.Fatal(err)
	}
	s.client.Command("mad-dash:check-alerts").AssertSuccessful()
	written, err := db.Table("query_runs").OrderBy("id").Offset(last).Limit(10).Pluck[string](ctx, "sql")
	if err != nil {
		s.t.Fatal(err)
	}

	return strings.Join(written, "\n")
}

func TestRulesAboutRowsNeverReadACopy(t *testing.T) {
	s := keep(t, map[string]string{"MD_CACHE_TTL": "0", "MD_EMBED_TTL": "86400"})
	s.copied()
	s.rolled("By region", "region")
	o := s.published()
	paths := map[string]func() string{
		"studio": func() string {
			return s.owner.Get(rendered(o.widget, dashboards+"/"+o.board)).Body
		},
		"editor": func() string { return s.mid.Get(rendered(o.widget, dashboards+"/"+o.board)).Body },
		"embed": func() string {
			return s.client.WithToken(o.token).Get(embed + "/widgets/" + o.widget + "/render").Body
		},
		"link": func() string {
			return s.client.Get(public + o.link + "/widgets/" + o.widget + "/render").Body
		},
		"alert": func() string {
			return s.owner.PostJSON(widgets+"/"+o.widget+"/alerts/preview", map[string]any{
				"metricPath": "value", "operator": "gt", "threshold": 30, "aggregation": "sum",
			}).Body
		},
	}
	alert := s.owner.PostJSON(widgets+"/"+o.widget+"/alerts", map[string]any{
		"metricPath": "value", "operator": "gt", "threshold": 30, "aggregation": "sum", "recipients": []string{"ops@example.com"},
	}).AssertStatus(http.StatusCreated)
	if sql := s.delivered(alert.Body); !strings.Contains(sql, `"rollup_`) {
		t.Error("the alert did not read the copy:", sql)
	}
	for name, read := range paths {
		s.client.Travel(time.Minute)
		if body := read(); !strings.Contains(body, `"materializedAt":"`) {
			t.Error(name, "did not read the copy:", body)
		}
	}
	if body := paths["embed"](); strings.Contains(body, "By region") || !strings.Contains(body, `"dataSource":"rollup"`) {
		t.Error("a visitor reads the name of a rollup:", body)
	}

	// Another source of the organization has rules: only administrators may use copies.
	other := connect(t, s.client, s.ana, nil)
	s.protect(other)
	if body := paths["studio"](); !strings.Contains(body, `"materializedAt":"`) {
		t.Error("an administrator did not read the copy:", body)
	}
	for _, name := range []string{"editor", "embed", "link"} {
		if body := paths[name](); strings.Contains(body, `"materializedAt":"`) {
			t.Error(name, "read the copy:", body)
		}
	}
	refused(t, s.mid.PostJSON(s.url+"/materialize", nil), http.StatusForbidden, "auth.forbidden")
	refused(t, s.mid.PostJSON(s.url+"/rollups", map[string]any{}), http.StatusForbidden, "auth.forbidden")
	if body := s.mid.Get(s.url + "/rollups").Body; strings.Contains(body, "By region") {
		t.Error("the editor sees the rollups:", body)
	}

	// Now its own source has them, and not even what is there already is read.
	s.protect(s.source)
	for name, read := range paths {
		s.client.Travel(time.Minute)
		if body := read(); strings.Contains(body, `"materializedAt":"`) {
			t.Error(name, "read a copy without the rules:", body)
		}
	}
	if sql := s.delivered(alert.Body); !strings.Contains(sql, `"orders"`) {
		t.Error("the alert did not read the source:", sql)
	}
	contains(t, s.owner.PostJSON(s.url+"/materialize", nil).AssertStatus(http.StatusForbidden).Body, "row_scope")
	s.client.Travel(25 * time.Hour)
	s.client.Command("mad-dash:materialize-datasets").AssertSuccessful().AssertErrorOutputContains("Materialized 0")
	s.client.Command("mad-dash:refresh-rollups").AssertSuccessful().AssertErrorOutputContains("Rebuilt 0 rollup(s), 0 failed, 2 orphan")
	s.tables(0)
}

// How old the data is cannot come from rows that were kept.
func TestAnAlertAboutTheAgeOfTheDataAsksTheSource(t *testing.T) {
	s := keep(t, nil)
	s.copied()
	spec := bars("table")
	spec["query"].(map[string]any)["metrics"] = []string{"revenue", "last"}
	widget := ulidOf(t, s.owner.PostJSON(widgets, map[string]any{
		"name": "Last order", "kind": "model", "datasetUlid": s.dataset.ULID, "spec": spec,
	}).AssertStatus(http.StatusCreated).Body)
	preview := func(metric, aggregation string) string {
		return s.owner.PostJSON(widgets+"/"+widget+"/alerts/preview", map[string]any{
			"metricPath": metric, "operator": "gt", "threshold": 30, "aggregation": aggregation,
		}).AssertOK().Body
	}
	contains(t, preview("revenue", "sum"), `"materializedAt":"2027-01-13`)
	contains(t, preview("last", "age_hours"), `"materializedAt":null`)
}

// Whoever read the file of the copies would read the rows of every source in them.
func TestNobodyConnectsToTheFileOfTheCopies(t *testing.T) {
	s := keep(t, nil)
	s.copied()
	file := s.file()
	inside, name := filepath.Dir(file), filepath.Base(file)
	link, alias := filepath.Join(t.TempDir(), "mine.sqlite"), filepath.Join(t.TempDir(), "mine")
	for from, to := range map[string]string{link: file, alias: inside} {
		if err := os.Symlink(to, from); err != nil {
			t.Fatal(err)
		}
	}
	paths := map[string]string{
		"as it is":          file,
		"through the root":  filepath.Dir(inside) + "/uploads/../copies/./" + name,
		"a link":            link,
		"a linked folder":   filepath.Join(alias, name),
		"in capitals":       filepath.Join(filepath.Dir(inside), "COPIES", strings.ToUpper(name)),
		"with options":      file + "?mode=ro",
		"a URI":             "file:" + file,
		"a URI with a host": "file://localhost" + file + "?immutable=1",
		"another file":      filepath.Join(inside, "org_other.sqlite"),
	}
	mine := "/api/v1/datasources/" + connect(t, s.client, s.ana, nil).ULID
	table := s.oneTable()
	for what, path := range paths {
		s.client.Travel(time.Minute)
		sent := map[string]any{"name": "Copies", "engine": "sqlite", "database": path}
		refused(t, s.owner.PostJSON("/api/v1/datasources", sent), http.StatusUnprocessableEntity, "datasource.invalid")
		refused(t, s.owner.PatchJSON(mine, map[string]any{"database": path}), http.StatusUnprocessableEntity, "datasource.invalid")

		// One that is stored already.
		there := connect(t, s.client, s.ana, func(source *models.DataSource) { source.Database = &path })
		url := "/api/v1/datasources/" + there.ULID
		if body := s.owner.PostJSON(url+"/test", nil).Body; !strings.Contains(body, `"ok":false`) || strings.Contains(body, `"ok":true`) {
			t.Error(what, "connected:", body)
		}
		if response := s.owner.PostJSON(url+"/query", map[string]any{"sql": `SELECT * FROM "` + table + `"`}); response.Status == http.StatusOK {
			t.Error(what, "answered:", response.Body)
		}
		if response := s.owner.Get(url + "/schema"); response.Status == http.StatusOK {
			t.Error(what, "has a schema:", response.Body)
		}
	}

	for _, statement := range []string{
		"ATTACH DATABASE '" + file + "' AS x",
		"SELECT 1; ATTACH '" + file + "' AS x",
		`SELECT * FROM "` + file + `"."` + table + `"`,
		`SELECT readfile('` + file + `')`,
		`WITH x AS (SELECT 1) ATTACH '` + file + `' AS y`,
	} {
		if response := s.owner.PostJSON(mine+"/query", map[string]any{"sql": statement}); response.Status == http.StatusOK {
			t.Error(statement, "answered:", response.Body)
		}
	}
}

func (s *stock) oneTable() string {
	s.t.Helper()
	file, err := sql.Open("sqlite", "file:"+s.file()+"?mode=ro")
	if err != nil {
		s.t.Fatal(err)
	}
	defer file.Close()
	name := ""
	if err := file.QueryRow("SELECT name FROM sqlite_master WHERE type = 'table'").Scan(&name); err != nil {
		s.t.Fatal(err)
	}

	return name
}

// Everybody sees the source with the files that people sent, and the copy of a model is
// only for whoever sees its source.
func TestTheSourceOfTheUploadsHasNoCopies(t *testing.T) {
	s := keep(t, nil)
	s.owner.PutJSON("/api/v1/datasources/"+s.source.ULID+"/access", map[string]any{"restricted": true}).AssertOK()
	s.copied()
	uploads := filepath.Join(s.root, "uploads", "org_"+strings.ToLower(s.ana.Organization.ULID)+".sqlite")
	if err := os.MkdirAll(filepath.Dir(uploads), 0o755); err != nil {
		t.Fatal(err)
	}
	run(t, uploads, "CREATE TABLE budget (year INTEGER)")
	source := connect(t, s.client, s.ana, func(source *models.DataSource) { source.Name, source.Database = "Uploads", &uploads })
	url, table := "/api/v1/datasources/"+source.ULID, s.oneTable()

	s.mid.PostJSON(url+"/query", map[string]any{"sql": "SELECT * FROM budget"}).AssertOK()
	for _, name := range []string{table, `main."` + table + `"`, `"` + s.file() + `"."` + table + `"`} {
		if response := s.mid.PostJSON(url+"/query", map[string]any{"sql": "SELECT * FROM " + name}); response.Status == http.StatusOK {
			t.Error(name, "answered:", response.Body)
		}
	}
	contains(t, s.mid.PostJSON(url+"/query", map[string]any{"sql": "SELECT count(*) AS n FROM sqlite_master"}).AssertOK().Body, `[1]`)
	s.owner.PostJSON("/api/v1/browse/datasources/"+source.ULID+"/sync", nil).AssertOK()
	for _, list := range []string{url + "/schema", "/api/v1/browse/tables?dataSource=" + source.ULID} {
		body := s.mid.Get(list).AssertOK().Body
		contains(t, body, "budget")
		if strings.Contains(body, "mat_") {
			t.Error(list, "lists a copy:", body)
		}
	}
	refused(t, s.mid.Get(s.url+"/materialization"), http.StatusNotFound, "resource.not_found")
}

func TestCopiesAreMadeWhenTheirHourComes(t *testing.T) {
	s := keep(t, nil)
	s.copied()
	s.rolled("By region", "region")
	broken := connect(t, s.client, s.ana, nil)
	_, other := modeled(t, s.client, s.ana, broken, sales())
	s.owner.PutJSON("/api/v1/datasets/"+other.ULID+"/materialization", map[string]any{"mode": "table", "schedule": daily}).AssertOK()
	run(t, *broken.Database, "DROP TABLE orders")

	s.client.Command("mad-dash:materialize-datasets").AssertSuccessful().AssertErrorOutputContains("Materialized 0 dataset(s), 0 failed.")
	s.client.Travel(24 * time.Hour)
	s.client.Command("mad-dash:materialize-datasets --dry-run").AssertSuccessful().
		AssertOutputContains("due: " + s.dataset.ULID + " (Sales)").AssertErrorOutputContains("2 dataset(s) due for materialization.")
	s.client.Command("mad-dash:materialize-datasets").AssertSuccessful().
		AssertOutputContains("ok: " + s.dataset.ULID + " (6 rows)").AssertErrorOutputContains("Materialized 1 dataset(s), 1 failed.").
		AssertErrorOutputMissing("no such table")
	s.client.Command("mad-dash:materialize-datasets").AssertSuccessful().AssertErrorOutputContains("Materialized 0 dataset(s), 0 failed.")
	s.client.Command("mad-dash:materialize-datasets --dataset=" + s.dataset.ULID).AssertSuccessful().AssertErrorOutputContains("Materialized 1 dataset(s), 0 failed.")

	s.client.Command("mad-dash:refresh-rollups --dry-run").AssertSuccessful().AssertErrorOutputContains("1 rollup(s) due.")
	s.client.Command("mad-dash:refresh-rollups").AssertSuccessful().AssertErrorOutputContains("Rebuilt 1 rollup(s), 0 failed, 0 orphan table(s) dropped.")
	s.client.Command("mad-dash:refresh-rollups --dry-run").AssertSuccessful().AssertErrorOutputContains("0 rollup(s) due.")
	s.tables(2)
}

func TestTheNumbersAreReadyBeforePeopleCome(t *testing.T) {
	s := keep(t, map[string]string{"MD_CACHE_TTL": "0"})
	o := s.published()
	url := "/api/v1/cache/dashboards/" + o.board
	s.owner.PutJSON(url, map[string]any{"policy": map[string]any{"mode": "scheduled", "ttlS": 60, "schedule": daily}}).AssertOK()
	due := func(want int) {
		t.Helper()
		s.client.Command("mad-dash:warm-cache --dry-run").AssertSuccessful().AssertErrorOutputContains(fmt.Sprintf("%d dashboard(s) due for warm-up.", want))
	}
	due(0)
	s.client.Travel(24 * time.Hour)
	due(1)
	s.client.Command("mad-dash:warm-cache").AssertSuccessful().AssertErrorOutputContains("Queued 1 dashboard warm-up(s).")
	due(0)
	if warmed := s.owner.Get(url).AssertOK().Body; strings.Contains(warmed, `"warmedAt":null`) {
		t.Error(warmed)
	}
	contains(t, s.mid.Get(rendered(o.widget, dashboards+"/"+o.board)).AssertOK().Body, `"cache":"hit"`)

	// What one with rules may read is not known ahead of them.
	s.protect(s.source)
	contains(t, s.owner.PostJSON(url+"/warm", nil).AssertOK().Body, `"warmed":0,"failed":0,"skipped":1`)
}

func TestTwoMakeTheSameCopy(t *testing.T) {
	s := keep(t, nil)
	s.copied()
	var both sync.WaitGroup
	for range 3 {
		both.Go(func() {
			if response := s.owner.PostJSON(s.url+"/materialize", nil); response.Status != http.StatusOK {
				t.Error(response.Body)
			}
		})
	}
	both.Wait()
	s.tables(1)
	if from, _ := s.ask(s.owner, "model", bars("table")); from != "materialized" {
		t.Errorf("came from %q", from)
	}
}

func TestWhoChangesHowAnswersAreKept(t *testing.T) {
	s := keep(t, nil)
	vic := tests.Join(t, s.client, "vic@example.com", models.Viewer, &s.ana.Organization)
	bia := tests.Join(t, s.client, "bia@example.com", models.Owner, nil)
	o := s.published()
	off := map[string]any{"policy": map[string]string{"mode": "off"}}
	board, source := "/api/v1/cache/dashboards/"+o.board, "/api/v1/cache/datasources/"+s.source.ULID
	for _, url := range []string{board, source, "/api/v1/cache/organization"} {
		refused(t, s.client.WithToken(vic.Token).PutJSON(url, off), http.StatusForbidden, "auth.forbidden")
	}
	refused(t, s.mid.PutJSON("/api/v1/cache/organization", off), http.StatusForbidden, "auth.forbidden")
	for _, url := range []string{board, source, s.url + "/materialization", s.url + "/rollups"} {
		refused(t, s.client.WithToken(bia.Token).Get(url), http.StatusNotFound, "resource.not_found")
	}
	refused(t, s.client.WithToken(bia.Token).PostJSON(s.url+"/materialize", nil), http.StatusNotFound, "resource.not_found")

	s.owner.PutJSON("/api/v1/cache/organization", off).AssertOK()
	contains(t, s.mid.Get(board).AssertOK().Body, `"effective":{"mode":"off","ttlS":0,"schedule":null,"source":"organization"}`)
	s.mid.PutJSON(source, map[string]any{"policy": map[string]any{"mode": "ttl", "ttlS": 60}}).AssertOK()
	o.studio(s.owner)
	if from, _ := o.studio(s.owner); from != "" {
		t.Error(from)
	}
	contains(t, s.owner.Get(rendered(o.widget, dashboards+"/"+o.board)).AssertOK().Body, `"cache":"hit"`)
	s.mid.PutJSON(board, off).AssertOK()
	contains(t, s.owner.Get(rendered(o.widget, dashboards+"/"+o.board)).AssertOK().Body, `"cache":"miss"`)
	s.mid.PutJSON(board, map[string]any{"policy": nil}).AssertOK()
	contains(t, s.owner.Get(rendered(o.widget, dashboards+"/"+o.board)).AssertOK().Body, `"cache":"hit"`)
}

func TestACopyWithTooMuchDataSaysSo(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	source := connect(t, client, ana, nil)
	ctx := tenant.WithMembership(client.Context(), &models.Membership{Organization: &ana.Organization, UserID: ana.User.ID, Role: models.Owner})
	databases := sources.New(sources.Settings{AllowSQLite: true, Connect: time.Minute, Statement: time.Minute, CopyRows: 10, Size: transport.Size{Answer: 100}})
	defer databases.Close()

	for size, code := range map[int]string{10: "", 200: failure.CopyTooLarge} {
		query := &sqlgen.Query{SQL: "SELECT '" + strings.Repeat("a", size) + "'", Limit: 1}
		got := ""
		for _, err := range databases.Everything(ctx, &source, query, sources.Origin{Name: "materialize"}) {
			if refused, ok := errors.AsType[*failure.Error](err); ok {
				got = refused.Code
			} else if err != nil {
				t.Fatal(err)
			}
		}
		if got != code {
			t.Errorf("%d bytes: got %q", size, got)
		}
	}
}
