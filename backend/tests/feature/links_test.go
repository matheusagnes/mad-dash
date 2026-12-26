package feature_test

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"app/models"
	"app/tests"
)

type link struct {
	Token, URL                string
	Widget, LastDay           *string
	HasPassword, Over, Closed bool
	Visits                    int
}

func linked(t *testing.T, response *webtest.Response) link {
	t.Helper()
	var answer struct{ Data link }
	if err := json.Unmarshal([]byte(response.Body), &answer, json.MatchCaseInsensitiveNames(true)); err != nil || response.Status > 201 {
		t.Fatalf("got %d %s", response.Status, response.Body)
	}

	return answer.Data
}

// twoCards publishes a dashboard with two cards. Both have a filter called place, and only the
// second one has the filter called kind, whose name would tell what else there is.
func twoCards(t *testing.T, client *laraveltest.Client, as tests.Person) (board, first, second string) {
	t.Helper()
	_, dataset := modeled(t, client, as, connect(t, client, as, nil), sales())
	first, second = drawn(t, client, as, dataset), drawn(t, client, as, dataset)
	owner := client.WithToken(as.Token)
	owner.PatchJSON(widgets+"/"+first, map[string]any{"name": "First card"}).AssertOK()
	owner.PatchJSON(widgets+"/"+second, map[string]any{"name": "Second card"}).AssertOK()
	address := arranged(t, client, as, "The whole board")
	layout := showing(first, second)
	bound := func(keys ...string) map[string]any {
		bindings := map[string]any{"kind": map[string]string{"target": "ignore"}}
		for _, key := range keys {
			bindings[key] = map[string]string{"target": "field", "field": "region", "op": "="}
		}

		return bindings
	}
	items := layout["items"].([]any)
	items[0].(map[string]any)["bindings"], items[1].(map[string]any)["bindings"] = bound("place"), bound("place", "kind")
	layout["items"] = append(items, map[string]any{"kind": "text", "id": "n1", "text": "A secret note", "variant": "text", "x": 0, "y": 20, "w": 6, "h": 2})
	owner.PatchJSON(address, map[string]any{"description": "About everything", "layout": layout, "filters": []any{
		map[string]any{"key": "place", "label": "Place", "type": "text"}, map[string]any{"key": "kind", "label": "Hidden kind", "type": "text"},
	}}).AssertOK()
	owner.PostJSON(address+"/publish", nil).AssertOK()

	return strings.TrimPrefix(address, dashboards+"/"), first, second
}

func TestALinkOrATokenOfOneCardOpensNothingElse(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	board, first, second := twoCards(t, client, ana)
	owner, address := client.WithToken(ana.Token), dashboards+"/"+board
	of := map[string]any{"widget": first}

	whole := linked(t, owner.PostJSON(address+"/public-link", nil))
	single := linked(t, owner.PostJSON(address+"/public-link", of))
	if whole.Token == single.Token || single.Widget == nil || *single.Widget != first || whole.Widget != nil {
		t.Fatalf("got %+v and %+v", whole, single)
	}
	if again := linked(t, owner.PostJSON(address+"/public-link", of)); again.Token != single.Token {
		t.Error("the copies of the address stopped working")
	}
	if again := linked(t, owner.PostJSON(address+"/public-link", nil)); again.Token != whole.Token || again.Widget != nil {
		t.Errorf("the link of the dashboard is taken for the one of its card: %+v", again)
	}
	token, _ := issued(t, client, ana, board, of)

	type channel struct {
		visitor     *laraveltest.Client
		page, cards string
	}
	for name, c := range map[string]channel{
		"link":  {client, public + single.Token, public + single.Token},
		"token": {client.WithToken(token), embed + "/dashboards/" + board, embed},
	} {
		page := c.visitor.Get(c.page).AssertOK().Body
		contains(t, page, `"name":"First card"`)
		contains(t, page, `"single":true`)
		contains(t, page, `"key":"place"`)
		for _, hidden := range []string{second, "Second", "whole board", "About everything", "secret note", `"key":"kind"`, "Hidden kind"} {
			if strings.Contains(page, hidden) {
				t.Errorf("%s: the page tells %q: %s", name, hidden, page)
			}
		}
		contains(t, c.visitor.Get(c.cards+"/widgets/"+first+"/render").AssertOK().Body, `"label":"south"`)
		if body := c.visitor.Get(c.cards + "/widgets/" + first + "/render" + bySending("place", "north")).AssertOK().Body; name == "link" && strings.Contains(body, "south") {
			t.Errorf("%s: the filter did nothing: %s", name, body)
		}
		// One of the same dashboard and one that never existed are answered alike.
		for _, path := range []string{"/render", "/summary?column=revenue&reading={}"} {
			other, none := c.visitor.Get(c.cards+"/widgets/"+second+path), c.visitor.Get(c.cards+"/widgets/"+strings.Repeat("0", 26)+path)
			if other.Status < 400 || other.Status != none.Status || other.Body != none.Body {
				t.Errorf("%s: another card is told apart: %d %s and %d %s", name, other.Status, other.Body, none.Status, none.Body)
			}
		}
		filters := c.page + "/filters/"
		if other, none := c.visitor.Get(filters+"kind/options"), c.visitor.Get(filters+"nothing/options"); other.Status != none.Status || other.Body != none.Body {
			t.Errorf("%s: a filter of another card is told apart: %s and %s", name, other.Body, none.Body)
		}
	}
	contains(t, client.Get(public+whole.Token).AssertOK().Body, second)

	// A lock has to hold the card itself, and not another one.
	owner.PostJSON(address+"/embed-token", map[string]any{"params": map[string]string{"kind": "x"}}).AssertStatus(http.StatusCreated)
	refused(t, owner.PostJSON(address+"/embed-token", map[string]any{"widget": first, "params": map[string]string{"kind": "x"}}), http.StatusUnprocessableEntity, "validation.failed")
	for _, path := range []string{"/embed-token", "/public-link"} {
		refused(t, owner.PostJSON(address+path, map[string]any{"widget": strings.Repeat("0", 26)}), http.StatusNotFound, "resource.not_found")
	}

	// What is only in the draft is not seen, and a card that leaves the dashboard closes.
	owner.PatchJSON(widgets+"/"+first, map[string]any{"name": "Renamed"}).AssertOK()
	contains(t, client.Get(public+single.Token).AssertOK().Body, `"name":"First card"`)
	owner.PatchJSON(address, map[string]any{"layout": showing(second)}).AssertOK()
	client.Get(public + single.Token).AssertOK()
	owner.PostJSON(address+"/publish", nil).AssertOK()
	refused(t, client.Get(public+single.Token), http.StatusNotFound, "resource.not_found")
	links := owner.Get(address + "/public-links").AssertOK().Body
	contains(t, links, `"closed":true`)
	if strings.Contains(links, single.Token) || !strings.Contains(links, whole.Token) {
		t.Errorf("only the address that opens something is told: %s", links)
	}
	client.Get(public + whole.Token).AssertOK()

	owner.Delete(address + "/public-link?widget=" + first).AssertNoContent()
	client.Get(public + whole.Token).AssertOK()
	if body := owner.Get(address + "/public-links").AssertOK().Body; strings.Contains(body, first) {
		t.Errorf("the link is still there: %s", body)
	}
}

// The other card still has the filter, so the dashboard has it too.
func TestACardThatLosesTheFilterOfALockCloses(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	board, first, second := twoCards(t, client, ana)
	owner, address := client.WithToken(ana.Token), dashboards+"/"+board
	locked := func(more map[string]any) *laraveltest.Client {
		more["params"] = map[string]string{"place": "north"}
		token, _ := issued(t, client, ana, board, more)

		return client.WithToken(token)
	}
	latest, pinned := locked(map[string]any{"widget": first, "latest": true}), locked(map[string]any{"widget": first})
	whole := locked(map[string]any{"latest": true})
	page, card := embed+"/dashboards/"+board, embed+"/widgets/"+first
	paths := []string{page, card + "/render", card + "/summary?column=revenue&reading={}", page + "/filters/place/options"}
	onlyNorth := func(name string, visitor *laraveltest.Client) {
		t.Helper()
		if body := visitor.Get(card + "/render").AssertOK().Body; !strings.Contains(body, "north") || strings.Contains(body, "south") {
			t.Errorf("%s: the lock does not hold: %s", name, body)
		}
	}
	onlyNorth("latest", latest)
	onlyNorth("pinned", pinned)

	layout := showing(first, second)
	for i, target := range []map[string]string{{"target": "ignore"}, {"target": "field", "field": "region", "op": "="}} {
		layout["items"].([]any)[i].(map[string]any)["bindings"] = map[string]any{"place": target, "kind": map[string]string{"target": "ignore"}}
	}
	owner.PatchJSON(address, map[string]any{"layout": layout}).AssertOK()
	latest.Get(page).AssertOK() // it is only a draft
	owner.PostJSON(address+"/publish", nil).AssertOK()
	for _, path := range paths {
		refused(t, latest.Get(path), http.StatusUnauthorized, "embed.invalid_token")
	}
	onlyNorth("pinned", pinned)
	whole.Get(page).AssertOK()
	refused(t, owner.PostJSON(address+"/embed-token", map[string]any{"widget": first, "params": map[string]string{"place": "north"}}), http.StatusUnprocessableEntity, "validation.failed")
}

func TestAPasswordClosesALink(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	board, first, _ := twoCards(t, client, ana)
	owner, address := client.WithToken(ana.Token), dashboards+"/"+board+"/public-link"

	owner.PatchJSON("/api/v1/organizations/current", map[string]any{"locale": "es"}).AssertOK()

	for _, wrong := range []string{"short", strings.Repeat("ã", 37)} { // 74 bytes
		refused(t, owner.PostJSON(address, map[string]any{"password": wrong}), http.StatusUnprocessableEntity, "validation.failed")
	}
	made := owner.PostJSON(address, map[string]any{"password": "a long password"}).AssertStatus(http.StatusCreated)
	contains(t, made.Body, `"hasPassword":true`)
	token := linked(t, made).Token
	if stored := client.Find[models.PublicLink](1).Password; stored == nil || strings.Contains(*stored, "long") {
		t.Fatalf("the password is stored as it is: %v", stored)
	}
	routes := []string{"", "/widgets/" + first + "/render", "/widgets/" + first + "/summary?column=revenue&reading={}", "/filters/place/options", "/assistant?q=hi"}
	for _, path := range routes {
		answer := client.Get(public + token + path)
		refused(t, answer, http.StatusUnauthorized, "link.password_required")
		if strings.Contains(answer.Body, "board") {
			t.Errorf("the name is told before the password: %s", answer.Body)
		}
		contains(t, answer.Body, `"locale":"es"`) // what asks for the password has a language too
	}
	refused(t, client.PostJSON(public+token+"/downloads", map[string]any{"format": "csv"}), http.StatusUnauthorized, "link.password_required")
	refused(t, client.PostJSON(public+token+"/visits", nil), http.StatusUnauthorized, "link.password_required")

	unlock := func(password string) *webtest.Response {
		return client.PostJSON(public+token+"/unlock", map[string]any{"password": password})
	}
	keyOf := func() string {
		t.Helper()
		var answer struct{ Data struct{ Key string } }
		if err := json.Unmarshal([]byte(unlock("a long password").AssertOK().Body), &answer, json.MatchCaseInsensitiveNames(true)); err != nil {
			t.Fatal(err)
		}

		return answer.Data.Key
	}
	refused(t, unlock("another password"), http.StatusUnprocessableEntity, "link.password_wrong")
	refused(t, unlock(""), http.StatusUnprocessableEntity, "link.password_wrong")
	key := keyOf()
	with := func(key string) *webtest.Response { return client.WithHeader("X-Link-Key", key).Get(public + token) }
	with(key).AssertOK()
	end, sum, _ := strings.Cut(key, ".")
	for _, forged := range []string{"", "x", end, end + ".", "9" + end + "." + sum, end + "." + strings.Repeat("0", len(sum))} {
		refused(t, with(forged), http.StatusUnauthorized, "link.password_required")
	}

	client.Travel(13 * time.Hour)
	refused(t, with(key), http.StatusUnauthorized, "link.password_required")
	key = keyOf()
	owner.PostJSON(address, map[string]any{"password": "another password"}).AssertOK()
	refused(t, with(key), http.StatusUnauthorized, "link.password_required")
	contains(t, owner.PostJSON(address, map[string]any{"password": nil}).AssertOK().Body, `"hasPassword":false`)
	client.Get(public + token).AssertOK()
}

func TestGuessingThePasswordOfALinkIsSlow(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	board, _, _ := twoCards(t, client, ana)
	token := linked(t, client.WithToken(ana.Token).PostJSON(dashboards+"/"+board+"/public-link", map[string]any{"password": "a long password"})).Token
	from := func(address, password string) *webtest.Response {
		return client.WithIP(address).PostJSON(public+token+"/unlock", map[string]any{"password": password})
	}
	for range 5 {
		refused(t, from("203.0.113.1", "a wrong one"), http.StatusUnprocessableEntity, "link.password_wrong")
	}
	refused(t, from("203.0.113.1", "a long password"), http.StatusTooManyRequests, "auth.too_many_attempts")
	from("203.0.113.2", "a long password").AssertOK()

	// Many networks together are slow too.
	tried := 0
	for network := range 60 {
		for range 5 {
			if from(fmt.Sprintf("198.51.%d.1", network), "a wrong one").Status == http.StatusUnprocessableEntity {
				tried++
			}
		}
	}
	if tried > 200 {
		t.Errorf("%d passwords were tried in one hour", tried)
	}
	refused(t, from("192.0.2.1", "a long password"), http.StatusTooManyRequests, "auth.too_many_attempts")
}

func TestALinkEndsAfterItsLastDay(t *testing.T) {
	client := tests.New(t, nil)
	client.TravelTo(time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC))
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	board, _, _ := twoCards(t, client, ana)
	owner, address := client.WithToken(ana.Token), dashboards+"/"+board+"/public-link"
	owner.PatchJSON("/api/v1/organizations/current", map[string]any{"timezone": "America/Sao_Paulo"}).AssertOK()

	for _, wrong := range []string{"2027-01-09", "2027-02-31", "tomorrow", "2027-1-20"} {
		refused(t, owner.PostJSON(address, map[string]any{"lastDay": wrong}), http.StatusUnprocessableEntity, "validation.failed")
	}
	token := linked(t, owner.PostJSON(address, map[string]any{"lastDay": "2027-01-10", "password": "a long password"})).Token
	page := client.Get(public + token)
	refused(t, page, http.StatusUnauthorized, "link.password_required")

	// The day ends at the midnight of the organization, which is three hours later.
	client.TravelTo(time.Date(2027, 1, 11, 2, 59, 0, 0, time.UTC))
	refused(t, client.Get(public+token), http.StatusUnauthorized, "link.password_required")
	client.TravelTo(time.Date(2027, 1, 11, 3, 1, 0, 0, time.UTC))
	likeNone := func(state string) {
		t.Helper()
		never := client.Get(public + strings.Repeat("0", 64))
		for name, got := range map[string]*webtest.Response{
			"page":           client.Get(public + token),
			"right password": client.PostJSON(public+token+"/unlock", map[string]any{"password": "a long password"}),
			"wrong password": client.PostJSON(public+token+"/unlock", map[string]any{"password": "another password"}),
			"visit":          client.PostJSON(public+token+"/visits", nil),
		} {
			if got.Status != never.Status || got.Body != never.Body {
				t.Errorf("%s: a link that %s is told apart: %d %s and %d %s", name, state, got.Status, got.Body, never.Status, never.Body)
			}
		}
	}
	likeNone("is over")

	// It is still there to be given more days, at the same address.
	contains(t, owner.Get(address+"s").AssertOK().Body, `"over":true`)
	if again := linked(t, owner.PostJSON(address, map[string]any{"lastDay": nil, "password": nil})); again.Token != token || again.Over {
		t.Errorf("got %+v", again)
	}
	client.Get(public + token).AssertOK()
	owner.Delete(address).AssertNoContent()
	likeNone("was taken back")
}

func TestTheVisitsOfALinkAreOfPeopleOutside(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	board, _, _ := twoCards(t, client, ana)
	owner, address := client.WithToken(ana.Token), dashboards+"/"+board+"/public-link"
	token := linked(t, owner.PostJSON(address, nil)).Token
	visit := func(browser string, teams ...string) {
		t.Helper()
		client.WithHeader("User-Agent", browser).PostJSON(public+token+"/visits", map[string]any{"organizations": append([]string{}, teams...)}).AssertNoContent()
	}
	count := func(want int) {
		t.Helper()
		if got := linked(t, owner.Get(address)).Visits; got != want {
			t.Errorf("got %d visits, want %d", got, want)
		}
	}

	visit("one", ana.Organization.ULID)
	client.Get(public + token).AssertOK()
	count(0)
	visit("one", bia.Organization.ULID)
	visit("one")
	count(1)
	visit("two")
	count(2)
	client.Travel(2 * time.Minute)
	visit("one")
	count(3)
	contains(t, owner.Get(address).Body, `"lastVisitedAt":"`)
	refused(t, client.PostJSON(public+strings.Repeat("0", 64)+"/visits", nil), http.StatusNotFound, "resource.not_found")
}

func TestWhoMayMakeALinkToACard(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	board, first, _ := twoCards(t, client, ana)
	address := dashboards + "/" + board
	client.WithToken(ana.Token).PostJSON(address+"/public-link", map[string]any{"widget": first}).AssertStatus(http.StatusCreated)

	for who, status := range map[string]int{leo.Token: http.StatusForbidden, bia.Token: http.StatusNotFound} {
		as := client.WithToken(who)
		for _, answer := range []*webtest.Response{
			as.PostJSON(address+"/public-link", map[string]any{"widget": first}), as.Get(address + "/public-links"),
			as.Delete(address + "/public-link?widget=" + first),
			as.PostJSON(address+"/embed-token", map[string]any{"widget": first}),
		} {
			if answer.Status != status {
				t.Errorf("got %d %s, want %d", answer.Status, answer.Body, status)
			}
		}
	}
}

func TestOnlyTheSitesOfADashboardShowIt(t *testing.T) {
	client := tests.New(t, map[string]string{"MD_EMBED_ALLOWED_ORIGINS": "https://shop.example"})
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	board, _, _ := twoCards(t, client, ana)
	other, _, _ := twoCards(t, client, ana)
	owner := client.WithToken(ana.Token)
	owner.PutJSON(dashboards+"/"+other+"/share", map[string]any{"embedOrigins": []string{"https://erp.example"}}).AssertOK()
	shows := func(board, host string) *webtest.Response {
		token, _ := issued(t, client, ana, board, nil)

		return client.WithToken(token).Get(embed + "/dashboards/" + board + "?host=" + host)
	}
	shows(board, "https://shop.example").AssertOK()
	shows(other, "https://erp.example").AssertOK()
	for name, answer := range map[string]*webtest.Response{
		"a site that another dashboard has": shows(board, "https://erp.example"), "the usual one": shows(other, "https://shop.example"),
		"a name that ends alike": shows(board, "https://evil-shop.example"), "no name": shows(board, "null"),
	} {
		if answer.Status != http.StatusForbidden || !strings.Contains(answer.Body, "embed.site_not_allowed") || strings.Contains(answer.Body, "whole board") {
			t.Errorf("%s: got %d %s", name, answer.Status, answer.Body)
		}
	}
}

func TestThePagesOnlyRunWhatIsOurs(t *testing.T) {
	home := t.TempDir()
	for _, name := range []string{"index.html", "embed.html", "inside.html", "public.html", "embed-demo.html"} {
		if err := os.MkdirAll(filepath.Join(home, "frontend"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, "frontend", name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	client := tests.New(t, map[string]string{
		"APP_BASE_PATH": home, "MD_EMBED_ALLOWED_ORIGINS": "https://shop.example, https://x.example;script-src",
		"MD_CAPTCHA_PROVIDER": "turnstile", "MD_CAPTCHA_SITE_KEY": "a", "MD_CAPTCHA_SECRET": "b",
	})
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	board, _, _ := twoCards(t, client, ana)
	client.WithToken(ana.Token).PutJSON(dashboards+"/"+board+"/share", map[string]any{"embedOrigins": []string{"https://erp.example"}}).AssertOK()

	policy := func(path, from string) map[string]string {
		t.Helper()
		parts := map[string]string{}
		for _, part := range strings.Split(client.WithHeader("Referer", from).Get(path).AssertOK().Header.Get("Content-Security-Policy"), "; ") {
			name, value, _ := strings.Cut(part, " ")
			parts[name] = value
		}

		return parts
	}
	const captcha = " https://challenges.cloudflare.com"
	for path, scripts := range map[string]string{
		"/": "'self'" + captcha, "/dashboards/1": "'self'" + captcha, "/embed.html": "'self'", "/p/" + strings.Repeat("0", 64): "'self'", "/embed-demo.html": "'self'", "/inside.html": "'self'",
	} {
		if got := policy(path, "")["script-src"]; got != scripts {
			t.Errorf("%s runs scripts of %q, want %q", path, got, scripts)
		}
	}
	for at, want := range map[[2]string]string{
		{"/", "https://shop.example/a"}: "'self'",
		// Here a click gives a program the account of the person.
		{"/connect?client_id=1&host=https://erp.example", "https://shop.example/a"}: "'self'",
		{"/embed.html", ""}:                                           "'self' https://shop.example",
		{"/embed.html", "https://erp.example/a?b"}:                    "'self' https://shop.example https://erp.example",
		{"/embed.html?host=https://erp.example", ""}:                  "'self' https://shop.example https://erp.example",
		{"/inside.html?host=https://erp.example", ""}:                 "'self' https://shop.example https://erp.example",
		{"/inside.html?host=https://evil.example", ""}:                "'self' https://shop.example",
		{"/embed.html?host=https://evil.example", ""}:                 "'self' https://shop.example",
		{"/embed.html?host=https://erp.example%3Bscript-src%20*", ""}: "'self' https://shop.example",
	} {
		if got := policy(at[0], at[1])["frame-ancestors"]; got != want {
			t.Errorf("%v may be shown by %q, want %q", at, got, want)
		}
	}
}
