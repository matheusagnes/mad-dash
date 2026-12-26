package feature_test

import (
	"encoding/json/v2"
	"net/http"
	"strings"
	"testing"
	"time"

	"go.laravel.com/webtest"

	"app/models"
	"app/tests"
)

const publicTimelines = "/api/public/v1/timelines/"

func TestALinkToATimelineShowsItsEvents(t *testing.T) {
	w := tell(t, map[string]string{"MD_STUDIO_URL": "https://bi.example.com"})
	timeline, _ := w.marked(w.ana)
	owner := w.client.WithToken(w.ana.Token)
	owner.PostJSON(timeline+"/events", map[string]any{"title": "Later", "at": "2027-01-13T09:00", "description": "<img src=x onerror=alert(1)>"}).AssertStatus(http.StatusCreated)
	made := linked(t, owner.PostJSON(timeline+"/links/public", nil))
	if made.URL != "https://bi.example.com/p/timeline/"+made.Token {
		t.Errorf("the address is %s", made.URL)
	}
	body := w.client.Get(publicTimelines + made.Token).AssertOK().Body
	contains(t, body, `"name":"Shop"`)
	contains(t, body, `"at":"2027-01-13T09:00"`)
	if strings.Index(body, "Later") > strings.Index(body, "A slow day") {
		t.Errorf("the last one does not come first: %s", body)
	}
	// Numbers are told only when somebody says so, and nothing of the studio ever is.
	for _, hidden := range []string{`"number"`, "Revenue", `"ulid"`, "createdBy", w.widget} {
		lacks(t, body, hidden)
	}
	contains(t, owner.PostJSON(timeline+"/links/public", map[string]any{"numbers": true}).AssertOK().Body, `"numbers":true`)
	contains(t, w.client.Get(publicTimelines+made.Token).AssertOK().Body, `"number":{"label":"Revenue","value":5,`)

	// The address of one thing does not open the other.
	refused(t, w.client.Get(public+made.Token), http.StatusNotFound, "resource.not_found")
	board := linked(t, owner.PostJSON(w.board+"/public-link", nil))
	refused(t, w.client.Get(publicTimelines+board.Token), http.StatusNotFound, "resource.not_found")
	contains(t, owner.Get(w.board+"/public-links").AssertOK().Body, board.Token)
	lacks(t, owner.Get(w.board+"/public-links").AssertOK().Body, made.Token)

	// What is archived or in the trash opens nothing.
	owner.PatchJSON(timeline, map[string]any{"archived": true}).AssertOK()
	refused(t, w.client.Get(publicTimelines+made.Token), http.StatusNotFound, "resource.not_found")
	owner.PatchJSON(timeline, map[string]any{"archived": false}).AssertOK()
	w.client.Get(publicTimelines + made.Token).AssertOK()
	owner.Delete(timeline).AssertNoContent()
	refused(t, w.client.Get(publicTimelines+made.Token), http.StatusNotFound, "resource.not_found")
}

func TestTheTermsOfALinkToATimeline(t *testing.T) {
	w := tell(t, nil)
	timeline, _ := w.marked(w.ana)
	owner, address := w.client.WithToken(w.ana.Token), timeline+"/links/public"
	refused(t, owner.PostJSON(address, map[string]any{"lastDay": "2027-01-12"}), http.StatusUnprocessableEntity, "validation.failed")
	refused(t, owner.PostJSON(address, map[string]any{"password": "short"}), http.StatusUnprocessableEntity, "validation.failed")
	token := linked(t, owner.PostJSON(address, map[string]any{"lastDay": "2027-01-13", "password": "a long password"})).Token
	page := publicTimelines + token
	closed := w.client.Get(page)
	refused(t, closed, http.StatusUnauthorized, "link.password_required")
	lacks(t, closed.Body, "Shop")
	refused(t, w.client.PostJSON(page+"/unlock", map[string]any{"password": "another password"}), http.StatusUnprocessableEntity, "link.password_wrong")
	var unlocked struct{ Data struct{ Key string } }
	if err := json.Unmarshal([]byte(w.client.PostJSON(page+"/unlock", map[string]any{"password": "a long password"}).AssertOK().Body), &unlocked, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}
	visitor := w.client.WithHeader("X-Link-Key", unlocked.Data.Key)
	visitor.Get(page).AssertOK()
	visitor.PostJSON(page+"/visits", nil).AssertNoContent()
	if got := linked(t, owner.PostJSON(address, nil)).Visits; got != 1 {
		t.Errorf("got %d visits", got)
	}

	owner = w.arrive(time.Date(2027, 1, 14, 0, 30, 0, 0, time.UTC))
	never := w.client.Get(publicTimelines + strings.Repeat("0", 64))
	likeNone := func(state string, got *webtest.Response) {
		t.Helper()
		if got.Status != never.Status || got.Body != never.Body {
			t.Errorf("a link that %s is told apart: %d %s", state, got.Status, got.Body)
		}
	}
	likeNone("is over", w.client.Get(page))
	owner.PostJSON(address, map[string]any{"lastDay": nil, "password": nil}).AssertOK()
	w.client.Get(page).AssertOK()
	owner.Delete(address).AssertNoContent()
	likeNone("was taken back", w.client.Get(page))
	if again := linked(t, owner.PostJSON(address, nil)); again.Token == token {
		t.Error("the address that was taken back works again")
	}
}

func TestWhoMayShareATimeline(t *testing.T) {
	w := tell(t, nil)
	timeline, _ := w.marked(w.ana)
	leo := tests.Join(t, w.client, "leo@example.com", models.Viewer, &w.ana.Organization)
	bia := tests.Join(t, w.client, "bia@example.com", models.Owner, nil)
	token := linked(t, w.client.WithToken(w.ana.Token).PostJSON(timeline+"/links/public", nil)).Token
	for person, want := range map[*tests.Person]int{&leo: http.StatusForbidden, &bia: http.StatusNotFound} {
		by := w.client.WithToken(person.Token)
		for _, answer := range []*webtest.Response{by.Get(timeline + "/links"), by.PostJSON(timeline+"/links/public", nil), by.Delete(timeline + "/links/public")} {
			if answer.Status != want || strings.Contains(answer.Body, token) {
				t.Errorf("%s: got %d %s, want %d", person.User.Email, answer.Status, answer.Body, want)
			}
		}
	}
	w.client.Get(publicTimelines + token).AssertOK()

	// One about a dashboard that the editor only reads is not theirs to show.
	folder := filed(t, w.client, w.ana, "Finance")
	owner := w.client.WithToken(w.ana.Token)
	owner.PatchJSON(w.board, map[string]any{"collectionUlid": folder}).AssertOK()
	about := timelinesURL + "/" + ulidOf(t, owner.PostJSON(timelinesURL, map[string]any{
		"name": "Sales", "dashboard": strings.TrimPrefix(w.board, dashboards+"/"),
	}).AssertStatus(http.StatusCreated).Body)
	restrict(t, w.client, w.ana, folder, "view", w.eva)
	refused(t, w.client.WithToken(w.eva.Token).PostJSON(about+"/links/public", nil), http.StatusForbidden, "auth.forbidden")
}

func TestALinkToATimelineIsOfOneCustomer(t *testing.T) {
	a := openClientele(t, nil)
	timeline := timelinesURL + "/" + a.made(timelinesURL, map[string]any{"name": "Everybody"})
	for _, c := range []*customer{a.kilo, a.zulu} {
		bars := tableOf("region", "revenue")
		bars["display"] = map[string]any{"type": "bar"}
		card := a.made(widgets, map[string]any{"name": c.word + " bars", "kind": "model", "datasetUlid": c.dataset, "collectionUlid": c.collection, "spec": bars})
		a.made(timeline+"/events", map[string]any{"title": c.word + " record", "at": "2027-01-12", "widget": card, "point": c.word + "north"})
	}
	a.made(timeline+"/events", map[string]any{"title": "A holiday", "at": "2027-01-11"})

	// Each one is told only of its own, by its people and by its link.
	kilo := linked(t, a.owner.PostJSON(timeline+"/links/public", map[string]any{"customerUlid": a.kilo.ulid, "numbers": true})).Token
	anybody := linked(t, a.owner.PostJSON(timeline+"/links/public", map[string]any{"numbers": true})).Token
	body := a.client.Get(publicTimelines + kilo).AssertOK().Body
	contains(t, body, "kilo record")
	contains(t, body, `"value":5,`)
	contains(t, body, "A holiday")
	a.silentAbout("the link of a customer", body, append(a.ofTheHouse(), "zulu")...)
	body = a.client.Get(publicTimelines + anybody).AssertOK().Body
	contains(t, body, "A holiday")
	a.silentAbout("the link for anybody", body, "kilo", "zulu", a.ana.Organization.Name)
	lacks(t, a.as(a.eva).Get(timelinesURL+"/events").AssertOK().Body, "zulu record")
	a.silentAbout("the links that Eva sees", a.as(a.eva).Get(timeline+"/links").AssertOK().Body, "zulu")

	// A timeline of one customer never has a number of another.
	board := strings.TrimPrefix(a.kilo.board, dashboards+"/")
	theirs := timelinesURL + "/" + a.made(timelinesURL, map[string]any{"name": "Kilo", "dashboard": board})
	refused(t, a.owner.PostJSON(theirs+"/events", map[string]any{"title": "x", "at": "2027-01-12", "widget": a.zulu.card, "metric": "revenue"}),
		http.StatusUnprocessableEntity, "validation.failed")
	token := linked(t, a.owner.PostJSON(theirs+"/links/public", nil)).Token
	a.client.Get(publicTimelines + token).AssertOK()

	// The dashboard goes to the other customer, and the address that the first one has closes.
	a.owner.PatchJSON(dashboards+"/"+board, map[string]any{"layout": showing()}).AssertOK()
	a.owner.PatchJSON(dashboards+"/"+board, map[string]any{"collectionUlid": a.zulu.collection, "confirmAccess": true}).AssertOK()
	refused(t, a.client.Get(publicTimelines+token), http.StatusNotFound, "resource.not_found")
	// It is of the first one for good: nobody may confirm it for the other.
	contains(t, a.owner.Get(theirs+"/links").AssertOK().Body, `"closed":true,"waits":false`)

	// Nobody outside sees anything of who is no longer a customer.
	a.owner.PostJSON(clients+"/"+a.kilo.ulid+"/archive", nil)
	refused(t, a.client.Get(publicTimelines+kilo), http.StatusNotFound, "resource.not_found")
}
