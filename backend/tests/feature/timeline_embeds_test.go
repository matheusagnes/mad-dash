package feature_test

import (
	"encoding/json/v2"
	"net/http"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/models"
	"app/tests"
)

// tokenOf makes a token of a timeline, by the address of the API.
func tokenOf(t *testing.T, by *laraveltest.Client, timeline string, terms map[string]any) (token, jti string) {
	t.Helper()
	var answer struct {
		Data struct{ Token, JTI string } `json:"data"`
	}
	body := by.PostJSON(timeline+"/embed/token", terms).AssertStatus(http.StatusCreated).Body
	if err := json.Unmarshal([]byte(body), &answer, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}

	return answer.Data.Token, answer.Data.JTI
}

// embeddedAt is where the iframe reads a timeline.
func embeddedAt(timeline string) string { return embed + strings.TrimPrefix(timeline, "/api/v1") }

func TestATokenOpensOneTimeline(t *testing.T) {
	w := tell(t, nil)
	timeline, _ := w.marked(w.ana)
	owner := w.client.WithToken(w.ana.Token)
	other := timelinesURL + "/" + ulidOf(t, owner.PostJSON(timelinesURL, map[string]any{"name": "Other"}).AssertStatus(http.StatusCreated).Body)
	owner.PostJSON(timeline+"/events", map[string]any{"title": "<img src=x onerror=alert(1)>", "at": "2027-01-13"}).AssertStatus(http.StatusCreated)
	token, jti := tokenOf(t, owner, timeline, map[string]any{"subject": "customer-42"})
	visitor, page := w.client.WithToken(token), embeddedAt(timeline)
	body := visitor.Get(page).AssertOK().Body
	contains(t, body, `"name":"Shop"`)
	contains(t, body, "A slow day")
	for _, hidden := range []string{`"number"`, "Revenue", `"ulid"`, "createdBy", w.widget, "customer-42"} {
		lacks(t, body, hidden)
	}
	numbers, _ := tokenOf(t, owner, timeline, map[string]any{"numbers": true})
	contains(t, w.client.WithToken(numbers).Get(page).AssertOK().Body, `"number":{"label":"Revenue","value":5,`)

	// It opens that timeline, and nothing else of the channel. A token of a dashboard opens none.
	board := strings.TrimPrefix(w.board, dashboards+"/")
	of, _ := issued(t, w.client, w.ana, board, nil)
	invalid := func(what string, answer *webtest.Response) {
		t.Helper()
		if answer.Status != http.StatusUnauthorized || !strings.Contains(answer.Body, "embed.invalid_token") {
			t.Errorf("%s answers %d: %s", what, answer.Status, answer.Body)
		}
	}
	invalid("another timeline", visitor.Get(embeddedAt(other)))
	invalid("a token of a dashboard", w.client.WithToken(of).Get(page))
	invalid("a session of the studio", owner.Get(page))
	invalid("nobody", w.client.Get(page))
	for _, path := range []string{"/dashboards/" + board, "/dashboards/" + board + "/figures", "/widgets/" + w.widget + "/render", "/widgets/" + w.widget + "/summary", "/writes/" + w.widget, "/exports/" + w.widget} {
		invalid(path, visitor.Get(embed+path))
	}
	for _, path := range []string{"/exports", "/downloads"} {
		invalid(path, visitor.PostJSON(embed+path, map[string]any{"format": "csv"}))
	}

	// Each list has its own, and the whole one has both.
	tokens := "/api/v1/embed-tokens"
	all := owner.Get(tokens).AssertOK().Body
	contains(t, all, `"timeline":{"ulid":"`+strings.TrimPrefix(timeline, timelinesURL+"/")+`","name":"Shop"}`)
	contains(t, all, `"dashboard":{"ulid":"`+board+`"`)
	lacks(t, owner.Get(tokens+"?dash="+board).AssertOK().Body, `"timeline"`)
	mine := owner.Get(tokens + "?timeline=" + strings.TrimPrefix(timeline, timelinesURL+"/")).AssertOK().Body
	contains(t, mine, jti)
	contains(t, mine, `"dashboard":null`)
	lacks(t, mine, `"dashboard":{`)

	// What is archived or in the trash opens nothing, and a token that is taken back never does.
	owner.PatchJSON(timeline, map[string]any{"archived": true}).AssertOK()
	invalid("an archived one", visitor.Get(page))
	refused(t, owner.PostJSON(timeline+"/embed/token", nil), http.StatusUnprocessableEntity, "validation.failed")
	owner.PatchJSON(timeline, map[string]any{"archived": false}).AssertOK()
	visitor.Get(page).AssertOK()
	owner.Delete(tokens + "/" + jti).AssertNoContent()
	invalid("a token that was taken back", visitor.Get(page))
	w.client.WithToken(numbers).Get(page).AssertOK()
	owner.Delete(timeline).AssertNoContent()
	invalid("one in the trash", w.client.WithToken(numbers).Get(page))
}

func TestATokenOfATimelineEnds(t *testing.T) {
	w := tell(t, nil)
	timeline, _ := w.marked(w.ana)
	token, _ := tokenOf(t, w.client.WithToken(w.ana.Token), timeline, map[string]any{"ttl": 120})
	visitor := w.client.WithToken(token)
	visitor.Get(embeddedAt(timeline)).AssertOK()
	w.client.Travel(121 * time.Second)
	refused(t, visitor.Get(embeddedAt(timeline)), http.StatusUnauthorized, "embed.invalid_token")
}

// A site that thinks that it locked something would show the events of everybody.
func TestATokenOfATimelineLocksNothing(t *testing.T) {
	w := tell(t, nil)
	timeline, _ := w.marked(w.ana)
	owner := w.client.WithToken(w.ana.Token)
	for _, terms := range []map[string]any{{"params": map[string]any{"customer_id": 42}}, {"allow": []string{"customer_id"}}} {
		answer := owner.PostJSON(timeline+"/embed/token", terms)
		refused(t, answer, http.StatusUnprocessableEntity, "validation.failed")
		contains(t, answer.Body, "customer_id")
	}
	tokenOf(t, owner, timeline, map[string]any{"params": map[string]any{}, "allow": []string{}})
}

func TestOnlyTheSitesOfATimelineShowIt(t *testing.T) {
	const site, listed, evil = "https://portal.example.com", "https://other.example.com", "https://evil.example.com"

	w := tell(t, map[string]string{"MD_EMBED_ALLOWED_ORIGINS": listed})
	timeline, _ := w.marked(w.ana)
	owner := w.client.WithToken(w.ana.Token)
	token, _ := tokenOf(t, owner, timeline, nil)
	page := embeddedAt(timeline)
	shows := func(origin string, want bool) {
		t.Helper()
		answer := w.client.WithToken(token).WithHeader("Origin", origin).Get(page + "?host=" + origin)
		if want != (answer.Status == http.StatusOK) || want != (answer.Header.Get("Access-Control-Allow-Origin") == origin) {
			t.Errorf("%s: got %d %v", origin, answer.Status, answer.Header)
		}
		if !want {
			refused(t, answer, http.StatusForbidden, "embed.site_not_allowed")
			lacks(t, answer.Body, "Shop")
		}
	}
	asks := func(origin string, want bool) {
		t.Helper()
		request, err := http.NewRequest(http.MethodOptions, page, nil)
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Origin", origin)
		request.Header.Set("Access-Control-Request-Method", "GET")
		if got := w.client.Do(request).AssertNoContent().Header.Get("Access-Control-Allow-Origin"); want != (got == origin) {
			t.Errorf("before the token, %s gets %q", origin, got)
		}
	}
	shows(listed, true)
	shows(site, false)
	asks(site, false)

	refused(t, owner.PutJSON(timeline+"/embed/sites", map[string]any{"embedOrigins": []string{"portal.example.com/path"}}), http.StatusUnprocessableEntity, "validation.failed")
	contains(t, owner.PutJSON(timeline+"/embed/sites", map[string]any{"embedOrigins": []string{"https://Portal.example.com", site}}).AssertOK().Body, `"embedOrigins":["`+site+`"]`)
	contains(t, owner.Get(timeline+"/embed/sites").AssertOK().Body, site)
	shows(site, true)
	asks(site, true)
	shows(listed, false) // the list of the timeline is instead of the other
	shows(evil, false)
	asks(evil, false)

	contains(t, owner.PutJSON(timeline+"/embed/sites", map[string]any{"embedOrigins": []string{}}).AssertOK().Body, `"embedOrigins":[]`)
	shows(listed, true)
	shows(site, false)
}

func TestWhoMayEmbedATimeline(t *testing.T) {
	w := tell(t, nil)
	timeline, _ := w.marked(w.ana)
	owner := w.client.WithToken(w.ana.Token)
	_, jti := tokenOf(t, owner, timeline, nil)
	leo := tests.Join(t, w.client, "leo@example.com", models.Viewer, &w.ana.Organization)
	bia := tests.Join(t, w.client, "bia@example.com", models.Owner, nil)
	for person, want := range map[*tests.Person]int{&leo: http.StatusForbidden, &bia: http.StatusNotFound} {
		by := w.client.WithToken(person.Token)
		for name, answer := range map[string]*webtest.Response{
			"making a token": by.PostJSON(timeline+"/embed/token", nil), "the sites": by.Get(timeline + "/embed/sites"),
			"changing the sites": by.PutJSON(timeline+"/embed/sites", map[string]any{"embedOrigins": []string{}}), "taking one back": by.Delete("/api/v1/embed-tokens/" + jti),
		} {
			if answer.Status != want || strings.Contains(answer.Body, "Shop") {
				t.Errorf("%s: %s answers %d %s, want %d", person.User.Email, name, answer.Status, answer.Body, want)
			}
		}
	}
	lacks(t, w.client.WithToken(bia.Token).Get("/api/v1/embed-tokens").AssertOK().Body, jti)

	// Who only reads the dashboard that it is about does not show it to others.
	eva := w.client.WithToken(w.eva.Token)
	folder := filed(t, w.client, w.ana, "Finance")
	owner.PatchJSON(w.board, map[string]any{"collectionUlid": folder}).AssertOK()
	about := timelinesURL + "/" + ulidOf(t, owner.PostJSON(timelinesURL, map[string]any{
		"name": "Sales", "dashboard": strings.TrimPrefix(w.board, dashboards+"/"),
	}).AssertStatus(http.StatusCreated).Body)
	_, secret := tokenOf(t, owner, about, nil)
	restrict(t, w.client, w.ana, folder, "view", w.eva)
	refused(t, eva.PostJSON(about+"/embed/token", nil), http.StatusForbidden, "auth.forbidden")
	refused(t, eva.PutJSON(about+"/embed/sites", map[string]any{"embedOrigins": []string{}}), http.StatusForbidden, "auth.forbidden")
	refused(t, eva.Delete("/api/v1/embed-tokens/"+secret), http.StatusForbidden, "auth.forbidden")
	restrict(t, w.client, w.ana, folder, "view")
	refused(t, eva.Delete("/api/v1/embed-tokens/"+secret), http.StatusNotFound, "resource.not_found")
	lacks(t, eva.Get("/api/v1/embed-tokens").AssertOK().Body, secret)

	// Nor does anybody give away a number that they do not see.
	owner.PutJSON("/api/v1/datasources/"+w.source.ULID+"/access", map[string]any{"restricted": true}).AssertOK()
	refused(t, eva.PostJSON(timeline+"/embed/token", map[string]any{"numbers": true}), http.StatusForbidden, "auth.forbidden")
	tokenOf(t, eva, timeline, nil)
}

func TestATokenOfATimelineIsOfOneCustomer(t *testing.T) {
	a := openClientele(t, nil)
	timeline := timelinesURL + "/" + a.made(timelinesURL, map[string]any{"name": "Everybody"})
	for _, c := range []*customer{a.kilo, a.zulu} {
		bars := tableOf("region", "revenue")
		bars["display"] = map[string]any{"type": "bar"}
		card := a.made(widgets, map[string]any{"name": c.word + " bars", "kind": "model", "datasetUlid": c.dataset, "collectionUlid": c.collection, "spec": bars})
		a.made(timeline+"/events", map[string]any{"title": c.word + " record", "at": "2027-01-12", "widget": card, "point": c.word + "north"})
	}
	a.made(timeline+"/events", map[string]any{"title": "A holiday", "at": "2027-01-11"})
	page := embeddedAt(timeline)
	body := func(token string) string {
		t.Helper()

		return a.client.WithToken(token).Get(page).AssertOK().Body
	}
	kilo, _ := tokenOf(t, a.owner, timeline, map[string]any{"customerUlid": a.kilo.ulid, "numbers": true})
	contains(t, body(kilo), "kilo record")
	contains(t, body(kilo), "A holiday")
	a.silentAbout("the token of a customer", body(kilo), append(a.ofTheHouse(), "zulu")...)
	anybody, _ := tokenOf(t, a.owner, timeline, map[string]any{"numbers": true})
	contains(t, body(anybody), "A holiday")
	a.silentAbout("the token for anybody", body(anybody), "kilo", "zulu", a.ana.Organization.Name)
	refused(t, a.as(a.eva).PostJSON(timeline+"/embed/token", map[string]any{"customerUlid": a.zulu.ulid}), http.StatusUnprocessableEntity, "validation.failed")

	// A key of the API makes one for each customer, whatever the last one was for.
	bot := tests.Join(t, a.client, "key@keys.example.com", models.Admin, &a.ana.Organization)
	if err := model.Update(a.client.Context(), &bot.User, db.Values{"service": true}); err != nil {
		t.Fatal(err)
	}
	key := a.as(bot)
	for range 2 {
		for _, c := range []*customer{a.kilo, a.zulu} {
			tokenOf(t, key, timeline, map[string]any{"customerUlid": c.ulid})
		}
	}

	// The dashboard that one is about goes to another customer: the tokens stop, and only a person
	// makes one again.
	board := strings.TrimPrefix(a.kilo.board, dashboards+"/")
	theirs := timelinesURL + "/" + a.made(timelinesURL, map[string]any{"name": "Kilo", "dashboard": board})
	before, _ := tokenOf(t, key, theirs, nil)
	a.client.WithToken(before).Get(embeddedAt(theirs)).AssertOK()
	a.owner.PatchJSON(dashboards+"/"+board, map[string]any{"layout": showing()}).AssertOK()
	a.owner.PatchJSON(dashboards+"/"+board, map[string]any{"collectionUlid": a.zulu.collection, "confirmAccess": true}).AssertOK()
	refused(t, a.client.WithToken(before).Get(embeddedAt(theirs)), http.StatusUnauthorized, "embed.invalid_token")

	// Nobody outside sees anything of who is no longer a customer.
	a.owner.PostJSON(clients+"/"+a.kilo.ulid+"/archive", nil)
	refused(t, a.client.WithToken(kilo).Get(page), http.StatusUnauthorized, "embed.invalid_token")
}
