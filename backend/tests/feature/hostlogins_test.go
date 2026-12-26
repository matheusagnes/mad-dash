package feature_test

import (
	"encoding/json/v2"
	"fmt"
	stdmaps "maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/access"
	"app/models"
	"app/tests"
)

const (
	hosts   = "/api/v1/sso/host-logins"
	embedIn = "/api/embed/v1/session"
	nowhere = "01hzzzzzzzzzzzzzzzzzzzzzzz"
)

// hosting is an own system of the organization, with the secret that it signs with.
type hosting struct {
	t            *testing.T
	client       *laraveltest.Client
	ulid, secret string
	signed       int
}

func (a *clientele) host(t *testing.T, more map[string]any) *hosting {
	t.Helper()
	body := map[string]any{"name": "Portal", "addsPeople": true, "can": models.HostAbilities}
	stdmaps.Copy(body, more)

	return hosted(t, a.client, a.owner, body)
}

func hosted(t *testing.T, client, admin *laraveltest.Client, body map[string]any) *hosting {
	t.Helper()
	made := admin.PostJSON(hosts, body).AssertStatus(http.StatusCreated)
	h := &hosting{t: t, client: client, ulid: field(t, made, "data", "ulid"), secret: field(t, made, "data", "secret")}
	if h.secret == "" {
		t.Fatal("there is no secret")
	}

	return h
}

// says signs a session of a page for somebody, with some claims in the place of the usual ones. A
// nil one is not sent.
func (h *hosting) says(email string, other map[string]any) string {
	h.t.Helper()
	h.signed++
	now := h.client.Now()
	claims := map[string]any{
		"aud": "embed", "jti": fmt.Sprintf("%s-%d", h.ulid, h.signed), "iat": now.Unix(), "exp": now.Add(2 * time.Minute).Unix(),
		"email": email, "name": "Somebody",
	}
	for name, value := range other {
		if claims[name] = value; value == nil {
			delete(claims, name)
		}
	}

	return h.sign(jose.HS256, []byte(h.secret), h.ulid, claims)
}

func (h *hosting) sign(algorithm jose.SignatureAlgorithm, key []byte, id string, claims map[string]any) string {
	h.t.Helper()
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: algorithm, Key: key}, (&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", id))
	if err != nil {
		h.t.Fatal(err)
	}
	body, err := json.Marshal(claims)
	if err != nil {
		h.t.Fatal(err)
	}
	signed, err := signer.Sign(body)
	if err != nil {
		h.t.Fatal(err)
	}
	text, err := signed.CompactSerialize()
	if err != nil {
		h.t.Fatal(err)
	}

	return text
}

// opens gives the client of the session that the page gets.
func (h *hosting) opens(email string, other map[string]any) *laraveltest.Client {
	h.t.Helper()
	opened := h.client.PostJSON(embedIn, map[string]any{"jwt": h.says(email, other)}).AssertStatus(http.StatusCreated)

	return h.client.WithToken(field(h.t, opened, "data", "token"))
}

func (h *hosting) refuses(why, signature, reason string) {
	h.t.Helper()
	refused(h.t, h.client.PostJSON(embedIn, map[string]any{"jwt": signature}), http.StatusUnauthorized, "embed.invalid_token")
	if reason == "" {
		return
	}
	row, err := model.Query[models.HostLogin]().WhereEq("ulid", h.ulid).First(h.client.Context())
	if err != nil {
		h.t.Fatal(err)
	}
	if row.LastRefusal == nil || *row.LastRefusal != reason {
		h.t.Errorf("%s: the administrators read %v, not %q", why, row.LastRefusal, reason)
	}
}

func TestAPageOfAnotherSystemOpensForWhoItSays(t *testing.T) {
	a := openClientele(t, nil)
	h := a.host(t, nil)
	for reference, code := range map[string]any{a.kilo.ulid: nil, "K-1": "K-1"} {
		if code != nil {
			a.owner.PatchJSON(clients+"/"+a.kilo.ulid, map[string]any{"code": code}).AssertOK()
		}
		email := strings.ToLower(reference) + "@new.example.com"
		mia := h.opens(email, map[string]any{"customer": reference, "can": []string{"browse"}})
		contains(t, mia.Get(a.kilo.board).AssertOK().Body, a.kilo.card)
		mia.Get(rendered(a.kilo.card, a.kilo.board)).AssertOK()
		body := mia.Get(dashboards).AssertOK().Body
		contains(t, body, "kilo board")
		a.silentAbout("the list in a page", body, "zulu", "housekeeping")
		me := mia.Get("/api/v1/auth/me").AssertOK().Body
		contains(t, me, `"role":"viewer"`)
		contains(t, me, `"can":["browse"]`)
		contains(t, me, `"downloads":false`)
		a.silentAbout("who is in a page", me, "zulu")
	}
	// Somebody of the organization is not of a customer, and reads what a reader does.
	eva := h.opens(a.eva.User.Email, map[string]any{"can": []string{"browse"}})
	contains(t, eva.Get(dashboards).AssertOK().Body, "kilo board")
	contains(t, eva.Get("/api/v1/auth/me").AssertOK().Body, `"role":"viewer"`)
	refused(t, eva.PatchJSON(a.kilo.board, map[string]any{"name": "Mine"}), http.StatusNotFound, "resource.not_found")
	refused(t, eva.Get("/api/v1/datasources"), http.StatusNotFound, "resource.not_found")

	list := a.owner.Get(hosts).AssertOK().Body
	contains(t, list, `"name":"Portal"`)
	lacks(t, list, h.secret)
	lacks(t, list, `"lastUsedAt":null`)
}

func TestWhatAPageMayNotOpen(t *testing.T) {
	a := openClientele(t, nil)
	h := a.host(t, map[string]any{"can": []string{"browse"}})
	kilo := map[string]any{"customer": a.kilo.ulid}
	with := func(more map[string]any) map[string]any {
		claims := stdmaps.Clone(kilo)
		stdmaps.Copy(claims, more)

		return claims
	}
	now := a.client.Now()
	at := func(d time.Duration) int64 { return now.Add(d).Unix() }

	once := h.says(a.pia.User.Email, kilo)
	a.client.PostJSON(embedIn, map[string]any{"jwt": once}).AssertStatus(http.StatusCreated)
	h.refuses("the same twice", once, "used")
	h.refuses("an old one", h.says(a.pia.User.Email, with(map[string]any{"iat": at(-10 * time.Minute), "exp": at(-6 * time.Minute)})), "expired")
	h.refuses("one for a day", h.says(a.pia.User.Email, with(map[string]any{"exp": at(24 * time.Hour)})), "too_long")
	h.refuses("one of tomorrow", h.says(a.pia.User.Email, with(map[string]any{"iat": at(time.Hour), "exp": at(61 * time.Minute)})), "clock")
	for _, name := range []string{"jti", "iat", "exp", "email"} {
		h.refuses("without "+name, h.says(a.pia.User.Email, with(map[string]any{name: nil})), "incomplete")
	}
	h.refuses("for the studio", h.says(a.pia.User.Email, with(map[string]any{"aud": "studio"})), "not_allowed")
	h.refuses("more than it may", h.says(a.pia.User.Email, with(map[string]any{"can": []string{"browse", "downloads"}})), "not_allowed")
	h.refuses("a customer that is not there", h.says(a.pia.User.Email, map[string]any{"customer": nowhere}), "customer")
	h.refuses("an owner", h.says(a.ana.User.Email, nil), "refused")
	h.refuses("somebody of the organization as of a customer", h.says(a.eva.User.Email, kilo), "refused")
	h.refuses("somebody of a customer as of the organization", h.says(a.pia.User.Email, nil), "refused")
	outsider := tests.Join(t, a.client, "zoe@elsewhere.example.com", models.Owner, nil)
	h.refuses("somebody of another organization", h.says(outsider.User.Email, kilo), "elsewhere")

	// What this server did not really sign with leaves no reason, for that would be written by anybody.
	claims := map[string]any{"aud": "embed", "jti": "x", "iat": at(0), "exp": at(time.Minute), "email": a.pia.User.Email, "customer": a.kilo.ulid}
	h.refuses("another secret", h.sign(jose.HS256, []byte(strings.Repeat("x", 64)), h.ulid, claims), "")
	h.refuses("another algorithm", h.sign(jose.HS512, []byte(h.secret), h.ulid, claims), "")
	h.refuses("no system", h.sign(jose.HS256, []byte(h.secret), nowhere, claims), "")
	h.refuses("nothing", "", "")
	body := strings.Split(h.sign(jose.HS256, []byte(h.secret), h.ulid, claims), ".")
	h.refuses("no algorithm", "eyJhbGciOiJub25lIiwia2lkIjoiIn0."+body[1]+".", "")

	// A system of another organization opens its own, and nothing of this one.
	theirs := hosted(t, a.client, a.client.WithToken(outsider.Token), map[string]any{"name": "Theirs", "addsPeople": true, "can": []string{"browse"}})
	theirs.refuses("a customer of another organization", theirs.says("new@elsewhere.example.com", kilo), "customer")
	theirs.refuses("a member of another organization", theirs.says(a.pia.User.Email, nil), "elsewhere")
	refused(t, theirs.opens("new@elsewhere.example.com", map[string]any{"can": []string{"browse"}}).Get(a.kilo.board), http.StatusNotFound, "resource.not_found")
	refused(t, a.client.WithToken(outsider.Token).PutJSON(hosts+"/"+h.ulid, map[string]any{"enabled": false}), http.StatusNotFound, "resource.not_found")
	refused(t, a.client.WithToken(outsider.Token).Delete(hosts+"/"+h.ulid), http.StatusNotFound, "resource.not_found")

	// One that adds nobody only takes whoever is there, and does not move them to another customer.
	closed := a.host(t, map[string]any{"addsPeople": false})
	closed.refuses("somebody new", closed.says("new@one.example.com", kilo), "unknown")
	closed.refuses("the customer of somebody else", closed.says(a.quin.User.Email, kilo), "customer")
	closed.opens(a.pia.User.Email, kilo).Get(a.kilo.board).AssertOK()
	refused(t, a.as(a.eva).Get(hosts), http.StatusForbidden, "auth.forbidden")
	refused(t, a.as(a.pia).Get(hosts), http.StatusNotFound, "resource.not_found")
}

// TestAPageShowsOneCustomer is about Ruth, who is of both and opened the page of Kilo.
func TestAPageShowsOneCustomer(t *testing.T) {
	a := openClientele(t, nil)
	h := a.host(t, nil)
	ruth := h.opens(a.ruth.User.Email, map[string]any{"customer": a.kilo.ulid, "can": models.HostAbilities})
	for _, client := range []*laraveltest.Client{ruth, ruth.WithHeader("X-Customer", a.zulu.ulid), ruth.WithHeader("X-Customer", a.kilo.ulid)} {
		for _, address := range []string{
			"/api/v1/auth/me", "/api/v1/organizations/current", dashboards, "/api/v1/collections", "/api/v1/search?q=board", "/api/v1/governance/home",
			"/api/v1/governance/recents", "/api/v1/governance/favorites", "/api/v1/governance/pins", a.kilo.board,
		} {
			a.silentAbout(address, client.Get(address).AssertOK().Body, "zulu", "housekeeping")
		}
		for _, address := range []string{
			a.zulu.board, rendered(a.zulu.card, a.zulu.board), "/api/v1/collections/" + a.zulu.collection, a.inside,
		} {
			refused(t, client.Get(address), http.StatusNotFound, "resource.not_found")
		}
		refused(t, client.PostJSON(a.zulu.board+"/exports", map[string]any{"locale": "en"}), http.StatusNotFound, "resource.not_found")
	}
	// Her own session still has both.
	contains(t, a.as(a.ruth).Get(dashboards).AssertOK().Body, "zulu board")

	// Archiving ends it, and opening the customer again does not bring it back.
	a.owner.PostJSON(clients+"/"+a.kilo.ulid+"/archive", nil).AssertOK()
	refused(t, ruth.Get(a.kilo.board), http.StatusUnauthorized, "auth.unauthenticated")
	h.refuses("an archived customer", h.says(a.ruth.User.Email, map[string]any{"customer": a.kilo.ulid}), "customer")
	a.owner.PostJSON(clients+"/"+a.kilo.ulid+"/reopen", nil).AssertOK()
	refused(t, ruth.Get(a.kilo.board), http.StatusUnauthorized, "auth.unauthenticated")

	// Whoever is taken out of the customer loses it too, while they are still of another.
	again := h.opens(a.ruth.User.Email, map[string]any{"customer": a.zulu.ulid})
	again.Get(a.zulu.board).AssertOK()
	a.owner.Delete(clients + "/" + a.zulu.ulid + "/people/" + a.ruth.User.ULID).AssertStatus(http.StatusNoContent)
	refused(t, again.Get(a.zulu.board), http.StatusNotFound, "resource.not_found")
}

// TestARouteIsClosedToAPageUntilItIsGiven walks every route with a session that was given nothing, and
// with one that was given each thing.
func TestARouteIsClosedToAPageUntilItIsGiven(t *testing.T) {
	a := openClientele(t, map[string]string{"MD_AUTH_PER_MINUTE": "1000"})
	h := a.host(t, nil)
	names := map[string]string{}
	for _, route := range tests.Routes(t) {
		for _, method := range route.Methods {
			names[method+" "+route.URI] = route.Name
		}
	}
	for _, can := range append([]string{""}, models.HostAbilities...) {
		given := []string{}
		if can != "" {
			given = append(given, can)
		}
		for who, claims := range map[string]map[string]any{
			a.pia.User.Email: {"customer": a.kilo.ulid, "can": given}, a.eva.User.Email: {"can": given},
		} {
			client, reached := h.opens(who, claims), 0
			var theirs []string // the people of a customer never ask nor edit, whatever the system says
			if can != "" && (who == a.eva.User.Email || can != models.CanAsk && can != models.CanEdit) {
				theirs = access.ForPages[can]
			}
			eachRoute(t, "/api/v1/", func(route, method, address string) {
				name := names[route]
				if slices.Contains(open, route) {
					return
				}
				if slices.Contains(access.ForPages[""], name) || slices.Contains(theirs, name) {
					reached++

					return
				}
				a.client.Travel(time.Second)
				request, _ := http.NewRequest(method, address, strings.NewReader("{}"))
				request.Header.Set("Content-Type", "application/json")
				request.Header.Set("Accept", "application/json")
				if answer := client.Do(request); answer.Status != http.StatusNotFound {
					t.Errorf("%s (%s) answers %d in a page with %q: %.200s", route, name, answer.Status, can, answer.Body)
				}
			})
			if want := len(access.ForPages[""]) + len(theirs); reached != want {
				t.Errorf("%d of the %d routes of %q exist for %s", reached, want, can, who)
			}
		}
	}
	// What says who sees something, or reaches a database, is only of the studio.
	closed := []string{
		"datasources", "schema", "sso", "scim", "members", "invitations", "groups", "grants", "access", "row", "api-keys", "tokens", "share", "public-link",
		"embed-token", "integration", "letterheads", "customers", "audit", "settings", "copies", "sql", "destroy", "rollback",
	}
	personal := []string{
		"v1.dashboards.chosen-filters.destroy", "v1.governance.favorites.destroy", "v1.exports.destroy",
		"v1.dashboards.notices.subscription.destroy", "v1.dashboards.notices.alerts.destroy",
	}
	for can, routes := range access.ForPages {
		for _, name := range routes {
			if !slices.Contains(personal, name) && slices.ContainsFunc(strings.Split(name, "."), func(part string) bool { return slices.Contains(closed, part) }) {
				t.Errorf("%q opens %s in a page", can, name)
			}
		}
		if can != "" && !slices.Contains(models.HostAbilities, can) {
			t.Errorf("%q cannot be given", can)
		}
		if can == models.CanAsk || can == models.CanEdit {
			continue // never for them
		}
		for _, name := range routes {
			if !strings.HasPrefix(name, "v1.auth.") && !slices.Contains(access.ForCustomers, name) {
				t.Errorf("%s is closed to the people of the customers", name)
			}
		}
	}
}

// TestAPageAsksAndEditsOnlyForWhoMay is about Eva, who edits and takes care of Kilo.
func TestAPageAsksAndEditsOnlyForWhoMay(t *testing.T) {
	a := openClientele(t, map[string]string{"MD_AUTH_PER_MINUTE": "1000"})
	h := a.host(t, nil)
	can := func(what ...string) map[string]any { return map[string]any{"can": what} }
	question := func(more map[string]any) map[string]any {
		body := map[string]any{"name": "Asked there", "kind": "model", "datasetUlid": a.kilo.dataset, "spec": tableOf("region", "revenue")}
		stdmaps.Copy(body, more)

		return body
	}
	nobody := func(who string, client *laraveltest.Client) {
		t.Helper()
		me := client.Get("/api/v1/auth/me").AssertOK().Body
		contains(t, me, `"role":"viewer"`)
		lacks(t, me, `"edit"`)
		for what, answer := range map[string]*webtest.Response{
			"a dashboard": client.PatchJSON(a.kilo.board, map[string]any{"name": "Changed"}), "a publication": client.PostJSON(a.kilo.board+"/publish", nil),
			"a card": client.PostJSON(widgets, question(nil)), "a new dashboard": client.PostJSON(dashboards, map[string]any{"name": "New"}),
		} {
			if answer.Status != http.StatusNotFound {
				t.Errorf("%s changes %s: %d %s", who, what, answer.Status, answer.Body)
			}
		}
	}

	eva := h.opens(a.eva.User.Email, can("ask", "edit"))
	me := eva.Get("/api/v1/auth/me").AssertOK().Body
	contains(t, me, `"role":"editor"`)
	contains(t, me, `"can":["ask","edit"]`)
	contains(t, me, `"abilities":[]`)
	eva.PostJSON(widgets+"/preview", question(nil)).AssertOK()
	made := ulidOf(t, eva.PostJSON(widgets, question(map[string]any{"collectionUlid": a.kilo.collection})).AssertStatus(http.StatusCreated).Body)
	contains(t, eva.Get(widgets+"/"+made).AssertOK().Body, `"dimensions"`)
	eva.PatchJSON(widgets+"/"+made, map[string]any{"spec": tableOf("region", "")}).AssertOK()
	board := a.kilo.board
	eva.PatchJSON(board, map[string]any{"name": "kilo renamed", "layout": showing(made)}).AssertOK()
	lacks(t, a.as(a.pia).Get(board).AssertOK().Body, made) // it is a draft until somebody publishes it
	eva.PostJSON(board+"/publish", nil).AssertOK()
	contains(t, a.as(a.pia).Get(board).AssertOK().Body, made)
	eva.PostJSON(dashboards, map[string]any{"name": "Made there", "collectionUlid": a.kilo.collection}).AssertStatus(http.StatusCreated)

	// SQL is neither written nor read there, nor the tables that a model is made of.
	typed := a.made(widgets, map[string]any{
		"name": "Typed", "kind": "sql", "dataSourceUlid": a.kilo.source.ULID, "collectionUlid": a.kilo.collection,
		"spec": map[string]any{"sql": "SELECT region FROM orders", "display": map[string]any{"type": "table"}},
	})
	shown := eva.Get(widgets + "/" + typed).AssertOK().Body
	lacks(t, shown, "SELECT")
	contains(t, shown, `"withheld":true`)
	contains(t, a.as(a.eva).Get(widgets+"/"+typed).AssertOK().Body, "SELECT")
	// Only the text is withheld: whoever sees the dashboard sees the rows, there as in the studio.
	eva.PatchJSON(board, map[string]any{"layout": showing(made, typed)}).AssertOK()
	eva.PostJSON(board+"/publish", nil).AssertOK()
	reads := h.opens(a.pia.User.Email, map[string]any{"customer": a.kilo.ulid})
	for who, client := range map[string]*laraveltest.Client{"an editor": eva, "somebody of the customer": reads} {
		drawn := client.Get(widgets + "/" + typed + "/render?dash=" + strings.TrimPrefix(board, dashboards+"/")).AssertOK().Body
		lacks(t, drawn, "SELECT")
		if !strings.Contains(string(drawn), `"rows":[{`) {
			t.Errorf("%s does not see the rows of a card made with SQL: %.300s", who, drawn)
		}
	}
	for _, address := range []string{"/api/v1/datasets", "/api/v1/datasets/" + a.kilo.dataset} {
		body := eva.Get(address).AssertOK().Body
		contains(t, body, `"name":"revenue"`)
		lacks(t, body, "orders")
		lacks(t, body, `"column"`)
	}
	written := map[string]any{"kind": "sql", "dataSourceUlid": a.kilo.source.ULID, "datasetUlid": nil, "spec": map[string]any{"sql": "SELECT 1 AS one", "display": map[string]any{"type": "table"}}}
	joined := tableOf("region", "revenue")
	joined["query"].(map[string]any)["joins"] = []any{map[string]any{"source": map[string]any{"table": "orders"}, "name": "other", "on": []any{map[string]any{"left": "region", "right": "region"}}}}
	for what, answer := range map[string]*webtest.Response{
		"trying SQL":              eva.PostJSON(widgets+"/preview", question(written)),
		"saving SQL":              eva.PostJSON(widgets, question(written)),
		"turning a card into SQL": eva.PatchJSON(widgets+"/"+made, written),
		"changing SQL":            eva.PatchJSON(widgets+"/"+typed, map[string]any{"spec": map[string]any{"sql": "SELECT 1 AS one", "display": map[string]any{"type": "table"}}}),
		"trying a table":          eva.PostJSON(widgets+"/preview", question(map[string]any{"datasetUlid": nil, "dataSourceUlid": a.kilo.source.ULID, "table": "orders"})),
		"the fields of a table":   eva.Get("/api/v1/questions/source?table=orders&dataSource=" + a.kilo.source.ULID),
		"trying a joined table":   eva.PostJSON(widgets+"/preview", question(map[string]any{"spec": joined})),
		"saving a joined table":   eva.PostJSON(widgets, question(map[string]any{"spec": joined})),
		"moving a dashboard":      eva.PatchJSON(board, map[string]any{"collectionUlid": nil, "confirmAccess": true}),
		"moving a card":           eva.PatchJSON(widgets+"/"+made, map[string]any{"collectionUlid": nil, "confirmAccess": true}),
		"giving a card away":      eva.PatchJSON(widgets+"/"+made, map[string]any{"ownerUlid": a.bob.User.ULID}),
	} {
		if answer.Status != http.StatusForbidden {
			t.Errorf("%s answers %d: %.200s", what, answer.Status, answer.Body)
		}
	}
	for _, address := range []string{a.zulu.board, widgets + "/" + a.zulu.card, "/api/v1/datasets/" + a.zulu.dataset} {
		refused(t, eva.Get(address), http.StatusNotFound, "resource.not_found")
	}
	refused(t, eva.PatchJSON(a.zulu.board, map[string]any{"name": "Changed"}), http.StatusNotFound, "resource.not_found")

	// One without the other.
	asking := h.opens(a.eva.User.Email, can("ask"))
	asking.PostJSON(widgets+"/preview", question(nil)).AssertOK()
	nobody("somebody who only asks", asking)
	refused(t, h.opens(a.eva.User.Email, can("edit")).PostJSON(widgets+"/preview", question(nil)), http.StatusNotFound, "resource.not_found")

	// Whoever does not edit in the studio does not edit there, nor who stops editing meanwhile.
	reader := tests.Join(t, a.client, "rita@staff.example.com", models.Viewer, &a.ana.Organization)
	nobody("a reader", h.opens(reader.User.Email, can("ask", "edit")))
	pia := h.opens(a.pia.User.Email, map[string]any{"customer": a.kilo.ulid, "can": []string{"ask", "edit"}})
	nobody("somebody of a customer", pia)
	refused(t, pia.PostJSON(widgets+"/preview", question(nil)), http.StatusNotFound, "resource.not_found")
	refused(t, pia.Get("/api/v1/datasets"), http.StatusNotFound, "resource.not_found")
	if _, err := db.Table("organization_user").WhereEq("user_id", a.eva.User.ID).Update(a.client.Context(), db.Values{"role": models.Viewer}); err != nil {
		t.Fatal(err)
	}
	nobody("who does not edit any more", eva)
}

func TestChangingASystemEndsWhatItOpened(t *testing.T) {
	a := openClientele(t, nil)
	h := a.host(t, map[string]any{"opensStudio": true})
	opened := func() *laraveltest.Client {
		t.Helper()
		client := h.opens(a.pia.User.Email, map[string]any{"customer": a.kilo.ulid, "can": []string{"browse"}})
		client.Get(dashboards).AssertOK()

		return client
	}
	over := func(client *laraveltest.Client) {
		t.Helper()
		refused(t, client.Get("/api/v1/auth/me"), http.StatusUnauthorized, "auth.unauthenticated")
	}
	first := opened()
	a.owner.PutJSON(hosts+"/"+h.ulid, map[string]any{"name": "Another name"}).AssertOK()
	first.Get(dashboards).AssertOK()
	a.owner.PutJSON(hosts+"/"+h.ulid, map[string]any{"can": []string{"downloads"}}).AssertOK()
	over(first)
	a.owner.PutJSON(hosts+"/"+h.ulid, map[string]any{"can": []string{"browse"}}).AssertOK()
	second := opened()
	a.owner.PutJSON(hosts+"/"+h.ulid, map[string]any{"enabled": false}).AssertOK()
	over(second)
	h.refuses("one that was turned off", h.says(a.pia.User.Email, map[string]any{"customer": a.kilo.ulid}), "")
	a.owner.PutJSON(hosts+"/"+h.ulid, map[string]any{"enabled": true}).AssertOK()
	third, inStudio := opened(), a.client.WithToken(h.studio(a.carl.User.Email))
	inStudio.Get("/api/v1/auth/me").AssertOK()
	a.owner.Delete(hosts + "/" + h.ulid).AssertStatus(http.StatusNoContent)
	over(third)
	over(inStudio)
	if left, err := db.Table("host_logins").Count(a.client.Context()); err != nil || left != 0 {
		t.Errorf("%d systems are left (%v)", left, err)
	}

	short := a.host(t, nil).opens(a.pia.User.Email, map[string]any{"customer": a.kilo.ulid})
	a.client.Travel(59 * time.Minute)
	short.Get("/api/v1/auth/me").AssertOK()
	a.client.Travel(2 * time.Minute)
	over(short)
}

// studio signs in with a form, and gives the token that the browser is sent back with.
func (h *hosting) studio(email string) string {
	h.t.Helper()
	name, value := h.sends(h.says(email, map[string]any{"aud": "studio"}))
	if name != "token" {
		h.t.Fatalf("the studio answers %s=%s", name, value)
	}

	return value
}

func (h *hosting) sends(signature string) (name, value string) {
	h.t.Helper()
	answer := h.client.Post("/api/v1/auth/host", url.Values{"jwt": {signature}})
	_, fragment, _ := strings.Cut(answer.Header.Get("Location"), "/sso/callback#")
	name, value, _ = strings.Cut(fragment, "=")
	value, _ = url.PathUnescape(value)

	return name, value
}

func TestSigningInToTheStudioOnTheWordOfASystem(t *testing.T) {
	a := openClientele(t, nil)
	h := a.host(t, map[string]any{"opensStudio": true})
	eva := a.client.WithToken(h.studio(a.eva.User.Email))
	contains(t, eva.Get("/api/v1/auth/me").AssertOK().Body, `"role":"editor"`)
	eva.PatchJSON(a.kilo.board, map[string]any{"name": "kilo board again"}).AssertOK()

	// What a page gets in a browser does not open the studio.
	for why, signature := range map[string]string{
		"the one of a page": h.says(a.eva.User.Email, nil),
		"an owner":          h.says(a.ana.User.Email, map[string]any{"aud": "studio"}),
		"nothing":           "",
	} {
		if name, value := h.sends(signature); name != "error" || value != "sso.failed" {
			t.Errorf("%s: got %s=%s", why, name, value)
		}
	}
	plain := a.host(t, nil)
	if name, _ := plain.sends(plain.says(a.eva.User.Email, map[string]any{"aud": "studio"})); name != "error" {
		t.Error("a system that is only for pages signed in to the studio")
	}
	if got := lines(t, a.client, a.ana, "action=signed_in"); len(got) == 0 || got[0].Details["method"] != "host" {
		t.Errorf("got %+v", got)
	}
}

// TestWhatASystemSaysOfSomebodyChoosesTheirRows, and it is said again each time.
func TestWhatASystemSaysOfSomebodyChoosesTheirRows(t *testing.T) {
	a := openClientele(t, nil)
	h := a.host(t, nil)
	h.opens(a.eva.User.Email, map[string]any{"attributes": map[string]any{"region": []string{"south"}, "Not a name": "x", "level": 3}})
	address := "/api/v1/organizations/members/" + a.eva.User.ULID + "/attributes"
	body := a.owner.Get(address).AssertOK().Body
	contains(t, body, "south")
	lacks(t, body, "Not a name")
	h.opens(a.eva.User.Email, nil)
	lacks(t, a.owner.Get(address).AssertOK().Body, "south")
}

// TestAPageShowsEveryCardOfADashboard has one card of each kind that reads something of its own.
func TestAPageShowsEveryCardOfADashboard(t *testing.T) {
	a := openClientele(t, map[string]string{"MD_AUTH_PER_MINUTE": "1000"})
	openWorld(a.client)
	h := a.host(t, nil)
	areas := a.made(regions, map[string]any{
		"name": "Areas of kilo", "property": "area", "file": strings.ReplaceAll(strings.ReplaceAll(areas, "North", "kilonorth"), `,"owner":"someone"`, ""),
	})
	mapped := tableOf("region", "revenue")
	mapped["display"] = map[string]any{"type": "map_br", "style": map[string]any{"region": areas}}
	atlas := a.made(widgets, map[string]any{"name": "Atlas", "kind": "model", "datasetUlid": a.kilo.dataset, "collectionUlid": a.kilo.collection, "spec": mapped})
	number := tableOf("region", "revenue")
	number["query"].(map[string]any)["dimensions"] = []any{}
	number["display"] = map[string]any{"type": "kpis"}
	metric := a.made(widgets, map[string]any{"name": "Revenue", "kind": "model", "datasetUlid": a.kilo.dataset, "collectionUlid": a.kilo.collection, "spec": number})
	money := func(id, quote string) map[string]any {
		return map[string]any{"kind": "text", "id": id, "variant": "live", "live": map[string]any{"quotes": []string{quote}}, "x": 0, "y": 40, "w": 4, "h": 3}
	}
	layout := showing(atlas, metric)
	layout["items"] = append(layout["items"].([]any), sheetOf("goals"), money("money", "usd"), passage("said", "We sold {{sales.s1.total}}."))
	layout["figures"] = []any{map[string]any{"key": "sales", "widget": a.kilo.card}}
	board := a.kilo.board
	a.owner.PatchJSON(board, map[string]any{"layout": layout}).AssertOK()
	a.owner.PostJSON(board+"/publish", nil).AssertOK()
	layout["items"] = append(layout["items"].([]any), money("later", "eur"))
	a.owner.PatchJSON(board, map[string]any{"layout": layout}).AssertOK()

	pia := h.opens(a.pia.User.Email, map[string]any{"customer": a.kilo.ulid, "can": []string{}})
	eva := h.opens(a.eva.User.Email, map[string]any{"can": []string{"edit"}})
	for who, client := range map[string]*laraveltest.Client{
		"a page of the customer": pia, "a page of the team": eva, "the customer in the studio": a.as(a.pia), "a reader without anything given": h.opens(a.eva.User.Email, map[string]any{"can": []string{}}),
	} {
		t.Run(who, func(t *testing.T) {
			shown := client.Get(board).AssertOK().Body
			contains(t, shown, `{"A":"Total","B":30}`)
			if who != "a page of the team" { // which may change them
				lacks(t, shown, "SUM(")
			}
			contains(t, client.Get(rendered(atlas, board)).AssertOK().Body, `"name":"kilonorth"`)
			contains(t, client.Get(rendered(metric, board)).AssertOK().Body, "35")
			numbersOf(t, client.Get(board+"/figures"+inEnglish)).expect(t, who, map[string]string{"sales.s1.total": "35"})
			contains(t, client.Get(board+"/live/money?locale=pt-BR").AssertOK().Body, `"value":"5.2"`)
			for _, other := range []string{"/live/later", "/live/goals", "/live/none"} { // of the draft, of another kind, of nobody
				refused(t, client.Get(board+other), http.StatusNotFound, "resource.not_found")
			}
			refused(t, client.Get(a.zulu.board+"/live/money"), http.StatusNotFound, "resource.not_found")
			refused(t, client.Get(a.zulu.board+"/figures"), http.StatusNotFound, "resource.not_found")
		})
	}
	// Who edits there sees what is being written, and the numbers that a text may tell.
	eva.Get(board + "/live/later?mode=draft").AssertOK()
	if status := pia.Get(board + "/live/later?mode=draft").Status; status != http.StatusNotFound {
		t.Errorf("a card that is not published answers %d to the customer", status)
	}
	numbers := widgets + "/" + a.kilo.card + "/figures" + inEnglish
	contains(t, eva.Get(numbers).AssertOK().Body, "35")
	refused(t, pia.Get(numbers), http.StatusNotFound, "resource.not_found")
	refused(t, eva.Get(widgets+"/"+a.zulu.card+"/figures"+inEnglish), http.StatusNotFound, "resource.not_found")
	// Any other quote, the maps by themselves and the calculator are of the studio.
	for _, client := range []*laraveltest.Client{pia, eva} {
		refused(t, client.Get("/api/v1/live?quotes=eur"), http.StatusNotFound, "resource.not_found")
		refused(t, client.Get(regions), http.StatusNotFound, "resource.not_found")
		refused(t, client.PostJSON("/api/v1/sheets/calculate", sheetOf("x")), http.StatusNotFound, "resource.not_found")
	}
}
