package feature_test

import (
	"cmp"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/engine/writing"
	"app/models"
	"app/tests"
)

// template is one dashboard that everybody sees, with the database of each customer behind it. The
// connection that it was drawn with has rows that say "house".
type template struct {
	*clientele
	source, card, shelf, board, url string
}

func openTemplate(t *testing.T, settings map[string]string) *template {
	t.Helper()
	a := openClientele(t, settings)
	source := connect(t, a.client, a.ana, nil)
	run(t, *source.Database, "UPDATE orders SET region = 'house' || region")
	c := &template{clientele: a, source: source.ULID, url: "/api/v1/datasources/" + source.ULID + "/databases"}
	c.assign(map[*customer]*customer{a.kilo: a.kilo, a.zulu: a.zulu}).AssertOK()
	c.shelf = a.made("/api/v1/collections", map[string]any{"name": "For everybody"})
	groups := []string{a.group(a.kilo, "people").ULID, a.group(a.zulu, "people").ULID, a.group(a.kilo, "team").ULID, a.group(a.zulu, "team").ULID}
	a.owner.PutJSON("/api/v1/collections/"+c.shelf+"/access", map[string]any{"restricted": true, "groupIds": groups}).AssertOK()
	_, dataset := modeled(t, a.client, a.ana, source, sales())
	a.owner.PatchJSON("/api/v1/datasets/"+dataset.ULID, map[string]any{"collectionUlid": c.shelf, "confirmAccess": true}).AssertOK()
	c.card = a.made(widgets, map[string]any{
		"name": "Everybody's card", "kind": "model", "datasetUlid": dataset.ULID, "collectionUlid": c.shelf, "spec": tableOf("region", "revenue"),
	})
	c.board = arranged(t, a.client, a.ana, "Everybody's board", c.card)
	a.owner.PatchJSON(c.board, map[string]any{"collectionUlid": c.shelf, "confirmAccess": true, "filters": []any{
		map[string]any{"key": "place", "label": "Place", "type": "select", "optionsSource": map[string]any{"dataset": dataset.ULID, "field": "region", "limit": 9}},
	}}).AssertOK()
	layout := showing(c.card)
	layout["items"].([]any)[0].(map[string]any)["bindings"] = map[string]any{"place": map[string]string{"target": "field", "field": "region"}}
	a.owner.PatchJSON(c.board, map[string]any{"layout": layout}).AssertOK()
	a.owner.PostJSON(c.board+"/publish", nil).AssertOK()

	return c
}

// assign gives to each customer the connection of one of them.
func (c *template) assign(chosen map[*customer]*customer) *webtest.Response {
	databases := []any{}
	for of, target := range chosen {
		databases = append(databases, map[string]any{"customerUlid": of.ulid, "dataSourceUlid": target.source.ULID})
	}

	return c.owner.PutJSON(c.url, map[string]any{"perCustomer": true, "databases": databases})
}

// sees fails when an answer does not have the rows of the word, or has the ones of others.
func (c *template) sees(who string, answer *webtest.Response, word string) {
	c.t.Helper()
	body := answer.AssertOK().Body
	contains(c.t, body, word+"south")
	for _, other := range []string{"kilosouth", "zulusouth", "housesouth"} {
		if other != word+"south" && strings.Contains(body, other) {
			c.t.Errorf("%s sees %s: %s", who, other, body)
		}
	}
}

func (c *template) nothing(who string, answer *webtest.Response) {
	c.t.Helper()
	refused(c.t, answer, http.StatusUnprocessableEntity, "customer.no_database")
	c.silentAbout(who, answer.Body, "south", "kilo", "zulu", "shop", "sqlite")
}

func TestEachCustomerReadsItsOwnDatabase(t *testing.T) {
	c := openTemplate(t, nil)
	card, options := rendered(c.card, c.board), c.board+choices("place")
	pia, quin, ruth := c.as(c.pia), c.as(c.quin), c.as(c.ruth)
	open := func(client *laraveltest.Client, of *customer) *laraveltest.Client {
		return client.WithHeader("X-Customer", of.ulid)
	}

	for range 2 { // the second time, with the answers that were kept
		c.sees("Ana", c.owner.Get(card), "house")
		c.sees("Pia", pia.Get(card), "kilo")
		c.sees("Quin", quin.Get(card), "zulu")
		c.sees("Ana as Kilo", open(c.owner, c.kilo).Get(card), "kilo")
		c.sees("the filter of Pia", pia.Get(options), "kilo")
		c.sees("the filter of Quin", quin.Get(options), "zulu")
		c.sees("the filter of Ana", c.owner.Get(options), "house")
	}

	// What the browser sends changes nothing that the person is not.
	c.sees("Pia as Zulu", open(pia, c.zulu).Get(card), "kilo")
	c.sees("Pia as Zulu, in the address", pia.Get(card+"&customerUlid="+c.zulu.ulid+"&customer="+c.zulu.ulid), "kilo")
	refused(t, open(c.as(c.eva), c.zulu).Get(card), http.StatusUnprocessableEntity, "validation.failed")
	c.sees("Eva as Kilo", open(c.as(c.eva), c.kilo).Get(card), "kilo")

	// Whoever is of two says which one.
	c.nothing("Ruth", ruth.Get(card))
	c.nothing("the filter of Ruth", ruth.Get(options))
	c.sees("Ruth in Kilo", open(ruth, c.kilo).Get(card), "kilo")
	c.sees("Ruth in Zulu", open(ruth, c.zulu).Get(card), "zulu")

	// The history says where each answer came from.
	runs, err := db.Table("query_runs").Pluck[int64](c.client.Context(), "data_source_id")
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range []int64{c.kilo.source.ID, c.zulu.source.ID} {
		if !slices.Contains(runs, source) {
			t.Errorf("no query of connection %d is in the history: %v", source, runs)
		}
	}
}

// The dashboard that a form is on chooses the database, so it is one that the person sees.
func TestAFormReadsNoDatabaseOfAnotherCustomer(t *testing.T) {
	c := openTemplate(t, nil)
	ctx := c.client.Context()
	source, err := model.Query[models.DataSource]().WhereEq("ulid", c.source).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	target := &models.WriteTarget{
		OrganizationID: source.OrganizationID, DataSourceID: source.ID, Kind: models.WriteTable, Name: "Orders", Subject: "orders", CanUpdate: true, MostRows: 1,
		Fields: db.NewJSON([]writing.Field{{Name: "id", Label: "Id", Kind: writing.Integer, Key: true, Change: writing.Never}, {Name: "region", Label: "Region", Kind: writing.Text, Change: writing.Always}}),
	}
	if err := model.Create(ctx, target); err != nil {
		t.Fatal(err)
	}
	for _, person := range []tests.Person{c.pia, c.eva} {
		if err := model.Create(ctx, &models.AccessGrant{
			OrganizationID: source.OrganizationID, SubjectType: models.WritingSubject, SubjectID: target.ID, UserID: person.User.ID, Permission: "edit", Queries: "none",
		}); err != nil {
			t.Fatal(err)
		}
	}
	in := func(board string) string {
		return writesURL + "/" + target.ULID + "/records?dashboard=" + strings.TrimPrefix(board, dashboards+"/")
	}
	for who, person := range map[string]tests.Person{"Pia": c.pia, "Eva": c.eva} {
		c.sees(who, c.as(person).Get(in(c.kilo.board)), "kilo")
		answer := c.as(person).Get(in(c.zulu.board))
		refused(t, answer, http.StatusNotFound, "resource.not_found")
		c.silentAbout(who, answer.Body, "zulu")
	}
	c.sees("Ana", c.owner.Get(in(c.zulu.board)), "zulu")
}

func TestWithoutADatabaseACustomerGetsAnError(t *testing.T) {
	c := openTemplate(t, nil)
	card := rendered(c.card, c.board)
	pia := c.as(c.pia)
	c.sees("Pia", pia.Get(card), "kilo")

	c.assign(map[*customer]*customer{c.zulu: c.zulu}).AssertOK()
	c.nothing("Pia, whose database was taken out", pia.Get(card))
	c.nothing("Ana as Kilo", c.owner.WithHeader("X-Customer", c.kilo.ulid).Get(card))
	c.sees("Quin", c.as(c.quin).Get(card), "zulu")

	// A connection that goes to another customer answers for neither.
	c.assign(map[*customer]*customer{c.kilo: c.kilo, c.zulu: c.zulu}).AssertOK()
	source := "/api/v1/datasources/" + c.kilo.source.ULID
	c.owner.PatchJSON(source, map[string]any{"customerUlid": c.zulu.ulid}).AssertOK()
	c.nothing("Pia, whose connection is of another", pia.Get(card))
	c.sees("Quin", c.as(c.quin).Get(card), "zulu")
	c.owner.PatchJSON(source, map[string]any{"customerUlid": c.kilo.ulid}).AssertOK()
	c.nothing("Pia, until somebody says it again", pia.Get(card))
	c.assign(map[*customer]*customer{c.kilo: c.kilo, c.zulu: c.zulu}).AssertOK()
	c.sees("Pia", pia.Get(card), "kilo")
	c.owner.Delete(source).AssertNoContent()
	c.nothing("Pia, with a connection in the trash", pia.Get(card))
}

func TestWhichDatabasesMayAnswerForACustomer(t *testing.T) {
	c := openTemplate(t, nil)
	reason := func(answer *webtest.Response, want string) {
		t.Helper()
		refused(t, answer, http.StatusUnprocessableEntity, "validation.failed")
		contains(t, answer.Body, `"`+want+`"`)
	}
	reason(c.assign(map[*customer]*customer{c.kilo: c.zulu}), "other_customer")
	ruled := policy{t, c.owner, "/api/v1/datasources/" + c.kilo.source.ULID + "/row-policy"}
	ruled.save(only("region", to("user", c.eva.User.ULID, "kilosouth")))
	c.owner.PutJSON(ruled.url+"/protection", map[string]any{"mode": "rules", "baseline": ruled.baseline(), "open": []any{}}).AssertOK()
	reason(c.assign(map[*customer]*customer{c.kilo: c.kilo}), "rules")
	// The organization protects its data from now on, so somebody looks at the connection of the house too.
	house := policy{t, c.owner, "/api/v1/datasources/" + c.source + "/row-policy"}
	c.owner.PutJSON(house.url+"/protection", map[string]any{"mode": "open", "baseline": house.baseline(), "confirmShared": true}).AssertOK()
	c.nothing("Pia, whose database has rules that nobody applied", c.as(c.pia).Get(rendered(c.card, c.board)))

	refused(t, c.as(c.eva).Get(c.url), http.StatusForbidden, "auth.forbidden")
	refused(t, c.as(c.eva).PutJSON(c.url, map[string]any{"perCustomer": false}), http.StatusForbidden, "auth.forbidden")
	refused(t, c.as(c.pia).Get(c.url), http.StatusNotFound, "resource.not_found")
	mia := tests.Join(t, c.client, "mia@example.com", "owner", nil)
	refused(t, c.as(mia).Get(c.url), http.StatusNotFound, "resource.not_found")
	refused(t, c.as(mia).PutJSON(c.url, map[string]any{"perCustomer": false}), http.StatusNotFound, "resource.not_found")

	// One for everybody again would open its rows to the people who see it.
	open := map[string]any{"perCustomer": false}
	answer := c.owner.PutJSON(c.url, open)
	reason(answer, "shared_rows")
	contains(t, answer.Body, `"name":"KILO"`)
	contains(t, answer.Body, `"name":"ZULU"`)
	open["confirmShared"] = true
	c.owner.PutJSON(c.url, open).AssertOK()
	c.sees("Pia", c.as(c.pia).Get(rendered(c.card, c.board)), "house")
	contains(t, c.owner.Get(trail+"?action=customer_databases_changed").AssertOK().Body, `"shared":2`)
}

func TestALinkOrATokenReadsTheDatabaseOfItsCustomer(t *testing.T) {
	c := openTemplate(t, nil)
	board := strings.TrimPrefix(c.board, dashboards+"/")
	inside := "/widgets/" + c.card + "/render"
	embedded := func(terms map[string]any) *laraveltest.Client {
		token, _ := issued(t, c.client, c.ana, board, terms)

		return c.client.WithToken(token)
	}
	address := embed + inside
	c.sees("a token of Kilo", embedded(map[string]any{"customerUlid": c.kilo.ulid}).Get(address), "kilo")
	c.sees("a token of Zulu", embedded(map[string]any{"customerUlid": c.zulu.ulid}).Get(address), "zulu")
	c.sees("a token of Kilo that asks for Zulu", embedded(map[string]any{"customerUlid": c.kilo.ulid}).WithHeader("X-Customer", c.zulu.ulid).
		Get(address+"?customerUlid="+c.zulu.ulid), "kilo")
	c.nothing("a token of nobody", embedded(nil).Get(address))
	c.nothing("a token of nobody that asks for Zulu", embedded(nil).WithHeader("X-Customer", c.zulu.ulid).Get(address+"?customerUlid="+c.zulu.ulid))
	// Eva does not work for Zulu, and is not told that there is one.
	refused(t, c.as(c.eva).PostJSON(c.board+"/embed-token", map[string]any{"customerUlid": c.zulu.ulid}), http.StatusUnprocessableEntity, "validation.failed")

	link := func(terms map[string]any) string {
		t.Helper()

		return linked(t, c.owner.PostJSON(c.board+"/public-link", terms).AssertStatus(http.StatusCreated)).Token
	}
	kilo, zulu, nobody := link(map[string]any{"customerUlid": c.kilo.ulid}), link(map[string]any{"customerUlid": c.zulu.ulid}), link(nil)
	c.sees("the link of Kilo", c.client.Get(public+kilo+inside), "kilo")
	c.sees("the link of Zulu", c.client.Get(public+zulu+inside), "zulu")
	c.sees("the link of Kilo that asks for Zulu", c.client.WithHeader("X-Customer", c.zulu.ulid).Get(public+kilo+inside+"?customerUlid="+c.zulu.ulid), "kilo")
	c.nothing("the link of nobody", c.client.Get(public+nobody+inside))
	contains(t, c.client.Get(public+kilo).AssertOK().Body, `"kind":"model"`)

	// Each one is changed and ended by itself.
	c.owner.Delete(c.board + "/public-link?customerUlid=" + c.kilo.ulid).AssertNoContent()
	refused(t, c.client.Get(public+kilo), http.StatusNotFound, "resource.not_found")
	c.sees("the link of Zulu", c.client.Get(public+zulu+inside), "zulu")

	// A dashboard that goes to one customer closes what was opened to the others.
	token := embedded(map[string]any{"customerUlid": c.zulu.ulid})
	c.owner.PatchJSON(c.board, map[string]any{"collectionUlid": c.kilo.collection, "confirmAccess": true}).AssertOK()
	refused(t, c.client.Get(public+zulu), http.StatusNotFound, "resource.not_found")
	refused(t, token.Get(address), http.StatusUnauthorized, "embed.invalid_token")
	refused(t, c.owner.PostJSON(c.board+"/public-link", map[string]any{"customerUlid": c.zulu.ulid}), http.StatusUnprocessableEntity, "validation.failed")
	c.sees("Ana, on a dashboard of Kilo", c.owner.Get(rendered(c.card, c.board)), "kilo")
}

func TestWhatLeavesByItselfReadsTheDatabaseOfItsCustomer(t *testing.T) {
	c := openTemplate(t, nil)
	board := strings.TrimPrefix(c.board, dashboards+"/")
	alert := func(of any, to string) string {
		t.Helper()

		return ulidOf(t, c.owner.PostJSON(widgets+"/"+c.card+"/alerts", map[string]any{
			"metricPath": "revenue", "operator": "gt", "threshold": 1, "aggregation": "sum", "recipients": []string{to}, "customerUlid": of,
		}).AssertStatus(http.StatusCreated).Body)
	}
	ofZulu := alert(c.zulu.ulid, "ops@two.example.com")
	alert(c.kilo.ulid, "ops@one.example.com")
	send := func(of any, to string) {
		t.Helper()
		c.owner.PostJSON(c.board+"/subscriptions", map[string]any{
			"scheduleKind": "daily", "hour": 11, "recipients": []string{to}, "customerUlid": of,
		}).AssertStatus(http.StatusCreated)
	}
	send(c.kilo.ulid, "boss@one.example.com")
	send(c.zulu.ulid, "boss@two.example.com")
	refused(t, c.as(c.eva).PostJSON(widgets+"/"+c.card+"/alerts", map[string]any{
		"metricPath": "revenue", "operator": "gt", "threshold": 1, "recipients": []string{"ops@one.example.com"}, "customerUlid": c.zulu.ulid,
	}), http.StatusUnprocessableEntity, "validation.failed") // for her there is no Zulu
	summary := map[string]any{"summary": "{{dashboard}}", "customerUlid": c.zulu.ulid}
	refused(t, c.as(c.eva).PostJSON(c.board+"/subscriptions/summary", summary), http.StatusUnprocessableEntity, "validation.failed")
	contains(t, c.owner.PostJSON(c.board+"/subscriptions/summary", summary).AssertOK().Body, `"text":"Everybody's board"`)
	// An agent chooses among the customers of its person too.
	asked := map[string]any{"widgetUlid": c.card, "metricPath": "revenue", "operator": "gt", "threshold": 1, "recipients": []string{"ops@one.example.com"}, "customerUlid": c.zulu.ulid}
	connected(t, c.client, c.eva, everything()...).fails("validation.failed", "create_alert", asked)
	asked["recipients"] = []string{"ops@two.example.com"}
	made := connected(t, c.client, c.ana, everything()...).must("create_alert", asked)["alert"].(map[string]any)
	if of, _ := made["customer"].(map[string]any); of["ulid"] != c.zulu.ulid {
		t.Errorf("the alert is of %v", made["customer"])
	}
	c.owner.Delete(widgets + "/" + c.card + "/alerts/" + made["ulid"].(string)).AssertNoContent()
	// Who works for one customer does not hear of what goes to another.
	c.owner.PutJSON("/api/v1/collections/"+c.shelf+"/access", map[string]any{"restricted": true, "groupIds": []string{c.group(c.kilo, "team").ULID}, "groupPermissions": map[string]string{c.group(c.kilo, "team").ULID: "edit"}}).AssertOK()
	c.owner.PostJSON(c.board+"/public-link", map[string]any{"customerUlid": c.zulu.ulid}).AssertStatus(http.StatusCreated)
	c.owner.PostJSON(c.board+"/public-link", map[string]any{"customerUlid": c.kilo.ulid}).AssertStatus(http.StatusCreated)
	issued(t, c.client, c.ana, board, map[string]any{"customerUlid": c.zulu.ulid, "subject": "two"})
	for _, list := range []string{widgets + "/" + c.card + "/alerts", c.board + "/subscriptions", c.board + "/public-links", "/api/v1/embed-tokens"} {
		c.silentAbout(list, c.as(c.eva).Get(list).AssertOK().Body, "zulu", c.zulu.ulid, "two")
	}
	refused(t, c.as(c.eva).Delete(widgets+"/"+c.card+"/alerts/"+ofZulu), http.StatusNotFound, "resource.not_found")

	c.client.Travel(31 * time.Minute)
	c.client.Command("mad-dash:check-alerts").AssertSuccessful()
	c.client.Command("mad-dash:send-subscriptions").AssertSuccessful()
	got := map[string]int{}
	for _, email := range c.mails.Emails() {
		for to, words := range map[string][2]string{"one.example.com": {"kilo", "zulu"}, "two.example.com": {"zulu", "kilo"}} {
			for _, person := range []string{"ops@", "boss@"} {
				if email.HasTo(person + to) {
					got[person+to]++
					c.silentAbout("the email to "+person+to, email.Subject+email.HTML+email.Text, words[1], "housesouth")
				}
			}
			if email.HasTo("boss@" + to) {
				contains(t, email.HTML, words[0]+"south")
			}
		}
	}
	if len(got) != 4 {
		t.Errorf("emails to %v", got)
	}
}

func TestAFileHasTheRowsOfTheDatabaseThatWasOpen(t *testing.T) {
	c := openTemplate(t, nil)
	written := func(client *laraveltest.Client) (address, text string) {
		t.Helper()
		ulid := ulidOf(t, client.PostJSON(widgets+"/"+c.card+"/exports", map[string]any{"format": "csv", "dash": strings.TrimPrefix(c.board, dashboards+"/")}).
			AssertStatus(http.StatusAccepted).Body)
		address = "/api/v1/exports/" + ulid + "/file"

		return address, client.Get(address).AssertOK().Body
	}
	ruth := c.as(c.ruth)
	for word, client := range map[string]*laraveltest.Client{
		"kilo": c.as(c.pia), "zulu": ruth.WithHeader("X-Customer", c.zulu.ulid), "house": c.owner,
	} {
		_, text := written(client)
		contains(t, text, word+"south")
	}
	address, _ := written(c.as(c.pia))
	c.assign(map[*customer]*customer{c.zulu: c.zulu}).AssertOK()
	if answer := c.as(c.pia).Get(address); answer.Status < 400 {
		t.Errorf("the file of a database that was taken out answers %d", answer.Status)
	}
}

func TestACopyIsOfNoCustomer(t *testing.T) {
	c := openTemplate(t, map[string]string{"MD_SQLITE_ROOT": filepath.Dir(t.TempDir())})
	dataset, err := db.Table("datasets").OrderBy("id").Pluck[string](c.client.Context(), "ulid")
	if err != nil {
		t.Fatal(err)
	}
	url := "/api/v1/datasets/" + dataset[len(dataset)-1]
	c.owner.PutJSON(url+"/materialization", map[string]any{"mode": "table", "schedule": daily}).AssertOK()
	contains(t, c.owner.PostJSON(url+"/materialize", nil).AssertOK().Body, `"status":"ok"`)
	card := rendered(c.card, c.board)
	contains(t, c.owner.Get(card).AssertOK().Body, `"materialized"`)
	c.sees("Pia", c.as(c.pia).Get(card), "kilo")
	c.sees("Quin", c.as(c.quin).Get(card), "zulu")
}

// TestWhichTablesAreForWhom: a table that is only for some does not exist for the others.
func TestWhichTablesAreForWhom(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	bob := tests.Join(t, client, "bob@example.com", models.Editor, &ana.Organization)
	source := connect(t, client, ana, nil)
	run(t, *source.Database, "CREATE TABLE costs (id INTEGER, amount INTEGER)")
	run(t, *source.Database, "INSERT INTO costs VALUES (1, 77)")
	owner := client.WithToken(ana.Token)
	group := ulidOf(t, owner.PostJSON(current+"/groups", map[string]any{"name": "Finance", "userIds": []string{eva.User.ULID}}).AssertStatus(http.StatusCreated).Body)
	rules := policy{t, owner, "/api/v1/datasources/" + source.ULID + "/row-policy"}
	whole := func(name string, grants ...map[string]any) map[string]any {
		return map[string]any{"name": name, "mode": "chosen", "grants": append([]map[string]any{}, grants...)}
	}
	rules.save([]map[string]any{whole("costs", to("group", group)), whole("orders", to("user", bob.User.ULID), to("group", group))})
	owner.PutJSON(rules.url+"/protection", map[string]any{"mode": "rules", "baseline": rules.baseline(), "open": []any{}}).AssertOK()

	preview := func(person tests.Person, table string) *webtest.Response {
		return client.WithToken(person.Token).PostJSON(widgets+"/preview", map[string]any{
			"dataSourceUlid": source.ULID, "table": table, "kind": "model",
			"spec": map[string]any{"query": map[string]any{"dimensions": []any{}, "metrics": []any{"rows"}}, "display": map[string]any{"type": "table"}},
		})
	}
	preview(eva, "costs").AssertOK()
	preview(eva, "orders").AssertOK()
	preview(bob, "orders").AssertOK()
	closed, missing := preview(bob, "costs"), preview(bob, "invented")
	if closed.Status < 400 || closed.Status != missing.Status || strings.ReplaceAll(closed.Body, "costs", "invented") != missing.Body {
		t.Errorf("a table that is for others answers %d %s, and one that does not exist %d %s", closed.Status, closed.Body, missing.Status, missing.Body)
	}
	for _, address := range []string{"/api/v1/datasources/" + source.ULID + "/schema", "/api/v1/browse/tables?datasource=" + source.ULID, "/api/v1/search?q=costs"} {
		if body := client.WithToken(bob.Token).Get(address).AssertOK().Body; strings.Contains(body, "costs") {
			t.Errorf("%s tells of a table that is for others: %s", address, body)
		}
	}
	contains(t, client.WithToken(eva.Token).Get("/api/v1/datasources/"+source.ULID+"/schema").AssertOK().Body, "costs")

	// It has no column to choose rows by, and nobody is in it twice.
	for reason, rule := range map[string]map[string]any{
		"chosen_has_column":    {"name": "costs", "mode": "chosen", "column": "id", "grants": []any{}},
		"every_has_values":     whole("costs", to("group", group, 1)),
		"duplicate_assignment": whole("costs", to("group", group), to("group", group)),
	} {
		answer := owner.PostJSON(rules.url+"/review", map[string]any{"baseline": rules.baseline(), "rules": []any{rule}})
		refused(t, answer, http.StatusUnprocessableEntity, "validation.failed")
		contains(t, answer.Body, "row_policy_"+reason)
	}
	client.Travel(time.Minute)
	// Nobody chosen is a closed table.
	rules.save([]map[string]any{whole("orders")})
	if answer := preview(bob, "orders"); answer.Status < 400 {
		t.Errorf("a table for nobody answers %s", answer.Body)
	}
}

// TestWhatEachGrantLetsPeopleAsk: with nothing, they only see what others made; with the builder,
// everything but SQL.
func TestWhatEachGrantLetsPeopleAsk(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	source := connect(t, client, ana, nil)
	owner, editor := client.WithToken(ana.Token), client.WithToken(eva.Token)
	_, dataset := modeled(t, client, ana, source, sales())
	made := func(client *laraveltest.Client, name string, more map[string]any) *webtest.Response {
		more["name"] = name

		return client.PostJSON(widgets, more)
	}
	built := func() map[string]any {
		return map[string]any{"kind": "model", "datasetUlid": dataset.ULID, "spec": tableOf("region", "revenue")}
	}
	typed := func() map[string]any {
		return map[string]any{"kind": "sql", "dataSourceUlid": source.ULID, "spec": map[string]any{"sql": "SELECT region FROM orders", "display": map[string]any{"type": "table"}}}
	}
	fromTable, fromSQL := ulidOf(t, made(owner, "Built", built()).AssertStatus(http.StatusCreated).Body), ulidOf(t, made(owner, "Typed", typed()).AssertStatus(http.StatusCreated).Body)

	snippet := "/api/v1/snippets/" + ulidOf(t, owner.PostJSON("/api/v1/snippets", map[string]any{"name": "large", "sql": "amount > 1"}).AssertStatus(http.StatusCreated).Body)
	draft := func() *webtest.Response {
		return editor.PostJSON("/api/v1/datasources/"+source.ULID+"/draft", map[string]any{"ask": "the regions"})
	}

	owner.Post("/api/v1/browse/datasources/"+source.ULID+"/sync", nil).AssertOK()
	turned, most := ulidOf(t, made(owner, "Turned", built()).AssertStatus(http.StatusCreated).Body), 100
	attempts := map[string]func() *webtest.Response{
		"builder: a card":    func() *webtest.Response { return made(editor, "Mine", built()) },
		"builder: a preview": func() *webtest.Response { return editor.PostJSON(widgets+"/preview", built()) },
		"builder: a question": func() *webtest.Response {
			return editor.PostJSON("/api/v1/datasets/"+dataset.ULID+"/preview", map[string]any{"query": map[string]any{"dimensions": []any{}, "metrics": []string{"revenue"}}})
		},
		"builder: the spec": func() *webtest.Response {
			most++ // the same question again changes nothing, and asks nothing
			spec := tableOf("region", "revenue")
			spec["query"].(map[string]any)["limit"] = most

			return editor.PatchJSON(widgets+"/"+fromTable, map[string]any{"spec": spec})
		},
		"builder: the rows": func() *webtest.Response {
			return editor.Get("/api/v1/browse/tables/preview?table=orders&datasource=" + source.ULID)
		},
		"builder: the profile": func() *webtest.Response {
			return editor.Get("/api/v1/browse/tables/profile?table=orders&datasource=" + source.ULID)
		},
		"builder: an x-ray": func() *webtest.Response {
			return editor.PostJSON("/api/v1/browse/xray", map[string]any{"datasource": source.ULID, "table": "orders"})
		},
		"builder: one of the model": func() *webtest.Response {
			return editor.PostJSON("/api/v1/browse/xray", map[string]any{"dataset": dataset.ULID})
		},
		"builder: a model": func() *webtest.Response {
			return editor.PostJSON("/api/v1/datasets", map[string]any{"name": "Mine", "dataSourceUlid": source.ULID, "definition": sales()})
		},
		"sql: a query": func() *webtest.Response {
			return editor.PostJSON("/api/v1/datasources/"+source.ULID+"/query", map[string]any{"sql": "SELECT 1"})
		},
		"sql: the columns of a model": func() *webtest.Response {
			return editor.PostJSON("/api/v1/datasets/probe", map[string]any{"dataSourceUlid": source.ULID, "sql": "SELECT region FROM orders"})
		},
		"sql: the SQL of a question": func() *webtest.Response { return editor.PostJSON(widgets+"/sql", built()) },
		"sql: a snippet": func() *webtest.Response {
			return editor.PostJSON(snippet+"/write", map[string]any{"dataSourceUlid": source.ULID})
		},
		"sql: a card":    func() *webtest.Response { return made(editor, "Mine", typed()) },
		"sql: a preview": func() *webtest.Response { return editor.PostJSON(widgets+"/preview", typed()) },
		"sql: a card that changes": func() *webtest.Response {
			most++
			other := typed()
			other["spec"].(map[string]any)["sql"] = fmt.Sprintf("SELECT region FROM orders LIMIT %d", most)

			return editor.PatchJSON(widgets+"/"+turned, other)
		},
		"sql: a model": func() *webtest.Response {
			return editor.PostJSON("/api/v1/datasets", map[string]any{"name": "Mine", "dataSourceUlid": source.ULID, "definition": map[string]any{
				"base": "sql", "sql": "SELECT region, amount FROM orders", "fields": []any{map[string]any{"name": "region", "column": "region", "type": "string"}}, "metrics": []any{},
			}})
		},
	}
	access := "/api/v1/datasources/" + source.ULID + "/access"
	for queries, allowed := range map[string][]string{"none": {}, "builder": {"builder"}, "sql": {"builder", "sql"}} {
		contains(t, owner.PutJSON(access, map[string]any{
			"restricted": true, "userIds": []string{eva.User.ULID}, "userPermissions": map[string]string{eva.User.ULID: "edit"}, "userQueries": map[string]string{eva.User.ULID: queries},
		}).AssertOK().Body, `"queries":"`+queries+`"`)
		for name, attempt := range attempts {
			client.Travel(61 * time.Second)
			answer := attempt()
			level, _, _ := strings.Cut(name, ":")
			if slices.Contains(allowed, level) {
				if answer.Status >= 300 {
					t.Errorf("with %s, %s answers %d %s", queries, name, answer.Status, answer.Body)
				}
			} else if answer.Status != http.StatusForbidden || !strings.Contains(answer.Body, "requiredPermission") {
				t.Errorf("with %s, %s answers %d %s", queries, name, answer.Status, answer.Body)
			}
		}
		// Without the grant nobody gets as far as the key of the assistant, which is missing here.
		if queries == "sql" {
			refused(t, draft(), http.StatusUnprocessableEntity, "ai.key_required")
		} else {
			contains(t, draft().AssertStatus(http.StatusForbidden).Body, "requiredPermission")
		}
		// What others made is there anyway, also with SQL, and may be named.
		editor.Get(widgets + "/" + fromSQL + "/render").AssertOK()
		editor.Get(widgets + "/" + fromTable + "/render").AssertOK()
		editor.PatchJSON(widgets+"/"+fromSQL, map[string]any{"name": "Typed by Ana, " + queries}).AssertOK()
		if queries != "sql" {
			contains(t, editor.Get("/api/v1/datasources/"+source.ULID).AssertOK().Body, `"queries":"`+queries+`"`)
		}
	}

	// The most that some grant gives counts, and what is not sent stays.
	group := ulidOf(t, owner.PostJSON(current+"/groups", map[string]any{"name": "Analysts", "userIds": []string{eva.User.ULID}}).AssertStatus(http.StatusCreated).Body)
	give := map[string]any{
		"restricted": true, "userIds": []string{eva.User.ULID}, "groupIds": []string{group},
		"userQueries": map[string]string{eva.User.ULID: "none"}, "groupQueries": map[string]string{group: "builder"},
	}
	owner.PutJSON(access, give).AssertOK()
	made(editor, "By the group", built()).AssertStatus(http.StatusCreated)
	refused(t, made(editor, "No SQL", typed()), http.StatusForbidden, "auth.forbidden")
	delete(give, "groupQueries")
	contains(t, owner.PutJSON(access, give).AssertOK().Body, `"queries":"builder"`)
	refused(t, owner.PutJSON(access, map[string]any{"restricted": true, "userIds": []string{eva.User.ULID}, "userQueries": map[string]string{eva.User.ULID: "all"}}), http.StatusUnprocessableEntity, "validation.failed")
	refused(t, editor.PutJSON(access, give), http.StatusForbidden, "auth.forbidden")

	// The SQL that somebody else wrote in a model may stay, and not change.
	bySQL := func(sql, label string) map[string]any {
		return map[string]any{
			"base": "sql", "sql": sql, "metrics": []any{},
			"fields": []any{map[string]any{"name": "region", "label": label, "column": "region", "type": "string"}},
		}
	}
	model := "/api/v1/datasets/" + ulidOf(t, owner.PostJSON("/api/v1/datasets", map[string]any{
		"name": "By SQL", "dataSourceUlid": source.ULID, "definition": bySQL("SELECT region FROM orders", "Region"),
	}).AssertStatus(http.StatusCreated).Body)
	editor.PatchJSON(model, map[string]any{"definition": bySQL("SELECT region FROM orders", "Place")}).AssertOK()
	refused(t, editor.PatchJSON(model, map[string]any{"definition": bySQL("SELECT 'x' AS region", "Place")}), http.StatusForbidden, "auth.forbidden")
	asked := map[string]any{"query": map[string]any{"dimensions": []any{map[string]string{"field": "region"}}, "metrics": []any{}}}
	editor.PostJSON(model+"/preview", asked).AssertOK()
	asked["definition"] = bySQL("SELECT 'x' AS region", "Place")
	refused(t, editor.PostJSON(model+"/preview", asked), http.StatusForbidden, "auth.forbidden")

	// Bringing back what a card was is asking it again.
	owner.PatchJSON(widgets+"/"+fromSQL, map[string]any{"kind": "model", "datasetUlid": dataset.ULID, "spec": tableOf("region", "revenue")}).AssertOK()
	refused(t, editor.PostJSON(widgets+"/"+fromSQL+"/versions/1/restore", nil), http.StatusForbidden, "auth.forbidden")

	// Administrators are above the grants, and nobody needs one in a connection that is open.
	bob := tests.Join(t, client, "bob@example.com", models.Admin, &ana.Organization)
	give["userIds"], give["userQueries"] = []string{eva.User.ULID, bob.User.ULID}, map[string]string{eva.User.ULID: "none", bob.User.ULID: "none"}
	give["groupIds"] = []string{}
	owner.PutJSON(access, give).AssertOK()
	made(client.WithToken(bob.Token), "By Bob", typed()).AssertStatus(http.StatusCreated)
	refused(t, made(editor, "Closed", built()), http.StatusForbidden, "auth.forbidden")
	give["restricted"] = false
	owner.PutJSON(access, give).AssertOK()
	made(editor, "Open", typed()).AssertStatus(http.StatusCreated)
}

// TestAClosedReportIsOfTheDatabaseThatItWasReadFrom: the card is the same for every customer, and
// the rows that somebody kept are not.
func TestAClosedReportIsOfTheDatabaseThatItWasReadFrom(t *testing.T) {
	c := openTemplate(t, nil)
	shelf := widgets + "/" + c.card + "/closed-reports"
	keep := func(name, as string) string {
		t.Helper()
		client := c.owner
		if as != "" {
			client = client.WithHeader("X-Customer", as)
		}
		made := ulidOf(t, client.PostJSON(widgets+"/"+c.card+"/exports", map[string]any{"format": "csv"}).AssertStatus(http.StatusAccepted).Body)

		return shelf + "/" + ulidOf(t, c.owner.PostJSON(files+"/"+made+"/close", map[string]any{"name": name}).AssertStatus(http.StatusCreated).Body) + "/file"
	}
	house, kilo := keep("Of the house", ""), keep("Of Kilo", c.kilo.ulid)
	c.sees("the report of Kilo", c.owner.Get(kilo), "kilo")
	c.sees("the report of the house", c.owner.Get(house), "house")
	contains(t, c.as(c.eva).Get(shelf).AssertOK().Body, "Of Kilo")
	c.sees("Eva", c.as(c.eva).Get(kilo), "kilo")
	c.silentAbout("the list of Bob", c.as(c.bob).Get(shelf).AssertOK().Body, "kilo")
	refused(t, c.as(c.bob).Get(kilo), http.StatusNotFound, "resource.not_found")
	refused(t, c.as(c.pia).Get(kilo), http.StatusNotFound, "resource.not_found")
}

// TestEveryWayToReadACardAsksTheDatabaseOfTheCustomer is about the ones that do not only draw it: the
// clicks, a page of a report, the sum of a column, and the question to go on in the explorer.
func TestEveryWayToReadACardAsksTheDatabaseOfTheCustomer(t *testing.T) {
	c := openTemplate(t, nil)
	card := rendered(c.card, c.board)
	kilo := c.owner.WithHeader("X-Customer", c.kilo.ulid)
	point := func(name string) string {
		return card + "&points=1&reading=" + url.QueryEscape(going(map[string]any{"at": map[string]any{"@0": name}, "records": "revenue"}))
	}
	c.sees("the records of a point", kilo.Get(point("kilosouth")), "kilo")
	c.silentAbout("a point of the house", kilo.Get(point("housesouth")).Body, "housesouth")
	dash := "?dash=" + strings.TrimPrefix(c.board, dashboards+"/")
	c.silentAbout("the sum", kilo.Get(widgets+"/"+c.card+"/summary"+dash+"&column=region").AssertOK().Body, "house", "zulu")
	kilo.Get(widgets + "/" + c.card + "/question" + dash).AssertOK()

	spec := tableOf("region", "revenue")
	spec["display"].(map[string]any)["report"] = map[string]any{"cover": map[string]any{"title": "Pages"}}
	c.owner.PatchJSON(widgets+"/"+c.card, map[string]any{"spec": spec}).AssertOK()
	made := ulidOf(t, kilo.PostJSON(widgets+"/"+c.card+"/exports", map[string]any{"format": "html", "locale": "en"}).AssertStatus(http.StatusAccepted).Body)
	c.sees("the pages", c.owner.Get(files+"/"+made+"/file"), "kilo")
}

// TestTheSearchReadsTheDatabaseOfTheCustomer that somebody opened, and has nothing to say of the
// one who has none: that is not an answer that is late.
func TestTheSearchReadsTheDatabaseOfTheCustomer(t *testing.T) {
	c := openTemplate(t, nil)
	source, err := model.Query[models.DataSource]().WhereEq("ulid", c.source).First(c.client.Context())
	if err != nil {
		t.Fatal(err)
	}
	dataset, err := model.Query[models.Dataset]().WhereEq("data_source_id", source.ID).First(c.client.Context())
	if err != nil {
		t.Fatal(err)
	}
	c.owner.PatchJSON("/api/v1/datasets/"+dataset.ULID, map[string]any{"searchField": "region"}).AssertOK()
	const records = "/api/v1/search/records?q=south"
	kilo := c.owner.WithHeader("X-Customer", c.kilo.ulid)

	for range 2 { // the second time, with the answers that were kept
		c.sees("Ana", c.owner.Get(records), "house")
		c.sees("Ana as Kilo", kilo.Get(records), "kilo")
		c.sees("Ana as Zulu", c.owner.WithHeader("X-Customer", c.zulu.ulid).Get(records), "zulu")
	}
	// Models do not exist for the people of a customer, and neither does this search.
	refused(t, c.as(c.pia).Get(records), http.StatusNotFound, "resource.not_found")

	c.assign(map[*customer]*customer{c.zulu: c.zulu}).AssertOK()
	none := kilo.Get(records).AssertOK().Body
	contains(t, none, `"data":[]`)
	contains(t, none, `"whole":true`)
}

// days is a model of a table that each database has with another number: 100 in the one of the house,
// 77 in the one of Kilo and 99 in the one of Zulu.
func (c *template) days() string {
	c.t.Helper()
	source, err := model.Query[models.DataSource]().WhereEq("ulid", c.source).First(c.client.Context())
	if err != nil {
		c.t.Fatal(err)
	}
	for path, amount := range map[string]string{*source.Database: "100", *c.kilo.source.Database: "77", *c.zulu.source.Database: "99"} {
		run(c.t, path, "CREATE TABLE days (day TEXT, amount REAL); INSERT INTO days VALUES ('2027-01-05', "+amount+")")
	}

	return c.made("/api/v1/datasets", map[string]any{"name": "Days", "dataSourceUlid": c.source, "collectionUlid": c.shelf, "definition": map[string]any{
		"primary": "d", "tables": []any{map[string]any{"alias": "d", "name": "days"}},
		"fields": []any{
			map[string]any{"name": "day", "type": "date", "table": "d", "column": "day"}, map[string]any{"name": "amount", "type": "number", "table": "d", "column": "amount"},
		},
		"metrics": []any{map[string]any{"name": "revenue", "agg": "sum", "field": "amount"}},
	}})
}

// TestAGoalIsOfTheRowsThatItWasMadeFor, which are not the ones of the database of a customer.
func TestAGoalIsOfTheRowsThatItWasMadeFor(t *testing.T) {
	c := openTemplate(t, nil)
	dataset := c.days()
	goal := c.made(goals, map[string]any{"name": "Wanted", "dataset": dataset, "metric": "revenue", "field": "day"})
	c.owner.PutJSON(goals+"/"+goal+"/values", amounts("month", "2027-01-01", 310)).AssertOK()
	card := overDays(dataset)
	card["spec"].(map[string]any)["goal"], card["spec"].(map[string]any)["display"] = map[string]any{"set": goal, "unit": "month"}, map[string]any{"type": "gauge"}
	gauge := widgets + "/" + c.made(widgets, card) + "/render"
	contains(t, c.owner.Get(gauge).AssertOK().Body, "310")
	theirs := c.owner.WithHeader("X-Customer", c.kilo.ulid).Get(gauge).AssertOK().Body
	contains(t, theirs, "77")
	c.silentAbout("the card of Kilo", theirs, "310")
}

// TestEachCustomerHasItsOwnGoal, and hears of no other: its people, its team and its links.
func TestEachCustomerHasItsOwnGoal(t *testing.T) {
	c := openTemplate(t, nil)
	dataset := c.days()
	goal := c.made(goals, map[string]any{"name": "Of each one", "dataset": dataset, "metric": "revenue", "field": "day", "by": "@customer"})
	month := func(part string, value float64) map[string]any {
		return map[string]any{"part": part, "unit": "month", "startsOn": "2027-01-01", "value": value}
	}
	values := []any{month("", 7310), month(c.kilo.ulid, 7050), month(c.zulu.ulid, 7088)}
	c.owner.PutJSON(goals+"/"+goal+"/values", map[string]any{"values": values}).AssertOK()
	spec := overDays(dataset)
	spec["collectionUlid"] = c.shelf
	spec["spec"].(map[string]any)["goal"], spec["spec"].(map[string]any)["display"] = map[string]any{"set": goal, "unit": "month"}, map[string]any{"type": "gauge"}
	card := c.made(widgets, spec)
	board := arranged(t, c.client, c.ana, "Goals of all", card)
	c.owner.PatchJSON(board, map[string]any{"collectionUlid": c.shelf, "confirmAccess": true}).AssertOK()
	c.owner.PostJSON(board+"/publish", nil).AssertOK()
	wants := func(who string, answer *webtest.Response, number, others string) {
		t.Helper()
		body := answer.AssertOK().Body
		contains(t, body, number)
		for _, other := range strings.Fields(others) {
			if strings.Contains(body, other) {
				t.Errorf("%s hears of %s: %s", who, other, body)
			}
		}
	}
	wants("Ana", c.owner.Get(rendered(card, board)), "7310", "7050 7088")
	wants("Ana as Kilo", c.owner.WithHeader("X-Customer", c.kilo.ulid).Get(rendered(card, board)), "7050", "7310 7088")
	wants("Pia", c.as(c.pia).Get(rendered(card, board)), "7050", "7310 7088")
	wants("Quin", c.as(c.quin).Get(rendered(card, board)), "7088", "7310 7050")

	eva := c.as(c.eva)
	theirs := eva.Get(goals + "/" + goal).AssertOK().Body
	contains(t, theirs, "7050")
	c.silentAbout("Eva", theirs, "7088", c.zulu.ulid, "zulu")
	refused(t, eva.PutJSON(goals+"/"+goal+"/values", map[string]any{"values": []any{month(c.zulu.ulid, 1)}}), http.StatusUnprocessableEntity, "validation.failed")
	refused(t, c.as(c.pia).Get(goals+"/"+goal), http.StatusNotFound, "resource.not_found")

	for shows, number := range map[bool]string{true: "7050", false: ""} {
		var link struct{ Data struct{ Token string } }
		made := c.owner.PostJSON(board+"/public-link", map[string]any{"customerUlid": c.kilo.ulid, "goals": shows}).Body
		if err := json.Unmarshal([]byte(made), &link, json.MatchCaseInsensitiveNames(true)); err != nil || link.Data.Token == "" {
			t.Fatal(made, err)
		}
		c.client.Travel(61 * time.Second)
		others := "7310 7088"
		if !shows {
			others += " 7050 no_goal"
		}
		wants("a visitor", c.client.Get(public+link.Data.Token+"/widgets/"+card+"/render"), cmp.Or(number, "77"), others)
	}
}
