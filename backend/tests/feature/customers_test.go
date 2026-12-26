package feature_test

import (
	"database/sql"
	"encoding/json/v2"
	stdmaps "maps"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/auth/social"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mailtest"
	"go.laravel.com/model"
	"go.laravel.com/queuetest"
	"go.laravel.com/webtest"

	"app/access"
	whose "app/customers"
	"app/exports"
	"app/ldap/ldaptest"
	"app/mails"
	"app/models"
	"app/permissions"
	"app/tenant"
	"app/tests"
	"app/webhooks"
)

const clients = "/api/v1/customers"

// client is a customer with everything of its own. Each name has its word, which nothing of
// anybody else has.
type customer struct {
	ulid, word                      string
	source                          models.DataSource
	collection, dataset, card, name string
	board                           string // URL
	link, token                     string
}

// clientele is an organization with two customers. Eva works for Kilo and Bob for Zulu, Pia is of
// Kilo, Quin of Zulu and Ruth of both. Carl works for the organization and for no customer.
type clientele struct {
	t                   *testing.T
	client              *laraveltest.Client
	hook                *receiver
	mails               *mailtest.Fake
	ana, eva, bob, carl tests.Person
	pia, quin, ruth     tests.Person
	kilo, zulu          *customer
	inside              string // a dashboard of the organization itself, by its URL
	owner               *laraveltest.Client
}

func (a *clientele) as(person tests.Person) *laraveltest.Client {
	return a.client.WithToken(person.Token)
}

func openClientele(t *testing.T, more map[string]string) *clientele {
	t.Helper()
	settings := map[string]string{"MD_SQLITE_ROOT": filepath.Dir(t.TempDir()), "MD_AUTH_PER_MINUTE": "100", "MD_NOTIFY_BACKOFF_MS": "1", "MD_NOTIFY_ATTEMPTS": "1", "MD_STUDIO_URL": "https://bi.example.com"}
	for name, value := range more {
		settings[name] = value
	}
	a := &clientele{t: t, client: tests.New(t, settings), hook: receive(t)}
	a.mails = mailtest.New(a.client)
	a.client.TravelTo(time.Date(2027, 1, 13, 10, 30, 0, 0, time.UTC))
	a.ana = tests.Join(t, a.client, "ana@staff.example.com", models.Owner, nil)
	a.owner = a.as(a.ana)
	a.eva = tests.Join(t, a.client, "eva@staff.example.com", models.Editor, &a.ana.Organization)
	a.bob = tests.Join(t, a.client, "bob@staff.example.com", models.Editor, &a.ana.Organization)
	a.carl = tests.Join(t, a.client, "carl@staff.example.com", models.Editor, &a.ana.Organization)
	a.kilo, a.zulu = a.customer("kilo", a.eva), a.customer("zulu", a.bob)
	a.pia, a.quin = a.person("pia@one.example.com", a.kilo), a.person("quin@two.example.com", a.zulu)
	a.ruth = a.person("ruth@both.example.com", a.kilo, a.zulu)
	a.inside = arranged(t, a.client, a.ana, "Housekeeping")
	a.owner.PostJSON(a.inside+"/publish", nil).AssertOK()
	if t.Failed() {
		t.FailNow()
	}

	return a
}

func (a *clientele) made(address string, body any) string {
	a.t.Helper()

	return ulidOf(a.t, a.owner.PostJSON(address, body).AssertStatus(http.StatusCreated).Body)
}

func (a *clientele) customer(word string, team ...tests.Person) *customer {
	a.t.Helper()
	c := &customer{word: word, name: strings.ToUpper(word)}
	c.ulid = a.made(clients, map[string]any{"name": c.name})
	ids := []string{}
	for _, person := range team {
		ids = append(ids, person.User.ULID)
	}
	a.owner.PutJSON(clients+"/"+c.ulid+"/team", map[string]any{"userIds": ids}).AssertOK()
	c.source = connect(a.t, a.client, a.ana, func(s *models.DataSource) { s.Name = word + " base" })
	run(a.t, *c.source.Database, "UPDATE orders SET region = '"+word+"' || region")
	a.owner.PatchJSON("/api/v1/datasources/"+c.source.ULID, map[string]any{"customerUlid": c.ulid}).AssertOK()
	c.collection = a.made("/api/v1/collections", map[string]any{"name": word + " shelf", "customerUlid": c.ulid})
	_, dataset := modeled(a.t, a.client, a.ana, c.source, sales())
	c.dataset = dataset.ULID
	a.owner.PatchJSON("/api/v1/datasets/"+c.dataset, map[string]any{"name": word + " sales", "collectionUlid": c.collection, "confirmAccess": true}).AssertOK()
	c.card = a.made(widgets, map[string]any{
		"name": word + " card", "kind": "model", "datasetUlid": c.dataset, "collectionUlid": c.collection, "spec": tableOf("region", "revenue"),
	})
	c.board = arranged(a.t, a.client, a.ana, word+" board", c.card)
	a.owner.PatchJSON(c.board, map[string]any{"collectionUlid": c.collection, "confirmAccess": true}).AssertOK()
	a.owner.PostJSON(c.board+"/publish", nil).AssertOK()
	var shared struct{ Data struct{ Token string } }
	body := a.owner.PostJSON(c.board+"/public-link", nil).AssertStatus(http.StatusCreated).Body
	if err := json.Unmarshal([]byte(body), &shared, json.MatchCaseInsensitiveNames(true)); err != nil {
		a.t.Fatal(err)
	}
	c.link = shared.Data.Token
	c.token, _ = issued(a.t, a.client, a.ana, strings.TrimPrefix(c.board, dashboards+"/"), nil)

	return c
}

// person comes in by the invitations of customers.
func (a *clientele) person(email string, of ...*customer) tests.Person {
	a.t.Helper()
	person := tests.Person{Organization: a.ana.Organization}
	for i, c := range of {
		if i > 0 { // already of another one, so there is nothing to accept
			a.owner.PostJSON(clients+"/"+c.ulid+"/people", map[string]any{"email": email}).AssertStatus(http.StatusNoContent)

			continue
		}
		a.owner.PostJSON(clients+"/"+c.ulid+"/people", map[string]any{"email": email}).AssertStatus(http.StatusCreated)
		link := ""
		for _, sent := range a.mails.Queued[mails.OrganizationInvitation]() {
			if !sent.HasTo(email) {
				continue
			}
			link = sent.Mailable.AcceptURL
			if said := sent.Subject + sent.HTML + sent.Text; strings.Contains(said, a.ana.Organization.Name) || !strings.Contains(said, c.name) {
				a.t.Errorf("the invitation says %s", said)
			}
		}
		_, token, _ := strings.Cut(link, "/invitations/")
		contains(a.t, a.client.Get("/api/v1/invitations/"+token).AssertOK().Body, `"organizationName":"`+c.name+`"`)
		body := a.client.PostJSON("/api/v1/invitations/"+token+"/accept", map[string]any{"name": "Reader " + email[:3], "password": "secret-password"}).
			AssertStatus(http.StatusCreated).Body
		if strings.Contains(body, a.ana.Organization.Name) || strings.Contains(body, a.ana.Organization.Slug) {
			a.t.Errorf("whoever comes in hears of the organization: %s", body)
		}
		var joined struct{ Data struct{ Token string } }
		if err := json.Unmarshal([]byte(body), &joined, json.MatchCaseInsensitiveNames(true)); err != nil {
			a.t.Fatal(err)
		}
		person.Token = joined.Data.Token
	}
	user, err := model.Query[models.User]().WhereEq("email", email).First(a.client.Context())
	if err != nil {
		a.t.Fatal(err)
	}
	person.User = user
	if person.Membership, err = tenant.Unscoped[models.Membership]("a test").WhereEq("user_id", user.ID).First(a.client.Context()); err != nil {
		a.t.Fatal(err)
	}

	return person
}

// silentAbout fails when a text has what somebody may not know.
func (a *clientele) silentAbout(where, body string, words ...string) {
	a.t.Helper()
	body = strings.ToLower(body)
	for _, word := range words {
		if at := strings.Index(body, strings.ToLower(word)); at >= 0 {
			a.t.Errorf("%s gives %q: …%s…", where, word, body[max(0, at-160):min(len(body), at+80)])
		}
	}
}

// ofTheHouse is what the people of a customer never hear.
func (a *clientele) ofTheHouse() []string {
	return []string{
		a.ana.Organization.Name, "staff.example.com", "housekeeping", " base", // the names of the connections
		`"slug":"` + a.ana.Organization.Slug,
	}
}

// addresses are every address of the studio to read, with the things of a customer in it.
func (a *clientele) addresses(c *customer) []string {
	fill := strings.NewReplacer(
		"/dashboards/{ulid}", strings.TrimPrefix(c.board, "/api/v1"), "/dashboards/{dashboard}", strings.TrimPrefix(c.board, "/api/v1"),
		"/widgets/{ulid}", "/widgets/"+c.card, "/widgets/{widget}", "/widgets/"+c.card, "/collections/{ulid}", "/collections/"+c.collection,
		"/datasets/{ulid}", "/datasets/"+c.dataset, "/datasources/{ulid}", "/datasources/"+c.source.ULID, "/customers/{ulid}", "/customers/"+c.ulid,
		"{type}/{ulid}", "dashboard/"+strings.TrimPrefix(c.board, dashboards+"/"), "{version}", "1", "{key}", "none",
	)
	board := strings.TrimPrefix(c.board, dashboards+"/")
	var found []string
	for _, route := range tests.Routes(a.t) {
		if !strings.HasPrefix(route.URI, "/api/v1/") || !slices.Contains(route.Methods, http.MethodGet) || strings.Contains(route.URI, "/auth/") {
			continue
		}
		address := regexp.MustCompile(`\{[^}]+\}`).ReplaceAllString(fill.Replace(route.URI), "01hzzzzzzzzzzzzzzzzzzzzzzz")
		found = append(found, address)
		switch route.URI {
		case "/api/v1/widgets/{ulid}/render":
			found = append(found, address+"?dash="+board, address+"?dash="+board+"&mode=draft")
		case "/api/v1/widgets/{ulid}/summary":
			found = append(found, address+"?dash="+board+"&column=region")
		case "/api/v1/search":
			found = append(found, address+"?q="+c.word, address+"?q=staff", address+"?q=housekeeping")
		case "/api/v1/lineage/graph", "/api/v1/lineage/impact":
			found = append(found, address+"?node=dataset:"+c.dataset, address+"?node=datasource:"+c.source.ULID)
		case "/api/v1/dashboards", "/api/v1/widgets", "/api/v1/datasets":
			found = append(found, address+"?collection="+c.collection, address+"?search="+c.word)
		case "/api/v1/browse/tables":
			found = append(found, address+"?datasource="+c.source.ULID)
		case "/api/v1/governance/home", "/api/v1/governance/pins":
			found = append(found, address+"?collection="+c.collection)
		}
	}

	return found
}

// TestNobodyHearsOfAnotherCustomer asks for everything that can be read, by whoever has nothing to
// do with a customer, with its own ULIDs in the address.
func TestNobodyHearsOfAnotherCustomer(t *testing.T) {
	a := openClientele(t, nil)
	// Something of the customer in every list that there is.
	ruth := a.as(a.ruth)
	for _, c := range []*customer{a.kilo, a.zulu} {
		board := strings.TrimPrefix(c.board, dashboards+"/")
		a.owner.PutJSON("/api/v1/governance/pins/dashboard/"+board, map[string]any{}).AssertOK()
		a.owner.PutJSON("/api/v1/governance/verifications/dashboard/"+board, map[string]any{"note": c.word + " was read by ana@staff.example.com"}).AssertOK()
		a.owner.PostJSON(widgets+"/"+c.card+"/exports", map[string]any{"format": "csv"}).AssertStatus(http.StatusAccepted)
		ruth.Get(c.board).AssertOK()
	}
	heard := map[string]bool{}
	for _, address := range a.addresses(a.zulu) {
		a.client.Travel(61 * time.Second)
		if strings.Contains(strings.ToLower(a.owner.Get(address).Body), "zulu") {
			heard[strings.SplitN(address, "?", 2)[0]] = true
		}
		for _, person := range []tests.Person{a.eva, a.carl} {
			a.silentAbout(address+" of "+person.User.Name, a.as(person).Get(address).Body, "zulu", a.zulu.ulid, a.zulu.source.ULID, "quin@")
		}
		answer := a.as(a.pia).Get(address)
		a.silentAbout(address+" of a person of the other customer", answer.Body, append(a.ofTheHouse(), "zulu", "quin@", a.zulu.ulid)...)
	}
	if len(heard) < 15 {
		t.Errorf("Ana hears of the customer only in %v, so the test proves little", heard)
	}

	// What is theirs opens, also without a word about the house.
	for _, address := range a.addresses(a.kilo) {
		a.client.Travel(61 * time.Second)
		answer := a.as(a.pia).Get(address)
		if answer.Status >= http.StatusInternalServerError {
			t.Errorf("%s breaks: %s", address, answer.Body)
		}
		a.silentAbout(address+" of a person of the customer", answer.Body, append(a.ofTheHouse(), "zulu", "was read by")...)
	}
	pia := a.as(a.pia)
	contains(t, pia.Get(dashboards).AssertOK().Body, `"kilo board"`)
	contains(t, pia.Get(a.kilo.board).AssertOK().Body, `"kilo shelf"`)
	contains(t, pia.Get(rendered(a.kilo.card, a.kilo.board)).AssertOK().Body, "kilosouth")
	contains(t, a.as(a.eva).Get(rendered(a.kilo.card, a.kilo.board)).AssertOK().Body, "kilosouth")
	a.as(a.eva).PatchJSON(a.kilo.board, map[string]any{"description": "By the team"}).AssertOK()
	for _, one := range []*customer{a.kilo, a.zulu} {
		ruth.Get(one.board).AssertOK()
		contains(t, ruth.Get(rendered(one.card, one.board)).AssertOK().Body, one.word+"south")
	}
}

// TestWhoseItIsIsToldToTheTeamOnly: Carl was given one collection of Zulu, and hears of no customer.
// What the team sees on a dashboard of a customer may be sent to them.
func TestAGoalOnTheDashboardOfACustomerIsOfThatCustomer(t *testing.T) {
	a := openClientele(t, nil)
	total := func(dataset string, more map[string]any) string {
		body := map[string]any{"name": "Total", "kind": "model", "datasetUlid": dataset, "spec": map[string]any{
			"query": map[string]any{"metrics": []string{"revenue"}}, "display": map[string]any{"type": "kpis"},
		}}
		stdmaps.Copy(body, more)

		return a.made(widgets, body)
	}
	drawn := func(card string) string {
		spec := tableOf("region", "revenue")
		spec["display"].(map[string]any)["style"] = map[string]any{"goals": []any{map[string]any{"card": card, "label": "Wanted"}}}
		a.owner.PatchJSON(widgets+"/"+a.kilo.card, map[string]any{"spec": spec}).AssertOK()

		return a.owner.Get(plain(a.kilo.card) + "?mode=draft&dash=" + strings.TrimPrefix(a.kilo.board, dashboards+"/")).AssertOK().Body
	}
	contains(t, drawn(total(a.kilo.dataset, map[string]any{"collectionUlid": a.kilo.collection})), "% Wanted")
	lacks(t, drawn(total(a.zulu.dataset, map[string]any{"collectionUlid": a.zulu.collection})), "% Wanted")
	lacks(t, drawn(total(a.zulu.dataset, nil)), "% Wanted")
}

func TestWhoseItIsIsToldToTheTeamOnly(t *testing.T) {
	a := openClientele(t, nil)
	a.owner.PutJSON("/api/v1/collections/"+a.zulu.collection+"/access", map[string]any{"restricted": true, "userIds": []string{a.carl.User.ULID}}).AssertOK()
	for _, address := range []string{"/api/v1/collections", a.zulu.board, dashboards, "/api/v1/datasources"} {
		carl := a.as(a.carl).Get(address).AssertOK().Body
		a.silentAbout(address+" of Carl", carl, a.zulu.ulid, `"zulu"`, a.kilo.ulid)
		if address != dashboards && address != a.zulu.board {
			contains(t, a.as(a.bob).Get(address).AssertOK().Body, `"customer":{"ulid":"`+a.zulu.ulid+`","name":"ZULU"}`)
			a.silentAbout(address+" of Bob", a.as(a.bob).Get(address).Body, a.kilo.ulid)
		}
	}
	contains(t, a.as(a.carl).Get("/api/v1/collections").Body, a.zulu.collection)
}

// TestWhatIsNotThereAndWhatIsOfAnotherAreTheSame: the answer to a real ULID of another customer
// and to an invented one have the same words.
func TestWhatIsNotThereAndWhatIsOfAnotherAreTheSame(t *testing.T) {
	a := openClientele(t, nil)
	const invented = "01hzzzzzzzzzzzzzzzzzzzzzzz"
	pia := a.as(a.pia)
	for _, address := range a.addresses(a.zulu) {
		a.client.Travel(61 * time.Second)
		other := address
		for _, ulid := range []string{strings.TrimPrefix(a.zulu.board, dashboards+"/"), a.zulu.card, a.zulu.collection, a.zulu.dataset, a.zulu.source.ULID, a.zulu.ulid} {
			other = strings.ReplaceAll(other, ulid, invented)
		}
		if other == address {
			continue
		}
		there, not := pia.Get(address), pia.Get(other)
		if there.Status != not.Status || there.Body != not.Body {
			t.Errorf("%s answers %d %s, and one that does not exist %d %s", address, there.Status, there.Body, not.Status, not.Body)
		}
	}
}

// TestARouteIsClosedToCustomersUntilSomebodyOpensIt walks every route of an organization.
func TestARouteIsClosedToCustomersUntilSomebodyOpensIt(t *testing.T) {
	a := openClientele(t, nil)
	names := map[string]string{}
	for _, route := range tests.Routes(t) {
		names[route.URI+" "+strings.Join(route.Methods, " ")] = route.Name
	}
	name := func(uri, method string) string {
		for key, name := range names {
			at, methods, _ := strings.Cut(key, " ")
			if at == uri && slices.Contains(strings.Fields(methods), method) {
				return name
			}
		}

		return ""
	}
	// The ones of the account of a person, or of nobody.
	personal := []string{"v1.auth.", "v1.me.", "v1.health", "v1.ready", "v1.invitations.", "v1.demo.", "v1.operations.organizations", "v1.openapi"}
	open := 0
	eachRoute(t, "/api/v1/", func(route, method, address string) {
		_, uri, _ := strings.Cut(route, " ")
		called := name(uri, method)
		if slices.ContainsFunc(personal, func(prefix string) bool { return strings.HasPrefix(called, prefix) }) {
			return
		}
		if slices.Contains(access.ForCustomers, called) {
			open++

			return
		}
		a.client.Travel(61 * time.Second)
		request, _ := http.NewRequest(method, address, strings.NewReader("{}"))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Accept", "application/json")
		if answer := a.as(a.pia).Do(request); answer.Status != http.StatusNotFound {
			t.Errorf("%s (%s) answers %d to a person of a customer: %.200s", route, called, answer.Status, answer.Body)
		}
	})
	if open != len(access.ForCustomers) {
		t.Errorf("%d of the %d open routes exist", open, len(access.ForCustomers))
	}
}

// TestPeopleOfACustomerOnlyCiteWhatTheySee is the same promise that a link makes.
func TestPeopleOfACustomerOnlyCiteWhatTheySee(t *testing.T) {
	a := openClientele(t, nil)
	pia := a.as(a.pia)
	board := strings.TrimPrefix(a.kilo.board, dashboards+"/")
	if drawn := data[map[string]any](t, pia.Get(rendered(a.kilo.card, a.kilo.board)).AssertOK()); drawn["columns"] != nil {
		t.Errorf("a person of a customer gets every column of the answer: %v", drawn["columns"])
	}
	refused(t, pia.Get(widgets+"/"+a.kilo.card+"/render"), http.StatusNotFound, "resource.not_found")
	refused(t, pia.PostJSON(widgets+"/"+a.kilo.card+"/exports", map[string]any{"format": "csv"}), http.StatusNotFound, "resource.not_found")
	pia.PostJSON(widgets+"/"+a.kilo.card+"/exports", map[string]any{"format": "csv", "dash": board}).AssertStatus(http.StatusAccepted)
	// Without Typst there are no pages, but whoever may not know of a dashboard is not told that.
	if answer := pia.PostJSON(a.kilo.board+"/exports", map[string]any{"locale": "en"}); answer.Status != http.StatusAccepted {
		refused(t, answer, http.StatusUnprocessableEntity, "export.no_pdf")
	}
	refused(t, pia.PostJSON(a.zulu.board+"/exports", map[string]any{"locale": "en"}), http.StatusNotFound, "resource.not_found")
	// Nothing that is being made, neither the draft nor what was never published.
	a.owner.PatchJSON(a.kilo.board, map[string]any{"layout": map[string]any{"tabs": []any{}, "items": []any{}}}).AssertOK()
	contains(t, pia.Get(a.kilo.board+"?mode=draft").AssertOK().Body, a.kilo.card)
	contains(t, pia.Get(a.kilo.board).AssertOK().Body, a.kilo.card)
	making := arranged(t, a.client, a.ana, "kilo idea")
	a.owner.PatchJSON(making, map[string]any{"collectionUlid": a.kilo.collection, "confirmAccess": true}).AssertOK()
	refused(t, pia.Get(making), http.StatusNotFound, "resource.not_found")
	for _, list := range []string{dashboards, "/api/v1/search?q=kilo", "/api/v1/governance/home"} {
		a.silentAbout(list, pia.Get(list).AssertOK().Body, "kilo idea", "kilo sales", "kilo base")
	}
	// They only read, whatever is written down.
	if _, err := db.Table("organization_user").WhereEq("user_id", a.pia.User.ID).Update(a.client.Context(), db.Values{"role": "admin"}); err != nil {
		t.Fatal(err)
	}
	refused(t, pia.PatchJSON(a.kilo.board, map[string]any{"name": "Mine"}), http.StatusNotFound, "resource.not_found")
	a.silentAbout("the list of who was made an administrator by hand", pia.Get(dashboards).AssertOK().Body, "zulu", "housekeeping")
}

func TestAPersonOfTwoCustomersOpensOneAtATime(t *testing.T) {
	a := openClientele(t, nil)
	ruth := a.as(a.ruth)
	me := ruth.Get("/api/v1/auth/me").AssertOK().Body
	for _, want := range []string{`"external":true`, `"KILO"`, `"ZULU"`, a.kilo.ulid, a.zulu.ulid} {
		contains(t, me, want)
	}
	a.silentAbout("who they are", me, a.ofTheHouse()...)
	for _, list := range []string{dashboards, "/api/v1/collections", "/api/v1/search?q=board", "/api/v1/governance/home"} {
		a.silentAbout(list, ruth.WithHeader("X-Customer", a.kilo.ulid).Get(list).AssertOK().Body, "zulu")
	}
	body := ruth.Get(dashboards).AssertOK().Body
	contains(t, body, "kilo board")
	contains(t, body, "zulu board")
	// The one of somebody else narrows nothing, and does not exist.
	refused(t, a.as(a.pia).WithHeader("X-Customer", a.zulu.ulid).Get(dashboards), http.StatusNotFound, "resource.not_found")
}

func TestNobodyIsOfTheTeamAndOfTheCustomer(t *testing.T) {
	a := openClientele(t, nil)
	refused(t, a.owner.PutJSON(clients+"/"+a.zulu.ulid+"/team", map[string]any{"userIds": []string{a.pia.User.ULID}}), http.StatusUnprocessableEntity, "validation.failed")
	refused(t, a.owner.PostJSON(clients+"/"+a.kilo.ulid+"/people", map[string]any{"email": a.carl.User.Email}), http.StatusUnprocessableEntity, "validation.failed")
	refused(t, a.owner.PostJSON(current+"/groups", map[string]any{"name": "Sales", "userIds": []string{a.pia.User.ULID}}), http.StatusUnprocessableEntity, "validation.failed")
	refused(t, a.owner.PatchJSON("/api/v1/organizations/members/"+a.pia.User.ULID, map[string]any{"role": "editor"}), http.StatusUnprocessableEntity, "validation.failed")
	refused(t, a.owner.PutJSON("/api/v1/datasources/"+a.zulu.source.ULID+"/access", map[string]any{
		"restricted": true, "userIds": []string{a.pia.User.ULID},
	}), http.StatusUnprocessableEntity, "validation.failed")

	// What is of a customer is not given to another one, and a grant would not open it.
	invalid(t, a.owner.PutJSON("/api/v1/collections/"+a.zulu.collection+"/access", map[string]any{
		"restricted": true, "groupIds": []string{a.group(a.kilo, "people").ULID}, "confirmShared": true,
	}), "groupIds", "other_customer")
	theirs, err := tenant.Unscoped[models.Collection]("a test").WhereEq("ulid", a.zulu.collection).First(a.client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := model.Create(a.client.Context(), &models.GroupAccessGrant{
		OrganizationID: a.ana.Organization.ID, AccessGroupID: a.group(a.kilo, "people").ID,
		SubjectType: models.CollectionSubject, SubjectID: theirs.ID, Permission: "manage",
	}); err != nil {
		t.Fatal(err)
	}
	a.silentAbout("the list", a.as(a.pia).Get(dashboards).AssertOK().Body, "zulu")
	refused(t, a.as(a.pia).Get(a.zulu.board), http.StatusNotFound, "resource.not_found")
	// And nothing of a customer is ever open to everybody.
	refused(t, a.owner.PutJSON("/api/v1/collections/"+a.kilo.collection+"/access", map[string]any{"restricted": false}), http.StatusUnprocessableEntity, "validation.failed")
	// The groups of the customers change with them, and not in the page of the groups.
	a.silentAbout("the groups", a.owner.Get(current+"/groups").AssertOK().Body, "kilo", "zulu")
	refused(t, a.owner.Delete(current+"/groups/"+a.group(a.kilo, "team").ULID), http.StatusNotFound, "resource.not_found")
}

func TestOnlyAdministratorsChangeCustomers(t *testing.T) {
	a := openClientele(t, nil)
	eva, address := a.as(a.eva), clients+"/"+a.kilo.ulid
	contains(t, eva.Get(address).AssertOK().Body, `"kilo shelf"`)
	contains(t, eva.Get(clients).AssertOK().Body, "KILO")
	a.silentAbout("the list of who works for the other", eva.Get(clients).Body, "zulu")
	contains(t, a.as(a.carl).Get(clients).AssertOK().Body, `{"data":[]}`)
	refused(t, eva.Get(clients+"/"+a.zulu.ulid), http.StatusNotFound, "resource.not_found")
	const code = "auth.forbidden"
	refused(t, eva.PostJSON(clients, map[string]any{"name": "Mine"}), http.StatusForbidden, code)
	refused(t, eva.PatchJSON(address, map[string]any{"name": "Mine"}), http.StatusForbidden, code)
	refused(t, eva.Delete(address), http.StatusForbidden, code)
	for _, part := range []string{"/archive", "/reopen", "/resume", "/people"} {
		refused(t, eva.PostJSON(address+part, map[string]any{}), http.StatusForbidden, code)
	}
	refused(t, eva.PutJSON(address+"/team", map[string]any{"userIds": []string{}}), http.StatusForbidden, code)
	refused(t, eva.Delete(address+"/people/"+a.pia.User.ULID), http.StatusForbidden, code)
	// They may make something for their customer, and not give it to another nor to everybody.
	refused(t, eva.PatchJSON("/api/v1/collections/"+a.kilo.collection, map[string]any{"customerUlid": nil}), http.StatusForbidden, code)
	refused(t, eva.PostJSON("/api/v1/collections", map[string]any{"name": "New", "customerUlid": a.zulu.ulid}), http.StatusUnprocessableEntity, "validation.failed")
	eva.PostJSON("/api/v1/collections", map[string]any{"name": "New", "customerUlid": a.kilo.ulid}).AssertStatus(http.StatusCreated)

	// Another organization knows nothing of them.
	eve := tests.Join(t, a.client, "eve@elsewhere.example.com", models.Owner, nil)
	other := a.as(eve)
	contains(t, other.Get(clients).AssertOK().Body, `{"data":[]}`)
	refused(t, other.Get(address), http.StatusNotFound, "resource.not_found")
	refused(t, other.PatchJSON(address, map[string]any{"name": "Taken"}), http.StatusNotFound, "resource.not_found")
	refused(t, other.PostJSON(address+"/archive", nil), http.StatusNotFound, "resource.not_found")
	refused(t, other.PostJSON(address+"/people", map[string]any{"email": "x@example.com"}), http.StatusNotFound, "resource.not_found")
	refused(t, other.PostJSON("/api/v1/collections", map[string]any{"name": "New", "customerUlid": a.kilo.ulid}), http.StatusUnprocessableEntity, "validation.failed")

	// Who left sees nothing more, and one that still has something is not deleted.
	a.owner.Delete(address + "/people/" + a.pia.User.ULID).AssertStatus(http.StatusNoContent)
	refused(t, a.as(a.pia).Get(dashboards), http.StatusNotFound, "resource.not_found")
	a.owner.Delete(clients + "/" + a.zulu.ulid + "/people/" + a.ruth.User.ULID).AssertStatus(http.StatusNoContent)
	a.silentAbout("the list of who left one of the two", a.as(a.ruth).Get(dashboards).AssertOK().Body, "zulu")
	refused(t, a.owner.Delete(address), http.StatusConflict, "customer.not_empty")
	empty := a.made(clients, map[string]any{"name": "Empty"})
	a.owner.Delete(clients + "/" + empty).AssertStatus(http.StatusNoContent)
}

func TestWhatIsArchivedClosesAtOnce(t *testing.T) {
	a := openClientele(t, nil)
	eva, pia, address := a.as(a.eva), a.as(a.pia), clients+"/"+a.kilo.ulid
	eva.PostJSON(a.kilo.board+"/subscriptions", map[string]any{"scheduleKind": "daily", "hour": 11, "recipients": []string{"board@example.com"}}).AssertStatus(http.StatusCreated)
	eva.PostJSON(widgets+"/"+a.kilo.card+"/alerts", map[string]any{
		"metricPath": "revenue", "operator": "gt", "threshold": 1, "aggregation": "sum", "recipients": []string{"ops@example.com"},
	}).AssertStatus(http.StatusCreated)
	a.owner.PostJSON(a.kilo.board+"/subscriptions", map[string]any{"scheduleKind": "daily", "hour": 11, "recipients": []string{"boss@example.com"}}).AssertStatus(http.StatusCreated)
	queued := queuetest.New(a.client, queuetest.Only(exports.Write{}))
	pia.PostJSON(widgets+"/"+a.kilo.card+"/exports", map[string]any{"format": "csv", "dash": strings.TrimPrefix(a.kilo.board, dashboards+"/")}).AssertStatus(http.StatusAccepted)
	link, embedded := public+a.kilo.link, embed+"/dashboards/"+strings.TrimPrefix(a.kilo.board, dashboards+"/")
	a.client.Get(link).AssertOK()
	a.client.WithToken(a.kilo.token).Get(embedded).AssertOK()

	contains(t, a.owner.PostJSON(address+"/archive", nil).AssertOK().Body, `"waiting":3`)

	refused(t, pia.Get(dashboards), http.StatusNotFound, "resource.not_found")
	contains(t, pia.Get("/api/v1/auth/me").AssertOK().Body, `"organizations":[]`)
	refused(t, eva.Get(a.kilo.board), http.StatusNotFound, "resource.not_found")
	contains(t, a.as(a.ruth).Get(dashboards).AssertOK().Body, "zulu board")
	a.silentAbout("the list of who is also of another", a.as(a.ruth).Get(dashboards).Body, "kilo")
	refused(t, a.client.Get(link), http.StatusNotFound, "resource.not_found")
	refused(t, a.client.WithToken(a.kilo.token).Get(embedded), http.StatusUnauthorized, "embed.invalid_token")
	for _, job := range queued.Pushed[exports.Write]() {
		a.client.Attempt(job.Job).AssertSucceeded()
	}
	ready, err := tenant.Unscoped[models.Export]("a test").WhereEq("status", models.ExportReady).WhereEq("user_id", a.pia.User.ID).Count(a.client.Context())
	if err != nil || ready != 0 {
		t.Errorf("%d files were made after it was archived: %v", ready, err)
	}
	// Even one that somebody turned on again goes nowhere.
	if _, err := db.Table("dashboard_subscriptions").WhereNotNull("id").Update(a.client.Context(), db.Values{"enabled": true}); err != nil {
		t.Fatal(err)
	}
	a.client.Travel(31 * time.Minute)
	a.client.Command("mad-dash:check-alerts").AssertSuccessful()
	a.client.Command("mad-dash:send-subscriptions").AssertSuccessful()
	for _, email := range a.mails.Emails() { // who saved them may hear that they stopped
		if email.HasTo("board@example.com") || email.HasTo("ops@example.com") || email.HasTo("boss@example.com") {
			t.Errorf("%s left after it was archived", email.Subject)
		}
	}
	if _, err := db.Table("dashboard_subscriptions").WhereNotNull("id").Update(a.client.Context(), db.Values{"enabled": false}); err != nil {
		t.Fatal(err)
	}
	refused(t, a.owner.PostJSON("/api/v1/collections", map[string]any{"name": "New", "customerUlid": a.kilo.ulid}), http.StatusUnprocessableEntity, "validation.failed")
	refused(t, a.owner.PostJSON(address+"/people", map[string]any{"email": "late@one.example.com"}), http.StatusUnprocessableEntity, "validation.failed")
	refused(t, a.owner.PostJSON(address+"/resume", map[string]any{"chosen": []string{}}), http.StatusUnprocessableEntity, "validation.failed")

	// Open again, everything is there, and nothing is sent until somebody says so.
	var again struct {
		Data struct {
			Paused []struct{ Kind, ULID, Name string } `json:"paused"`
		} `json:"data"`
	}
	body := a.owner.PostJSON(address+"/reopen", nil).AssertOK().Body
	if err := json.Unmarshal([]byte(body), &again, json.MatchCaseInsensitiveNames(true)); err != nil || len(again.Data.Paused) != 3 {
		t.Fatalf("got %v %s", err, body)
	}
	pia.Get(a.kilo.board).AssertOK()
	a.client.Get(link).AssertOK()
	enabled := func() int64 {
		t.Helper()
		alerts, err := db.Table("widget_alerts").WhereEq("enabled", true).Count(a.client.Context())
		if err != nil {
			t.Fatal(err)
		}
		subscriptions, err := db.Table("dashboard_subscriptions").WhereEq("enabled", true).Count(a.client.Context())
		if err != nil {
			t.Fatal(err)
		}

		return int64(alerts) + int64(subscriptions)
	}
	if got := enabled(); got != 0 {
		t.Errorf("%d deliveries went on by themselves", got)
	}
	refused(t, a.owner.PostJSON(address+"/resume", map[string]any{"chosen": []string{"01hzzzzzzzzzzzzzzzzzzzzzzz"}}), http.StatusUnprocessableEntity, "validation.failed")
	contains(t, a.owner.PostJSON(address+"/resume", map[string]any{"chosen": []string{again.Data.Paused[0].ULID}}).AssertOK().Body, `"paused":[]`)
	if got := enabled(); got != 1 {
		t.Errorf("%d deliveries are on, and one was chosen", got)
	}
}

// group is one of the two of a customer.
func (a *clientele) group(c *customer, part string) models.AccessGroup {
	a.t.Helper()
	row, err := tenant.Unscoped[models.AccessGroup]("a test").WhereEq("name", c.name+" · "+part).First(a.client.Context())
	if err != nil {
		a.t.Fatal(err)
	}

	return row
}

func (a *clientele) isExternal(person tests.Person) bool {
	a.t.Helper()
	row, err := tenant.Unscoped[models.Membership]("a test").WhereEq("user_id", person.User.ID).First(a.client.Context())
	if err != nil {
		a.t.Fatal(err)
	}

	return row.External
}

// TestEachRuleHoldsByItself breaks what the other rules keep, one thing at a time.
func TestEachRuleHoldsByItself(t *testing.T) {
	a := openClientele(t, nil)
	set := func(table, column string, id any, values db.Values) {
		t.Helper()
		if changed, err := db.Table(table).WhereEq(column, id).Update(a.client.Context(), values); err != nil || changed == 0 {
			t.Fatalf("%d rows of %s changed: %v", changed, table, err)
		}
	}
	board := func(name, collection string, cards ...string) string {
		t.Helper()
		url := arranged(t, a.client, a.ana, name, cards...)
		if collection != "" {
			a.owner.PatchJSON(url, map[string]any{"collectionUlid": collection, "confirmAccess": true}).AssertOK()
		}

		return url
	}

	// What is of a customer is closed to the others even without the mark of something restricted.
	set("collections", "ulid", a.kilo.collection, db.Values{"restricted": false})
	refused(t, a.as(a.carl).Get(a.kilo.board), http.StatusNotFound, "resource.not_found")
	set("collections", "ulid", a.kilo.collection, db.Values{"restricted": true})
	// And what stops being of one stays closed until somebody opens it.
	spare := connect(t, a.client, a.ana, nil)
	url := "/api/v1/datasources/" + spare.ULID
	a.as(a.carl).Get(url).AssertOK()
	a.owner.PatchJSON(url, map[string]any{"customerUlid": a.kilo.ulid}).AssertOK()
	a.owner.PatchJSON(url, map[string]any{"customerUlid": nil}).AssertOK()
	refused(t, a.as(a.carl).Get(url), http.StatusNotFound, "resource.not_found")

	// Nor do they see something that is in no list, like what was just erased.
	person := a.pia.Membership
	person.Organization = &a.ana.Organization
	may, err := permissions.Of(tenant.WithMembership(a.client.Context(), &person))
	if err != nil || may.See(models.DataSourceSubject, 1<<40) {
		t.Errorf("somebody of a customer sees what is of nobody: %v", err)
	}

	// The role of who is of a customer opens nothing.
	set("organization_user", "user_id", a.pia.User.ID, db.Values{"role": models.Editor})
	shelf, err := tenant.Unscoped[models.Collection]("a test").WhereEq("ulid", a.kilo.collection).First(a.client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := model.Create(a.client.Context(), &models.GroupAccessGrant{
		OrganizationID: a.ana.Organization.ID, AccessGroupID: a.group(a.kilo, "people").ID,
		SubjectType: models.CollectionSubject, SubjectID: shelf.ID, Permission: "manage",
	}); err != nil {
		t.Fatal(err)
	}
	contains(t, a.as(a.pia).Get(a.kilo.board).AssertOK().Body, `"canEdit":false`)
	may, err = permissions.For(tenant.WithOrganization(a.client.Context(), &a.ana.Organization), a.pia.User.ID, models.Editor)
	if err != nil || !may.See(models.CollectionSubject, shelf.ID) || may.Edit(models.CollectionSubject, shelf.ID) || may.Manage(models.CollectionSubject, shelf.ID) {
		t.Errorf("somebody of a customer changes a collection: %v", err)
	}

	// An invitation of a customer does not let in who came to work for the organization since.
	a.owner.PostJSON(clients+"/"+a.kilo.ulid+"/people", map[string]any{"email": "nina@one.example.com"}).AssertStatus(http.StatusCreated)
	var token string
	for _, sent := range a.mails.Queued[mails.OrganizationInvitation]() {
		if sent.HasTo("nina@one.example.com") {
			_, token, _ = strings.Cut(sent.Mailable.AcceptURL, "/invitations/")
		}
	}
	nina := tests.Join(t, a.client, "nina@one.example.com", models.Editor, &a.ana.Organization)
	a.as(nina).PostJSON("/api/v1/invitations/"+token+"/accept", map[string]any{})
	if there, err := db.Table("access_group_members").WhereEq("user_id", nina.User.ID).Exists(a.client.Context()); err != nil || there {
		t.Errorf("somebody of the organization is of a customer too: %v", err)
	}

	// A card of a customer may go out on a dashboard of nobody, and not on the one of another, also
	// when only its connection says whose it is.
	loose := a.made(widgets, map[string]any{"name": "Loose", "kind": "model", "datasetUlid": a.zulu.dataset, "spec": tableOf("region", "revenue")})
	common, mixed := board("Common", "", a.kilo.card), board("Mixed", a.kilo.collection, loose)
	a.owner.PostJSON(common+"/publish", nil).AssertOK()
	a.owner.PostJSON(common+"/public-link", nil).AssertStatus(http.StatusCreated)
	agent := connected(t, a.client, a.ana)
	if said := agent.ask("tools/call", map[string]any{"name": "share_dashboard", "arguments": map[string]any{
		"dashboardUlid": strings.TrimPrefix(mixed, dashboards+"/"),
	}}); !strings.Contains(said, "something of another one") {
		t.Errorf("a draft with something of two customers was shared: %s", said)
	}
	if closed, err := whose.Closed(tenant.WithOrganization(a.client.Context(), &a.ana.Organization), &shelf.ID, whose.Parts{Cards: []string{loose}}); err != nil || !closed {
		t.Errorf("a card may leave with the connection of another customer: %v", err)
	}

	// Who came to be of a customer has no agent any more.
	set("organization_user", "user_id", nina.User.ID, db.Values{"role": models.Owner})
	theirs := connected(t, a.client, nina)
	contains(t, theirs.ask("tools/list", map[string]any{}), "list_dashboards")
	set("organization_user", "user_id", nina.User.ID, db.Values{"external": true})
	if err := db.Table("access_group_members").Insert(a.client.Context(), db.Values{
		"organization_id": a.ana.Organization.ID, "access_group_id": a.group(a.kilo, "people").ID, "user_id": nina.User.ID,
	}); err != nil {
		t.Fatal(err)
	}
	a.as(nina).Get(dashboards).AssertOK()
	refused(t, a.client.WithToken(theirs.secret).PostJSON("/mcp/v1", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}), http.StatusUnauthorized, "auth.unauthenticated")

	// An alert that somebody turned on again, of a customer that is archived, goes nowhere.
	a.owner.PostJSON(widgets+"/"+a.zulu.card+"/alerts", map[string]any{
		"metricPath": "revenue", "operator": "gt", "threshold": 1, "aggregation": "sum", "recipients": []string{"late@two.example.com"},
	}).AssertStatus(http.StatusCreated)
	a.owner.PostJSON(clients+"/"+a.zulu.ulid+"/archive", nil).AssertOK()
	set("widget_alerts", "enabled", false, db.Values{"enabled": true})
	a.client.Travel(31 * time.Minute)
	a.client.Command("mad-dash:check-alerts").AssertSuccessful()
	for _, email := range a.mails.Emails() {
		if email.HasTo("late@two.example.com") {
			t.Errorf("an archived customer got %s", email.Subject)
		}
	}
}

func TestWhoComesToWorkForTheOrganizationIsOfNoCustomer(t *testing.T) {
	a := openClientele(t, nil)
	if _, err := db.Table("organization_user").WhereEq("user_id", a.ruth.User.ID).Update(a.client.Context(), db.Values{"deactivated_at": a.client.Now()}); err != nil {
		t.Fatal(err)
	}
	a.owner.PostJSON("/api/v1/organizations/members", map[string]any{"email": a.ruth.User.Email, "role": "editor"}).AssertStatus(http.StatusCreated)
	if left, err := db.Table("access_group_members").WhereEq("user_id", a.ruth.User.ID).Count(a.client.Context()); err != nil || left != 0 {
		t.Errorf("they are still in %d groups of customers, %v", left, err)
	}
	if a.isExternal(a.ruth) {
		t.Error("they are still of a customer")
	}
	refused(t, a.as(a.ruth).Get(a.kilo.board), http.StatusNotFound, "resource.not_found")
	if told := a.owner.Get(trail + "?action=customer_person_removed").AssertOK().Body; !strings.Contains(told, "KILO") || !strings.Contains(told, "ZULU") {
		t.Errorf("the trail says %s", told)
	}
	a.owner.PutJSON(clients+"/"+a.zulu.ulid+"/team", map[string]any{"userIds": []string{a.ruth.User.ULID}}).AssertOK()
}

// TestTheProviderIsOfTheOrganizationAndNotOfItsCustomers is about who has no account there.
func TestTheProviderIsOfTheOrganizationAndNotOfItsCustomers(t *testing.T) {
	a := openClientele(t, samlVariables)
	company := federated(t, a.client, a.ana, "acme", map[string]any{"jitProvisioning": true})
	owner := sessionBy(t, a.client, &a.ana.User, models.BySAML)
	owner.PutJSON(rules, map[string]any{"refusePasswords": true}).AssertOK()
	refused(t, a.as(a.eva).Get(here), http.StatusForbidden, "auth.sso_required")
	a.as(a.pia).Get(here).AssertOK()
	if said := a.as(a.pia).Get(myself).AssertOK().Body; strings.Contains(said, "refusedBy") {
		t.Errorf("they are told that they may not enter: %s", said)
	}
	// The other rules are for everybody.
	if _, err := db.Table("organizations").WhereEq("id", a.ana.Organization.ID).Update(a.client.Context(), db.Values{"requires_second_factor": true}); err != nil {
		t.Fatal(err)
	}
	refused(t, a.as(a.pia).Get(here), http.StatusForbidden, "auth.second_factor_required")
	if _, err := db.Table("organizations").WhereEq("id", a.ana.Organization.ID).Update(a.client.Context(), db.Values{"requires_second_factor": false}); err != nil {
		t.Fatal(err)
	}
	a.client.WithIP("203.0.113.7").WithToken(a.ana.Token).PutJSON(rules, allow("203.0.113.0/24")).AssertOK()
	refused(t, a.client.WithIP("198.51.100.4").WithToken(a.pia.Token).Get(here), http.StatusForbidden, "auth.network_refused")
	a.client.WithIP("203.0.113.7").WithToken(a.pia.Token).Get(here).AssertOK()
	a.client.WithIP("203.0.113.7").WithToken(a.ana.Token).PutJSON(rules, allow()).AssertOK()

	// Signing in there does not make them of the organization, nor may its directory see them.
	if token, _ := company.signIn(a.pia.User.Email, "admins"); token != "" {
		t.Error("the provider of the organization let in somebody of a customer")
	}
	directory := directoryOf(t, a.client, a.ana)
	a.silentAbout("the directory", directory.send("GET", "/Users", "").AssertOK().Body, "one.example.com", "two.example.com", "both.example.com")
	declined(t, directory.send("GET", "/Users/"+a.pia.User.ULID, ""), http.StatusNotFound, "")
	declined(t, directory.patch("/Users/"+a.pia.User.ULID, `{"op":"replace","path":"active","value":false}`), http.StatusNotFound, "")
	declined(t, directory.send("DELETE", "/Users/"+a.pia.User.ULID, ""), http.StatusNotFound, "")
	declined(t, directory.send("POST", "/Users", `{"userName":"`+a.pia.User.Email+`","displayName":"Pia"}`), http.StatusConflict, "uniqueness")
	a.silentAbout("who came by the directory", owner.Get("/api/v1/sso/members").AssertOK().Body, "one.example.com")
	if !a.isExternal(a.pia) {
		t.Error("they became a member")
	}
	a.as(a.pia).Get(a.kilo.board).AssertOK()
}

// TestAPersonOfACustomerComesInByAnyDoor is about the ways in that are not of the organization.
// They open the account that there is, and make nobody a member.
func TestAPersonOfACustomerComesInByAnyDoor(t *testing.T) {
	provider := newIssuer(t)
	settings := with(withSocial, "MD_SOCIAL_SIGN_UP", "true")
	for name, value := range provider.variables() {
		settings[name] = value
	}
	a := openClientele(t, settings)
	doors := map[string]func() string{
		"the provider of the installation": func() string {
			token, _ := provider.signIn(t, a.client, a.pia.User.Email, nil)

			return token
		},
		"Google": func() string {
			_, token := arrive(t, a.client, social.Google, google("1", a.pia.User.Email, true))

			return token
		},
		"GitHub": func() string {
			_, token := arrive(t, a.client, social.GitHub, &social.Profile{Provider: social.GitHub, ID: "1", Email: a.pia.User.Email, EmailVerified: true})

			return token
		},
	}
	for name, enter := range doors {
		t.Run(name, func(t *testing.T) {
			inside := a.client.WithToken(enter())
			inside.Get(a.kilo.board).AssertOK()
			refused(t, inside.Get(a.zulu.board), http.StatusNotFound, "resource.not_found")
			refused(t, inside.Get("/api/v1/organizations/members"), http.StatusNotFound, "resource.not_found")
			a.silentAbout("who they are", inside.Get(myself).AssertOK().Body, a.ofTheHouse()...)
			if !a.isExternal(a.pia) {
				t.Error("they became a member")
			}
		})
	}
}

// TestTheDirectoryOfTheHouseHasNobodyOfACustomer has them in the directory too, as a boss.
func TestTheDirectoryOfTheHouseHasNobodyOfACustomer(t *testing.T) {
	finder := ldaptest.Entry{DN: "cn=finder", Password: "finds"}
	pia := inLDAP("pia", "Bosses")
	pia.Attributes["mail"] = []string{"pia@one.example.com"}
	server := ldaptest.New(t, pia, finder)
	a := openClientele(t, map[string]string{
		"MD_LDAP_URL": server.URL, "MD_LDAP_BASE_DN": "dc=example,dc=com", "MD_LDAP_BIND_DN": finder.DN, "MD_LDAP_BIND_PASSWORD": finder.Password,
		"MD_LDAP_ORGANIZATION": "acme", "MD_LDAP_GROUP_ROLES": "Bosses=admin",
	})
	if err := model.Update(a.client.Context(), &a.ana.Organization, db.Values{"slug": "acme"}); err != nil {
		t.Fatal(err)
	}
	refused(t, signIn(a.client, a.pia.User.Email, "pia knows"), http.StatusUnauthorized, "auth.unauthenticated")
	if !a.isExternal(a.pia) {
		t.Error("they became a member")
	}
	signIn(a.client, a.pia.User.Email, "secret-password").AssertOK()
}

// TestASharedConnectionIsNotOpenedToACustomerByMistake has the rows of two customers in one table.
func TestASharedConnectionIsNotOpenedToACustomerByMistake(t *testing.T) {
	a := openClientele(t, nil)
	shared := connect(t, a.client, a.ana, func(s *models.DataSource) { s.Name = "Everybody" })
	a.made("/api/v1/collections", map[string]any{"name": "Spare"}) // so that no two things have the same id
	shelf := a.made("/api/v1/collections", map[string]any{"name": "Common"})
	_, dataset := modeled(t, a.client, a.ana, shared, sales())
	a.owner.PatchJSON("/api/v1/datasets/"+dataset.ULID, map[string]any{"collectionUlid": shelf, "confirmAccess": true}).AssertOK()
	card := a.made(widgets, map[string]any{"name": "Common card", "kind": "model", "datasetUlid": dataset.ULID, "collectionUlid": shelf, "spec": tableOf("region", "revenue")})
	board := arranged(t, a.client, a.ana, "Common board", card)
	a.owner.PatchJSON(board, map[string]any{"collectionUlid": shelf, "confirmAccess": true}).AssertOK()
	a.owner.PostJSON(board+"/publish", nil).AssertOK()

	ofSource, ofShelf := "/api/v1/datasources/"+shared.ULID+"/access", "/api/v1/collections/"+shelf+"/access"
	kilo, zulu := a.group(a.kilo, "people").ULID, a.group(a.zulu, "people").ULID
	give := func(url string, confirmed bool, groups ...string) *webtest.Response {
		return a.owner.PutJSON(url, map[string]any{"restricted": true, "groupIds": groups, "confirmShared": confirmed})
	}
	asks := func(answer *webtest.Response, says ...string) {
		t.Helper()
		refused(t, answer, http.StatusUnprocessableEntity, "validation.failed")
		for _, part := range append(says, `"reason":"shared_rows"`, `"name":"Everybody"`) {
			contains(t, answer.Body, part)
		}
	}
	reads := func(person tests.Person, want ...string) {
		t.Helper()
		body := a.as(person).Get(rendered(card, board)).AssertOK().Body
		for _, region := range []string{"south", "north"} {
			if strings.Contains(body, region) != slices.Contains(want, region) {
				t.Errorf("%s should read %v, and got %s", person.User.Email, want, body)
			}
		}
	}

	// Without rules, whoever is given it reads the rows of everybody.
	asks(give(ofSource, false, kilo), `"name":"KILO"`)
	asks(give(ofShelf, false, kilo), `"name":"KILO"`)
	refused(t, a.as(a.pia).Get(rendered(card, board)), http.StatusNotFound, "resource.not_found")
	give(ofSource, false, a.group(a.kilo, "team").ULID).AssertOK() // who works here is another matter
	give(ofSource, true, kilo).AssertOK()
	give(ofShelf, true, kilo).AssertOK()
	reads(a.pia, "south", "north")
	contains(t, a.owner.Get(trail+"?action=access_changed").AssertOK().Body, `"shared":1`)
	give(ofSource, false, kilo).AssertOK() // it opens nothing new
	asks(give(ofSource, false, kilo, zulu), `"name":"ZULU"`)

	// With rules, each one has its own rows, and there is nothing to confirm.
	by := policy{t, a.owner, "/api/v1/datasources/" + shared.ULID + "/row-policy"}
	protect := func(mode string, confirmed bool) *webtest.Response {
		return a.owner.PutJSON(by.url+"/protection", map[string]any{"mode": mode, "baseline": by.baseline(), "confirmShared": confirmed})
	}
	own := only("region", to("group", kilo, "south"), to("group", zulu, "north"))
	by.save(own)
	protect("rules", false).AssertOK()
	give(ofSource, false, kilo, zulu).AssertOK()
	give(ofShelf, false, kilo, zulu).AssertOK()
	reads(a.pia, "south")
	reads(a.quin, "north")

	// A table that came later has no rule, so nobody of a customer reads it: it is not open.
	file, err := sql.Open("sqlite", *shared.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err := file.Exec("CREATE TABLE invoices AS SELECT * FROM orders"); err != nil {
		t.Fatal(err)
	}
	about := sales()
	about["tables"] = []any{map[string]any{"alias": "o", "name": "invoices"}}
	_, later := modeled(t, a.client, a.ana, shared, about)
	a.owner.PatchJSON("/api/v1/datasets/"+later.ULID, map[string]any{"collectionUlid": shelf, "confirmAccess": true}).AssertOK()
	unruled := a.made(widgets, map[string]any{"name": "Later card", "kind": "model", "datasetUlid": later.ULID, "collectionUlid": shelf, "spec": tableOf("region", "revenue")})
	other := arranged(t, a.client, a.ana, "Later board", unruled)
	a.owner.PatchJSON(other, map[string]any{"collectionUlid": shelf, "confirmAccess": true}).AssertOK()
	a.owner.PostJSON(other+"/publish", nil).AssertOK()
	contains(t, a.owner.Get(rendered(unruled, other)).AssertOK().Body, "south")
	if answer := a.as(a.pia).Get(rendered(unruled, other)); answer.Status != http.StatusForbidden || strings.Contains(answer.Body, "south") {
		t.Errorf("a table without a rule answers %d %s", answer.Status, answer.Body)
	}
	give(ofSource, false, kilo).AssertOK()
	give(ofSource, false, kilo, zulu).AssertOK()

	// Whoever takes the rules away is asked too.
	asks(protect("open", false), `"name":"KILO"`, `"name":"ZULU"`)
	replace := func(confirmed bool, rules any) *webtest.Response {
		baseline := by.baseline()

		return a.owner.PutJSON(by.url, map[string]any{"baseline": baseline, "rules": rules, "reviewToken": by.review(baseline, rules), "confirmShared": confirmed})
	}
	asks(replace(false, []map[string]any{{"name": "orders", "mode": "all"}}), `"tables":["orders"]`, `"name":"KILO"`, `"name":"ZULU"`)
	every := only("region", map[string]any{"group": kilo, "every": true, "values": []any{}}, to("group", zulu, "north"))
	if answer := replace(false, every); strings.Contains(answer.Body, "ZULU") {
		t.Errorf("the rows of who has a rule did not change: %s", answer.Body)
	} else {
		asks(answer, `"name":"KILO"`)
	}
	asks(replace(false, only("region", map[string]any{"user": a.quin.User.ULID, "every": true, "values": []any{}})), `"name":"ZULU"`)
	reads(a.pia, "south")
	reads(a.quin, "north")
	replace(true, every).AssertOK()
	contains(t, a.owner.Get(trail+"?action=data_rules_changed").AssertOK().Body, `"shared":1`)
	reads(a.pia, "south", "north")
	reads(a.quin, "north")
	protect("open", true).AssertOK()
	contains(t, a.owner.Get(trail+"?action=data_protection_changed").AssertOK().Body, `"mode":"open","shared":2`)
	reads(a.quin, "south", "north")

	// What was of a customer for a while is not given back to the others.
	source := "/api/v1/datasources/" + shared.ULID
	a.owner.PatchJSON(source, map[string]any{"customerUlid": a.kilo.ulid}).AssertOK()
	if answer := a.as(a.quin).Get(rendered(card, board)); answer.Status != http.StatusForbidden {
		t.Errorf("it is of another customer, and answers %d %s", answer.Status, answer.Body)
	}
	a.owner.PatchJSON(source, map[string]any{"customerUlid": nil}).AssertOK()
	if answer := a.as(a.quin).Get(rendered(card, board)); answer.Status != http.StatusForbidden {
		t.Errorf("nobody gave it again, and it answers %d %s", answer.Status, answer.Body)
	}
}

// TestARuleAboutThePeopleOfACustomerIsNotAboutItsTeam is about a connection that everybody shares.
func TestARuleAboutThePeopleOfACustomerIsNotAboutItsTeam(t *testing.T) {
	a := openClientele(t, nil)
	shared := connect(t, a.client, a.ana, func(s *models.DataSource) { s.Name = "Shared" })
	_, dataset := modeled(t, a.client, a.ana, shared, sales())
	a.owner.PatchJSON("/api/v1/datasets/"+dataset.ULID, map[string]any{"collectionUlid": a.kilo.collection, "confirmAccess": true}).AssertOK()
	card := a.made(widgets, map[string]any{"name": "Shared card", "kind": "model", "datasetUlid": dataset.ULID, "collectionUlid": a.kilo.collection, "spec": tableOf("region", "revenue")})
	board := arranged(t, a.client, a.ana, "Shared board", card)
	a.owner.PatchJSON(board, map[string]any{"collectionUlid": a.kilo.collection, "confirmAccess": true}).AssertOK()
	a.owner.PostJSON(board+"/publish", nil).AssertOK()
	pia, eva := a.as(a.pia), a.as(a.eva)
	// A connection of nobody opens to the people of a customer only when it is given to them.
	if answer := pia.Get(rendered(card, board)); answer.Status != http.StatusForbidden {
		t.Errorf("a connection that was not given to them answers %d %s", answer.Status, answer.Body)
	}
	rules := policy{t, a.owner, "/api/v1/datasources/" + shared.ULID + "/row-policy"}
	var about struct {
		Data struct {
			Groups []struct{ ULID, Name, Part string } `json:"groups"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(a.owner.Get(rules.url).AssertOK().Body), &about, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}
	groups := map[string]string{}
	for _, group := range about.Data.Groups {
		groups[group.Name[:4]+group.Part] = group.ULID
	}
	rules.save([]map[string]any{{
		"name": "orders", "mode": "filter", "column": "region",
		"grants": []map[string]any{to("group", groups["KILOpeople"], "south"), to("group", groups["KILOteam"], "south", "north")},
	}})
	a.owner.PutJSON(rules.url+"/protection", map[string]any{"mode": "rules", "baseline": rules.baseline()}).AssertOK()
	a.owner.PutJSON("/api/v1/datasources/"+shared.ULID+"/access", map[string]any{"restricted": false, "groupIds": []string{groups["KILOpeople"]}}).AssertOK()
	for person, want := range map[*laraveltest.Client]bool{pia: false, eva: true} {
		body := person.Get(rendered(card, board)).AssertOK().Body
		contains(t, body, "south")
		if strings.Contains(body, "north") != want {
			t.Errorf("wanted the north to be there: %v, and got %s", want, body)
		}
	}
}

func TestTheTrailSaysWhatWasDoneToACustomer(t *testing.T) {
	a := openClientele(t, nil)
	address := clients + "/" + a.kilo.ulid
	a.owner.PatchJSON(address, map[string]any{"name": "Kilo Two"}).AssertOK()
	a.owner.PutJSON("/api/v1/datasources/"+connect(t, a.client, a.ana, nil).ULID+"/databases", map[string]any{"perCustomer": true}).AssertOK()
	a.owner.PostJSON(address+"/archive", nil).AssertOK()
	a.owner.PostJSON(address+"/reopen", nil).AssertOK()
	a.owner.PostJSON(address+"/resume", map[string]any{"chosen": []string{}}).AssertOK()
	a.owner.Delete(address + "/people/" + a.pia.User.ULID).AssertNoContent()
	a.owner.Delete(clients + "/" + a.made(clients, map[string]any{"name": "Nobody"})).AssertNoContent()
	a.owner.PutJSON(side+"/indicators", map[string]any{"indicators": []any{}}).AssertOK()
	for _, action := range aboutCustomers {
		contains(t, a.owner.Get(trail+"?action="+string(action)).AssertOK().Body, `"action":"`+string(action)+`"`)
	}
}

func TestACustomerHasItsOwnLook(t *testing.T) {
	a := openClientele(t, nil)
	file := func(shade uint8) string {
		t.Helper()

		return stored(t, a.owner.Upload(current+"/brand/files", url.Values{"kind": {"picture"}}, asFile("logo.png", photo(t, shade))))
	}
	house, own := file(10), file(200)
	a.owner.PutJSON(current+"/brand", map[string]any{"name": "House", "logo": house, "accent": "#1d4ed8"}).AssertOK()
	a.owner.PatchJSON(clients+"/"+a.kilo.ulid, map[string]any{"logo": own, "accent": "#9d174d"}).AssertOK()
	kilo, zulu := a.client.Get(public+a.kilo.link).AssertOK().Body, a.client.Get(public+a.zulu.link).AssertOK().Body
	contains(t, kilo, own)
	contains(t, kilo, "#9d174d")
	a.silentAbout("the link of the customer", kilo, house, "#1d4ed8")
	contains(t, zulu, house)
	contains(t, zulu, "#1d4ed8")
	a.silentAbout("the link of the other", zulu, own, "#9d174d")
	contains(t, a.as(a.pia).Get("/api/v1/auth/me").AssertOK().Body, own)
	contains(t, a.as(a.pia).Get(a.kilo.board).AssertOK().Body, "#9d174d")
	a.client.Get("/api/public/v1/brand/" + own).AssertOK()
	// What a customer uses is not thrown away with what the organization stopped using.
	a.client.Travel(48 * time.Hour)
	a.owner.PutJSON(current+"/brand", map[string]any{"logo": nil}).AssertOK()
	a.client.Get("/api/public/v1/brand/" + own).AssertOK()

	a.client.TravelTo(time.Date(2027, 2, 10, 10, 30, 0, 0, time.UTC))
	a.owner = sessionBy(t, a.client, &a.ana.User, models.ByPassword)
	a.owner.PostJSON(a.kilo.board+"/subscriptions", map[string]any{"scheduleKind": "daily", "hour": 11, "recipients": []string{"board@example.com"}}).AssertStatus(http.StatusCreated)
	a.client.Travel(31 * time.Minute)
	a.client.Command("mad-dash:send-subscriptions").AssertSuccessful()
	if len(a.mails.Emails()) != 1 {
		t.Fatalf("%d emails left", len(a.mails.Emails()))
	}
	email := a.mails.Emails()[0]
	contains(t, strings.ToLower(email.HTML), "#9d174d")
	a.silentAbout("the email", email.Subject+email.HTML+email.Text, a.ana.Organization.Name, "zulu", "#1d4ed8")

	refused(t, a.owner.PatchJSON(clients+"/"+a.kilo.ulid, map[string]any{"accent": "#fefefe"}), http.StatusUnprocessableEntity, "theme.unreadable")
	refused(t, a.owner.PatchJSON(clients+"/"+a.kilo.ulid, map[string]any{"logo": "01hzzzzzzzzzzzzzzzzzzzzzzz"}), http.StatusUnprocessableEntity, "validation.failed")
	refused(t, a.owner.PatchJSON(clients+"/"+a.kilo.ulid, map[string]any{"name": "ZULU"}), http.StatusUnprocessableEntity, "validation.failed")
	contains(t, a.owner.PatchJSON(clients+"/"+a.kilo.ulid, map[string]any{"name": "Kilo Two"}).AssertOK().Body, `"Kilo Two"`)
}

func TestADashboardOfTwoCustomersGoesToNobodyOutside(t *testing.T) {
	a := openClientele(t, nil)
	board := arranged(t, a.client, a.ana, "Mixed", a.kilo.card, a.zulu.card)
	a.owner.PatchJSON(board, map[string]any{"collectionUlid": a.kilo.collection, "confirmAccess": true}).AssertOK()
	a.owner.PostJSON(board+"/publish", nil).AssertOK()
	// A dashboard of a customer with a card of another one goes to nobody outside.
	refused(t, a.owner.PostJSON(board+"/public-link", nil), http.StatusUnprocessableEntity, "validation.failed")
	refused(t, a.owner.PostJSON(board+"/embed-token", nil), http.StatusUnprocessableEntity, "validation.failed")
	a.silentAbout("the card of the other", a.as(a.pia).Get(rendered(a.zulu.card, board)).Body, "zulu")
}

func TestAnAgentOfTheTeamHearsOnlyOfItsCustomer(t *testing.T) {
	a := openClientele(t, nil)
	now := a.eva.Membership.Role
	becomes := func(role models.Role) {
		t.Helper()
		if _, err := db.Table("organization_user").WhereEq("user_id", a.eva.User.ID).Update(a.client.Context(), db.Values{"role": role}); err != nil {
			t.Fatal(err)
		}
	}
	becomes(models.Owner)
	agent := connected(t, a.client, a.eva)
	becomes(now)
	board := strings.TrimPrefix(a.zulu.board, dashboards+"/")
	for tool, given := range map[string]map[string]any{
		"search": {"q": "zulu"}, "list_dashboards": {}, "get_dashboard": {"dashboardUlid": board}, "list_widgets": {}, "get_widget": {"widgetUlid": a.zulu.card},
		"render_widget": {"widgetUlid": a.zulu.card}, "list_datasets": {}, "get_dataset": {"datasetUlid": a.zulu.dataset}, "list_data_sources": {},
		"run_sql": {"dataSourceUlid": a.zulu.source.ULID, "sql": "SELECT * FROM orders"}, "whoami": {}, "list_customers": {}, "compare_customers": {"totals": true},
	} {
		a.client.Travel(61 * time.Second)
		answer := agent.ask("tools/call", map[string]any{"name": tool, "arguments": given})
		a.silentAbout(tool, answer, "zulu", a.zulu.ulid, "quin@")
	}
	contains(t, agent.ask("tools/call", map[string]any{"name": "list_customers", "arguments": map[string]any{}}), "KILO")
}

// TestAnEventSaysWhoseItIs: a system of the organization may pass messages on, so each one says
// which customer it is about.
func TestAnEventSaysWhoseItIs(t *testing.T) {
	a := openClientele(t, nil)
	system := listen(t)
	system.tell(t, a.client, a.ana.Token, webhooks.Events...)
	a.client.Travel(61 * time.Second)
	a.owner.Get(a.inside).AssertOK()
	a.owner.Get(a.kilo.board).AssertOK()
	made := ulidOf(t, a.owner.PostJSON(widgets+"/"+a.kilo.card+"/exports", map[string]any{"format": "csv"}).AssertStatus(http.StatusAccepted).Body)
	a.owner.Get("/api/v1/exports/" + made + "/file").AssertOK()
	a.owner.Delete(a.zulu.board).AssertNoContent()
	a.person("rita@one.example.com", a.kilo)
	tests.Join(t, a.client, "gus@staff.example.com", models.Editor, &a.ana.Organization)

	seen := map[string]bool{}
	for _, one := range system.all() {
		var want *customer
		name, _ := one.Details["customer"].(string)
		switch {
		case one.Event == webhooks.MemberAdded:
			if name != a.kilo.name {
				t.Errorf("who joined is not told to be of the customer: %s", one.body)
			}
		case one.Subject.ULID == strings.TrimPrefix(a.zulu.board, dashboards+"/"):
			want = a.zulu
		case one.Subject.ULID != strings.TrimPrefix(a.inside, dashboards+"/"):
			want = a.kilo
		}
		if want == nil && one.Customer != nil || want != nil && (one.Customer == nil || one.Customer.ULID != want.ulid || one.Customer.Name != want.name) {
			t.Errorf("%s says that it is of %+v: %s", one.Event, one.Customer, one.body)
		}
		seen[one.Event] = true
	}
	for _, event := range []string{webhooks.DashboardViewed, webhooks.FileReady, webhooks.FileDownloaded, webhooks.DashboardDeleted, webhooks.MemberAdded} {
		if !seen[event] {
			t.Errorf("nothing was told of %s", event)
		}
	}
}
