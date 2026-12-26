package feature_test

import (
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/mailtest"
	"go.laravel.com/model"

	"app/engine/lake"
	"app/models"
	"app/services"
	"app/tenant"
	"app/tests"
)

// ruledCopies is an organization whose customers are in the lake too, where their place has another name.
// The rules are only about the database that they came from: Eva reads the south and Leo the north.
func ruledCopies(t *testing.T) *market {
	t.Helper()
	m := &market{t: t, model: speaks(t), hook: receive(t), cards: map[string]string{}, secrets: secrets}
	m.client = assisted(t, m.model, map[string]string{
		"MD_NOTIFY_BACKOFF_MS": "1", "MD_NOTIFY_ATTEMPTS": "1", "MD_SQLITE_ROOT": filepath.Dir(t.TempDir()), "MD_LAKE_ROOT": t.TempDir(),
		"MD_LAKE_SOCKET": pretend(t, customers+"; ALTER TABLE customers RENAME COLUMN place TO spot"),
	})
	m.ana = tests.Join(t, m.client, "ana@example.com", models.Owner, nil)
	m.eva = tests.Join(t, m.client, "eva@example.com", models.Editor, &m.ana.Organization)
	m.leo = tests.Join(t, m.client, "leo@example.com", models.Viewer, &m.ana.Organization)
	shop := connect(t, m.client, m.ana, nil)
	(&told{t: t, source: shop}).exec(customers)
	m.source = connect(t, m.client, m.ana, asLake)
	copied := func(name string, columns ...lake.Column) string {
		t.Helper()
		fields := make([]lake.Field, len(columns))
		for i, column := range columns {
			fields[i] = lake.Field{Name: column.Name, Type: column.Type, From: column.Source()}
		}
		ulid := inLake(t, m.client, shop, name, fields...)
		if _, err := model.Query[models.LakeTable]().WhereEq("ulid", ulid).Update(m.client.Context(), db.Values{"columns": db.NewJSON(columns)}); err != nil {
			t.Fatal(err)
		}

		return ulid
	}
	table := copied("customers", lake.Column{Name: "id", Type: lake.Bigint}, lake.Column{Name: "spot", From: "place", Type: lake.Text}, lake.Column{Name: "person", Type: lake.Text},
		lake.Column{Name: "total", Type: lake.Bigint}, lake.Column{Name: "qxpay", Type: lake.Bigint}, lake.Column{Name: "qxdoc", Type: lake.Text}, lake.Column{Name: "day", Type: lake.Date})
	copied("qxvault", lake.Column{Name: "id", Type: lake.Bigint}, lake.Column{Name: "code", Type: lake.Text})

	owner := m.client.WithToken(m.ana.Token)
	home := tenant.WithOrganization(m.client.Context(), &m.ana.Organization)
	if err := services.From(home).Databases.Remember(home, &m.source); err != nil {
		t.Fatal(err)
	}
	made := func(address string, body any) string {
		t.Helper()

		return ulidOf(t, owner.PostJSON(address, body).AssertStatus(http.StatusCreated).Body)
	}
	field := func(name, kind string) any {
		return map[string]any{"name": name, "type": kind, "table": "t", "column": name}
	}
	about := func(name, table string, fields []any, metrics ...any) string {
		return made("/api/v1/datasets", map[string]any{"name": name, "dataSourceUlid": m.source.ULID, "definition": map[string]any{
			"primary": "t", "tables": []any{map[string]any{"alias": "t", "name": table}}, "fields": fields, "metrics": metrics,
		}})
	}
	m.dataset = about("Customers", "customers",
		[]any{field("spot", "string"), field("person", "string"), field("total", "number"), field("day", "date"), field("qxpay", "number"), field("qxdoc", "string")},
		map[string]any{"name": "revenue", "agg": "sum", "field": "total"}, map[string]any{"name": "qxmoney", "agg": "sum", "field": "qxpay"})
	m.boxes = about("Boxes", "qxvault", []any{field("code", "string")}, map[string]any{"name": "boxes", "agg": "count", "field": "code"})
	for ulid, field := range map[string]string{m.dataset: "person", m.boxes: "code"} {
		owner.PatchJSON("/api/v1/datasets/"+ulid, map[string]any{"searchField": field}).AssertOK()
	}
	m.raw = m.dataset
	owner.PatchJSON("/api/v1/datasets/"+m.dataset, map[string]any{"searchField": "person"}).AssertOK()
	card := func(name, dataset, dimension, metric string) {
		m.cards[name] = made(widgets, map[string]any{"name": name, "kind": "model", "datasetUlid": dataset, "spec": tableOf(dimension, metric)})
	}
	card("open", m.dataset, "spot", "revenue")
	card("persons", m.dataset, "person", "revenue")
	card("closed", m.dataset, "spot", "qxmoney")
	card("boxes", m.boxes, "code", "boxes")
	m.cards["raw"] = made(widgets, map[string]any{"name": "raw", "kind": "sql", "dataSourceUlid": m.source.ULID, "spec": map[string]any{
		"sql": "SELECT spot, qxpay FROM customers", "display": map[string]any{"type": "table"},
	}})
	m.board = arranged(t, m.client, m.ana, "Everything", m.cards["open"], m.cards["persons"], m.cards["closed"], m.cards["boxes"], m.cards["raw"])
	owner.PostJSON(m.board+"/publish", nil).AssertOK()
	board := strings.TrimPrefix(m.board, dashboards+"/")
	goal := made(goals, map[string]any{"name": "Wanted", "dataset": m.dataset, "metric": "qxmoney", "field": "day"})
	owner.PutJSON(goals+"/"+goal+"/values", amounts("year", "2026-01-01", 5510009)).AssertOK()
	channel := made(channels, map[string]any{"type": "webhook", "name": "Ops", "config": map[string]any{"url": m.hook.url}})
	m.places = map[string]string{"dashboard": board, "channel": channel, "copy": table, "goal": goal, "shop": shop.ULID}
	for _, one := range m.cards { // what is kept has it all
		contains(t, owner.Get(widgets+"/"+one+"/render").AssertOK().Body, `"rows":[{`)
	}

	group := made("/api/v1/organizations/current/groups", map[string]any{"name": "Sales", "userIds": []string{m.eva.User.ULID, m.leo.User.ULID}, "description": ""})
	owner.PutJSON("/api/v1/organizations/members/"+m.leo.User.ULID+"/attributes", map[string]any{
		"attributes": []any{map[string]any{"name": "area", "values": []string{"northside"}}},
	}).AssertOK()
	rules := policy{t, owner, "/api/v1/datasources/" + shop.ULID + "/row-policy"}
	rules.save([]map[string]any{{
		"name": "customers", "mode": "filter", "column": "place", "attribute": "area",
		"grants": []map[string]any{to("user", m.eva.User.ULID, "southside")},
		"hidden": []map[string]any{
			{"column": "qxpay", "everyone": false, "groups": []string{group}},
			{"column": "qxdoc", "everyone": true, "groups": []string{}},
		},
	}})
	owner.PutJSON(rules.url+"/protection", map[string]any{"mode": "rules", "baseline": rules.baseline(), "open": []any{
		map[string]any{"ulid": m.source.ULID, "seal": inventory(t, m.client, m.ana)[m.source.ULID].Seal},
	}}).AssertOK()
	if t.Failed() {
		t.FailNow() // nothing below would mean anything
	}

	return m
}

// TestNoChannelGivesWhatARuleHidesInACopy asks for the copies as the other battery asks for the database
// that the rules are about.
func TestNoChannelGivesWhatARuleHidesInACopy(t *testing.T) {
	m := ruledCopies(t)
	source, board := m.source.ULID, m.places["dashboard"]
	limited := []*tests.Person{&m.eva, &m.leo}

	t.Run("reads", func(t *testing.T) {
		for person, sum := range map[*tests.Person]string{&m.eva: `"revenue":330033`, &m.leo: `"revenue":440044`} {
			contains(t, m.send(person, http.MethodGet, widgets+"/"+m.cards["open"]+"/render", nil).AssertOK().Body, sum)
			contains(t, m.send(person, http.MethodGet, widgets+"/"+m.cards["closed"]+"/render", nil).Body, "This needs a permission that you do not have.")
			refused(t, m.send(person, http.MethodGet, widgets+"/"+m.cards["raw"]+"/render", nil), http.StatusForbidden, "auth.forbidden")
		}
		table := "datasource=" + source + "&table="
		m.everywhere(t, map[string][]string{
			"/api/v1/browse/business-kits/fields":         {table + "customers"},
			"/api/v1/browse/tables":                       {"datasource=" + source},
			"/api/v1/browse/tables/preview":               {table + "customers", table + "qxvault"},
			"/api/v1/browse/tables/profile":               {table + "customers", table + "qxvault"},
			"/api/v1/browse/tables/dictionary":            {table + "customers", table + "qxvault"},
			"/api/v1/search/records":                      {"q=ern", "q=paper"},
			"/api/v1/datasets/{ulid}/field-values":        {"field=spot", "field=person", "field=spot&search=side"},
			"/api/v1/lake/tables/{ulid}/period":           {"column=day&from=2026-01-01&to=2026-01-09"},
			"/api/v1/lineage/counts":                      {"type=dataset", "type=widget"},
			"/api/v1/lineage/graph":                       {"node=dataset:" + m.dataset, "node=widget:" + m.cards["closed"], "node=widget:" + m.cards["boxes"], "node=datasource:" + source},
			"/api/v1/lineage/impact":                      {"node=dataset:" + m.dataset},
			"/api/v1/metadata/datasources/{ulid}/columns": {"table=customers", "table=qxvault"},
			"/api/v1/operations/content":                  {"problem=failing", "problem=duplicated", "problem=broken"},
			"/api/v1/questions/joins":                     {"model=" + m.dataset, "model=" + m.boxes, "widget=" + m.cards["closed"]},
			"/api/v1/questions/source":                    {"model=" + m.dataset, "widget=" + m.cards["closed"], "table=customers&dataSource=" + source},
			"/api/v1/search":                              {"q=qx", "q=customers"},
			"/api/v1/solution-packages/export":            {"dashboard=" + board},
			"/api/v1/widgets/{ulid}/render":               {"", "dash=" + board},
			"/api/v1/widgets/{ulid}/summary":              {"reading={}&column=revenue", "reading={}&column=person"},
			// There are no filters here.
			"/api/v1/dashboards/{ulid}/filters/{key}/options": {},
		}, strings.Fields(`/api/v1/lake/tables /api/v1/lake/tables/{ulid} /api/v1/browse/tables /api/v1/browse/tables/preview /api/v1/browse/tables/profile
			/api/v1/datasets/{ulid} /api/v1/datasets/{ulid}/field-values /api/v1/datasources/{ulid}/schema /api/v1/goals/{goal} /api/v1/search/records
			/api/v1/metadata/datasources/{ulid}/tables /api/v1/metadata/datasources/{ulid}/columns /api/v1/widgets/{ulid} /api/v1/widgets/{ulid}/render`))
	})

	t.Run("questions", func(t *testing.T) {
		const all = "SELECT * FROM customers"
		for address, body := range map[string]any{
			"/api/v1/datasets/" + m.dataset + "/preview": map[string]any{"query": tableOf("spot", "qxmoney")["query"]},
			"/api/v1/datasets/" + m.boxes + "/preview":   map[string]any{"query": tableOf("code", "boxes")["query"]},
			"/api/v1/datasets/probe":                     map[string]any{"dataSourceUlid": source, "sql": all},
			"/api/v1/datasources/" + source + "/query":   map[string]any{"sql": all},
			"/api/v1/widgets/preview":                    map[string]any{"kind": "model", "datasetUlid": m.dataset, "spec": tableOf("qxdoc", "revenue")},
			"/api/v1/widgets/preview?sql": map[string]any{"kind": "sql", "dataSourceUlid": source, "spec": map[string]any{
				"sql": all, "display": map[string]any{"type": "table"},
			}},
			"/api/v1/browse/xray":                               map[string]any{"datasource": source, "table": "qxvault"},
			"/api/v1/dashboards/" + board + "/public-link":      nil,
			"/api/v1/dashboards/" + board + "/embed-token":      map[string]any{"ttl": 3600},
			"/api/v1/lake/tables/" + m.places["copy"] + "/runs": nil,
		} {
			for _, person := range limited {
				answer := m.send(person, http.MethodPost, address, body)
				if answer.Status < 400 || answer.Status >= 500 {
					t.Errorf("%s answers %d to %s: %s", address, answer.Status, person.User.Name, answer.Body)
				}
				// The error of a name that is not there repeats what was asked, and says nothing else.
				m.check(t, address, person, strings.NewReplacer("'qxmoney'", "", `"qxmoney"`, "", "'qxdoc'", "", `"qxdoc"`, "").Replace(answer.Body))
			}
		}
		for _, person := range limited {
			answer := m.send(person, http.MethodPost, "/api/v1/datasets/"+m.dataset+"/preview", map[string]any{"query": tableOf("person", "revenue")["query"]})
			m.check(t, "a question", person, answer.Body)
			for _, name := range []string{"open", "persons", "closed", "raw"} {
				m.check(t, "the file of "+name, person, m.send(person, http.MethodPost, widgets+"/"+m.cards[name]+"/exports", map[string]any{"format": "csv"}).Body)
			}
		}
	})

	t.Run("agents", func(t *testing.T) {
		calls := []using{
			{"c1", "get_data_source_schema", map[string]any{"dataSourceUlid": source}},
			{"c2", "get_dataset", map[string]any{"datasetUlid": m.dataset}},
			{"c3", "render_widget", map[string]any{"widgetUlid": m.cards["persons"]}},
			{"c4", "render_widget", map[string]any{"widgetUlid": m.cards["closed"]}},
			{"c5", "run_sql", map[string]any{"dataSourceUlid": source, "sql": "SELECT * FROM customers"}},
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
				tells = m.check(t, call.tool, person, agent.ask("tools/call", map[string]any{"name": call.tool, "arguments": call.arguments})) || tells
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
		sent := mailtest.New(m.client)
		as.PostJSON(widgets+"/"+m.cards["persons"]+"/alerts", map[string]any{
			"metricPath": "revenue", "operator": "gt", "threshold": 1, "aggregation": "sum", "recipients": []string{"ops@example.com"}, "channels": []string{m.places["channel"]},
		}).AssertStatus(http.StatusCreated)
		m.client.Command("mad-dash:check-alerts").AssertSuccessful()
		only := arranged(t, m.client, m.eva, "Mine", m.cards["persons"])
		m.send(&m.eva, http.MethodPost, only+"/publish", nil).AssertOK()
		tomorrow := date.Now(m.client.Context()).UTC().AddDate(0, 0, 1)
		m.client.TravelTo(time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(), 10, 30, 0, 0, time.UTC))
		as.PostJSON(only+"/subscriptions", map[string]any{
			"scheduleKind": "daily", "hour": 11, "attachments": []string{"csv", "xlsx"}, "recipients": []string{"board@example.com"}, "channels": []string{m.places["channel"]},
		}).AssertStatus(http.StatusCreated)
		m.client.Travel(31 * time.Minute)
		m.client.Command("mad-dash:send-subscriptions").AssertSuccessful()
		mine := false
		for _, email := range sent.Emails() {
			for _, text := range append([]string{email.Subject, email.HTML, email.Text}, attached(t, email)...) {
				m.check(t, "an email", &m.eva, text)
				mine = mine || strings.Contains(text, "Southern")
			}
		}
		if !mine {
			t.Error("Eva sent nothing of the south, so the test proves nothing")
		}
		for _, message := range m.hook.messages {
			m.check(t, "a webhook", &m.eva, message)
		}
	})
}

// A copy that lost what its rule is about is for nobody, and so is what nobody reviewed.
func TestACopyThatARuleCannotBeAppliedToIsClosed(t *testing.T) {
	m := ruledCopies(t)
	ctx := m.client.Context()
	reads := func() bool {
		t.Helper()

		return strings.Contains(m.send(&m.eva, http.MethodGet, widgets+"/"+m.cards["open"]+"/render", nil).Body, `"revenue":330033`)
	}
	if !reads() {
		t.Fatal("she reads the south")
	}
	copied, err := model.Query[models.LakeTable]().WhereEq("ulid", m.places["copy"]).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	with := func(change func(column *lake.Column, field *lake.Field)) {
		t.Helper()
		columns, fields := slices.Clone(copied.Columns.V), slices.Clone(copied.Fields.V)
		change(&columns[1], &fields[1])
		if _, err := model.Query[models.LakeTable]().WhereEq("id", copied.ID).Update(ctx, db.Values{"columns": db.NewJSON(columns), "fields": db.NewJSON(fields)}); err != nil {
			t.Fatal(err)
		}
	}
	for what, change := range map[string]func(column *lake.Column, field *lake.Field){
		"it is not there":              func(_ *lake.Column, field *lake.Field) { field.Name = "elsewhere" },
		"it is a code":                 func(_ *lake.Column, field *lake.Field) { field.As = lake.Code },
		"it is of another column":      func(_ *lake.Column, field *lake.Field) { field.From = "person" },
		"nobody knows its origin":      func(_ *lake.Column, field *lake.Field) { field.From = "" },
		"it is gone from the database": func(column *lake.Column, _ *lake.Field) { column.Gone = true },
	} {
		if with(change); reads() {
			t.Errorf("%s, and she reads the table", what)
		}
	}
	// What was chosen for the next copy says nothing of the rows that are there.
	if with(func(column *lake.Column, _ *lake.Field) { column.Treatment = lake.Code }); !reads() {
		t.Error("the choice for the next copy closes the one of now")
	}
	if with(func(*lake.Column, *lake.Field) {}); !reads() {
		t.Fatal("she reads the south again")
	}
	// Another password is another connection until an administrator says that it is the same.
	if _, err := model.Query[models.DataSource]().WhereEq("ulid", m.places["shop"]).Update(ctx, db.Values{"row_security_connection_hash": "another"}); err != nil {
		t.Fatal(err)
	}
	if reads() {
		t.Error("nobody reviewed where it came from")
	}
}

// Rules of the lake itself close more of a copy, and never open what the ones of its source close.
func TestTheRulesOfTheLakeOnlyCloseMore(t *testing.T) {
	m := ruledCopies(t)
	owner := m.client.WithToken(m.ana.Token)
	rules := policy{t, owner, "/api/v1/datasources/" + m.source.ULID + "/row-policy"}
	rules.save([]map[string]any{{"name": "customers", "mode": "all", "hidden": []map[string]any{{"column": "person", "everyone": true, "groups": []string{}}}}, {"name": "qxvault", "mode": "all", "hidden": []any{}}})
	owner.PutJSON(rules.url+"/protection", map[string]any{"mode": "rules", "baseline": rules.baseline(), "open": []any{}}).AssertOK()

	contains(t, m.send(&m.eva, http.MethodGet, widgets+"/"+m.cards["open"]+"/render", nil).AssertOK().Body, `"revenue":330033`)
	for _, name := range []string{"persons", "closed", "boxes"} {
		body := m.send(&m.eva, http.MethodGet, widgets+"/"+m.cards[name]+"/render", nil).Body
		contains(t, body, "This needs a permission that you do not have.")
		m.check(t, name, &m.eva, body)
	}
}
