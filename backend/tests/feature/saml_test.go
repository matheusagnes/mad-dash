package feature_test

import (
	"compress/flate"
	"encoding/base64"
	"encoding/xml"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/models"
	"app/tenant"
	"app/tests"
	"app/tests/idp"
)

var samlVariables = map[string]string{"APP_URL": installation, "MD_STUDIO_URL": "https://studio.example.test"}

// federation is an organization that trusts a provider.
type federation struct {
	t        testing.TB
	client   *laraveltest.Client
	admin    tests.Person
	provider idp.Provider
	ulid     string
}

func federate(t testing.TB, client *laraveltest.Client, name string, settings map[string]any) federation {
	t.Helper()

	return federated(t, client, tests.Join(t, client, "admin@"+name+".test", models.Admin, nil), name, settings)
}

func federated(t testing.TB, client *laraveltest.Client, admin tests.Person, name string, settings map[string]any) federation {
	t.Helper()
	provider := idp.New(t, "https://idp."+name+".test", client.Now())
	body := map[string]any{
		"enabled": true, "idpEntityId": provider.EntityID, "idpSsoUrl": "https://idp." + name + ".test/sso",
		"certificates": []string{base64.StdEncoding.EncodeToString(provider.Certificate.Raw)},
		"attributeMap": map[string]any{"name": "name", "groups": "groups"},
	}
	for field, value := range settings {
		body[field] = value
	}
	saved := client.WithToken(admin.Token).PutJSON("/api/v1/sso/connection", body).AssertOK()

	return federation{t, client, admin, provider, field(t, saved, "data", "ulid")}
}

func (f federation) address(end string) string { return "/api/v1/auth/saml/" + f.ulid + "/" + end }

func (f federation) answer(request, email string) idp.Answer {
	return idp.Answer{
		Service: installation + f.address("metadata"), ACS: installation + f.address("acs"),
		InResponseTo: request, Email: email, Name: "Ada Lovelace", Now: f.client.Now(),
	}
}

// leave starts a sign-in in the browser, and returns the id of the request and the state.
func (f federation) leave(b browser) (request, state string) {
	f.t.Helper()
	response := b.visit(installation + f.address("login"))
	response.AssertStatus(http.StatusFound)
	to, err := url.Parse(response.Header.Get("Location"))
	if err != nil {
		f.t.Fatal(err)
	}
	short, err := base64.StdEncoding.DecodeString(to.Query().Get("SAMLRequest"))
	if err != nil {
		f.t.Fatal(err)
	}
	var asked struct {
		ID string `xml:",attr"`
	}
	if err := xml.NewDecoder(flate.NewReader(strings.NewReader(string(short)))).Decode(&asked); err != nil {
		f.t.Fatal(err)
	}

	return asked.ID, to.Query().Get("RelayState")
}

// deliver posts an answer as the page of the provider does.
func (f federation) deliver(b browser, content, state string) (token, failure string) {
	f.t.Helper()
	request, err := http.NewRequest("POST", installation+f.address("acs"), strings.NewReader(url.Values{"SAMLResponse": {content}, "RelayState": {state}}.Encode()))
	if err != nil {
		f.t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Origin", "https://idp.example.test")

	return handed(f.t, b.WithoutRedirects().Do(request))
}

func handed(t testing.TB, response *webtest.Response) (token, failure string) {
	t.Helper()
	response.AssertStatus(http.StatusFound)
	fragment, ok := strings.CutPrefix(response.Header.Get("Location"), "https://studio.example.test/sso/callback#")
	if !ok {
		t.Fatalf("the browser went to %s", response.Header.Get("Location"))
	}
	values, err := url.ParseQuery(fragment)
	if err != nil {
		t.Fatal(err)
	}

	return values.Get("token"), values.Get("error")
}

func (f federation) signIn(email string, groups ...string) (token, failure string) {
	f.t.Helper()
	b := visitor(f.t, f.client)
	request, state := f.leave(b)
	answer := f.answer(request, email)
	answer.Groups = groups

	return f.deliver(b, f.provider.Send(f.t, answer), state)
}

func (f federation) mustSignIn(email string, groups ...string) string {
	f.t.Helper()
	token, failure := f.signIn(email, groups...)
	if token == "" {
		f.t.Fatalf("%s did not sign in: %s", email, failure)
	}

	return token
}

func me(t testing.TB, client *laraveltest.Client, token string) string {
	t.Helper()

	return client.WithToken(token).GetJSON("/api/v1/auth/me").Body
}

func TestSigningInWithSAML(t *testing.T) {
	t.Parallel()
	client := tests.New(t, samlVariables)
	acme := federate(t, client, "acme", map[string]any{"groupRoleMap": map[string]any{"BI": "editor", "Bosses": "admin"}})

	token := acme.mustSignIn("ada@acme.test", "BI")
	body := me(t, client, token)
	for _, want := range []string{`"email":"ada@acme.test"`, `"name":"Ada Lovelace"`, `"role":"editor"`, `"` + acme.admin.Organization.Name + `"`} {
		if !strings.Contains(body, want) {
			t.Errorf("no %s in %s", want, body)
		}
	}
	// The role is the one of the groups each time, and the account is the same.
	if body := me(t, client, acme.mustSignIn("ADA@acme.test", "Bosses")); !strings.Contains(body, `"role":"admin"`) {
		t.Errorf("the role did not follow the group: %s", body)
	}
	if count := accountsOf(t, client); count != 2 {
		t.Errorf("%d accounts", count)
	}
	// Nobody becomes, or stops being, an owner by signing in.
	owner := tests.Join(t, client, "owner@acme.test", models.Owner, &acme.admin.Organization)
	if err := model.Update(client.Context(), &owner.Membership, map[string]any{"provision_source": models.SAML}); err != nil {
		t.Fatal(err)
	}
	if body := me(t, client, acme.mustSignIn(owner.User.Email, "BI")); !strings.Contains(body, `"role":"owner"`) {
		t.Errorf("the owner changed: %s", body)
	}
}

func TestTheSessionOfAProviderOnlyOpensItsOrganization(t *testing.T) {
	t.Parallel()
	client := tests.New(t, samlVariables)
	acme := federate(t, client, "acme", nil)
	other := tests.Join(t, client, "ada@other.test", models.Owner, nil)
	membership := models.Membership{OrganizationID: acme.admin.Organization.ID, UserID: other.User.ID, Role: models.Viewer}
	if err := model.Create(client.Context(), &membership); err != nil {
		t.Fatal(err)
	}

	session := client.WithToken(acme.mustSignIn(other.User.Email))
	body := session.GetJSON("/api/v1/auth/me").AssertOK().Body
	if strings.Contains(body, other.Organization.ULID) || !strings.Contains(body, acme.admin.Organization.ULID) {
		t.Errorf("sees the other organization: %s", body)
	}
	session.WithHeader("X-Organization", other.Organization.ULID).GetJSON("/api/v1/organizations/current").AssertStatus(http.StatusNotFound)
	session.PostJSON("/api/v1/organizations/switch", map[string]any{"organization": other.Organization.ULID}).AssertStatus(http.StatusNotFound)
	if body := session.GetJSON("/api/v1/organizations/current").AssertOK().Body; !strings.Contains(body, acme.admin.Organization.ULID) {
		t.Errorf("works in %s", body)
	}
	// The one they opened with the password goes everywhere.
	if body := me(t, client, other.Token); !strings.Contains(body, other.Organization.ULID) || !strings.Contains(body, acme.admin.Organization.ULID) {
		t.Errorf("the password lost an organization: %s", body)
	}
}

func TestAProviderCannotTakeAnAccountOfSomebodyElse(t *testing.T) {
	t.Parallel()
	client := tests.New(t, samlVariables)
	acme := federate(t, client, "acme", nil)
	victim := tests.Join(t, client, "victim@other.test", models.Owner, nil)
	if token, _ := acme.signIn(victim.User.Email); token != "" {
		t.Error("signed in as a person of another organization")
	}

	// An answer for one organization is not one for another that trusts the same provider.
	globex := federate(t, client, "globex", map[string]any{
		"idpEntityId": acme.provider.EntityID, "certificates": []string{base64.StdEncoding.EncodeToString(acme.provider.Certificate.Raw)},
	})
	b := visitor(t, client)
	request, state := globex.leave(b)
	if token, _ := globex.deliver(b, acme.provider.Send(t, acme.answer(request, "ada@acme.test")), state); token != "" {
		t.Error("the answer for acme opened globex")
	}
}

func TestWhoTheProviderCannotBringBack(t *testing.T) {
	t.Parallel()
	client := tests.New(t, samlVariables)
	ctx := client.Context()
	acme := federate(t, client, "acme", nil)
	token := acme.mustSignIn("ada@acme.test")
	user, err := model.Query[models.User]().WhereEq("email", "ada@acme.test").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	client.WithToken(acme.admin.Token).DeleteJSON("/api/v1/organizations/members/" + user.ULID)
	if status := client.WithToken(token).GetJSON("/api/v1/organizations/current").Status; status < 400 {
		t.Errorf("who was removed still gets %d", status)
	}

	// The directory took the access away.
	gone := acme.mustSignIn("gone@acme.test")
	directory := directoryOf(t, client, acme.admin)
	leaver, err := model.Query[models.User]().WhereEq("email", "gone@acme.test").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	directory.send("DELETE", "/Users/"+leaver.ULID, "").AssertStatus(http.StatusNoContent)
	if token, _ := acme.signIn("gone@acme.test"); token != "" {
		t.Error("signing in undid the removal")
	}
	if status := client.WithToken(gone).GetJSON("/api/v1/auth/me").Status; status != http.StatusUnauthorized {
		t.Errorf("the old session answers %d", status)
	}

	closed := federate(t, client, "closed", map[string]any{"jitProvisioning": false})
	if token, _ := closed.signIn("new@closed.test"); token != "" {
		t.Error("an account was made, and the connection does not make any")
	}
}

func TestAnAnswerWorksOnceAndInOneBrowser(t *testing.T) {
	t.Parallel()
	client := tests.New(t, samlVariables)
	acme := federate(t, client, "acme", nil)
	refused := func(name, token, failure string) {
		t.Helper()
		if token != "" || failure != "sso.failed" {
			t.Errorf("%s: token %q, error %q", name, token, failure)
		}
	}

	mine := visitor(t, client)
	request, state := acme.leave(mine)
	content := acme.provider.Send(t, acme.answer(request, "ada@acme.test"))
	token, failure := acme.deliver(visitor(t, client), content, state)
	refused("somebody else's browser", token, failure)
	victim := visitor(t, client)
	acme.leave(victim)
	token, failure = acme.deliver(victim, content, state)
	refused("a browser with another sign-in", token, failure)
	if token, failure = acme.deliver(mine, content, state); token == "" {
		t.Fatal(failure)
	}
	token, failure = acme.deliver(mine, content, state)
	refused("twice", token, failure)

	late := visitor(t, client)
	request, state = acme.leave(late)
	client.Travel(11 * time.Minute)
	token, failure = acme.deliver(late, acme.provider.Send(t, acme.answer(request, "ada@acme.test")), state)
	refused("too late", token, failure)

	token, failure = acme.deliver(visitor(t, client), acme.provider.Send(t, acme.answer("", "ada@acme.test")), "")
	refused("without asking", token, failure)

	// Another organization takes answers it did not ask for, but each one only once.
	open := federate(t, client, "open", map[string]any{"allowIdpInitiated": true})
	unasked := open.provider.Send(t, open.answer("", "ada@open.test"))
	if token, failure = open.deliver(visitor(t, client), unasked, ""); token == "" {
		t.Fatal(failure)
	}
	token, failure = open.deliver(visitor(t, client), unasked, "")
	refused("the same one again", token, failure)
	client.Travel(5*time.Minute + 30*time.Second)
	token, failure = open.deliver(visitor(t, client), unasked, "")
	refused("again, while the clocks may still differ", token, failure)
	token, failure = open.deliver(visitor(t, client), open.provider.Send(t, open.answer("_other", "ada@open.test")), "")
	refused("for a request nobody made", token, failure)
}

func TestTheCookieOfASignInComesBackFromAnotherSite(t *testing.T) {
	t.Parallel()
	client := tests.New(t, samlVariables)
	acme := federate(t, client, "acme", nil)
	cookie := visitor(t, client).visit(installation + acme.address("login")).Header.Get("Set-Cookie")
	for _, want := range []string{"HttpOnly", "Secure", "SameSite=None", "Path=/api/v1/auth/saml"} {
		if !strings.Contains(cookie, want) {
			t.Errorf("no %s in %s", want, cookie)
		}
	}

	post := federate(t, client, "post", map[string]any{"requestBinding": "post"})
	page := visitor(t, client).visit(installation + post.address("login")).AssertOK()
	if !strings.Contains(page.Body, `action="https://idp.post.test/sso"`) || page.Header.Get("X-Frame-Options") != "DENY" {
		t.Errorf("the page is %s", page.Body)
	}
}

func TestSettingsOfAConnection(t *testing.T) {
	t.Parallel()
	client := tests.New(t, samlVariables)
	acme := federate(t, client, "acme", nil)
	admin := client.WithToken(acme.admin.Token)

	for _, bad := range []map[string]any{
		{"idpSsoUrl": "javascript:alert(1)"}, {"idpSsoUrl": "//evil.example.test"}, {"idpEntityId": strings.Repeat("a", 256)},
		{"certificates": []string{"AAAA"}}, {"defaultRole": "owner"}, {"groupRoleMap": map[string]any{"B.Staff": "owner"}}, {"clockSkewS": 301},
	} {
		admin.PutJSON("/api/v1/sso/connection", bad).AssertStatus(http.StatusUnprocessableEntity)
	}

	// The key stays here, and is not readable in the database either.
	answer := admin.PostJSON("/api/v1/sso/connection/keypair", nil).AssertOK()
	stored, err := tenant.Unscoped[models.SsoConnection]("reads what was stored").WhereEq("ulid", acme.ulid).First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(answer.Body, "PRIVATE") || strings.Contains(answer.Body, *stored.SPPrivateKey) || strings.Contains(*stored.SPPrivateKey, "PRIVATE") {
		t.Error("the private key came out")
	}
	admin.PutJSON("/api/v1/sso/connection", map[string]any{"signAuthnRequests": true}).AssertOK()
	if to := visitor(t, client).visit(installation + acme.address("login")).Header.Get("Location"); !strings.Contains(to, "&Signature=") {
		t.Errorf("the request is not signed: %s", to)
	}

	// Another administrator sees nothing of this.
	other := tests.Join(t, client, "admin@other.test", models.Admin, nil)
	if body := client.WithToken(other.Token).GetJSON("/api/v1/sso/connection").AssertOK().Body; !strings.Contains(body, `"connection":null`) {
		t.Errorf("sees %s", body)
	}

	// A field can be emptied, and then nobody signs in.
	admin.PutJSON("/api/v1/sso/connection", map[string]any{"idpSsoUrl": nil}).AssertOK()
	if _, failure := handed(t, visitor(t, client).visit(installation+acme.address("login"))); failure != "sso.disabled" {
		t.Errorf("error %q", failure)
	}
}

func TestAnAnswerTriedInTheSettings(t *testing.T) {
	t.Parallel()
	client := tests.New(t, samlVariables)
	acme := federate(t, client, "acme", nil)
	content := acme.provider.Send(t, acme.answer("_gone", "ada@acme.test"))
	tried := client.WithToken(acme.admin.Token).PostJSON("/api/v1/sso/connection/test", map[string]any{"samlResponse": content}).AssertOK()
	if field(t, tried, "data", "probe", "ok") != "true" || field(t, tried, "data", "probe", "email") != "ada@acme.test" {
		t.Errorf("tried: %s", tried.Body)
	}
	if count := accountsOf(t, client); count != 1 {
		t.Error("trying it made an account")
	}
}

func TestANewMapChangesTheRolesOfTheDirectory(t *testing.T) {
	t.Parallel()
	client := tests.New(t, samlVariables)
	acme := federate(t, client, "acme", nil)
	directory := directoryOf(t, client, acme.admin)
	ada := directory.create("ada@acme.test", "")
	directory.send("POST", "/Groups", `{"displayName":"BI.Team","members":[{"value":"`+ada+`"}]}`).AssertStatus(http.StatusCreated)
	if role := directory.role(ada); role != "viewer" {
		t.Fatalf("started as %s", role)
	}
	client.WithToken(acme.admin.Token).PutJSON("/api/v1/sso/connection", map[string]any{"groupRoleMap": map[string]any{"BI.Team": "editor"}}).AssertOK()
	if role := directory.role(ada); role != "editor" {
		t.Errorf("stayed as %s", role)
	}
}

func TestTurningSAMLOffFromTheConsole(t *testing.T) {
	t.Parallel()
	client := tests.New(t, samlVariables)
	acme, globex := federate(t, client, "acme", nil), federate(t, client, "globex", nil)
	on := func() int64 {
		count, err := tenant.Unscoped[models.SsoConnection]("counts them all").WhereEq("enabled", true).Count(client.Context())
		if err != nil {
			t.Fatal(err)
		}

		return int64(count)
	}

	client.Command("mad-dash:sso-disable --list").AssertSuccessful().AssertOutputContains(acme.admin.Organization.Slug + " on")
	client.Command("mad-dash:sso-disable --org=nobody").AssertExitCode(2)
	if on() != 2 {
		t.Fatal("looking turned something off")
	}
	client.Command("mad-dash:sso-disable --org=" + acme.admin.Organization.Slug).AssertSuccessful()
	if on() != 1 {
		t.Errorf("%d are on", on())
	}
	client.Command("mad-dash:sso-disable").AssertSuccessful()
	if on() != 0 {
		t.Errorf("%d are on", on())
	}
	if token, failure := globex.deliver(visitor(t, client), "x", ""); token != "" || failure != "sso.disabled" {
		t.Errorf("token %q, error %q", token, failure)
	}
	client.PostJSON("/api/v1/auth/login", map[string]any{"email": acme.admin.User.Email, "password": tests.Password}).AssertOK()
}
