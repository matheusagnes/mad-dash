package feature_test

import (
	"encoding/base64"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/connectors"
	"app/engine/lake"
	"app/lakes"
	"app/models"
	"app/tests"
)

// derived is what other parts of the product make from the data of a customer.
type derived struct {
	dataset, goal, gauge string
	report               string // URL
	table                string // in the lake
	connection, account  string
}

// derive makes one of each from a customer, with its word in the names.
func (a *clientele) derive(c *customer) *derived {
	a.t.Helper()
	d := &derived{}
	run(a.t, *c.source.Database, `CREATE TABLE days (day TEXT, amount REAL); INSERT INTO days VALUES ('2027-01-05', 70), ('2027-01-06', 30)`)
	d.dataset = a.made("/api/v1/datasets", map[string]any{
		"name": c.word + " days", "dataSourceUlid": c.source.ULID, "collectionUlid": c.collection, "definition": map[string]any{
			"primary": "d", "tables": []any{map[string]any{"alias": "d", "name": "days"}},
			"fields": []any{
				map[string]any{"name": "day", "type": "date", "table": "d", "column": "day"}, map[string]any{"name": "amount", "type": "number", "table": "d", "column": "amount"},
			},
			"metrics": []any{map[string]any{"name": "revenue", "agg": "sum", "field": "amount"}},
		},
	})
	d.goal = a.made(goals, map[string]any{"name": c.word + " aim", "dataset": d.dataset, "metric": "revenue", "field": "day"})
	a.owner.PutJSON(goals+"/"+d.goal+"/values", amounts("month", "2027-01-01", 310)).AssertOK()
	card := overDays(d.dataset)
	spec := card["spec"].(map[string]any)
	spec["goal"], spec["display"] = map[string]any{"set": d.goal, "unit": "month"}, map[string]any{"type": "gauge"}
	card["collectionUlid"], card["name"] = c.collection, c.word+" gauge"
	d.gauge = a.made(widgets, card)

	made := ulidOf(a.t, a.owner.PostJSON(widgets+"/"+c.card+"/exports", map[string]any{"format": "csv"}).AssertStatus(http.StatusAccepted).Body)
	d.report = widgets + "/" + c.card + "/closed-reports/" +
		ulidOf(a.t, a.owner.PostJSON(files+"/"+made+"/close", map[string]any{"name": c.word + " closing"}).AssertStatus(http.StatusCreated).Body)
	d.table = a.copied(c)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `[{"id": 1, "qxpay": 5}]`)
	}))
	a.t.Cleanup(server.Close)
	d.connection = a.made(connecting+"/connections", map[string]any{"connector": "rest", "name": c.word + " login", "fields": map[string]any{"url": server.URL, "auth": "none"}})
	a.owner.PostJSON(connecting+"/accounts", map[string]any{
		"connection": d.connection, "hours": 24, "dataSourceName": c.word + " ads", "accounts": []any{map[string]any{"name": c.word + " account", "options": linkedTable}},
	}).AssertStatus(http.StatusCreated)
	account, err := model.Query[models.ConnectorAccount]().OrderByDesc("id").First(a.client.Context())
	if err != nil {
		a.t.Fatal(err)
	}
	source, err := model.Query[models.DataSource]().WhereEq("id", account.DataSourceID).First(a.client.Context())
	if err != nil {
		a.t.Fatal(err)
	}
	d.account = account.ULID
	a.owner.PatchJSON("/api/v1/datasources/"+source.ULID, map[string]any{"customerUlid": c.ulid}).AssertOK()

	return d
}

// copied is a table that is in the lake, and is copied again every day.
func (a *clientele) copied(c *customer) string {
	a.t.Helper()
	ctx := a.client.Context()
	table := &models.LakeTable{
		OrganizationID: a.ana.Organization.ID, DataSourceID: c.source.ID, SourceTable: "orders", Name: c.word + "_orders", Label: c.word + " orders",
		Mode: models.LakeWhole, Rows: new(int64(3)), Columns: db.JSON[[]lake.Column]{V: []lake.Column{{Name: "id", Type: lake.Integer}}},
		Key: db.JSON[[]string]{V: []string{}}, Checks: db.JSON[[]lake.Check]{V: []lake.Check{}}, NextAt: new(date.Now(ctx).Add(time.Hour)),
	}
	if err := model.Create(ctx, table); err != nil {
		a.t.Fatal(err)
	}

	return table.ULID
}

// with puts what was derived in the addresses, in place of what does not exist.
func (d *derived) with(c *customer) []string {
	report := d.report[strings.LastIndex(d.report, "/")+1:]

	return []string{
		goals, goals + "/" + d.goal, goals + "/" + d.goal + "/now", widgets + "/" + d.gauge, rendered(d.gauge, c.board),
		widgets + "/" + c.card + "/closed-reports", widgets + "/" + c.card + "/closed-reports/" + report + "/file", widgets + "/" + c.card + "/question",
		widgets + "/" + c.card + "/documents", widgets + "/" + c.card + "/documents/fields",
		"/api/v1/lake", "/api/v1/lake/tables", "/api/v1/lake/tables/" + d.table, "/api/v1/lake/tables/" + d.table + "/runs",
		"/api/v1/lake/datasources/" + c.source.ULID + "/table?table=orders", "/api/v1/lake/datasources/" + c.source.ULID + "/pace",
		connecting, connecting + "/connections", connecting + "/connections/" + d.connection + "/accounts",
		connecting + "/accounts", connecting + "/accounts/" + d.account, connecting + "/accounts/" + d.account + "/runs",
		"/api/v1/letterheads", "/api/v1/ai/assistant", "/api/v1/trash", "/api/v1/datasources", "/api/v1/datasets",
	}
}

func openDerived(t *testing.T) (a *clientele, kilo, zulu *derived) {
	t.Helper()
	a = openClientele(t, map[string]string{"MD_CONNECTORS_PRIVATE_NETWORKS": "true"})

	return a, a.derive(a.kilo), a.derive(a.zulu)
}

func TestWhatIsMadeFromACustomerIsClosedToTheOthers(t *testing.T) {
	a, kilo, zulu := openDerived(t)
	heard := map[string]bool{}
	hidden := []string{"zulu", a.zulu.ulid, a.zulu.source.ULID, zulu.goal, zulu.table, zulu.account}
	for i, address := range zulu.with(a.zulu) {
		a.client.Travel(61 * time.Second)
		heard[address] = strings.Contains(strings.ToLower(a.owner.Get(address).Body), "zulu")
		for _, person := range []tests.Person{a.eva, a.carl} {
			answer := a.as(person).Get(address)
			if answer.Status >= http.StatusInternalServerError {
				t.Errorf("%s breaks: %s", address, answer.Body)
			}
			a.silentAbout(address+" of "+person.User.Name, answer.Body, hidden...)
		}
		a.silentAbout(address+" of a person of the other customer", a.as(a.pia).Get(address).Body, append(a.ofTheHouse(), hidden...)...)
		// The people of the customer itself have its dashboards, and nothing of how they are made.
		if own := kilo.with(a.kilo)[i]; own != rendered(kilo.gauge, a.kilo.board) {
			refused(t, a.as(a.pia).Get(own), http.StatusNotFound, "resource.not_found")
		}
	}
	for _, address := range []string{
		goals, goals + "/" + zulu.goal, widgets + "/" + a.zulu.card + "/closed-reports", "/api/v1/lake/tables", "/api/v1/lake/tables/" + zulu.table,
		connecting + "/accounts", connecting + "/accounts/" + zulu.account, connecting + "/connections",
	} {
		if !heard[address] {
			t.Errorf("Ana hears nothing of the customer in %s, so the test proves nothing about it", address)
		}
	}
	bob := a.as(a.bob)
	for _, address := range []string{goals + "/" + zulu.goal, "/api/v1/lake/tables/" + zulu.table, connecting + "/accounts/" + zulu.account, zulu.report + "/file"} {
		bob.Get(address).AssertOK()
	}
	eva := a.as(a.eva)
	for method, address := range map[string]string{
		http.MethodPost + " ":  "/api/v1/lake/tables/" + zulu.table + "/runs",
		http.MethodPost + "  ": connecting + "/accounts/" + zulu.account + "/sync",
		http.MethodPut:         goals + "/" + zulu.goal + "/values",
		http.MethodDelete:      zulu.report,
	} {
		request, _ := http.NewRequest(strings.TrimSpace(method), address, strings.NewReader(`{"values":[]}`))
		request.Header.Set("Content-Type", "application/json")
		refused(t, eva.Do(request), http.StatusNotFound, "resource.not_found")
	}
}

func TestAnAgentOfTheTeamHearsNothingMadeFromAnotherCustomer(t *testing.T) {
	a, _, zulu := openDerived(t)
	a.role(a.eva, models.Owner)
	agent := connected(t, a.client, a.eva)
	a.role(a.eva, models.Editor)
	for tool, given := range map[string]map[string]any{
		"list_goals": {}, "get_goal_progress": {"goalUlid": zulu.goal}, "list_connected_accounts": {}, "sync_connected_account": {"accountUlid": zulu.account},
		"list_collections": {}, "list_timelines": {}, "list_events": {}, "list_notification_channels": {},
		"list_subscriptions": {"dashboardUlid": strings.TrimPrefix(a.zulu.board, dashboards+"/")}, "list_alerts": {"widgetUlid": a.zulu.card},
		"preview_alert": {"widgetUlid": a.zulu.card}, "get_data_source_schema": {"dataSourceUlid": a.zulu.source.ULID},
	} {
		a.client.Travel(61 * time.Second)
		a.silentAbout(tool, agent.ask("tools/call", map[string]any{"name": tool, "arguments": given}), "zulu", a.zulu.ulid, "quin@")
	}
	contains(t, agent.ask("tools/call", map[string]any{"name": "list_goals", "arguments": map[string]any{}}), "kilo aim")
	contains(t, agent.ask("tools/call", map[string]any{"name": "list_connected_accounts", "arguments": map[string]any{}}), "kilo account")
}

func (a *clientele) role(person tests.Person, role models.Role) {
	a.t.Helper()
	if _, err := db.Table("organization_user").WhereEq("user_id", person.User.ID).Update(a.client.Context(), db.Values{"role": role}); err != nil {
		a.t.Fatal(err)
	}
}

// TestTheAimOfTheHouseIsNotOnTheCardOfACustomer: a goal says what the organization wants from the
// customer, and is for its people to know.
func TestTheAimOfTheHouseIsNotOnTheCardOfACustomer(t *testing.T) {
	a, kilo, _ := openDerived(t)
	a.owner.PatchJSON(a.kilo.board, map[string]any{"layout": showing(a.kilo.card, kilo.gauge)}).AssertOK()
	a.owner.PostJSON(a.kilo.board+"/publish", nil).AssertOK()
	address := rendered(kilo.gauge, a.kilo.board)
	contains(t, a.as(a.eva).Get(address).AssertOK().Body, "310")
	theirs := a.as(a.pia).Get(address).AssertOK().Body
	contains(t, theirs, "100") // the number of the month
	a.silentAbout("the card", theirs, "310", "aim", "goal")
}

// TestACardIsOfEverybodyWhoseThingsItReads: a card of Kilo over a connection of the house, that reads a
// question or a model which is of Zulu.
func TestACardIsOfEverybodyWhoseThingsItReads(t *testing.T) {
	a := openClientele(t, nil)
	common := connect(t, a.client, a.ana, func(s *models.DataSource) { s.Name = "Everybody" })
	(&told{t: t, source: common}).exec(`CREATE TABLE regions (name TEXT, boss TEXT); INSERT INTO regions VALUES ('south', 'Sofia'), ('north', 'Nina')`)
	a.owner.PutJSON("/api/v1/datasources/"+common.ULID+"/access", map[string]any{
		"restricted": true, "groupIds": []string{a.group(a.kilo, "people").ULID, a.group(a.kilo, "team").ULID}, "confirmShared": true,
	}).AssertOK()
	_, sold := modeled(t, a.client, a.ana, common, sales())
	_, regions := modeled(t, a.client, a.ana, common, regionModel())
	question := a.made(widgets, map[string]any{"name": "Quiet question", "kind": "model", "datasetUlid": sold.ULID, "spec": tableOf("region", "revenue")})
	between := a.made(widgets, map[string]any{"name": "Between", "kind": "model", "dataSourceUlid": common.ULID, "spec": about(question)})
	card := func(name string, more map[string]any) string {
		t.Helper()
		body := map[string]any{"name": name, "kind": "model", "collectionUlid": a.kilo.collection}
		for key, value := range more {
			body[key] = value
		}

		return a.made(widgets, body)
	}
	plain := card("Plain", map[string]any{"datasetUlid": sold.ULID, "spec": tableOf("region", "revenue")})
	reads := card("Reads a question", map[string]any{"dataSourceUlid": common.ULID, "spec": about(question)})
	deep := card("Reads one that reads it", map[string]any{"dataSourceUlid": common.ULID, "spec": about(between)})
	joins := card("Joins a model", map[string]any{"datasetUlid": sold.ULID, "spec": joinedTo(map[string]any{"model": regions.ULID}, "called", "boss")})
	place := func(kind, ulid string, collection any) {
		t.Helper()
		a.owner.PatchJSON("/api/v1/"+kind+"/"+ulid, map[string]any{"collectionUlid": collection, "confirmAccess": true}).AssertOK()
	}

	for name, one := range map[string]struct {
		card, kind, of string
		filter         string // the model of a filter
	}{
		"a question":                        {reads, "widgets", question, ""},
		"a question under another one":      {deep, "widgets", question, ""},
		"a model that is joined":            {joins, "datasets", regions.ULID, ""},
		"its own model":                     {plain, "datasets", sold.ULID, ""},
		"the options of one of its filters": {reads, "datasets", regions.ULID, regions.ULID},
	} {
		board := arranged(t, a.client, a.ana, "Mixed "+name, one.card)
		changes := map[string]any{"collectionUlid": a.kilo.collection, "confirmAccess": true}
		if one.filter != "" {
			changes["filters"] = []any{map[string]any{"key": "where", "label": "Where", "type": "select", "optionsSource": map[string]any{"dataset": one.filter, "field": "called"}}}
		}
		a.owner.PatchJSON(board, changes).AssertOK()
		a.owner.PostJSON(board+"/publish", nil).AssertOK()
		var shared struct{ Data struct{ Token string } }
		link := a.owner.PostJSON(board+"/public-link", nil).AssertStatus(http.StatusCreated).Body
		if err := json.Unmarshal([]byte(link), &shared, json.MatchCaseInsensitiveNames(true)); err != nil {
			t.Fatal(err)
		}
		visit := public + shared.Data.Token
		pia, eva := a.as(a.pia), a.as(a.eva)

		// What is of the house is there for whoever has the dashboard.
		a.client.Get(visit).AssertOK()
		contains(t, pia.Get(rendered(one.card, board)).AssertOK().Body, `"rows"`)

		a.owner.PostJSON(board+"/subscriptions", map[string]any{"scheduleKind": "daily", "hour": 11, "recipients": []string{"board@example.com"}}).AssertStatus(http.StatusCreated)
		alert := ""
		if one.filter == "" {
			alert = widgets + "/" + one.card + "/alerts"
			alert += "/" + ulidOf(t, a.owner.PostJSON(alert, map[string]any{
				"metricPath": "revenue", "operator": "gt", "threshold": 1, "aggregation": "sum", "recipients": []string{"board@example.com"},
			}).AssertStatus(http.StatusCreated).Body)
		}
		place(one.kind, one.of, a.zulu.collection)
		a.client.Travel(61 * time.Second)
		if answer := a.client.Get(visit); answer.Status != http.StatusNotFound {
			t.Errorf("%s: the link answers %d", name, answer.Status)
		}
		if one.filter == "" {
			answer := pia.Get(rendered(one.card, board))
			if answer.Status == http.StatusOK {
				t.Errorf("%s: a person of the customer still reads it", name)
			}
			a.silentAbout(name, answer.Body, "quiet", "zulu", one.of)
		}
		a.silentAbout(name+" to the team", eva.Get(board).AssertOK().Body, "zulu", "quiet")
		refused(t, a.owner.PostJSON(board+"/public-link", nil), http.StatusUnprocessableEntity, "validation.failed")
		refused(t, a.owner.PostJSON(board+"/embed-token", nil), http.StatusUnprocessableEntity, "validation.failed")
		draft := connected(t, a.client, a.ana).ask("tools/call", map[string]any{"name": "share_dashboard", "arguments": map[string]any{"dashboardUlid": strings.TrimPrefix(board, dashboards+"/")}})
		if !strings.Contains(draft, "something of another one") {
			t.Errorf("%s: an agent shared it: %s", name, draft)
		}
		before := len(a.mails.Emails())
		a.client.Travel(25 * time.Hour)
		a.owner = sessionBy(t, a.client, &a.ana.User, models.ByPassword)
		a.client.Command("mad-dash:send-subscriptions").AssertSuccessful()
		a.client.Command("mad-dash:check-alerts").AssertSuccessful()
		for _, email := range a.mails.Emails()[before:] {
			if email.HasTo("board@example.com") {
				t.Errorf("%s: %q left", name, email.Subject)
			}
		}

		place(one.kind, one.of, nil)
		a.owner.Delete(board).AssertNoContent()
		if alert != "" { // the card is in more than one of them
			a.owner.Delete(alert).AssertNoContent()
		}
	}
}

// TestTheNumberOfAnotherCustomerIsNoGoal: a card may show the number of another one as its goal, and
// whoever does not see the other does not hear its number.
func TestTheNumberOfAnotherCustomerIsNoGoal(t *testing.T) {
	a := openClientele(t, nil)
	run(t, *a.zulu.source.Database, "UPDATE orders SET total = 0; UPDATE orders SET total = 73519 WHERE rowid = 1")
	number := func(name string, of *customer, style map[string]any) string {
		t.Helper()
		spec := map[string]any{"query": map[string]any{"metrics": []string{"revenue"}}, "display": map[string]any{"type": "kpis", "style": style}}

		return a.made(widgets, map[string]any{"name": name, "kind": "model", "datasetUlid": of.dataset, "collectionUlid": of.collection, "spec": spec})
	}
	wanted := number("Zulu number", a.zulu, map[string]any{})
	card := number("Kilo number", a.kilo, map[string]any{"goals": []any{map[string]any{"card": wanted, "label": "Wanted"}}})
	board := arranged(t, a.client, a.ana, "Two numbers", card, wanted)
	a.owner.PatchJSON(board, map[string]any{"collectionUlid": a.kilo.collection, "confirmAccess": true}).AssertOK()
	a.owner.PostJSON(board+"/publish", nil).AssertOK()
	contains(t, a.owner.Get(rendered(card, board)).AssertOK().Body, "73519")
	for who, person := range map[string]tests.Person{"Pia": a.pia, "Eva": a.eva} {
		a.silentAbout(who, a.as(person).Get(rendered(card, board)).AssertOK().Body, "73519")
		a.silentAbout(who, a.as(person).Get(widgets+"/"+card+"/render").Body, "73519")
	}

	a.owner.PostJSON(widgets+"/"+card+"/alerts", map[string]any{
		"metricPath": "revenue", "operator": "gt", "threshold": 1, "aggregation": "sum", "recipients": []string{"ops@example.com"},
	}).AssertStatus(http.StatusCreated)
	a.client.Travel(31 * time.Minute)
	a.client.Command("mad-dash:check-alerts").AssertSuccessful()
	for _, email := range a.mails.Emails() { // its picture would show it
		if email.HasTo("ops@example.com") {
			t.Errorf("%q left", email.Subject)
		}
	}
}

// TestACardOfOnlyOneDashboardGoesWithIt: it has no collection of its own to choose.
func TestACardOfOnlyOneDashboardGoesWithIt(t *testing.T) {
	a := openClientele(t, nil)
	board := arranged(t, a.client, a.ana, "Moving")
	ulid := strings.TrimPrefix(board, dashboards+"/")
	card := a.made(widgets, map[string]any{"name": "Quiet revenue", "kind": "model", "datasetUlid": a.kilo.dataset, "spec": tableOf("region", "revenue"), "dashboardUlid": ulid})
	a.owner.PatchJSON(board, map[string]any{"layout": showing(card), "collectionUlid": a.kilo.collection, "confirmAccess": true}).AssertOK()
	a.owner.PostJSON(board+"/publish", nil).AssertOK()
	contains(t, a.as(a.pia).Get(rendered(card, board)).AssertOK().Body, "kilosouth")
	refused(t, a.as(a.quin).Get(rendered(card, board)), http.StatusNotFound, "resource.not_found")
	a.owner.PatchJSON(board, map[string]any{"collectionUlid": a.zulu.collection, "confirmAccess": true}).AssertOK()
	refused(t, a.as(a.pia).Get(rendered(card, board)), http.StatusNotFound, "resource.not_found")
	a.silentAbout("the card in the dashboard of another customer", a.as(a.quin).Get(rendered(card, board)).Body, "kilosouth")
}

// TestWhatHappenedToTheHouseIsNotOnTheChartOfACustomer is about the events that explain a chart.
func TestWhatHappenedToTheHouseIsNotOnTheChartOfACustomer(t *testing.T) {
	a, kilo, _ := openDerived(t)
	line := overDays(kilo.dataset)
	line["collectionUlid"] = a.kilo.collection
	line["spec"].(map[string]any)["query"].(map[string]any)["dimensions"] = []any{map[string]any{"field": "day"}}
	line["spec"].(map[string]any)["display"] = map[string]any{"type": "line"}
	card := a.made(widgets, line)
	a.owner.PatchJSON(a.kilo.board, map[string]any{"layout": showing(card)}).AssertOK()
	happened := func(name string, of map[string]any) {
		t.Helper()
		of["name"] = name
		timeline := a.made(timelinesURL, of)
		a.made(timelinesURL+"/"+timeline+"/events", map[string]any{"title": name + " happened", "at": "2027-01-05"})
	}
	happened("Layoffs", map[string]any{})
	happened("Repricing", map[string]any{"dataset": kilo.dataset})
	happened("Campaign", map[string]any{"dashboard": strings.TrimPrefix(a.kilo.board, dashboards+"/")})
	a.owner.PostJSON(a.kilo.board+"/publish", nil).AssertOK()
	contains(t, a.owner.Get(widgets+"/"+card+"/render").AssertOK().Body, "Layoffs happened")
	for _, person := range []tests.Person{a.pia, a.eva} {
		shown := a.as(person).Get(rendered(card, a.kilo.board)).AssertOK().Body
		contains(t, shown, "Campaign happened")
		a.silentAbout("the chart of "+person.User.Name, shown, "Layoffs", "Repricing")
	}
}

// TestAPointOpensForACustomerWhatItsAuthorChose is about the clicks on a card: records are of
// people, and the explorer is of the studio.
func TestAPointOpensForACustomerWhatItsAuthorChose(t *testing.T) {
	a := openClientele(t, nil)
	card := func(name string, points map[string]any) string {
		t.Helper()
		spec := tableOf("region", "revenue")
		spec["display"].(map[string]any)["points"] = points

		return a.made(widgets, map[string]any{"name": name, "kind": "model", "datasetUlid": a.kilo.dataset, "collectionUlid": a.kilo.collection, "spec": spec})
	}
	opened := card("Opened", map[string]any{"records": []string{"total"}, "outside": []string{"records"}})
	closed := card("Closed", map[string]any{"records": []string{"total"}})
	a.owner.PatchJSON(a.kilo.board, map[string]any{"layout": showing(opened, closed)}).AssertOK()
	a.owner.PostJSON(a.kilo.board+"/publish", nil).AssertOK()
	at := func(client *laraveltest.Client, card, reading string) string {
		return client.Get(rendered(card, a.kilo.board) + "&points=1&reading=" + url.QueryEscape(reading)).Body
	}
	pia, eva := a.as(a.pia), a.as(a.eva)
	records := going(map[string]any{"at": map[string]any{"@0": "kilosouth"}, "records": "revenue"})
	contains(t, at(eva, closed, "{}"), `"explore":true`)
	for _, one := range []string{opened, closed} {
		a.silentAbout("the points", at(pia, one, "{}"), `"explore":true`)
	}
	contains(t, at(pia, opened, records), `"rows"`)
	for name, reading := range map[string]string{
		"the records":     records,
		"another group":   going(map[string]any{"at": map[string]any{"@0": "kilosouth"}, "by": map[string]any{"field": "total"}}),
		"only the point":  going(map[string]any{"at": map[string]any{"@0": "kilosouth"}}),
		"what is not one": going(map[string]any{"at": map[string]any{"@0": "zulusouth"}, "records": "revenue"}),
	} {
		if body := at(pia, closed, reading); strings.Contains(body, `"rows"`) {
			t.Errorf("%s of a card that its author closed: %s", name, body)
		}
	}
	refused(t, pia.Get(widgets+"/"+opened+"/question?dash="+strings.TrimPrefix(a.kilo.board, dashboards+"/")), http.StatusNotFound, "resource.not_found")
}

// TestNoProgramReadsForAPersonOfACustomer, not even when the organization lets everybody connect.
func TestNoProgramReadsForAPersonOfACustomer(t *testing.T) {
	a := openClientele(t, nil)
	a.owner.PutJSON("/api/v1/mcp/config", map[string]any{"everyone": true}).AssertOK()
	p := register(t, a.client, backThere)
	refused(t, a.as(a.pia).PostJSON(authorization, p.wants(map[string]any{"agree": true, "scopes": []string{"read"}})), http.StatusNotFound, "resource.not_found")

	given := p.exchange(p.agreed(a.carl, "read")).AssertOK()
	agent, again := p.as(given), member(t, given, "refresh_token")
	contains(t, agent.ask("tools/call", map[string]any{"name": "whoami", "arguments": map[string]any{}}), "carl@staff.example.com")
	if _, err := db.Table("organization_user").WhereEq("user_id", a.carl.User.ID).Update(a.client.Context(), db.Values{"role": models.Viewer, "external": true}); err != nil {
		t.Fatal(err)
	}
	a.client.WithToken(agent.secret).PostJSON("/mcp/v1", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}).AssertUnauthorized()
	wrong(t, p.renew(again), "invalid_grant")

	everyone := &models.Organization{}
	if err := everyone.ConnectPrograms(models.Programs{Everyone: true}); err != nil {
		t.Fatal(err)
	}
	for _, role := range []models.Role{models.Viewer, models.Admin} {
		if (&models.Membership{Role: role, External: true, Organization: everyone}).ConnectsPrograms() {
			t.Errorf("a %s of a customer connects programs", role)
		}
	}
}

// TestNothingIsReadFromAnArchivedCustomer by itself: neither a copy, nor the lake, nor an account.
func TestNothingIsReadFromAnArchivedCustomer(t *testing.T) {
	a, _, _ := openDerived(t)
	for _, c := range []*customer{a.kilo, a.zulu} {
		a.owner.PutJSON("/api/v1/datasets/"+c.dataset+"/materialization", map[string]any{"mode": "table", "schedule": daily}).AssertOK()
		a.made("/api/v1/datasets/"+c.dataset+"/rollups", map[string]any{
			"name": "Daily", "schedule": daily, "definition": map[string]any{"dimensions": []string{"region"}, "metrics": []string{"revenue"}, "timeDimension": nil, "filters": []any{}},
		})
	}
	a.owner.PostJSON(clients+"/"+a.kilo.ulid+"/archive", nil).AssertOK()
	runs := func(table, of string, source int64) int64 {
		t.Helper()
		count, err := db.Table(table).WhereIn(of, db.Table(strings.TrimSuffix(of, "_id")+"s").WhereEq("data_source_id", source).Select("id")).Count(a.client.Context())
		if err != nil {
			t.Fatal(err)
		}

		return int64(count)
	}
	accounts, err := model.Query[models.ConnectorAccount]().OrderBy("id").Get(a.client.Context())
	if err != nil || len(accounts) != 2 {
		t.Fatalf("%d accounts, %v", len(accounts), err)
	}
	read := func() [4]int64 {
		return [4]int64{
			runs("lake_runs", "lake_table_id", a.kilo.source.ID), runs("lake_runs", "lake_table_id", a.zulu.source.ID),
			accountRuns(t, a.client, accounts[0].ID), accountRuns(t, a.client, accounts[1].ID),
		}
	}
	before := read()
	a.client.Travel(25 * time.Hour)
	if err := lakes.Tick(a.client.Context()); err != nil {
		t.Fatal(err)
	}
	if err := connectors.Tick(a.client.Context()); err != nil {
		t.Fatal(err)
	}
	after := read()
	if after[0] != before[0] || after[2] != before[2] {
		t.Errorf("the archived customer was read: %v, and it was %v", after, before)
	}
	if after[1] != before[1]+1 || after[3] != before[3]+1 {
		t.Errorf("the other was not read: %v, and it was %v", after, before)
	}
	a.client.Command("mad-dash:materialize-datasets --dry-run").AssertSuccessful().
		AssertOutputContains("due: " + a.zulu.dataset).AssertErrorOutputContains("1 dataset(s) due for materialization.")
	a.client.Command("mad-dash:refresh-rollups --dry-run").AssertSuccessful().AssertErrorOutputContains("1 rollup(s) due.")

	// It goes on by itself when somebody opens it again.
	a.owner = sessionBy(t, a.client, &a.ana.User, models.ByPassword)
	a.owner.PostJSON(clients+"/"+a.kilo.ulid+"/reopen", nil).AssertOK()
	a.client.Command("mad-dash:materialize-datasets --dry-run").AssertSuccessful().AssertErrorOutputContains("2 dataset(s) due for materialization.")
}

func accountRuns(t *testing.T, client *laraveltest.Client, account int64) int64 {
	t.Helper()
	count, err := db.Table("connector_runs").WhereIn("connector_table_id", db.Table("connector_tables").WhereEq("connector_account_id", account).Select("id")).
		Count(client.Context())
	if err != nil {
		t.Fatal(err)
	}

	return int64(count)
}

// TestAFileHasTheLookOfItsCustomer: a letterhead that somebody chose says more than the customer,
// and the customer more than the organization.
func TestAFileHasTheLookOfItsCustomer(t *testing.T) {
	a := openClientele(t, nil)
	picture := func(shade uint8) (ulid, drawn string) {
		t.Helper()
		content := photo(t, shade)
		ulid = stored(t, a.owner.Upload(current+"/brand/files", url.Values{"kind": {"picture"}}, asFile("logo.png", content)))
		shown := a.client.Get("/api/public/v1/brand/" + ulid).AssertOK().Body

		return ulid, base64.StdEncoding.EncodeToString([]byte(shown))
	}
	house, ofTheHouse := picture(10)
	own, ofKilo := picture(200)
	a.owner.PutJSON(current+"/brand", map[string]any{"logo": house}).AssertOK()
	a.owner.PatchJSON(clients+"/"+a.kilo.ulid, map[string]any{"logo": own}).AssertOK()
	plain := a.made(letterheads, map[string]any{"name": "Plain"})
	paper := base64.StdEncoding.EncodeToString(photo(t, 90))
	dressed := a.made(letterheads, map[string]any{"name": "Dressed", "logo": "data:image/png;base64," + paper})
	logo := regexp.MustCompile(`<img class="logo"[^>]*base64,([^"]+)"`)
	file := func(c *customer, letterhead, dash string) string {
		t.Helper()
		spec := tableOf("region", "revenue")
		spec["display"].(map[string]any)["report"] = map[string]any{"letterhead": letterhead}
		card := a.made(widgets, map[string]any{"name": "Pages", "kind": "model", "datasetUlid": c.dataset, "collectionUlid": c.collection, "spec": spec})
		body := map[string]any{"format": "html", "locale": "en"}
		if dash != "" {
			a.owner.PatchJSON(dash, map[string]any{"layout": showing(card)}).AssertOK()
			a.owner.PostJSON(dash+"/publish", nil).AssertOK()
			body["dash"] = strings.TrimPrefix(dash, dashboards+"/")
		}
		made := ulidOf(t, a.owner.PostJSON(widgets+"/"+card+"/exports", body).AssertStatus(http.StatusAccepted).Body)
		found := logo.FindStringSubmatch(a.owner.Get(files + "/" + made + "/file").AssertOK().Body)
		if found == nil {
			t.Fatal("the file has no logo")
		}

		return found[1]
	}
	for name, one := range map[string]struct{ got, want string }{
		"a card of the customer":               {file(a.kilo, plain, ""), ofKilo},
		"a card in a dashboard of it":          {file(a.kilo, plain, a.kilo.board), ofKilo},
		"a card of one that has no logo":       {file(a.zulu, plain, a.zulu.board), ofTheHouse},
		"its card in a dashboard of the house": {file(a.kilo, plain, a.inside), ofTheHouse},
	} {
		if one.got != one.want {
			t.Errorf("%s has another logo", name)
		}
	}
	if got := file(a.kilo, dressed, a.kilo.board); got == ofKilo || got == ofTheHouse {
		t.Error("the letterhead that somebody chose does not say whose the page is")
	}
}

// TestThePagesOfACustomerHaveItsLook is about the PDF of a dashboard, and the picture of a chart in
// an email.
func TestThePagesOfACustomerHaveItsLook(t *testing.T) {
	settings, seen := printer(t)
	a := openClientele(t, settings)
	a.owner.PatchJSON(clients+"/"+a.kilo.ulid, map[string]any{"accent": "#b3005e"}).AssertOK()
	accent := func() string {
		t.Helper()
		found := regexp.MustCompile(`"accent":"([^"]*)"`).FindStringSubmatch(seen())
		if found == nil {
			t.Fatal("nothing was drawn")
		}

		return found[1]
	}
	colors := map[string]string{}
	for name, board := range map[string]string{"kilo": a.kilo.board, "house": a.inside} {
		card := a.made(widgets, map[string]any{"name": "Bars", "kind": "model", "datasetUlid": a.kilo.dataset, "collectionUlid": a.kilo.collection, "spec": bars("bar")})
		a.owner.PatchJSON(board, map[string]any{"layout": showing(card)}).AssertOK()
		a.owner.PostJSON(board+"/publish", nil).AssertOK()
		a.owner.PostJSON(board+"/exports", nil).AssertStatus(http.StatusAccepted)
		colors[name] = accent()
	}
	if colors["kilo"] == "" || colors["house"] != "" {
		t.Fatalf("the PDF of the customer has the colors of the house: %v", colors)
	}

	before := len(a.mails.Emails())
	a.owner.PostJSON(a.kilo.board+"/subscriptions", map[string]any{"charts": true, "scheduleKind": "daily", "hour": 11, "recipients": []string{"board@example.com"}}).AssertStatus(http.StatusCreated)
	a.owner.PostJSON(a.inside+"/exports", nil).AssertStatus(http.StatusAccepted) // the last thing drawn is not of the customer
	a.client.Travel(31 * time.Minute)
	a.client.Command("mad-dash:send-subscriptions").AssertSuccessful()
	if len(a.mails.Emails()) != before+1 || accent() != colors["kilo"] {
		t.Errorf("%d emails, and the picture has %s", len(a.mails.Emails())-before, accent())
	}
}

// TestWhatWasPublishedIsOfWhomItReads, although the card reads something else by now.
func TestWhatWasPublishedIsOfWhomItReads(t *testing.T) {
	a := openClientele(t, nil)
	common := connect(t, a.client, a.ana, func(s *models.DataSource) { s.Name = "Common" })
	card := a.made(widgets, map[string]any{
		"name": "Typed", "kind": "sql", "dataSourceUlid": a.zulu.source.ULID, "collectionUlid": a.kilo.collection,
		"spec": map[string]any{"sql": "SELECT region FROM orders", "display": map[string]any{"type": "table"}},
	})
	board := arranged(t, a.client, a.ana, "Typed board", card)
	a.owner.PatchJSON(board, map[string]any{"collectionUlid": a.kilo.collection, "confirmAccess": true}).AssertOK()
	a.owner.PostJSON(board+"/publish", nil).AssertOK()
	a.owner.PatchJSON(widgets+"/"+card, map[string]any{"dataSourceUlid": common.ULID}).AssertOK()
	refused(t, a.owner.PostJSON(board+"/public-link", nil), http.StatusUnprocessableEntity, "validation.failed")
	a.silentAbout("Pia", a.as(a.pia).Get(rendered(card, board)).Body, "zulusouth")
	a.owner.PostJSON(board+"/publish", nil).AssertOK()
	a.owner.PostJSON(board+"/public-link", nil).AssertStatus(http.StatusCreated)
}

// TestADeliveryStopsWhenItHasSomethingOfAnotherCustomer, although it is of the house and may have it:
// whoever chose the recipients did not know.
func TestADeliveryStopsWhenItHasSomethingOfAnotherCustomer(t *testing.T) {
	a := openClientele(t, nil)
	common := connect(t, a.client, a.ana, func(s *models.DataSource) { s.Name = "Everybody" })
	_, sold := modeled(t, a.client, a.ana, common, sales())
	question := a.made(widgets, map[string]any{"name": "Quiet question", "kind": "model", "datasetUlid": sold.ULID, "spec": tableOf("region", "revenue")})
	card := a.made(widgets, map[string]any{"name": "Of the house", "kind": "model", "dataSourceUlid": common.ULID, "spec": about(question)})
	board := arranged(t, a.client, a.ana, "House board", card)
	a.owner.PostJSON(board+"/publish", nil).AssertOK()
	outside := []string{"outside@example.com"}
	subscription := map[string]any{"scheduleKind": "daily", "hour": 11, "recipients": outside}
	alert := map[string]any{"metricPath": "revenue", "operator": "gt", "threshold": 1, "aggregation": "sum", "cooldownMinutes": 0, "recipients": outside}
	subscriptions, alerts := board+"/subscriptions", widgets+"/"+card+"/alerts"
	subscriptions += "/" + ulidOf(t, a.owner.PostJSON(subscriptions, subscription).AssertStatus(http.StatusCreated).Body)
	alerts += "/" + ulidOf(t, a.owner.PostJSON(alerts, alert).AssertStatus(http.StatusCreated).Body)

	sent := func() (outside, warned int) {
		t.Helper()
		before := len(a.mails.Emails())
		a.client.Travel(25 * time.Hour)
		a.owner = sessionBy(t, a.client, &a.ana.User, models.ByPassword)
		a.client.Command("mad-dash:send-subscriptions").AssertSuccessful()
		a.client.Command("mad-dash:check-alerts").AssertSuccessful()
		for _, email := range a.mails.Emails()[before:] {
			if email.HasTo("outside@example.com") {
				outside++
			} else if email.HasTo(a.ana.User.Email) {
				warned++
			}
		}

		return outside, warned
	}
	expect := func(when string, wantsOutside, wantsWarned int) {
		t.Helper()
		if outside, warned := sent(); outside != wantsOutside || warned != wantsWarned {
			t.Errorf("%s: %d went out and %d warnings", when, outside, warned)
		}
	}
	expect("all of the house", 2, 0)
	a.owner.PatchJSON(widgets+"/"+question, map[string]any{"collectionUlid": a.zulu.collection, "confirmAccess": true}).AssertOK()
	expect("a part is of Zulu", 0, 2)
	expect("the next day", 0, 0)
	a.owner.PatchJSON(subscriptions, map[string]any{}).AssertOK()
	a.owner.PatchJSON(alerts, map[string]any{}).AssertOK()
	expect("somebody saved them again", 2, 0)
	a.owner.PatchJSON(widgets+"/"+question, map[string]any{"collectionUlid": nil, "confirmAccess": true}).AssertOK()
	expect("nothing is of a customer any more", 2, 0)
}

// TestMovingToACustomerSaysWhoStartsToSeeIt, with the people of the customer apart, and says nothing
// of them to who does not know the customer.
func TestMovingToACustomerSaysWhoStartsToSeeIt(t *testing.T) {
	a := openClientele(t, nil)
	board := arranged(t, a.client, a.ana, "Of the house", a.kilo.card)
	answer := a.owner.PatchJSON(board, map[string]any{"collectionUlid": a.kilo.collection})
	refused(t, answer, http.StatusConflict, "access.opens")
	contains(t, answer.Body, `"customers":[{"name":"`+a.kilo.name+`","people":2}]`) // Pia and Ruth
	refused(t, a.as(a.pia).Get(board), http.StatusNotFound, "resource.not_found")
	a.owner.PatchJSON(board, map[string]any{"collectionUlid": a.kilo.collection, "confirmAccess": true}).AssertOK()

	answer = a.owner.PatchJSON(board, map[string]any{"collectionUlid": a.zulu.collection})
	refused(t, answer, http.StatusConflict, "access.opens")
	contains(t, answer.Body, `"customers":[{"name":"`+a.zulu.name+`","people":1}]`) // Ruth already saw it
}

// TestAPersonIsToldForAKeyThatDoesNotKnowTheCustomer: for the key the dashboard is not there any
// more, and nobody would know why the site stopped.
func TestAPersonIsToldForAKeyThatDoesNotKnowTheCustomer(t *testing.T) {
	a := openClientele(t, nil)
	common := connect(t, a.client, a.ana, func(s *models.DataSource) { s.Name = "Everybody" })
	_, sold := modeled(t, a.client, a.ana, common, sales())
	board := arranged(t, a.client, a.ana, "House board", a.made(widgets, map[string]any{
		"name": "Of the house", "kind": "model", "datasetUlid": sold.ULID, "spec": tableOf("region", "revenue"),
	}))
	a.owner.PostJSON(board+"/publish", nil).AssertOK()
	bot := tests.Join(t, a.client, "key@keys.example.com", models.Editor, &a.ana.Organization)
	if err := model.Update(a.client.Context(), &bot.User, db.Values{"service": true}); err != nil {
		t.Fatal(err)
	}
	a.as(bot).PostJSON(board+"/embed-token", nil).AssertStatus(http.StatusCreated)
	a.owner.PatchJSON("/api/v1/datasets/"+sold.ULID, map[string]any{"collectionUlid": a.zulu.collection, "confirmAccess": true}).AssertOK()

	before := len(a.mails.Emails())
	ask := func(by tests.Person) {
		refused(t, a.as(by).PostJSON(board+"/embed-token", nil), http.StatusNotFound, "resource.not_found")
	}
	ask(a.eva)
	if len(a.mails.Emails()) != before {
		t.Error("a person who cannot see it had somebody told")
	}
	ask(bot)
	ask(bot)
	told := a.mails.Emails()[before:]
	if len(told) != 1 || !told[0].HasTo(a.ana.User.Email) || told[0].Subject != "Closed to visitors: House board" {
		t.Errorf("told %+v", told)
	}
}

// TestVisitorsWaitForWhatBecameOfAnotherCustomer: a link or a token of a dashboard of the house is
// closed when a part of it becomes of a customer, until a person opens it again.
func TestVisitorsWaitForWhatBecameOfAnotherCustomer(t *testing.T) {
	a := openClientele(t, nil)
	common := connect(t, a.client, a.ana, func(s *models.DataSource) { s.Name = "Everybody" })
	_, sold := modeled(t, a.client, a.ana, common, sales())
	card := a.made(widgets, map[string]any{"name": "Of the house", "kind": "model", "datasetUlid": sold.ULID, "spec": tableOf("region", "revenue")})
	board := arranged(t, a.client, a.ana, "House board", card)
	a.owner.PostJSON(board+"/publish", nil).AssertOK()
	var made struct{ Data struct{ Token string } }
	body := a.owner.PostJSON(board+"/public-link", nil).AssertStatus(http.StatusCreated).Body
	if err := json.Unmarshal([]byte(body), &made, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}
	link, embedded := public+made.Data.Token, embed+strings.TrimPrefix(board, "/api/v1")
	// One that sees what is of every customer: the others lose the dashboard with its part.
	bot := tests.Join(t, a.client, "key@keys.example.com", models.Admin, &a.ana.Organization)
	if err := model.Update(a.client.Context(), &bot.User, db.Values{"service": true}); err != nil {
		t.Fatal(err)
	}
	key := a.as(bot)
	token := func(by *laraveltest.Client, latest bool) *laraveltest.Client {
		t.Helper()
		var made struct{ Data struct{ Token string } }
		body := by.PostJSON(board+"/embed-token", map[string]any{"latest": latest}).AssertStatus(http.StatusCreated).Body
		if err := json.Unmarshal([]byte(body), &made, json.MatchCaseInsensitiveNames(true)); err != nil {
			t.Fatal(err)
		}

		return a.client.WithToken(made.Data.Token)
	}
	pinned, following := token(key, false), token(a.owner, true)
	pinned.Get(embedded).AssertOK()
	following.Get(embedded).AssertOK()
	a.client.Get(link).AssertOK()

	a.owner.PatchJSON("/api/v1/datasets/"+sold.ULID, map[string]any{"collectionUlid": a.zulu.collection, "confirmAccess": true}).AssertOK()
	before := len(a.mails.Emails())
	for range 2 {
		for name, answer := range map[string]*webtest.Response{
			"the link": a.client.Get(link), "a card of the link": a.client.Get(link + "/widgets/" + card + "/render"),
			"a token": pinned.Get(embedded), "a token that follows": following.Get(embedded),
		} {
			if answer.Status == http.StatusOK || strings.Contains(answer.Body, "zulu") || strings.Contains(answer.Body, "customer") {
				t.Errorf("%s answers %d: %s", name, answer.Status, answer.Body)
			}
		}
		refused(t, key.PostJSON(board+"/embed-token", nil), http.StatusUnprocessableEntity, "validation.failed")
	}
	told := map[string]int{}
	for _, email := range a.mails.Emails()[before:] {
		if email.HasTo(a.ana.User.Email) {
			told[email.Subject]++
		}
	}
	if len(told) != 1 || len(a.mails.Emails()) != before+2 { // one for the link, and one for the tokens
		t.Errorf("%d emails: %v", len(a.mails.Emails())-before, told)
	}
	shown := a.owner.Get(board + "/public-links").AssertOK().Body
	contains(t, shown, `"waits":true`)
	lacks(t, shown, made.Data.Token)

	a.owner.PostJSON(board+"/public-link", nil).AssertOK()
	a.client.Get(link).AssertOK()
	refused(t, key.PostJSON(board+"/embed-token", nil), http.StatusUnprocessableEntity, "validation.failed")
	token(a.owner, false).Get(embedded).AssertOK()
	token(key, false).Get(embedded).AssertOK()
}
