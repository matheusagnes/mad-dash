package feature_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"app/access"
	"app/models"
	"app/tenant"
	"app/tests"
	"app/usage"
	"app/webhooks"
)

const hooks = "/api/v1/webhooks"

func limited(t *testing.T, client *laraveltest.Client, as tests.Person, role models.Role, scopes ...string) serverKey {
	t.Helper()
	answer := client.WithToken(as.Token).PostJSON(apiKeys, map[string]any{"name": "Limited", "role": role, "scopes": scopes})
	answer.AssertStatus(http.StatusCreated)
	answer.Status = http.StatusOK

	return data[serverKey](t, answer)
}

// A route that is new has a scope, or this fails: without one, no key with limits opens it.
func TestAKeyOnlyOpensWhatItWasGivenFor(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	server := client.WithToken(limited(t, client, ana, models.Admin, "webhooks:read").Key)
	server.Get("/api/v1/auth/me").AssertOK()
	scopes, personal := map[string]string{}, map[string]bool{}
	for _, route := range tests.Routes(t) {
		for _, method := range route.Methods {
			personal[method+" "+route.URI] = slices.ContainsFunc(route.Middleware, func(one string) bool { return strings.Contains(one, "access.Person") })
			scopes[method+" "+route.URI] = access.ScopeOf(route.Name, method)
		}
	}
	tried := 0
	eachRoute(t, "/api/v1/", func(name, method, address string) {
		if slices.Contains(open, name) || strings.Contains(name, "/demo/") || name == "GET /api/v1/auth/me" {
			return
		}
		request, _ := http.NewRequest(method, address, nil)
		answer := server.Do(request)
		if personal[name] {
			if answer.Status != http.StatusForbidden {
				t.Errorf("%s is for people, and answers %d to a key", name, answer.Status)
			}

			return
		}
		tried++
		switch scope := scopes[name]; {
		case scope == "":
			t.Errorf("%s has no scope: give it one in package access", name)
		case !slices.Contains(models.KeyScopes, scope):
			t.Errorf("%s needs %q, which no key may have", name, scope)
		case scope == "webhooks:read":
			if answer.Status == http.StatusForbidden {
				t.Errorf("%s is closed to its scope: %s", name, answer.Body)
			}
		case answer.Status != http.StatusForbidden || !strings.Contains(answer.Body, `"reason":"scope"`) || !strings.Contains(answer.Body, `"scope":"`+scope+`"`):
			t.Errorf("%s answers %d to a key for something else: %.200s", name, answer.Status, answer.Body)
		}
	})
	if tried < 150 {
		t.Errorf("only %d routes were tried", tried)
	}
}

func TestTheScopesOfAKey(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	key := limited(t, client, ana, models.Editor, "dashboards:write", "widgets:read")
	server := client.WithToken(key.Key)
	made := server.PostJSON(dashboards, map[string]any{"name": "Sales"}).AssertStatus(http.StatusCreated)
	address := dashboards + "/" + field(t, made, "data", "ulid")
	server.Get(address).AssertOK()
	server.Get(widgets).AssertOK()
	refused(t, server.PostJSON(widgets, nil), http.StatusForbidden, "auth.forbidden")
	// To write SQL without keeping it changes nothing.
	refused(t, server.PostJSON(widgets+"/sql", nil), http.StatusUnprocessableEntity, "validation.failed")
	reader := client.WithToken(limited(t, client, ana, models.Editor, "models:read").Key)
	refused(t, reader.PostJSON("/api/v1/snippets/nobody/write", nil), http.StatusNotFound, "resource.not_found")
	// What opens a dashboard to others is a scope of its own.
	refused(t, server.PostJSON(address+"/public-link", nil), http.StatusForbidden, "auth.forbidden")
	refused(t, server.PostJSON(address+"/embed-token", nil), http.StatusForbidden, "auth.forbidden")
	refused(t, server.Get("/api/v1/datasources"), http.StatusForbidden, "auth.forbidden")
	// Neither does the scope of the collections move what is in them, nor the one of a dashboard make cards.
	refused(t, server.PostJSON(address+"/copies", map[string]any{"name": "Copy", "copyCards": true}), http.StatusForbidden, "auth.forbidden")
	server.PostJSON(address+"/copies", map[string]any{"name": "Copy"}).AssertStatus(http.StatusCreated)
	items := map[string]any{"collectionUlid": nil, "items": []any{map[string]any{"type": "dashboard", "ulid": field(t, made, "data", "ulid")}}}
	filer := client.WithToken(limited(t, client, ana, models.Editor, "content:write").Key)
	for _, url := range []string{folders + "/move", folders + "/trash"} {
		answer := filer.PostJSON(url, items)
		refused(t, answer, http.StatusForbidden, "auth.forbidden")
		contains(t, answer.Body, `"scope":"dashboards:write"`)
	}
	client.WithToken(limited(t, client, ana, models.Editor, "content:write", "dashboards:write").Key).PostJSON(folders+"/move", items).AssertOK()
	// The role is still the most that it may do.
	refused(t, server.Delete(address), http.StatusForbidden, "auth.forbidden")
	contains(t, client.WithToken(ana.Token).Get(apiKeys).AssertOK().Body, `"scopes":["dashboards:write","widgets:read"]`)

	for _, wrong := range []any{[]string{}, []string{"dashboards"}, []string{"members:read"}, []string{"widgets:read", "widgets:read"}, "widgets:read"} {
		answer := client.WithToken(ana.Token).PostJSON(apiKeys, map[string]any{"name": "Wrong", "role": "viewer", "scopes": wrong})
		refused(t, answer, http.StatusUnprocessableEntity, "validation.failed")
	}
}

func TestWhatEachKeyAskedFor(t *testing.T) {
	client := tests.New(t, nil)
	client.Freeze()
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	key, quiet := limited(t, client, ana, models.Editor, "dashboards:read"), keyOf(t, client, ana, "Quiet", models.Viewer, nil)
	server := client.WithToken(key.Key)
	server.Get(dashboards).AssertOK()
	client.Travel(24 * time.Hour)
	server.Get(dashboards).AssertOK()
	server.Get(dashboards).AssertOK()
	server.Get(widgets).AssertStatus(http.StatusForbidden)

	address := apiKeys + "/" + strconv.FormatInt(key.ID, 10) + "/usage"
	found := data[usage.KeyUsage](t, client.WithToken(ana.Token).Get(address))
	if len(found.Days) != 30 || found.Days[29].Requests != 3 || found.Days[29].Refused != 1 || found.Days[28].Requests != 1 {
		t.Errorf("the days are %+v", found.Days)
	}
	if len(found.Scopes) != 2 || found.Scopes[0].Scope != "dashboards:read" || found.Scopes[0].Requests != 3 || found.Scopes[1].Refused != 1 {
		t.Errorf("the scopes are %+v", found.Scopes)
	}
	for _, listed := range data[[]models.APIKeySummary](t, client.WithToken(ana.Token).Get(apiKeys)) {
		if want := map[int64]int{key.ID: 4, quiet.ID: 0}[listed.ID]; listed.Requests != want {
			t.Errorf("%s made %d requests, not %d", listed.Name, listed.Requests, want)
		}
	}
	refused(t, client.WithToken(bia.Token).Get(address), http.StatusNotFound, "resource.not_found")
	refused(t, client.WithToken(eva.Token).Get(address), http.StatusForbidden, "auth.forbidden")
	refused(t, client.WithToken(keyOf(t, client, ana, "Admin", models.Admin, nil).Key).Get(address), http.StatusForbidden, "auth.forbidden")

	// They wait in memory, and are written when a server stops too.
	server.Get(dashboards).AssertOK()
	client.AssertDatabaseMissing("api_key_usage", db.Values{"requests": 4, "scope": "dashboards:read"})
	if err := usage.WriteKeys(client.Context()); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("api_key_usage", db.Values{"api_key_id": key.ID, "requests": 3, "scope": "dashboards:read"})

	client.Travel(100 * 24 * time.Hour)
	client.Command("mad-dash:prune-usage").AssertSuccessful()
	client.AssertDatabaseCount("api_key_usage", 0)
}

// The way of the guide: a server asks for a file, waits for it, and takes it.
func TestAServerTakesAReport(t *testing.T) {
	c := clerkWith(t, "model", nil)
	told := listen(t)
	owner := c.client.WithToken(c.ana.Token)
	owner.PostJSON(hooks, map[string]any{"name": "Files", "url": told.url, "events": []string{"file.ready", "file.failed"}}).AssertStatus(http.StatusCreated)
	key := limited(t, c.client, c.ana, models.Viewer, "files:read")
	server := tests.Person{Token: key.Key}
	for _, format := range []string{"xlsx", "html", "csv"} {
		made := c.ask(server, map[string]any{"format": format, "locale": "en"})
		if made.Status != models.ExportReady || made.Rows != 2500 {
			t.Fatalf("%s: got %+v", format, made)
		}
		c.client.WithToken(key.Key).Get(files + "/" + made.ULID + "/file").AssertOK()
		// It is of who asked, and not of who made the key.
		refused(t, owner.Get(files+"/"+made.ULID), http.StatusNotFound, "resource.not_found")
		last := told.last(t)
		if last.Event != "file.ready" || last.Subject.ULID != made.ULID || !strings.HasSuffix(last.Subject.URL, files+"/"+made.ULID+"/file") || last.By.Kind != "key" {
			t.Errorf("the webhook got %+v", last)
		}
	}
	refused(t, c.client.WithToken(key.Key).Get(widgets+"/"+c.card), http.StatusForbidden, "auth.forbidden")
}

// listener is a system that somebody told mad-dash about.
type listener struct {
	url    string
	lock   sync.Mutex
	status int
	got    []received
}

type received struct {
	ID, Event string
	By        *struct{ Kind, Name string }
	Subject   struct{ Kind, ULID, Name, URL string }
	Customer  *struct{ ULID, Name string }
	Details   map[string]any
	header    http.Header
	body      string
}

func listen(t *testing.T) *listener {
	t.Helper()
	l := &listener{status: http.StatusOK}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		one := received{header: r.Header, body: string(body)}
		if err := json.Unmarshal(body, &one, json.MatchCaseInsensitiveNames(true)); err != nil {
			t.Errorf("%v: %s", err, body)
		}
		l.lock.Lock()
		defer l.lock.Unlock()
		l.got = append(l.got, one)
		w.WriteHeader(l.status)
	}))
	t.Cleanup(server.Close)
	l.url = server.URL + "/mad-dash?token=hidden"

	return l
}

func (l *listener) answer(status int) {
	l.lock.Lock()
	defer l.lock.Unlock()
	l.status = status
}

func (l *listener) all() []received {
	l.lock.Lock()
	defer l.lock.Unlock()

	return slices.Clone(l.got)
}

func (l *listener) last(t *testing.T) received {
	t.Helper()
	all := l.all()
	if len(all) == 0 {
		t.Fatal("nothing arrived")
	}

	return all[len(all)-1]
}

type madeHook struct{ ULID, Secret, Host string }

func (l *listener) tell(t *testing.T, client *laraveltest.Client, token string, events ...string) madeHook {
	t.Helper()
	answer := client.WithToken(token).PostJSON(hooks, map[string]any{"name": "Portal", "url": l.url, "events": events})
	answer.AssertStatus(http.StatusCreated)
	answer.Status = http.StatusOK

	return data[madeHook](t, answer)
}

func TestAnotherSystemIsToldOfWhatHappens(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	mine, theirs, picky := listen(t), listen(t), listen(t)
	hook := mine.tell(t, client, ana.Token, webhooks.Events...)
	theirs.tell(t, client, bia.Token, webhooks.Events...)
	picky.tell(t, client, ana.Token, "member.removed")
	owner := client.WithToken(ana.Token)

	made := owner.PostJSON(dashboards, map[string]any{"name": "Sales"}).AssertStatus(http.StatusCreated)
	ulid := field(t, made, "data", "ulid")
	address := dashboards + "/" + ulid
	owner.PostJSON(address+"/publish", nil).AssertOK()
	owner.Get(address).AssertOK()
	owner.PostJSON(address+"/public-link", nil).AssertStatus(http.StatusCreated)
	owner.Delete(address + "/public-link")
	owner.Delete(address).AssertNoContent()
	var names []string
	for _, one := range mine.all() {
		names = append(names, one.Event)
		if one.Subject.ULID != ulid || one.Subject.Name != "Sales" || !strings.HasSuffix(one.Subject.URL, "/dashboards/"+ulid) || one.By.Kind != "person" {
			t.Errorf("got %s", one.body)
		}
		if one.header.Get("X-MadDash-Signature") != signatureOf(one.body, hook.Secret) ||
			one.header.Get("X-MadDash-Event") != one.Event || one.header.Get("X-MadDash-Delivery") != one.ID {
			t.Errorf("the headers are %v", one.header)
		}
	}
	want := []string{"dashboard.created", "dashboard.published", "dashboard.viewed", "dashboard.link_opened", "dashboard.link_closed", "dashboard.deleted"}
	if !slices.Equal(names, want) {
		t.Errorf("got %q, not %q", names, want)
	}
	if len(theirs.all()) != 0 || len(picky.all()) != 0 {
		t.Errorf("another organization got %d, and who did not ask got %d", len(theirs.all()), len(picky.all()))
	}

	// The address may have a secret, so nobody reads it again.
	list := owner.Get(hooks).AssertOK().Body
	if strings.Contains(list, "hidden") || strings.Contains(list, hook.Secret) || !strings.Contains(list, `"host":"127.0.0.1"`) {
		t.Errorf("the list has %s", list)
	}
}

func TestAnEventIsTriedAgainUntilItArrives(t *testing.T) {
	client := tests.New(t, months)
	client.Freeze()
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	system := listen(t)
	hook := system.tell(t, client, ana.Token, "dashboard.created")
	owner := client.WithToken(ana.Token)
	system.answer(http.StatusBadGateway)
	create := func() { owner.PostJSON(dashboards, map[string]any{"name": "Sales"}).AssertStatus(http.StatusCreated) }
	create()
	again := func(after time.Duration) {
		t.Helper()
		client.Travel(after)
		client.Command("mad-dash:send-webhooks").AssertSuccessful()
	}
	history := func() []models.WebhookDeliverySummary {
		t.Helper()

		return data[[]models.WebhookDeliverySummary](t, owner.Get(hooks+"/"+hook.ULID+"/deliveries"))
	}
	again(0)
	if n := len(system.all()); n != 1 {
		t.Fatalf("it was sent %d times", n)
	}
	if one := history()[0]; one.Status != models.DeliveryWaiting || one.Attempts != 1 || *one.HTTPStatus != 502 || *one.Error != "HTTP 502" || one.NextAttemptAt == nil {
		t.Errorf("the history has %+v", one)
	}
	again(time.Minute)
	system.answer(http.StatusNoContent)
	again(5 * time.Minute)
	again(time.Hour)
	all := system.all()
	if len(all) != 3 || all[0].ID != all[2].ID || all[0].body != all[2].body {
		t.Fatalf("it was sent %d times", len(all))
	}
	if one := history()[0]; one.Status != models.DeliveryDelivered || one.Attempts != 3 || one.Error != nil {
		t.Errorf("the history has %+v", one)
	}

	// It is given up in the end, and may still be sent by hand.
	system.answer(http.StatusNotFound)
	create()
	for _, wait := range []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 8 * time.Hour, 24 * time.Hour, 48 * time.Hour} {
		again(wait)
	}
	if n := len(system.all()); n != 3+7 {
		t.Errorf("it was sent %d times", n)
	}
	lost := history()[0]
	if lost.Status != models.DeliveryGivenUp || lost.NextAttemptAt != nil {
		t.Errorf("the history has %+v", lost)
	}
	system.answer(http.StatusOK)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	resend := hooks + "/" + hook.ULID + "/deliveries/" + lost.ULID + "/resend"
	refused(t, client.WithToken(bia.Token).PostJSON(resend, nil), http.StatusNotFound, "resource.not_found")
	owner.PostJSON(resend, nil).AssertStatus(http.StatusAccepted)
	if one := history()[0]; one.Status != models.DeliveryDelivered || system.last(t).ID != lost.ULID {
		t.Errorf("the history has %+v", one)
	}

	client.Travel(31 * 24 * time.Hour)
	client.Command("mad-dash:prune-webhooks").AssertSuccessful()
	if left := history(); len(left) != 0 {
		t.Errorf("%d are left", len(left))
	}
}

func TestAWebhookThatNobodyWaitsForStops(t *testing.T) {
	client := tests.New(t, months)
	client.Freeze()
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	system := listen(t)
	hook := system.tell(t, client, ana.Token, "dashboard.created")
	create := func() { owner.PostJSON(dashboards, map[string]any{"name": "Sales"}).AssertStatus(http.StatusCreated) }
	system.answer(http.StatusGone)
	create()
	create()
	if n := len(system.all()); n != 1 {
		t.Errorf("it was sent %d times", n)
	}
	contains(t, owner.Get(hooks+"/"+hook.ULID).AssertOK().Body, `"stoppedFor":"gone"`)

	owner.PatchJSON(hooks+"/"+hook.ULID, map[string]any{"enabled": true}).AssertOK()
	system.answer(http.StatusInternalServerError)
	for range 10 {
		create()
	}
	for range 7 {
		client.Travel(25 * time.Hour)
		client.Command("mad-dash:send-webhooks").AssertSuccessful()
	}
	contains(t, owner.Get(hooks+"/"+hook.ULID).AssertOK().Body, `"stoppedFor":"failing"`)

	// A test says how it went, and is not tried again.
	before := len(system.all())
	tried := data[models.WebhookDeliverySummary](t, owner.PostJSON(hooks+"/"+hook.ULID+"/test", nil))
	client.Travel(25 * time.Hour)
	client.Command("mad-dash:send-webhooks").AssertSuccessful()
	if tried.Status != models.DeliveryGivenUp || *tried.Error != "HTTP 500" || len(system.all()) != before+1 || system.last(t).Event != "webhook.test" {
		t.Errorf("the test says %+v", tried)
	}
}

func TestWhoMayHaveAWebhook(t *testing.T) {
	client := tests.New(t, map[string]string{"MD_BLOCK_PRIVATE_NETWORKS": "true"})
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	body := map[string]any{"name": "Portal", "url": "https://8.8.8.8/hook", "events": []string{"dashboard.created"}}
	ulid := field(t, client.WithToken(ana.Token).PostJSON(hooks, body).AssertStatus(http.StatusCreated), "data", "ulid")
	for _, person := range []struct {
		token  string
		status int
		code   string
	}{{eva.Token, http.StatusForbidden, "auth.forbidden"}, {bia.Token, http.StatusNotFound, "resource.not_found"}} {
		as := client.WithToken(person.token)
		refused(t, as.Get(hooks+"/"+ulid), person.status, person.code)
		refused(t, as.PatchJSON(hooks+"/"+ulid, map[string]any{"name": "Mine"}), person.status, person.code)
		refused(t, as.PostJSON(hooks+"/"+ulid+"/secret", nil), person.status, person.code)
		refused(t, as.PostJSON(hooks+"/"+ulid+"/test", nil), person.status, person.code)
		refused(t, as.Get(hooks+"/"+ulid+"/deliveries"), person.status, person.code)
		refused(t, as.Delete(hooks+"/"+ulid), person.status, person.code)
	}
	refused(t, client.WithToken(eva.Token).PostJSON(hooks, body), http.StatusForbidden, "auth.forbidden")
	lacks(t, client.WithToken(bia.Token).Get(hooks).AssertOK().Body, ulid)
	for _, address := range []string{"https://127.0.0.1/hook", "http://8.8.8.8/hook", "ftp://8.8.8.8", "nothing"} {
		body["url"] = address
		refused(t, client.WithToken(ana.Token).PostJSON(hooks, body), http.StatusUnprocessableEntity, "notification.channel_invalid")
	}

	// What a key told others to listen to ends with it.
	key := limited(t, client, ana, models.Admin, "webhooks:write", "dashboards:read")
	body["url"] = "https://8.8.4.4/hook"
	theirs := field(t, client.WithToken(key.Key).PostJSON(hooks, body).AssertStatus(http.StatusCreated), "data", "ulid")
	client.WithToken(ana.Token).Delete(apiKeys + "/" + strconv.FormatInt(key.ID, 10)).AssertNoContent()
	refused(t, client.WithToken(ana.Token).Get(hooks+"/"+theirs), http.StatusNotFound, "resource.not_found")
	client.WithToken(ana.Token).Get(hooks + "/" + ulid).AssertOK()
}

func signatureOf(body, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(body))

	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// A webhook must not tell a key what it could not read by itself.
func TestAWebhookOfAKeyHearsWhatTheKeyMayRead(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	system := listen(t)
	hers := system.tell(t, client, ana.Token, "dashboard.created", "file.ready")
	shared := system.tell(t, client, ana.Token, "file.ready")
	for event, scope := range map[string]string{
		"dashboard.viewed": "dashboards:read", "dashboard.link_opened": "sharing:read", "file.downloaded": "files:read",
		"alert.triggered": "deliveries:read", "subscription.sent": "deliveries:read", "member.added": "organization:read",
	} {
		body := map[string]any{"name": "Spy", "url": system.url, "events": []string{event}}
		only := client.WithToken(limited(t, client, ana, models.Admin, "webhooks:write").Key)
		answer := only.PostJSON(hooks, body)
		refused(t, answer, http.StatusForbidden, "auth.forbidden")
		contains(t, answer.Body, `"scope":"`+scope+`"`)
		client.WithToken(limited(t, client, ana, models.Admin, "webhooks:write", scope).Key).PostJSON(hooks, body).AssertStatus(http.StatusCreated)
	}
	for _, event := range webhooks.Events {
		if webhooks.Missing(&models.User{Scopes: []string{"webhooks:write"}}, []string{event}) == ":read" {
			t.Errorf("%s is of no part of the API", event)
		}
	}

	files := client.WithToken(limited(t, client, ana, models.Admin, "webhooks:write", "files:read").Key)
	list := files.Get(hooks).AssertOK().Body
	if strings.Contains(list, hers.ULID) || !strings.Contains(list, shared.ULID) || strings.Contains(list, "dashboard.") {
		t.Errorf("the key sees %s", list)
	}
	address := hooks + "/" + hers.ULID
	for _, answer := range []*webtest.Response{
		files.Get(address), files.Get(address + "/deliveries"), files.PatchJSON(address, map[string]any{"events": []string{"file.ready"}}),
		files.PostJSON(address+"/test", nil), files.PostJSON(address+"/secret", nil), files.PostJSON(address+"/deliveries/x/resend", nil),
		files.Delete(address), files.PatchJSON(hooks+"/"+shared.ULID, map[string]any{"events": []string{"file.ready", "member.added"}}),
	} {
		refused(t, answer, http.StatusForbidden, "auth.forbidden")
	}
	files.PatchJSON(hooks+"/"+shared.ULID, map[string]any{"name": "Files"}).AssertOK()
}

func TestAnEventNeverStopsWhatHappened(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	system := listen(t)
	system.tell(t, client, ana.Token, "dashboard.created", "dashboard.published")
	owner := client.WithToken(ana.Token)
	ulid := field(t, owner.PostJSON(dashboards, map[string]any{"name": "Sales"}).AssertStatus(http.StatusCreated), "data", "ulid")

	// Nothing is sent of what did not happen, nor before it did.
	ctx := tenant.WithMembership(client.Context(), &models.Membership{Organization: &ana.Organization, UserID: ana.User.ID, Role: models.Owner})
	before := len(system.all())
	regret := errors.New("no")
	for _, result := range []error{regret, nil} {
		err := db.Transaction(ctx, func(ctx context.Context) error {
			webhooks.Emit(ctx, webhooks.DashboardCreated, webhooks.Subject{Kind: "dashboard", ULID: ulid, Name: "Sales"}, nil)
			if n := len(system.all()); n != before {
				t.Errorf("%d arrived before the end", n-before)
			}

			return result
		})
		if !errors.Is(err, result) {
			t.Fatal(err)
		}
	}
	if n := len(system.all()) - before; n != 1 {
		t.Errorf("%d arrived", n)
	}

	// PostgreSQL refuses everything in a transaction after an error.
	if _, err := db.Unprepared(client.Context(), "DROP TABLE webhook_deliveries"); err != nil {
		t.Fatal(err)
	}
	owner.PostJSON(dashboards+"/"+ulid+"/publish", nil).AssertOK()
	contains(t, owner.Get(dashboards+"/"+ulid).AssertOK().Body, `"publishedVersion":1`)
	if got := lines(t, client, ana, "action=published"); len(got) != 1 {
		t.Errorf("the trail has %+v", got)
	}
}

func TestTheSecretBeforeSignsForADay(t *testing.T) {
	client := tests.New(t, nil)
	client.Freeze()
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	system := listen(t)
	hook := system.tell(t, client, ana.Token, "dashboard.created")
	answer := owner.PostJSON(hooks+"/"+hook.ULID+"/secret", nil).AssertOK()
	secret := field(t, answer, "data", "secret")
	if secret == hook.Secret || field(t, answer, "data", "oldSecretUntil") == "" {
		t.Errorf("got %s", answer.Body)
	}
	owner.PostJSON(dashboards, map[string]any{"name": "Sales"}).AssertStatus(http.StatusCreated)
	if one := system.last(t); one.header.Get("X-MadDash-Signature") != signatureOf(one.body, secret)+", "+signatureOf(one.body, hook.Secret) {
		t.Errorf("the signature is %s", one.header.Get("X-MadDash-Signature"))
	}
	client.Travel(24 * time.Hour)
	owner.PostJSON(dashboards, map[string]any{"name": "Sales"}).AssertStatus(http.StatusCreated)
	if one := system.last(t); one.header.Get("X-MadDash-Signature") != signatureOf(one.body, secret) {
		t.Errorf("the signature is %s", one.header.Get("X-MadDash-Signature"))
	}
}
