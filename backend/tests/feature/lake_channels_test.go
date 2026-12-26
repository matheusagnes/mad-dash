package feature_test

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mailtest"
	"go.laravel.com/model"

	"app/engine/lake"
	"app/engine/transport"
	"app/models"
	"app/services"
	"app/tenant"
	"app/tests"
)

// pretend answers for the engine of the lake with a file of SQLite, which is enough for the
// questions of these tests.
func pretend(t *testing.T, statements string) (socket string) {
	t.Helper()
	// The name of a socket cannot be long.
	folder, err := os.MkdirTemp("/tmp", "lake")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(folder) })
	file, err := sql.Open("sqlite", filepath.Join(folder, "lake.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { file.Close() })
	if _, err := file.Exec(statements); err != nil {
		t.Fatal(err)
	}
	socket = filepath.Join(folder, "s")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthy", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"temporary":{"limit":2048,"free":4096,"enough":true}}`)
	})
	mux.HandleFunc("POST /lakes/{lake}/query", func(w http.ResponseWriter, r *http.Request) {
		var question struct {
			SQL    string             `json:"sql"`
			Params []any              `json:"params"`
			Hide   []transport.Hidden `json:"hide"`
		}
		if err := json.UnmarshalRead(r.Body, &question); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)

			return
		}
		lines, err := inLines(file, question.SQL, question.Params, question.Hide)
		if err != nil {
			w.WriteHeader(http.StatusUnprocessableEntity)
			lines = []any{map[string]string{"code": "failed", "message": err.Error()}}
		}
		for _, line := range lines {
			json.MarshalWrite(w, line)
			fmt.Fprintln(w)
		}
	})
	server := &httptest.Server{Listener: listener, Config: &http.Server{Handler: mux}}
	server.Start()
	t.Cleanup(server.Close)

	return socket
}

func inLines(file *sql.DB, query string, args []any, hide []transport.Hidden) ([]any, error) {
	conn, err := file.Conn(context.Background())
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	for _, hidden := range hide { // a view with the name of the table, as in the real one
		var left string
		err := conn.QueryRowContext(context.Background(), "SELECT group_concat(name) FROM pragma_table_info(?) WHERE name <> ?", hidden.Table, hidden.Column).Scan(&left)
		if err == nil {
			_, err = conn.ExecContext(context.Background(), "CREATE TEMP VIEW "+hidden.Table+" AS SELECT "+left+" FROM main."+hidden.Table)
		}
		if err != nil {
			return nil, err
		}
		defer conn.ExecContext(context.Background(), "DROP VIEW temp."+hidden.Table)
	}
	// What SQLite calls like looks at no capitals.
	rows, err := conn.QueryContext(context.Background(), strings.ReplaceAll(query, " ilike ", " like "), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	names, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	columns := make([]map[string]string, len(names))
	for i, name := range names {
		columns[i] = map[string]string{"name": name, "type": "VARCHAR"}
	}
	lines := []any{columns}
	for rows.Next() {
		cells, into := make([]any, len(names)), make([]any, len(names))
		for i := range cells {
			into[i] = &cells[i]
		}
		if err := rows.Scan(into...); err != nil {
			return nil, err
		}
		lines = append(lines, cells)
	}

	return append(lines, map[string]any{}), rows.Err()
}

func asLake(source *models.DataSource) {
	source.Name, source.Engine, source.Database = "Lake", models.LakeEngine, nil
}

// inLake is a table with a copy that is ready.
func inLake(t *testing.T, client *laraveltest.Client, from models.DataSource, name string, fields ...lake.Field) (ulid string) {
	t.Helper()
	now := date.Now(client.Context())
	table := models.LakeTable{
		OrganizationID: from.OrganizationID, DataSourceID: from.ID, SourceTable: name, Name: name, Label: name, Mode: models.LakeWhole,
		Columns: db.JSON[[]lake.Column]{V: []lake.Column{}}, Key: db.JSON[[]string]{V: []string{"id"}}, Checks: db.JSON[[]lake.Check]{V: []lake.Check{}},
		PublishedAt: &now, Rows: new(int64(2)), Bytes: new(int64(900)), Fields: new(db.JSON[[]lake.Field]{V: fields}),
	}
	if err := model.Create(client.Context(), &table); err != nil {
		t.Fatal(err)
	}

	return table.ULID
}

// lakeMarket is an organization with two tables in its lake. The one of the salaries came from a
// data source that is only for Ana.
func lakeMarket(t *testing.T) *market {
	t.Helper()
	m := &market{t: t, model: speaks(t), hook: receive(t), cards: map[string]string{}, secrets: []string{"qx", "990099", "secret wage"}}
	m.client = assisted(t, m.model, map[string]string{
		"MD_NOTIFY_BACKOFF_MS": "1", "MD_NOTIFY_ATTEMPTS": "1", "MD_SQLITE_ROOT": filepath.Dir(t.TempDir()), "MD_LAKE_ROOT": t.TempDir(),
		"MD_LAKE_SOCKET": pretend(t, `CREATE TABLE sales (id INTEGER, place TEXT, total INTEGER, day TEXT);
			INSERT INTO sales VALUES (1, 'harbour', 1200, '2026-01-02'), (2, 'station', 3400, '2026-01-03');
			CREATE TABLE qxsalaries (id INTEGER, qxperson TEXT, qxwage INTEGER, day TEXT);
			INSERT INTO qxsalaries VALUES (1, 'Qxavier', 990099, '2026-01-02')`),
	})
	m.ana = tests.Join(t, m.client, "ana@example.com", models.Owner, nil)
	m.eva = tests.Join(t, m.client, "eva@example.com", models.Editor, &m.ana.Organization)
	m.leo = tests.Join(t, m.client, "leo@example.com", models.Viewer, &m.ana.Organization)
	shop := connect(t, m.client, m.ana, nil)
	payroll := connect(t, m.client, m.ana, func(source *models.DataSource) { source.Name, source.Restricted = "Qxpayroll", true })
	m.source = connect(t, m.client, m.ana, asLake)
	inLake(t, m.client, shop, "sales", lake.Field{Name: "id", Type: lake.Integer}, lake.Field{Name: "place", Type: lake.Text}, lake.Field{Name: "total", Type: lake.Integer}, lake.Field{Name: "day", Type: lake.Date})
	copied := inLake(t, m.client, payroll, "qxsalaries", lake.Field{Name: "id", Type: lake.Integer}, lake.Field{Name: "qxperson", Type: lake.Text}, lake.Field{Name: "qxwage", Type: lake.Integer}, lake.Field{Name: "day", Type: lake.Date})

	plan := models.LakePlan{
		OrganizationID: m.ana.Organization.ID, DataSourceID: payroll.ID, SourceTable: "qxsalaries", Status: models.LakePlanWaiting, Seal: "seal", ExpiresAt: date.Now(m.client.Context()).Add(time.Hour),
		Choice: db.NewJSON(models.LakeChoice{Label: "Qxsalaries", Mode: models.LakeWhole, Columns: []lake.Column{{Name: "qxwage", Type: lake.Integer}}, Key: []string{}, Checks: []lake.Check{}}),
	}
	if err := model.Create(m.client.Context(), &plan); err != nil {
		t.Fatal(err)
	}

	owner := m.client.WithToken(m.ana.Token)
	home := tenant.WithOrganization(m.client.Context(), &m.ana.Organization)
	if err := services.From(home).Databases.Remember(home, &m.source); err != nil { // as when a copy is published
		t.Fatal(err)
	}
	made := func(address string, body any) string {
		t.Helper()

		return ulidOf(t, owner.PostJSON(address, body).AssertStatus(http.StatusCreated).Body)
	}
	about := func(name, table, dimension, value, label string) string {
		return made("/api/v1/datasets", map[string]any{"name": name, "dataSourceUlid": m.source.ULID, "definition": map[string]any{
			"primary": "t", "tables": []any{map[string]any{"alias": "t", "name": table}},
			"fields": []any{
				map[string]any{"name": dimension, "type": "string", "table": "t", "column": dimension},
				map[string]any{"name": value, "label": label, "type": "number", "table": "t", "column": value},
				map[string]any{"name": "day", "type": "date", "table": "t", "column": "day"},
			},
			"metrics": []any{map[string]any{"name": value + "_sum", "label": label, "agg": "sum", "field": value}},
		}})
	}
	m.dataset, m.boxes = about("Sales", "sales", "place", "total", "Total"), about("People", "qxsalaries", "qxperson", "qxwage", "Secret wage")
	m.raw = m.dataset
	m.cards["open"] = made(widgets, map[string]any{"name": "open", "kind": "model", "datasetUlid": m.dataset, "spec": tableOf("place", "total_sum")})
	m.cards["closed"] = made(widgets, map[string]any{"name": "closed", "kind": "model", "datasetUlid": m.boxes, "spec": tableOf("qxperson", "qxwage_sum")})
	m.cards["raw"] = made(widgets, map[string]any{"name": "raw", "kind": "sql", "dataSourceUlid": m.source.ULID, "spec": map[string]any{
		"sql": "SELECT qxperson, qxwage FROM qxsalaries", "display": map[string]any{"type": "table"},
	}})
	m.board = arranged(t, m.client, m.ana, "Everything", m.cards["open"], m.cards["closed"], m.cards["raw"])
	owner.PostJSON(m.board+"/publish", nil).AssertOK()
	board := strings.TrimPrefix(m.board, dashboards+"/")
	goal := made(goals, map[string]any{"name": "Wanted", "dataset": m.boxes, "metric": "qxwage_sum", "field": "day"})
	owner.PutJSON(goals+"/"+goal+"/values", amounts("year", "2026-01-01", 990099)).AssertOK()
	channel := made(channels, map[string]any{"type": "webhook", "name": "Ops", "config": map[string]any{"url": m.hook.url}})
	m.places = map[string]string{"dashboard": board, "channel": channel, "copy": copied, "plan": plan.ULID, "shop": shop.ULID, "payroll": payroll.ULID, "goal": goal}
	// Ana reads everything first, so what is kept has it all.
	for _, one := range m.cards {
		contains(t, owner.Get(widgets+"/"+one+"/render").AssertOK().Body, `"rows":[{`)
	}
	if t.Failed() {
		t.FailNow() // nothing below would mean anything
	}

	return m
}

// TestNoChannelGivesATableOfTheLakeThatIsForOthers is about who may not know of the data source
// that a copy came from.
func TestNoChannelGivesATableOfTheLakeThatIsForOthers(t *testing.T) {
	m := lakeMarket(t)
	source, board := m.source.ULID, m.places["dashboard"]

	t.Run("reads", func(t *testing.T) {
		for _, person := range []*tests.Person{&m.eva, &m.leo} {
			as := m.client.WithToken(person.Token)
			contains(t, as.Get(widgets+"/"+m.cards["open"]+"/render").AssertOK().Body, "harbour")
			contains(t, as.Get(widgets+"/"+m.cards["closed"]+"/render").Body, "This needs a permission that you do not have.")
		}
		table := "datasource=" + source + "&table="
		m.everywhere(t, map[string][]string{
			"/api/v1/browse/business-kits/fields":             {table + "sales"},
			"/api/v1/browse/tables":                           {"datasource=" + source},
			"/api/v1/browse/tables/preview":                   {table + "sales", table + "qxsalaries"},
			"/api/v1/browse/tables/profile":                   {table + "sales", table + "qxsalaries"},
			"/api/v1/browse/tables/dictionary":                {table + "sales", table + "qxsalaries"},
			"/api/v1/search/records":                          {"q=har", "q=qxp"},
			"/api/v1/lake/tables/{ulid}/period":               {"column=day&from=2026-01-01&to=2026-01-02"},
			"/api/v1/datasets/{ulid}/field-values":            {"field=place", "field=qxperson"},
			"/api/v1/lineage/counts":                          {"type=dataset", "type=widget"},
			"/api/v1/lineage/graph":                           {"node=dataset:" + m.boxes, "node=widget:" + m.cards["closed"], "node=datasource:" + source},
			"/api/v1/lineage/impact":                          {"node=dataset:" + m.boxes},
			"/api/v1/metadata/datasources/{ulid}/columns":     {"table=sales", "table=qxsalaries"},
			"/api/v1/operations/content":                      {"problem=failing", "problem=duplicated", "problem=broken"},
			"/api/v1/questions/joins":                         {"model=" + m.dataset, "model=" + m.boxes, "widget=" + m.cards["closed"]},
			"/api/v1/questions/source":                        {"model=" + m.boxes, "widget=" + m.cards["closed"], "table=qxsalaries&dataSource=" + source},
			"/api/v1/search":                                  {"q=qx", "q=sales"},
			"/api/v1/solution-packages/export":                {"dashboard=" + board},
			"/api/v1/widgets/{ulid}/render":                   {"", "dash=" + board},
			"/api/v1/widgets/{ulid}/summary":                  {"reading={}&column=qxwage_sum"},
			"/api/v1/dashboards/{ulid}/filters/{key}/options": {}, // it has no filters
		}, strings.Fields(`/api/v1/lake/tables /api/v1/lake/tables/{ulid} /api/v1/browse/tables /api/v1/browse/tables/preview /api/v1/browse/tables/profile
			/api/v1/datasets/{ulid} /api/v1/datasources /api/v1/datasources/{ulid}/schema /api/v1/goals /api/v1/goals/{goal} /api/v1/lineage/graph
			/api/v1/metadata/datasources/{ulid}/tables /api/v1/metadata/datasources/{ulid}/columns /api/v1/widgets/{ulid} /api/v1/widgets/{ulid}/render`))
	})

	t.Run("questions", func(t *testing.T) {
		const secret = "SELECT * FROM qxsalaries"
		card := map[string]any{"kind": "model", "datasetUlid": m.boxes, "spec": tableOf("qxperson", "qxwage_sum")}
		written := map[string]any{"kind": "sql", "dataSourceUlid": source, "spec": map[string]any{"sql": secret, "display": map[string]any{"type": "table"}}}
		for address, body := range map[string]any{
			"/api/v1/datasets/" + m.boxes + "/preview":             map[string]any{"query": tableOf("qxperson", "qxwage_sum")["query"]},
			"/api/v1/datasets/probe":                               map[string]any{"dataSourceUlid": source, "sql": secret},
			"/api/v1/datasources/" + source + "/query":             map[string]any{"sql": secret},
			"/api/v1/widgets/preview":                              card,
			"/api/v1/widgets/preview?sql":                          written,
			"/api/v1/browse/xray":                                  map[string]any{"datasource": source, "table": "qxsalaries"},
			"/api/v1/browse/models":                                map[string]any{"datasource": source, "table": "qxsalaries"},
			"/api/v1/dashboards/" + board + "/public-link":         nil,
			"/api/v1/dashboards/" + board + "/embed-token":         map[string]any{"ttl": 3600},
			"/api/v1/dashboards/" + board + "/integration-preview": nil,
		} {
			for _, person := range []*tests.Person{&m.eva, &m.leo} {
				answer := m.send(person, http.MethodPost, address, body)
				if answer.Status < 400 || answer.Status >= 500 {
					t.Errorf("%s answers %d to %s: %s", address, answer.Status, person.User.Name, answer.Body)
				}
				m.check(t, address, person, answer.Body)
			}
		}
		// A file is made later, as the person, and says then that it could not be.
		for _, name := range []string{"closed", "raw"} {
			for _, person := range []*tests.Person{&m.eva, &m.leo} {
				answer := m.send(person, http.MethodPost, widgets+"/"+m.cards[name]+"/exports", map[string]any{"format": "csv"})
				contains(t, answer.Body, `"status":"failed"`)
				contains(t, answer.Body, `"error":"auth.forbidden"`)
				m.check(t, "the file of "+name, person, answer.Body)
			}
		}
		// What is not there and what is for others are told apart by nobody.
		for _, address := range []string{"/api/v1/browse/tables/preview?datasource=" + source + "&table=", "/api/v1/metadata/datasources/" + source + "/columns?table="} {
			hidden, nothing := m.send(&m.eva, http.MethodGet, address+"qxsalaries", nil), m.send(&m.eva, http.MethodGet, address+"salaries", nil)
			if hidden.Status != nothing.Status || strings.ReplaceAll(hidden.Body, "qxsalaries", "salaries") != nothing.Body {
				t.Errorf("%s: %s and %s", address, hidden.Body, nothing.Body)
			}
		}
	})

	t.Run("agents", func(t *testing.T) {
		calls := []using{
			{"c1", "get_data_source_schema", map[string]any{"dataSourceUlid": source}},
			{"c2", "get_dataset", map[string]any{"datasetUlid": m.boxes}},
			{"c3", "render_widget", map[string]any{"widgetUlid": m.cards["closed"]}},
			{"c4", "run_sql", map[string]any{"dataSourceUlid": source, "sql": "SELECT * FROM qxsalaries"}},
			{"c5", "list_data_sources", map[string]any{}},
		}
		for _, person := range []*tests.Person{&m.ana, &m.eva} {
			now := person.Membership.Role
			m.becomes(person, models.Owner)
			agent := connected(t, m.client, *person)
			m.becomes(person, now)
			keyed(t, m.client, *person)
			tells := false
			for _, call := range calls {
				m.client.Travel(61 * time.Second)
				answer := agent.ask("tools/call", map[string]any{"name": call.tool, "arguments": call.arguments})
				tells = m.check(t, call.tool, person, answer) || tells
			}
			if person == &m.ana && !tells {
				t.Error("the tools say nothing to Ana")
			}
			m.model.will(calling(calls[0], calls[1], calls[2], calls[4]), saying("There."))
			answer := m.client.WithToken(person.Token).PostJSON(chat, map[string]any{"message": "What do we have?"})
			m.check(t, "the chat", person, answer.Body)
			m.check(t, "the prompt", person, m.model.last())
		}
	})

	t.Run("deliveries", func(t *testing.T) {
		as := m.client.WithToken(m.eva.Token)
		// It is evaluated as her, who may not read it.
		as.PostJSON(widgets+"/"+m.cards["closed"]+"/alerts", map[string]any{
			"metricPath": "qxwage_sum", "operator": "gt", "threshold": 1, "aggregation": "sum", "recipients": []string{"ops@example.com"}, "channels": []string{m.places["channel"]},
		}).AssertStatus(http.StatusCreated)
		sent := mailtest.New(m.client)
		m.client.Command("mad-dash:check-alerts").AssertSuccessful()
		for _, email := range sent.Emails() { // she is told that it stopped
			if len(email.To) != 1 || !email.HasTo("eva@example.com") {
				t.Errorf("an alert about what Eva may not read went to %v", email.To)
			}
			m.check(t, "the alert", &m.eva, email.Subject+email.HTML+email.Text)
		}
		if len(m.hook.messages) != 0 {
			t.Errorf("an alert went out about what Eva may not read: %v", m.hook.messages)
		}
		tomorrow := date.Now(m.client.Context()).UTC().AddDate(0, 0, 1)
		m.client.TravelTo(time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(), 10, 30, 0, 0, time.UTC))
		as.PostJSON(m.board+"/subscriptions", map[string]any{
			"scheduleKind": "daily", "hour": 11, "attachments": []string{"csv", "xlsx"}, "recipients": []string{"board@example.com"}, "channels": []string{m.places["channel"]},
		})
		m.client.Travel(31 * time.Minute)
		m.client.Command("mad-dash:send-subscriptions").AssertSuccessful()
		for _, email := range sent.Emails() {
			for _, text := range append([]string{email.Subject, email.HTML, email.Text}, attached(t, email)...) {
				m.check(t, "an email", &m.eva, text)
			}
		}
		for _, message := range m.hook.messages {
			m.check(t, "a webhook", &m.eva, message)
		}
	})

	t.Run("outside", func(t *testing.T) {
		// Whoever sees all of it may show it. The visitor sees what they show.
		link := m.send(&m.ana, http.MethodPost, m.board+"/public-link", nil).AssertStatus(http.StatusCreated)
		var shared struct {
			Data struct{ Token string }
		}
		if err := json.Unmarshal([]byte(link.Body), &shared, json.MatchCaseInsensitiveNames(true)); err != nil {
			t.Fatal(err)
		}
		contains(t, m.client.Get(public+shared.Data.Token+"/widgets/"+m.cards["closed"]+"/render").AssertOK().Body, "990099")
		only := arranged(t, m.client, m.eva, "Sales", m.cards["open"])
		m.send(&m.eva, http.MethodPost, only+"/publish", nil).AssertOK()
		m.send(&m.eva, http.MethodPost, only+"/public-link", nil).AssertStatus(http.StatusCreated)

		// With rules for the rows of where it came from, not even them.
		if _, err := model.Query[models.DataSource]().WhereEq("name", "Qxpayroll").Update(m.client.Context(), db.Values{"row_security_enabled": true}); err != nil {
			t.Fatal(err)
		}
		m.client.Travel(61 * time.Second)
		m.check(t, "the public link", &m.leo, m.client.Get(public+shared.Data.Token+"/widgets/"+m.cards["closed"]+"/render").Body)
	})
}

// TestACardLeadsToTheTableThatWasCopied goes through the lake to the database of the customer.
func TestACardLeadsToTheTableThatWasCopied(t *testing.T) {
	m := lakeMarket(t)
	above := func(person *tests.Person, card string) string {
		t.Helper()

		return m.send(person, http.MethodGet, "/api/v1/lineage/graph?node=widget:"+m.cards[card]+"&direction=upstream&depth=6", nil).Body
	}
	edge := func(from, to string) string { return `"from":"` + from + `","to":"` + to + `"` }
	of := func(source, table string) string { return "table:" + m.places[source] + ":" + table }
	m.places["lake"] = m.source.ULID
	for _, person := range []*tests.Person{&m.ana, &m.leo} {
		contains(t, above(person, "open"), edge(of("shop", "sales"), of("lake", "sales")))
	}
	contains(t, above(&m.ana, "closed"), edge(of("payroll", "qxsalaries"), of("lake", "qxsalaries")))
	// What is written in SQL is read too.
	contains(t, above(&m.ana, "raw"), edge(of("payroll", "qxsalaries"), of("lake", "qxsalaries")))
	if body := above(&m.leo, "closed"); strings.Contains(body, m.places["payroll"]) {
		t.Errorf("Leo reaches a data source that is not for them: %s", body)
	}
}

// TestTheLakeOfAnotherOrganizationDoesNotExist looks for it by the address of its data source.
func TestTheLakeOfAnotherOrganizationDoesNotExist(t *testing.T) {
	m := lakeMarket(t)
	bia := tests.Join(t, m.client, "bia@example.com", models.Owner, nil)
	as := func() *laraveltest.Client {
		m.client.Travel(61 * time.Second)

		return m.client.WithToken(bia.Token)
	}
	for _, address := range []string{"/schema", ""} {
		as().Get("/api/v1/datasources/" + m.source.ULID + address).AssertStatus(http.StatusNotFound)
	}
	as().PostJSON("/api/v1/datasources/"+m.source.ULID+"/query", map[string]any{"sql": "SELECT * FROM sales"}).AssertStatus(http.StatusNotFound)
	if body := as().Get("/api/v1/lake").AssertOK().Body; !strings.Contains(body, `"dataSourceUlid":null`) {
		t.Error(body)
	}
}

func TestNobodyMakesOrChangesTheSourceOfTheLake(t *testing.T) {
	m := lakeMarket(t)
	owner, at := m.client.WithToken(m.ana.Token), "/api/v1/datasources/"+m.source.ULID
	owner.PostJSON("/api/v1/datasources", map[string]any{"name": "Other", "engine": "lake", "database": m.ana.Organization.ULID}).AssertStatus(http.StatusUnprocessableEntity)
	owner.PatchJSON(at, map[string]any{"database": "01KDC0000000000000000000ZZ"}).AssertStatus(http.StatusUnprocessableEntity)
	contains(t, owner.PatchJSON(at, map[string]any{"name": "Copies"}).AssertOK().Body, `"name":"Copies"`)
	refused(t, owner.Delete(at), http.StatusUnprocessableEntity, "lake.invalid")
	// The results of its models are not kept apart: it is a copy already.
	owner.PutJSON("/api/v1/datasets/"+m.dataset+"/materialization", map[string]any{"mode": "table", "schedule": daily}).AssertStatus(http.StatusUnprocessableEntity)
	refused(t, owner.PostJSON("/api/v1/datasets/"+m.dataset+"/rollups", map[string]any{
		"name": "By place", "schedule": daily, "definition": map[string]any{"dimensions": []string{"place"}, "timeDimension": nil, "metrics": []string{"total_sum"}, "filters": []any{}},
	}), http.StatusUnprocessableEntity, "lake.invalid")
	if engines := models.Engines; slices.Contains(engines, models.LakeEngine) {
		t.Errorf("the lake is one of the databases to connect: %v", engines)
	}
}
