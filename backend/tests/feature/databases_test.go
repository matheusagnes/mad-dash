package feature_test

import (
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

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
	a.owner.PatchJSON("/api/v1/datasets/"+dataset.ULID, map[string]any{"collectionUlid": c.shelf}).AssertOK()
	c.card = a.made(widgets, map[string]any{
		"name": "Everybody's card", "kind": "model", "datasetUlid": dataset.ULID, "collectionUlid": c.shelf, "spec": tableOf("region", "revenue"),
	})
	c.board = arranged(t, a.client, a.ana, "Everybody's board", c.card)
	a.owner.PatchJSON(c.board, map[string]any{"collectionUlid": c.shelf, "filters": []any{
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
	refused(t, c.as(c.eva).PostJSON(c.board+"/embed-token", map[string]any{"customerUlid": c.zulu.ulid}), http.StatusForbidden, "auth.forbidden")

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
	c.owner.PatchJSON(c.board, map[string]any{"collectionUlid": c.kilo.collection}).AssertOK()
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
	}), http.StatusForbidden, "auth.forbidden")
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
