package connectors_test

import (
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"app/models"
)

const links = base + "/links"

type madeLink struct {
	ULID string `json:"ulid"`
	URL  string `json:"url"`
}

// invite makes a link and gives where the page of its visitor talks to.
func (a *agency) invite(more map[string]any) (madeLink, string) {
	a.t.Helper()
	body := map[string]any{"name": "Bakery of Rui", "externalId": "client-7", "connectors": []string{"fake_ads"}}
	maps.Copy(body, more)
	made := data[madeLink](a.t, a.as(a.ana).PostJSON(links, body).AssertStatus(http.StatusCreated))
	_, token, found := strings.Cut(made.URL, "/connect-account/")
	if !found || len(token) < 40 {
		a.t.Fatal(made.URL)
	}

	return made, "/api/public/v1/connect/" + token
}

func (a *agency) visitor() *laraveltest.Client {
	a.client.Travel(7 * time.Second)

	return a.client
}

// enter goes to the service and comes back, all with a link.
func (a *agency) enter(at string) string {
	a.t.Helper()

	return data[models.ConnectorConnectionSummary](a.t, a.back(at, a.leave(at)).AssertOK()).ULID
}

func (a *agency) leave(at string) (state string) {
	a.t.Helper()
	address, err := url.Parse(data[struct {
		URL string `json:"url"`
	}](a.t, a.visitor().PostJSON(at+"/logins", map[string]any{"connector": "fake_ads"}).AssertOK()).URL)
	if err != nil {
		a.t.Fatal(err)
	}

	return address.Query().Get("state")
}

func (a *agency) back(at, state string) *webtest.Response {
	return a.visitor().PostJSON(at+"/logins/finish", map[string]any{"state": state, "code": "good"})
}

func TestSomebodyConnectsTheirAccountWithALink(t *testing.T) {
	a := open(t, nil)
	a.register(a.ana)
	_, at := a.invite(map[string]any{"returnUrl": "https://crm.example/clients/7"})
	shown := a.visitor().Get(at).AssertOK().Body
	for _, want := range []string{`"name":"Bakery of Rui"`, `"name":"fake_ads"`, `"connected":[]`, `"returnUrl":"https://crm.example/clients/7"`} {
		if !strings.Contains(shown, want) {
			t.Errorf("%s is not in %s", want, shown)
		}
	}

	connection := a.enter(at)
	if body := a.visitor().Get(at + "/connections/" + connection + "/accounts").AssertOK().Body; !strings.Contains(body, `"id":"222"`) {
		t.Error(body)
	}
	choose := func(at, connection string) *webtest.Response {
		return a.visitor().PostJSON(at+"/accounts", map[string]any{"connection": connection, "accounts": []any{map[string]any{"reference": "222"}}})
	}
	if body := choose(at, connection).AssertOK().Body; !strings.Contains(body, `"connected":[{"connector":"fake_ads","name":"Bakery"}]`) {
		t.Error(body)
	}
	theirs := func() []models.ConnectorAccountSummary {
		t.Helper()

		return data[[]models.ConnectorAccountSummary](t, a.as(a.ana).Get(accounts+"?externalId=client-7").AssertOK())
	}
	first := theirs()
	if len(first) != 1 || first[0].Reference != "222" || *first[0].ExternalID != "client-7" {
		t.Fatalf("%+v", first)
	}
	// The data source is for administrators until somebody opens it.
	a.as(a.eva).Get(accounts + "/" + first[0].ULID).AssertNotFound()
	if others := data[[]models.ConnectorAccountSummary](t, a.as(a.ana).Get(accounts+"?externalId=client-8").AssertOK()); len(others) != 0 {
		t.Errorf("%+v", others)
	}

	// Connecting again mends the account, and does not make another one.
	_, second := a.invite(nil)
	choose(second, a.enter(second)).AssertOK()
	again := theirs()
	if len(again) != 1 || again[0].ULID != first[0].ULID || *again[0].Connection.ULID == *first[0].Connection.ULID {
		t.Errorf("%+v", again)
	}
}

func TestALinkOnlyOpensWhatIsItsOwn(t *testing.T) {
	a := open(t, nil)
	a.register(a.ana)
	_, one := a.invite(nil)
	made, other := a.invite(map[string]any{"externalId": "client-8"})
	hers := a.connect(a.ana)

	// Neither the connections of the studio nor the ones of another link.
	connection := a.enter(one)
	for _, ulid := range []string{hers.ULID, connection} {
		a.visitor().Get(other + "/connections/" + ulid + "/accounts").AssertNotFound()
		a.visitor().PostJSON(other+"/accounts", map[string]any{"connection": ulid, "accounts": []any{map[string]any{"reference": "111"}}}).AssertNotFound()
	}
	// A sign-in ends where it began.
	refused(t, a.back(other, a.leave(one)), http.StatusUnprocessableEntity, "connector.login_expired")
	refused(t, a.finish(a.ana, a.leave(one)), http.StatusUnprocessableEntity, "connector.login_expired")
	refused(t, a.back(one, a.begin(a.ana, nil)), http.StatusUnprocessableEntity, "connector.login_expired")
	refused(t, a.visitor().PostJSON(one+"/logins", map[string]any{"connector": "hotmart"}), http.StatusUnprocessableEntity, "connector.unknown")
	refused(t, a.visitor().PostJSON(one+"/accounts", map[string]any{"connection": connection, "accounts": []any{map[string]any{"reference": "999"}}}),
		http.StatusUnprocessableEntity, "connector.missing")

	over := func(at string) {
		t.Helper()
		refused(t, a.visitor().Get(at), http.StatusNotFound, "connector.link_over")
	}
	over("/api/public/v1/connect/nothing")
	a.as(a.bia).Delete(links + "/" + made.ULID).AssertNotFound()
	a.as(a.ana).Delete(links + "/" + made.ULID).AssertNoContent()
	over(other)
	a.client.Travel(25 * time.Hour)
	over(one)
}

func (a *agency) choose(at, connection string, references ...string) *webtest.Response {
	var all []any
	for _, reference := range references {
		all = append(all, map[string]any{"reference": reference})
	}

	return a.visitor().PostJSON(at+"/accounts", map[string]any{"connection": connection, "accounts": all})
}

func (a *agency) connected() (ulids []string) {
	a.t.Helper()
	for _, one := range data[[]models.ConnectorConnectionSummary](a.t, a.as(a.ana).Get(connections).AssertOK()) {
		ulids = append(ulids, one.ULID)
	}
	slices.Sort(ulids)

	return ulids
}

func (a *agency) withdrawn() int {
	count := 0
	a.service.set(func() { count = len(a.service.revoked) })

	return count
}

func TestACredentialThatNobodyUsesIsNotKept(t *testing.T) {
	a := open(t, nil)
	a.register(a.ana)
	hers := a.connect(a.ana).ULID // of the studio, and without accounts too
	closed, one := a.invite(nil)
	enter := func(at, who string) string {
		a.service.set(func() { a.service.who = who })

		return a.enter(at)
	}
	used := enter(one, "rui")
	enter(one, "leo")
	a.choose(one, used, "222").AssertOK()
	_, other := a.invite(map[string]any{"externalId": "client-8"})
	enter(other, "gil")
	if got := a.connected(); len(got) != 4 {
		t.Fatal(got)
	}

	before := a.withdrawn()
	a.as(a.ana).Delete(links + "/" + closed.ULID).AssertNoContent()
	if got := a.connected(); len(got) != 3 || !slices.Contains(got, used) || a.withdrawn() == before {
		t.Errorf("closing a link left %v, and the service was told %d times", got, a.withdrawn()-before)
	}
	a.as(a.ana).Delete(links + "/" + closed.ULID).AssertNotFound()
	if trail := a.as(a.ana).Get("/api/v1/organizations/current/audit?action=key_revoked").AssertOK().Body; !strings.Contains(trail, "Bakery of Rui") {
		t.Error(trail)
	}

	// The other one still works, and is over a day later.
	run(t, a.client, "mad-dash:prune-readings")
	if got := a.connected(); len(got) != 3 {
		t.Error(got)
	}
	a.client.Travel(25 * time.Hour)
	before = a.withdrawn()
	run(t, a.client, "mad-dash:prune-readings")
	want := []string{hers, used}
	slices.Sort(want)
	if got := a.connected(); !slices.Equal(got, want) || a.withdrawn() == before {
		t.Errorf("%v, and not %v", got, want)
	}

	// Connecting again leaves the first credential without an account.
	_, again := a.invite(nil)
	mended := enter(again, "rui")
	before = a.withdrawn()
	a.choose(again, mended, "222").AssertOK()
	run(t, a.client, "mad-dash:prune-readings")
	// The service would take back what the new one has too.
	if got := a.connected(); slices.Contains(got, used) || !slices.Contains(got, mended) || a.withdrawn() != before {
		t.Errorf("%v, and the service was told %d times", got, a.withdrawn()-before)
	}
}

func TestAccountsAreConnectedTogetherOrNotAtAll(t *testing.T) {
	a := open(t, nil)
	a.register(a.ana)
	_, one := a.invite(nil)
	first := a.enter(one)
	a.choose(one, first, "222").AssertOK()
	second := a.enter(one)
	refused(t, a.choose(one, second, "222", "111", "111"), http.StatusConflict, "connector.duplicate")
	theirs := data[[]models.ConnectorAccountSummary](t, a.as(a.ana).Get(accounts+"?externalId=client-7").AssertOK())
	if len(theirs) != 1 || *theirs[0].Connection.ULID != first {
		t.Errorf("%+v", theirs)
	}
}

func TestOnlyAdministratorsAndTheirKeysMakeLinks(t *testing.T) {
	a := open(t, nil)
	a.register(a.ana)
	body := map[string]any{"name": "Rui", "externalId": "7", "connectors": []string{"fake_ads"}}
	for _, person := range []string{a.eva.Token, a.leo.Token} {
		a.client.WithToken(person).PostJSON(links, body).AssertForbidden()
		a.client.WithToken(person).Get(links).AssertForbidden()
	}
	for field, wrong := range map[string]any{"connectors": []string{"rest"}, "returnUrl": "http://crm.example", "hours": 2, "expiresInHours": 1000, "externalId": ""} {
		sent := maps.Clone(body)
		sent[field] = wrong
		a.as(a.ana).PostJSON(links, sent).AssertStatus(http.StatusUnprocessableEntity)
	}
	sends := maps.Clone(body)
	sends["connectors"] = []string{"bigquery"} // it has nothing to read
	a.as(a.ana).PostJSON(links, sends).AssertStatus(http.StatusUnprocessableEntity)

	const keys = "/api/v1/organizations/current/api-keys"
	key := func(more map[string]any) (address, secret string) {
		t.Helper()
		sent := map[string]any{"name": "CRM", "role": "admin"}
		maps.Copy(sent, more)
		made := data[struct {
			ID  int64  `json:"id"`
			Key string `json:"key"`
		}](t, a.as(a.ana).PostJSON(keys, sent).AssertStatus(http.StatusCreated))

		return keys + "/" + strconv.FormatInt(made.ID, 10), made.Key
	}
	_, reads := key(map[string]any{"scopes": []string{"sources:read"}})
	a.client.WithToken(reads).PostJSON(links, body).AssertForbidden()
	address, secret := key(map[string]any{"scopes": []string{"sources:write"}})
	made := data[madeLink](t, a.client.WithToken(secret).PostJSON(links, body).AssertStatus(http.StatusCreated))
	at := "/api/public/v1/connect" + made.URL[strings.LastIndex(made.URL, "/"):]
	a.visitor().Get(at).AssertOK()
	// The link has the access of the key, and ends with it.
	a.as(a.ana).Delete(address).AssertNoContent()
	refused(t, a.visitor().Get(at), http.StatusNotFound, "connector.link_over")
}

type page struct {
	Data struct {
		Columns []struct{ Name, Type string } `json:"columns"`
		Rows    [][]any                       `json:"rows"`
	} `json:"data"`
	Meta struct {
		Next     *string `json:"next"`
		SyncedAt *string `json:"syncedAt"`
	} `json:"meta"`
}

func TestTheRowsOfAnAccountAreGivenInParts(t *testing.T) {
	a := open(t, nil)
	a.register(a.ana)
	added := a.add(a.ana, a.connect(a.ana).ULID, map[string]any{"accounts": []any{map[string]any{"reference": "111"}, map[string]any{"reference": "222"}}})
	rows := accounts + "/" + added[1].ULID + "/tables/days/rows"
	read := func(query string) page {
		t.Helper()

		return whole[page](t, a.as(a.ana).Get(rows+query).AssertOK())
	}
	if whole := read(""); len(whole.Data.Rows) != 6 || whole.Meta.SyncedAt == nil || whole.Meta.Next != nil {
		t.Errorf("%+v", whole)
	}

	seen, after, parts := map[string]bool{}, "", 0
	for {
		part := read("?limit=2&after=" + after)
		names := ""
		for _, column := range part.Data.Columns {
			names += column.Name + " "
		}
		if !strings.HasPrefix(names, "account_id account_name date campaign spend clicks ") || strings.Contains(names, "email") || strings.Contains(names, "_row") {
			t.Error(names)
		}
		for _, row := range part.Data.Rows {
			if row[0] != "222" { // the other account is in the same table
				t.Errorf("%v", row)
			}
			seen[row[2].(string)] = true
		}
		if parts++; part.Meta.Next == nil || parts > 9 {
			break
		}
		after = *part.Meta.Next
	}
	if len(seen) != 6 || parts != 3 {
		t.Errorf("%v in %d parts", seen, parts)
	}
	if some := read("?from=2026-01-07&to=2026-01-08"); len(some.Data.Rows) != 2 {
		t.Errorf("%+v", some)
	}
	for _, wrong := range []string{"?from=yesterday", "?limit=9999", "?after=x"} {
		a.as(a.ana).Get(rows + wrong).AssertStatus(http.StatusUnprocessableEntity)
	}
	a.as(a.ana).Get(accounts + "/" + added[1].ULID + "/tables/orders/rows?from=2026-01-01").AssertStatus(http.StatusUnprocessableEntity)
	a.as(a.ana).Get(accounts + "/" + added[1].ULID + "/tables/secrets/rows").AssertNotFound()
	a.as(a.bia).Get(rows).AssertNotFound()
	a.client.Get(rows).AssertUnauthorized()
}
