package feature_test

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/models"
	"app/rowaccess"
	"app/tests"
)

const apiKeys = "/api/v1/organizations/current/api-keys"

type serverKey struct {
	ID        int64   `json:"id"`
	Account   string  `json:"account"`
	Name      string  `json:"name"`
	Role      string  `json:"role"`
	Prefix    string  `json:"prefix"`
	LastUsed  *string `json:"lastUsedAt"`
	CreatedBy *string `json:"createdBy"`
	Key       string  `json:"key"`
}

func keyOf(t *testing.T, client *laraveltest.Client, as tests.Person, name string, role models.Role, days any) serverKey {
	t.Helper()
	answer := client.WithToken(as.Token).PostJSON(apiKeys, map[string]any{"name": name, "role": role, "ttlDays": days})
	answer.AssertStatus(http.StatusCreated)
	answer.Status = http.StatusOK

	return data[serverKey](t, answer)
}

func TestAKeyIsShownOnceAndStopsAtOnce(t *testing.T) {
	client := tests.New(t, nil)
	client.Freeze()
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	admin := tests.Join(t, client, "admin@example.com", models.Admin, &ana.Organization)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	key := keyOf(t, client, admin, "Portal", models.Editor, 30)
	list := func(as tests.Person) []serverKey {
		return data[[]serverKey](t, client.WithToken(as.Token).Get(apiKeys))
	}

	if len(key.Key) < 64 || !strings.HasPrefix(key.Key, key.Prefix) || len(key.Prefix) > 16 {
		t.Errorf("the key is %q and its prefix %q", key.Key, key.Prefix)
	}
	client.AssertDatabaseMissing("api_keys", db.Values{"hash": key.Key})
	body := client.WithToken(ana.Token).Get(apiKeys).AssertOK().Body
	if strings.Contains(body, key.Key) || strings.Contains(body, `"key"`) || strings.Contains(body, "hash") {
		t.Errorf("the list gives the secret away: %s", body)
	}
	if one := list(ana)[0]; one.Name != "Portal" || one.Role != "editor" || one.LastUsed != nil || *one.CreatedBy != admin.User.Name {
		t.Errorf("the list has %+v", one)
	}
	if others := list(bia); len(others) != 0 {
		t.Errorf("another organization sees %v", others)
	}
	refused(t, client.WithToken(eva.Token).Get(apiKeys), http.StatusForbidden, "auth.forbidden")
	refused(t, client.WithToken(eva.Token).PostJSON(apiKeys, map[string]any{"name": "Mine", "role": "viewer"}), http.StatusForbidden, "auth.forbidden")
	refused(t, client.WithToken(ana.Token).PostJSON(apiKeys, map[string]any{"name": "All", "role": "owner"}), http.StatusUnprocessableEntity, "validation.failed")

	server := client.WithToken(key.Key)
	server.Get(dashboards).AssertOK()
	used := *list(ana)[0].LastUsed
	client.Travel(59 * time.Second)
	server.Get(dashboards).AssertOK()
	if now := *list(ana)[0].LastUsed; now != used {
		t.Errorf("the last use was written again: %s", now)
	}
	client.Travel(time.Second)
	server.Get(dashboards).AssertOK()
	if now := *list(ana)[0].LastUsed; now == used {
		t.Error("the last use stays as it was")
	}
	// Not even if its account was a member there.
	account, err := model.Query[models.User]().WhereEq("ulid", key.Account).First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	also(t, client, &account, bia.Organization, models.Admin)
	refused(t, server.WithHeader("X-Organization", bia.Organization.ULID).Get(dashboards), http.StatusNotFound, "resource.not_found")
	refused(t, client.WithToken(key.Key[:len(key.Key)-1]+"x").Get(dashboards), http.StatusUnauthorized, "auth.unauthenticated")

	// It does not depend on who made it.
	client.WithToken(ana.Token).Delete("/api/v1/organizations/members/" + admin.User.ULID).AssertNoContent()
	server.Get(dashboards).AssertOK()

	address := apiKeys + "/" + strconv.FormatInt(key.ID, 10)
	refused(t, client.WithToken(bia.Token).Delete(address), http.StatusNotFound, "resource.not_found")
	refused(t, client.WithToken(eva.Token).Delete(address), http.StatusForbidden, "auth.forbidden")
	server.Get(dashboards).AssertOK()
	client.WithToken(ana.Token).Delete(address).AssertNoContent()
	refused(t, server.Get(dashboards), http.StatusUnauthorized, "auth.unauthenticated")
	refused(t, server.Get(myself), http.StatusUnauthorized, "auth.unauthenticated")
	refused(t, client.WithToken(ana.Token).Delete(address), http.StatusNotFound, "resource.not_found")
	if left := list(ana); len(left) != 0 {
		t.Errorf("%v is still listed", left)
	}

	short, lasting := keyOf(t, client, ana, "Short", models.Viewer, 1), keyOf(t, client, ana, "Lasting", models.Viewer, nil)
	client.WithToken(short.Key).Get(dashboards).AssertOK()
	client.Travel(24 * time.Hour)
	refused(t, client.WithToken(short.Key).Get(dashboards), http.StatusUnauthorized, "auth.unauthenticated")
	client.Travel(400 * 24 * time.Hour)
	client.WithToken(lasting.Key).Get(dashboards).AssertOK()
}

// postsThatRead are the routes that change nothing, although what they need does not fit in an address.
var postsThatRead = []string{
	"POST /api/v1/downloads", "POST /api/v1/widgets/{ulid}/exports", "POST /api/v1/dashboards/{ulid}/exports",
	"POST /api/v1/datasets/{ulid}/preview", "POST /api/v1/widgets/preview", "POST /api/v1/formulas/check",
}

func TestAKeyThatReadsOnlyReads(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	server := client.WithToken(keyOf(t, client, ana, "Reports", models.Viewer, nil).Key)
	server.Get(dashboards).AssertOK()
	eachRoute(t, "/api/v1/", func(name, method, address string) {
		if method == http.MethodGet || slices.Contains(open, name) || strings.Contains(name, "/demo/") || slices.Contains(postsThatRead, name) {
			return
		}
		request, _ := http.NewRequest(method, address, nil)
		if answer := server.Do(request); answer.Status != http.StatusForbidden {
			t.Errorf("%s answers %d to a key that reads: %.200s", name, answer.Status, answer.Body)
		}
	})
}

// personal are the parts of an address that are about who enters. A new route with one of
// them is closed to keys, or this fails.
var personal = []string{
	"/me/", "/auth/", "/invitations", "/members/", "/api-keys", "/sessions", "/sign-ins", "/groups", "/sso/", "/scim/",
	"/org-keys", "/switch",
}

func TestAKeyDoesNotDecideWhoEnters(t *testing.T) {
	client := tests.New(t, map[string]string{"MD_AUTH_PER_MINUTE": "1000"})
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	server := client.WithToken(keyOf(t, client, ana, "Automation", models.Admin, nil).Key)
	server.Get("/api/v1/auth/me").AssertOK()
	server.PatchJSON("/api/v1/organizations/current", map[string]any{"name": "Renamed"}).AssertOK()
	closed := 0
	eachRoute(t, "/api/v1/", func(name, method, address string) {
		about := slices.ContainsFunc(personal, func(part string) bool { return strings.Contains(name+"/", part) })
		switch {
		case name == "GET /api/v1/auth/me", strings.HasPrefix(name, "GET /api/v1/auth/s"), strings.HasPrefix(name, "GET /api/v1/auth/oidc"),
			// These read who enters from what a provider or a system signed, and not from the token.
			strings.HasSuffix(name, "/acs"), name == "POST /api/v1/auth/host", strings.HasSuffix(name, "/saml/{connection}/logout"), strings.Contains(name, "/demo/"), name == "GET /api/v1/organizations/members":
			return
		case strings.Contains(name, "/mcp/tokens"), strings.Contains(name, "/alerts"), strings.Contains(name, "/outlets"), strings.Contains(name, "/subscriptions"):
			about = method != http.MethodGet && !strings.HasSuffix(name, "/preview") && !strings.HasSuffix(name, "/subscriptions/summary")
		}
		if !about {
			return
		}
		closed++
		request, _ := http.NewRequest(method, address, nil)
		if answer := server.Do(request); answer.Status != http.StatusForbidden || !strings.Contains(answer.Body, `"reason":"api_key"`) {
			t.Errorf("%s answers %d to a key: %.200s", name, answer.Status, answer.Body)
		}
	})
	if closed < 45 {
		t.Errorf("only %d routes were tried", closed)
	}
}

func TestAKeyIsNotAPerson(t *testing.T) {
	client := tests.New(t, map[string]string{"MD_AUTH_PER_MINUTE": "1000"})
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	key := keyOf(t, client, ana, "Portal", models.Editor, nil)
	account, err := model.Query[models.User]().WhereEq("ulid", key.Account).First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	owner := client.WithToken(ana.Token)
	for _, list := range []string{"/api/v1/organizations/members", "/api/v1/sso/members"} {
		if body := owner.Get(list).AssertOK().Body; strings.Contains(body, key.Account) || !strings.Contains(body, ana.User.ULID) {
			t.Errorf("%s has %s", list, body)
		}
	}
	directory := directoryOf(t, client, ana)
	contains(t, directory.send("GET", "/Users", "").AssertOK().Body, `"totalResults":1`)
	directory.send("GET", "/Users/"+key.Account, "").AssertStatus(http.StatusNotFound)
	contains(t, owner.Get("/api/v1/onboarding").AssertOK().Body, `"memberCount":1`)

	member := "/api/v1/organizations/members/" + key.Account
	refused(t, owner.PatchJSON(member, map[string]any{"role": "admin"}), http.StatusNotFound, "resource.not_found")
	refused(t, owner.Delete(member), http.StatusNotFound, "resource.not_found")
	refused(t, client.WithToken(bia.Token).PostJSON("/api/v1/organizations/members", map[string]any{"email": account.Email, "role": "viewer"}),
		http.StatusNotFound, "resource.not_found")

	// Not even with a password.
	if err := account.SetPassword(client.Context(), tests.Password); err != nil {
		t.Fatal(err)
	}
	if err := model.Save(client.Context(), &account); err != nil {
		t.Fatal(err)
	}
	refused(t, signIn(client, account.Email, tests.Password), http.StatusUnauthorized, "auth.unauthenticated")
}

func TestAKeySeesWhatItsAccountMay(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	source := connect(t, client, ana, nil)
	_, dataset := modeled(t, client, ana, source, sales())
	key := keyOf(t, client, ana, "Portal", models.Editor, nil)
	owner, server := client.WithToken(ana.Token), client.WithToken(key.Key)
	address := "/api/v1/datasources/" + source.ULID

	owner.PutJSON(address+"/access", map[string]any{"restricted": true, "userIds": []string{}}).AssertOK()
	refused(t, server.Get(address), http.StatusNotFound, "resource.not_found")
	group := owner.PostJSON("/api/v1/organizations/current/groups", map[string]any{"name": "Servers", "userIds": []string{key.Account}})
	contains(t, group.AssertStatus(http.StatusCreated).Body, `"name":"Portal"`)
	ulid := field(t, group, "data", "ulid")
	owner.PutJSON(address+"/access", map[string]any{
		"restricted": true, "userIds": []string{}, "groupIds": []string{ulid}, "groupPermissions": map[string]string{ulid: "view"},
	}).AssertOK()
	server.Get(address).AssertOK()

	// What it makes has an author, also after it is revoked.
	answer := server.PostJSON("/api/v1/widgets", map[string]any{
		"name": "Revenue", "kind": "model", "datasetUlid": dataset.ULID, "spec": bars("bar"),
	})
	if answer.Status != http.StatusCreated {
		t.Fatalf("%d %s", answer.Status, answer.Body)
	}
	owner.Delete(apiKeys + "/" + strconv.FormatInt(key.ID, 10)).AssertNoContent()
	groups := owner.Get("/api/v1/organizations/current/groups").AssertOK().Body
	if strings.Contains(groups, key.Account) {
		t.Errorf("a revoked key stays in the group: %s", groups)
	}
	made, err := model.Query[models.Widget]().WhereEq("ulid", field(t, answer, "data", "ulid")).First(client.Context())
	if err != nil || made.CreatedBy == nil {
		t.Fatalf("%v %v", made.CreatedBy, err)
	}
	client.AssertDatabaseHas("users", db.Values{"id": *made.CreatedBy, "ulid": key.Account, "name": "Portal"})
}

func TestAKeyReadsTheRowsOfItsRule(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	source := connect(t, client, ana, func(s *models.DataSource) { s.RowSecurityEnabled = true })
	fingerprint, err := rowaccess.Fingerprint(&source)
	if err != nil {
		t.Fatal(err)
	}
	change(t, client, "data_sources", source.ULID, db.Values{"row_security_connection_hash": fingerprint})
	_, dataset := modeled(t, client, ana, source, sales())
	widget := drawn(t, client, ana, dataset)
	key := keyOf(t, client, ana, "Reports", models.Viewer, nil)
	server := client.WithToken(key.Key)
	// Without a rule for it, nothing.
	if body := server.Get("/api/v1/widgets/" + widget + "/render").Body; strings.Contains(body, `"north"`) || strings.Contains(body, `"south"`) {
		t.Errorf("without a rule the key reads %s", body)
	}

	rows := policy{t, client.WithToken(ana.Token), "/api/v1/datasources/" + source.ULID + "/row-policy"}
	rows.save(only("region", to("user", key.Account, "north")))
	body := server.Get("/api/v1/widgets/" + widget + "/render").AssertOK().Body
	if !strings.Contains(body, `"north"`) || strings.Contains(body, `"south"`) {
		t.Errorf("the key reads %s", body)
	}
}

// The way of the guides: the server of the customer asks for a token with its key, and the
// browser opens the dashboard with it.
func TestAServerShowsADashboardWithItsKey(t *testing.T) {
	client := tests.New(t, nil)
	client.Freeze()
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	_, dataset := modeled(t, client, ana, connect(t, client, ana, nil), sales())
	board, widget := shown(t, client, ana, dataset)
	portal := tests.Person{Token: keyOf(t, client, ana, "Portal", models.Editor, 365).Key}
	token, _ := issued(t, client, portal, board, map[string]any{"params": map[string]string{"place": "north"}})
	body := client.WithToken(token).Get(embed + "/widgets/" + widget + "/render").AssertOK().Body
	if !strings.Contains(body, `"north"`) || strings.Contains(body, `"south"`) {
		t.Errorf("the visitor sees %s", body)
	}

	// Each page that somebody opens is a token: more than what a person may ask for.
	for range 100 {
		issued(t, client, portal, board, nil)
	}
}

type openedByKey struct {
	PublicLinks      []struct{ Dashboard, Name string }
	EmbedTokens      int
	EmbedTokensUntil *string
}

// What a key opened works without the key, so whoever revokes it is told and may end it.
func TestRevokingAKeyMayEndWhatItOpened(t *testing.T) {
	client := tests.New(t, nil)
	client.Freeze()
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	_, dataset := modeled(t, client, ana, connect(t, client, ana, nil), sales())
	link := func(token, board string) string {
		t.Helper()
		body := client.WithToken(token).PostJSON(dashboards+"/"+board+"/public-link", nil).AssertStatus(http.StatusCreated).Body
		_, rest, _ := strings.Cut(body, `"token":"`)

		return public + rest[:64]
	}
	hers, _ := shown(t, client, ana, dataset)
	kept := link(ana.Token, hers)
	herToken, _ := issued(t, client, ana, hers, nil)

	for _, withdraw := range []bool{false, true} {
		board, _ := shown(t, client, ana, dataset)
		key := keyOf(t, client, ana, "Portal", models.Editor, nil)
		page := link(key.Key, board)
		token, _ := issued(t, client, tests.Person{Token: key.Key}, board, nil)
		address := apiKeys + "/" + strconv.FormatInt(key.ID, 10)

		opened := data[openedByKey](t, client.WithToken(ana.Token).Get(address+"/opened"))
		if len(opened.PublicLinks) != 1 || opened.PublicLinks[0].Dashboard != board || opened.EmbedTokens != 1 || opened.EmbedTokensUntil == nil {
			t.Errorf("it opened %+v", opened)
		}
		refused(t, client.WithToken(eva.Token).Get(address+"/opened"), http.StatusForbidden, "auth.forbidden")
		refused(t, client.WithToken(bia.Token).Get(address+"/opened"), http.StatusNotFound, "resource.not_found")
		refused(t, client.WithToken(key.Key).Get(address+"/opened"), http.StatusForbidden, "auth.forbidden")
		refused(t, client.WithToken(bia.Token).Delete(address+"?withdraw=1"), http.StatusNotFound, "resource.not_found")
		client.Get(page).AssertOK()

		want, how := http.StatusOK, ""
		if withdraw {
			want, how = http.StatusNotFound, "?withdraw=1"
		}
		client.WithToken(ana.Token).Delete(address + how).AssertNoContent()
		client.Get(page).AssertStatus(want)
		if withdraw {
			want = http.StatusUnauthorized
		}
		client.WithToken(token).Get(embed + "/dashboards/" + board).AssertStatus(want)
		// What a person opened is not of the key.
		client.Get(kept).AssertOK()
		client.WithToken(herToken).Get(embed + "/dashboards/" + hers).AssertOK()
	}
}

func TestAKeyChangesItsSecretAndStaysItself(t *testing.T) {
	client := tests.New(t, nil)
	client.Freeze()
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	key := keyOf(t, client, ana, "Portal", models.Editor, 30)
	renew := apiKeys + "/" + strconv.FormatInt(key.ID, 10) + "/secret"
	works := func(secret string) bool {
		t.Helper()

		return client.WithToken(secret).Get(dashboards).Status == http.StatusOK
	}

	refused(t, client.WithToken(eva.Token).PostJSON(renew, nil), http.StatusForbidden, "auth.forbidden")
	refused(t, client.WithToken(bia.Token).PostJSON(renew, nil), http.StatusNotFound, "resource.not_found")
	refused(t, client.WithToken(key.Key).PostJSON(renew, nil), http.StatusForbidden, "auth.forbidden")
	refused(t, client.WithToken(ana.Token).PostJSON(renew, map[string]any{"keepHours": 25}), http.StatusUnprocessableEntity, "validation.failed")
	if !works(key.Key) {
		t.Fatal("somebody who may not changed the key")
	}

	type renewed struct {
		serverKey
		PreviousUntil *string `json:"previousUntil"`
		ExpiresAt     *string `json:"expiresAt"`
	}
	second := data[renewed](t, client.WithToken(ana.Token).PostJSON(renew, map[string]any{"keepHours": 24}))
	if second.ID != key.ID || second.Account != key.Account || second.Key == key.Key || second.PreviousUntil == nil || !strings.HasPrefix(second.Key, second.Prefix) {
		t.Errorf("the key is now %+v", second)
	}
	if !works(second.Key) || !works(key.Key) {
		t.Error("one of the two does not work while both should")
	}
	body := client.WithToken(ana.Token).Get(apiKeys).AssertOK().Body
	contains(t, body, `"previousUntil":"`+*second.PreviousUntil+`"`)
	if strings.Contains(body, key.Key) || strings.Contains(body, second.Key) || strings.Contains(strings.ToLower(body), "hash") {
		t.Errorf("the list gives a secret away: %s", body)
	}
	client.Travel(24 * time.Hour)
	if works(key.Key) || !works(second.Key) {
		t.Error("the old secret outlives its day, or takes the new one with it")
	}
	contains(t, client.WithToken(ana.Token).Get(apiKeys).AssertOK().Body, `"previousUntil":null`)

	// Without being asked to, the old one ends at once.
	third := data[renewed](t, client.WithToken(ana.Token).PostJSON(renew, nil))
	if works(second.Key) || !works(third.Key) {
		t.Error("the old secret goes on")
	}
	if *third.ExpiresAt != *second.ExpiresAt {
		t.Errorf("the end moved by itself from %s to %s", *second.ExpiresAt, *third.ExpiresAt)
	}

	// The old one never lasts longer than it would have.
	client.Travel(28*24*time.Hour + 12*time.Hour)
	ana.Token = another(t, client, &ana.User, nil) // nobody used the other one for a week
	fourth := data[renewed](t, client.WithToken(ana.Token).PostJSON(renew, map[string]any{"keepHours": 24, "ttlDays": 90}))
	if *fourth.PreviousUntil != *third.ExpiresAt {
		t.Errorf("the old one works until %s, and expired on %s", *fourth.PreviousUntil, *third.ExpiresAt)
	}
	client.Travel(12 * time.Hour)
	if works(third.Key) || !works(fourth.Key) {
		t.Error("an expired secret works")
	}

	// Revoking ends both.
	fifth := data[renewed](t, client.WithToken(ana.Token).PostJSON(renew, map[string]any{"keepHours": 24}))
	client.WithToken(ana.Token).Delete(strings.TrimSuffix(renew, "/secret")).AssertNoContent()
	if works(fourth.Key) || works(fifth.Key) {
		t.Error("a revoked key works")
	}
	refused(t, client.WithToken(ana.Token).PostJSON(renew, nil), http.StatusNotFound, "resource.not_found")
}

func TestAnExpiredKeyNeedsAnotherEnd(t *testing.T) {
	client := tests.New(t, nil)
	client.Freeze()
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	key := keyOf(t, client, ana, "Portal", models.Viewer, 1)
	renew := apiKeys + "/" + strconv.FormatInt(key.ID, 10) + "/secret"
	client.Travel(25 * time.Hour)
	invalid(t, client.WithToken(ana.Token).PostJSON(renew, map[string]any{"keepHours": 24}), "ttlDays", "expired")
	second := data[serverKey](t, client.WithToken(ana.Token).PostJSON(renew, map[string]any{"keepHours": 24, "ttlDays": nil}))
	client.WithToken(second.Key).Get(dashboards).AssertOK()
	refused(t, client.WithToken(key.Key).Get(dashboards), http.StatusUnauthorized, "auth.unauthenticated")
}
