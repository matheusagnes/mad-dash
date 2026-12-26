package feature_test

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/models"
	"app/tenant"
	"app/tests"
)

// provider is the directory of one organization.
type provider struct {
	*laraveltest.Client
	t testing.TB
}

func directoryOf(t testing.TB, client *laraveltest.Client, admin tests.Person) provider {
	t.Helper()
	answer := client.WithToken(admin.Token).PostJSON("/api/v1/sso/scim/tokens", map[string]any{"name": "Okta"})
	answer.AssertStatus(http.StatusCreated)

	return provider{client.WithToken(field(t, answer, "data", "token")), t}
}

func field(t testing.TB, response *webtest.Response, path ...string) string {
	t.Helper()
	var value any
	if err := json.Unmarshal([]byte(response.Body), &value); err != nil {
		t.Fatalf("%v: %s", err, response.Body)
	}
	for _, name := range path {
		object, _ := value.(map[string]any)
		value = object[name]
	}

	return fmt.Sprint(value)
}

func (p provider) create(email, more string) string {
	p.t.Helper()
	answer := p.send("POST", "/Users", `{"userName":"`+email+`","displayName":"Somebody"`+more+`}`)
	answer.AssertStatus(http.StatusCreated)

	return field(p.t, answer, "id")
}

func (p provider) send(method, path, body string) *webtest.Response {
	p.t.Helper()
	request, err := http.NewRequest(method, "/scim/v2"+path, strings.NewReader(body))
	if err != nil {
		p.t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/scim+json")

	return p.Do(request)
}

func (p provider) patch(path, steps string) *webtest.Response {
	p.t.Helper()

	return p.send("PATCH", path, `{"schemas":["urn:ietf:params:scim:api:messages:2.0:PatchOp"],"Operations":[`+steps+`]}`)
}

func (p provider) role(id string) string {
	p.t.Helper()
	var user struct{ Roles []struct{ Value string } }
	if err := json.Unmarshal([]byte(p.send("GET", "/Users/"+id, "").AssertOK().Body), &user, json.MatchCaseInsensitiveNames(true)); err != nil {
		p.t.Fatal(err)
	}

	return user.Roles[0].Value
}

func declined(t testing.TB, response *webtest.Response, status int, kind string) {
	t.Helper()
	if response.Status != status || kind != "" && field(t, response, "scimType") != kind {
		t.Errorf("got %d %s", response.Status, response.Body)
	}
	if got := response.Header.Get("Content-Type"); got != "application/scim+json" {
		t.Errorf("the answer is %s", got)
	}
}

func trust(t testing.TB, client *laraveltest.Client, organization models.Organization, roles map[string]models.Role) {
	t.Helper()
	groups := db.NewJSON(roles)
	connection := models.SsoConnection{OrganizationID: organization.ID, GroupRoleMap: &groups}
	if err := model.Create(client.Context(), &connection); err != nil {
		t.Fatal(err)
	}
}

func TestOneDirectoryNeverReachesAnotherOrganization(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@acme.test", models.Owner, nil)
	bia := tests.Join(t, client, "bia@other.test", models.Owner, nil)
	acme, other := directoryOf(t, client, ana), directoryOf(t, client, bia)
	caio := other.create("caio@other.test", "")
	group := field(t, other.send("POST", "/Groups", `{"displayName":"BI","members":[{"value":"`+caio+`"}]}`), "id")

	before := other.send("GET", "/Users", "").Body + other.send("GET", "/Groups", "").Body
	for _, id := range []string{caio, bia.User.ULID, strings.ToUpper(caio)} {
		declined(t, acme.send("GET", "/Users/"+id, ""), http.StatusNotFound, "")
		declined(t, acme.send("PUT", "/Users/"+id, `{"userName":"mine@acme.test"}`), http.StatusNotFound, "")
		declined(t, acme.patch("/Users/"+id, `{"op":"replace","path":"active","value":false}`), http.StatusNotFound, "")
		declined(t, acme.send("DELETE", "/Users/"+id, ""), http.StatusNotFound, "")
		declined(t, acme.send("POST", "/Groups", `{"displayName":"X","members":[{"value":"`+id+`"}]}`), http.StatusBadRequest, "invalidValue")
	}
	declined(t, acme.send("GET", "/Groups/"+group, ""), http.StatusNotFound, "")
	declined(t, acme.send("PUT", "/Groups/"+group, `{"displayName":"Mine"}`), http.StatusNotFound, "")
	declined(t, acme.patch("/Groups/"+group, `{"op":"remove","path":"members"}`), http.StatusNotFound, "")
	declined(t, acme.send("DELETE", "/Groups/"+group, ""), http.StatusNotFound, "")
	for _, path := range []string{"/Users", "/Groups", `/Users?filter=userName%20eq%20%22caio@other.test%22`, `/Groups?filter=displayName%20pr`, `/Users?filter=userName%20co%20%22%25%22`} {
		if body := acme.send("GET", path, "").AssertOK().Body; strings.Contains(body, "other.test") || strings.Contains(body, group) {
			t.Errorf("%s shows another organization: %s", path, body)
		}
	}
	if after := other.send("GET", "/Users", "").Body + other.send("GET", "/Groups", "").Body; after != before {
		t.Errorf("the other organization changed\nfrom %s\nto   %s", before, after)
	}
	// The same names are free in each organization.
	acme.send("POST", "/Groups", `{"displayName":"BI"}`).AssertStatus(http.StatusCreated)
	// A token of the studio is not one of a directory, nor the other way around.
	declined(t, provider{client.WithToken(ana.Token), t}.send("GET", "/Users", ""), http.StatusUnauthorized, "")
	refused(t, acme.Get("/api/v1/auth/me"), http.StatusUnauthorized, "auth.unauthenticated")
}

func TestADirectoryCannotTakeAnAccountOfSomebodyElse(t *testing.T) {
	client := tests.New(t, nil)
	ctx := client.Context()
	ana := tests.Join(t, client, "ana@acme.test", models.Owner, nil)
	bia := tests.Join(t, client, "Bia@other.test", models.Owner, nil)
	acme := directoryOf(t, client, ana)

	// Adopting: whoever made the account knows its password, and would come in with it.
	declined(t, acme.send("POST", "/Users", `{"userName":"bia@OTHER.test"}`), http.StatusConflict, "uniqueness")
	// Renaming one of its own into it.
	dora := acme.create("dora@acme.test", "")
	declined(t, acme.patch("/Users/"+dora, `{"op":"replace","path":"userName","value":"bia@other.test"}`), http.StatusConflict, "uniqueness")
	declined(t, acme.send("PUT", "/Users/"+dora, `{"userName":"bia@other.test"}`), http.StatusConflict, "uniqueness")

	// Renaming somebody who came by invitation, here or shared with another organization.
	joined := models.Membership{OrganizationID: ana.Organization.ID, UserID: bia.User.ID, Role: models.Editor}
	if err := model.Create(ctx, &joined); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{bia.User.ULID, ana.User.ULID} {
		declined(t, acme.patch("/Users/"+id, `{"op":"replace","path":"userName","value":"evil@acme.test"}`), http.StatusBadRequest, "mutability")
		acme.patch("/Users/"+id, `{"op":"replace","path":"displayName","value":"Evil"}`).AssertOK()
	}
	// Even one it created, once another organization has the person too.
	created := client.Find[models.User](ctxID(t, client, dora))
	if err := model.Create(ctx, &models.Membership{OrganizationID: bia.Organization.ID, UserID: created.ID, Role: models.Viewer}); err != nil {
		t.Fatal(err)
	}
	declined(t, acme.patch("/Users/"+dora, `{"op":"replace","path":"userName","value":"evil@acme.test"}`), http.StatusBadRequest, "mutability")

	for _, person := range []models.User{ana.User, bia.User} {
		if now := client.Find[models.User](person.ID); now.Email != person.Email || now.Name != person.Name || now.Password != person.Password {
			t.Errorf("%s became %s, %s", person.Email, now.Email, now.Name)
		}
	}

	// Leaving one organization does not sign anybody out of the other.
	acme.send("DELETE", "/Users/"+bia.User.ULID, "").AssertStatus(http.StatusNoContent)
	client.WithToken(bia.Token).WithHeader("X-Organization", bia.Organization.ULID).Get("/api/v1/organizations/current").AssertOK()
	refused(t, client.WithToken(bia.Token).WithHeader("X-Organization", ana.Organization.ULID).Get("/api/v1/organizations/current"), http.StatusUnauthorized, "auth.unauthenticated")
}

func ctxID(t testing.TB, client *laraveltest.Client, ulid string) int64 {
	t.Helper()
	user, err := model.Query[models.User]().WhereEq("ulid", ulid).First(client.Context())
	if err != nil {
		t.Fatal(err)
	}

	return user.ID
}

func TestAnAccountInNoOrganizationComesBackWithoutItsPassword(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@acme.test", models.Owner, nil)
	bia := tests.Join(t, client, "bia@acme.test", models.Editor, &ana.Organization)
	acme := directoryOf(t, client, ana)
	client.WithToken(ana.Token).Delete("/api/v1/organizations/members/" + bia.User.ULID).AssertStatus(http.StatusNoContent)

	if id := acme.create("BIA@acme.test", ""); id != bia.User.ULID {
		t.Errorf("a second account was made: %s", id)
	}
	refused(t, client.PostJSON("/api/v1/auth/login", map[string]any{"email": "bia@acme.test", "password": tests.Password}), http.StatusUnauthorized, "auth.unauthenticated")
	refused(t, client.WithToken(bia.Token).Get("/api/v1/auth/me"), http.StatusUnauthorized, "auth.unauthenticated")
	if now := client.Find[models.User](bia.User.ID); hash.Check(tests.Password, now.Password) {
		t.Error("the old password still works")
	}
}

func TestWhoADirectoryBringsReadsTheLanguageOfTheOrganization(t *testing.T) {
	client := tests.New(t, nil)
	owner := tests.Join(t, client, "owner@acme.test", models.Owner, nil)
	acme := directoryOf(t, client, owner)
	acme.create("ana@acme.test", "")
	client.WithToken(owner.Token).PatchJSON("/api/v1/organizations/current", map[string]any{"locale": "pt-BR"}).AssertOK()
	acme.create("bia@acme.test", "")
	for email, want := range map[string]string{"ana@acme.test": "en", "bia@acme.test": "pt-BR"} {
		user, err := model.Query[models.User]().WhereEq("email", email).First(client.Context())
		if err != nil || user.Locale != want {
			t.Errorf("%s reads %q: %v", email, user.Locale, err)
		}
	}
}

func TestADirectoryCannotLeaveAnOrganizationWithoutOwners(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@acme.test", models.Owner, nil)
	bia := tests.Join(t, client, "bia@acme.test", models.Owner, &ana.Organization)
	acme := directoryOf(t, client, ana)
	trust(t, client, ana.Organization, map[string]models.Role{"viewers": models.Viewer, "owners": models.Owner})

	acme.send("DELETE", "/Users/"+bia.User.ULID, "").AssertStatus(http.StatusNoContent)
	for name, try := range map[string]func() *webtest.Response{
		"DELETE": func() *webtest.Response { return acme.send("DELETE", "/Users/"+ana.User.ULID, "") },
		"PUT": func() *webtest.Response {
			return acme.send("PUT", "/Users/"+ana.User.ULID, `{"userName":"ana@acme.test","active":false}`)
		},
		"PATCH": func() *webtest.Response {
			return acme.patch("/Users/"+ana.User.ULID, `{"op":"replace","value":{"active":false}}`)
		},
		"a new address along": func() *webtest.Response {
			return acme.patch("/Users/"+ana.User.ULID, `{"op":"replace","value":{"active":false,"userName":"x@acme.test"}}`)
		},
	} {
		t.Run(name, func(t *testing.T) { declined(t, try(), http.StatusBadRequest, "mutability") })
	}
	client.WithToken(ana.Token).Get("/api/v1/organizations/current").AssertOK()

	// A group neither takes the ownership away nor gives it, whoever brought the owner.
	_, err := tenant.Unscoped[models.Membership]("a test").WhereEq("user_id", ana.User.ID).
		Update(client.Context(), db.Values{"provision_source": models.SCIM})
	if err != nil {
		t.Fatal(err)
	}
	dora := acme.create("dora@acme.test", "")
	acme.send("POST", "/Groups", `{"displayName":"Viewers","members":[{"value":"`+ana.User.ULID+`"}]}`).AssertStatus(http.StatusCreated)
	acme.send("POST", "/Groups", `{"displayName":"Owners","members":[{"value":"`+dora+`"}]}`).AssertStatus(http.StatusCreated)
	if owner, viewer := acme.role(ana.User.ULID), acme.role(dora); owner != "owner" || viewer != "viewer" {
		t.Errorf("the owner is %s and the new member is %s", owner, viewer)
	}
}

func TestRequestsAtOnceCannotRemoveEveryOwner(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@acme.test", models.Owner, nil)
	owners := []tests.Person{ana}
	for i := range 7 {
		owners = append(owners, tests.Join(t, client, fmt.Sprintf("owner%d@acme.test", i), models.Owner, &ana.Organization))
	}
	acme := directoryOf(t, client, ana)

	var all sync.WaitGroup
	for _, owner := range owners {
		all.Go(func() { acme.send("DELETE", "/Users/"+owner.User.ULID, "") })
	}
	all.Wait()
	left, err := tenant.Unscoped[models.Membership]("a test").
		WhereEq("organization_id", ana.Organization.ID).WhereNull("deactivated_at").Count(client.Context())
	if err != nil || left != 1 {
		t.Errorf("%d owners left, %v", left, err)
	}
}

func TestRolesFollowTheGroups(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@acme.test", models.Owner, nil)
	local := tests.Join(t, client, "local@acme.test", models.Editor, &ana.Organization)
	acme := directoryOf(t, client, ana)
	trust(t, client, ana.Organization, map[string]models.Role{" BI Admins ": models.Admin, "BI Editors": models.Editor})
	dora := acme.create("dora@acme.test", "")
	member := `{"value":"` + dora + `"}`
	expect := func(step, role string) {
		t.Helper()
		if got := acme.role(dora); got != role {
			t.Errorf("%s: the role is %s, want %s", step, got, role)
		}
	}

	expect("at first", "viewer")
	admins := field(t, acme.send("POST", "/Groups", `{"displayName":"bi admins","members":[`+member+`,{"value":"`+local.User.ULID+`"}]}`), "id")
	acme.send("POST", "/Groups", `{"displayName":"BI Editors","members":[`+member+`]}`).AssertStatus(http.StatusCreated)
	expect("in two groups", "admin")
	if got := acme.role(local.User.ULID); got != "editor" {
		t.Errorf("a role given by hand became %s", got)
	}
	acme.patch("/Groups/"+admins, `{"op":"replace","path":"displayName","value":"Sales"}`).AssertOK()
	expect("after the group got another name", "editor")
	acme.patch("/Groups/"+admins, `{"op":"replace","value":{"id":"`+admins+`","displayName":"BI Admins"}}`).AssertOK()
	expect("after the name came back", "admin")
	acme.patch("/Groups/"+admins, `{"op":"remove","path":"members[value eq \"`+dora+`\"]"}`).AssertOK()
	expect("out of the group", "editor")
	acme.send("PUT", "/Groups/"+admins, `{"displayName":"BI Admins","members":[`+member+`]}`).AssertOK()
	expect("back in it", "admin")
	declined(t, acme.patch("/Groups/"+admins, `{"op":"replace","path":"displayName","value":"bi EDITORS"}`), http.StatusConflict, "uniqueness")
	acme.send("DELETE", "/Groups/"+admins, "").AssertStatus(http.StatusNoContent)
	expect("without the group", "editor")
}

func TestLeavingTheOrganization(t *testing.T) {
	client := tests.New(t, nil)
	ctx := client.Context()
	ana := tests.Join(t, client, "ana@acme.test", models.Owner, nil)
	bia := tests.Join(t, client, "bia@acme.test", models.Admin, &ana.Organization)
	acme := directoryOf(t, client, ana)
	grant := models.AccessGrant{OrganizationID: ana.Organization.ID, SubjectType: models.DataSourceSubject, SubjectID: 1, UserID: bia.User.ID, Permission: "manage"}
	if err := model.Create(ctx, &grant); err != nil {
		t.Fatal(err)
	}
	group := field(t, acme.send("POST", "/Groups", `{"displayName":"BI","members":[{"value":"`+bia.User.ULID+`"}]}`), "id")

	// The address is not for this directory to change, and that is no reason to let them in.
	acme.patch("/Users/"+bia.User.ULID, `{"op":"replace","value":{"active":"False","userName":"gone-bia@acme.test"}}`).AssertOK()
	refused(t, client.WithToken(bia.Token).Get("/api/v1/auth/me"), http.StatusUnauthorized, "auth.unauthenticated")
	refused(t, client.PostJSON("/api/v1/auth/login", map[string]any{"email": "bia@acme.test", "password": tests.Password}), http.StatusUnauthorized, "auth.unauthenticated")
	granted, err := tenant.Unscoped[models.AccessGrant]("a test").WhereEq("user_id", bia.User.ID).Exists(ctx)
	if err != nil || granted {
		t.Errorf("the permissions stayed: %v, %v", granted, err)
	}

	// A profile without active does not bring anybody back.
	if got := field(t, acme.send("PUT", "/Users/"+bia.User.ULID, `{"userName":"bia@acme.test"}`).AssertOK(), "active"); got != "false" {
		t.Errorf("active is %s", got)
	}
	acme.patch("/Users/"+bia.User.ULID, `{"op":"replace","path":"active","value":true}`).AssertOK()
	client.PostJSON("/api/v1/auth/login", map[string]any{"email": "bia@acme.test", "password": tests.Password}).AssertOK()

	// Removed by hand, they are in no group any more, and a repeated removal is fine.
	client.WithToken(ana.Token).Delete("/api/v1/organizations/members/" + bia.User.ULID).AssertStatus(http.StatusNoContent)
	if body := acme.send("GET", "/Groups/"+group, "").Body; strings.Contains(body, bia.User.ULID) {
		t.Errorf("the group still shows who left: %s", body)
	}
	acme.patch("/Groups/"+group, `{"op":"remove","path":"members[value eq \"`+bia.User.ULID+`\"]"}`).AssertOK()
}

func TestTokensOfDirectories(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@acme.test", models.Owner, nil)
	other := tests.Join(t, client, "bia@other.test", models.Owner, nil)
	admin := client.WithToken(ana.Token)
	issue := func(body map[string]any) (id, secret string) {
		answer := admin.PostJSON("/api/v1/sso/scim/tokens", body)
		answer.AssertStatus(http.StatusCreated)

		return field(t, answer, "data", "id"), field(t, answer, "data", "token")
	}
	works := func(secret string) bool {
		t.Helper()
		answer := provider{client.WithToken(secret), t}.send("GET", "/Users", "")
		if answer.Status != http.StatusOK {
			declined(t, answer, http.StatusUnauthorized, "")
		}

		return answer.Status == http.StatusOK
	}

	revoked, first := issue(map[string]any{"name": "Okta"})
	_, short := issue(map[string]any{"name": "Entra", "ttlDays": 2})
	if !works(first) || !works(short) {
		t.Error("a new token does not work")
	}
	stored, err := tenant.Unscoped[models.ScimToken]("a test").OrderBy("id").First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"", "mdscim_", stored.TokenHash, "mdscim_" + stored.TokenHash, stored.TokenPrefix, first + "0", strings.ToUpper(first), ana.Token} {
		if works(secret) {
			t.Errorf("%q works", secret)
		}
	}
	if list := admin.Get("/api/v1/sso/scim/tokens").Body; strings.Contains(list, first) || strings.Contains(list, stored.TokenHash) {
		t.Errorf("the list shows a secret: %s", list)
	}

	refused(t, client.WithToken(other.Token).Delete("/api/v1/sso/scim/tokens/"+revoked), http.StatusNotFound, "resource.not_found")
	if !works(first) {
		t.Error("another organization revoked the token")
	}
	admin.Delete("/api/v1/sso/scim/tokens/" + revoked).AssertStatus(http.StatusNoContent)
	client.Travel(49 * time.Hour)
	if works(first) || works(short) {
		t.Error("a revoked or old token works")
	}

	_, last := issue(map[string]any{"name": "Last"})
	organization := client.Find[models.Organization](ana.Organization.ID)
	if err := model.Update(client.Context(), &organization, db.Values{"deleted_at": time.Now()}); err != nil {
		t.Fatal(err)
	}
	if works(last) {
		t.Error("the token of a deleted organization works")
	}
}

func TestTheChannelOfDirectoriesSpeaksItsProtocol(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@acme.test", models.Owner, nil)
	acme := directoryOf(t, client, ana)
	declined(t, acme.send("GET", "/Nothing", ""), http.StatusNotFound, "")
	declined(t, acme.send("DELETE", "/Users", ""), http.StatusMethodNotAllowed, "")
	declined(t, acme.send("POST", "/Users", `{"userName":`), http.StatusBadRequest, "invalidSyntax")
	declined(t, acme.send("POST", "/Users", `{"userName":"`+strings.Repeat("a", 3<<20)+`"}`), http.StatusRequestEntityTooLarge, "")
	declined(t, acme.send("POST", "/Groups", `{"displayName":"Everybody","members":[{"value":"0"}`+strings.Repeat(`,{"value":"1"}`, 5000)+`]}`), http.StatusBadRequest, "invalidValue")
	declined(t, acme.send("GET", "/Users?filter=active%20pr", ""), http.StatusBadRequest, "invalidFilter")

	// Two synchronizations at once: the second one writes over what it did not see.
	id := acme.create("dora@acme.test", "")
	seen := acme.send("GET", "/Users/"+id, "").Header.Get("ETag")
	if fresh := (provider{acme.WithHeader("If-None-Match", `"x", `+seen), t}).send("GET", "/Users/"+id, ""); fresh.Status != http.StatusNotModified || fresh.Body != "" {
		t.Errorf("got %d %s", fresh.Status, fresh.Body)
	}
	matching := provider{acme.WithHeader("If-Match", seen), t}
	matching.patch("/Users/"+id, `{"op":"replace","path":"displayName","value":"Dora"}`).AssertOK()
	declined(t, matching.patch("/Users/"+id, `{"op":"replace","path":"active","value":false}`), http.StatusPreconditionFailed, "")
	declined(t, matching.send("DELETE", "/Users/"+id, ""), http.StatusPreconditionFailed, "")

	demo := tests.New(t, map[string]string{"MD_DEMO_MODE": "true"})
	declined(t, provider{demo, t}.send("GET", "/Users", ""), http.StatusForbidden, "")
}
