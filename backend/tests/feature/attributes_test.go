package feature_test

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/attributes"
	"app/ldap/ldaptest"
	"app/models"
	"app/tenant"
	"app/tests"
)

// attributesOf is what the organization knows of a member: each attribute, who gave it, and
// whether that is the one in use.
func attributesOf(t *testing.T, client *laraveltest.Client, admin tests.Person, email string) string {
	t.Helper()
	user, err := model.Query[models.User]().WhereEq("email", email).First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	var answer struct {
		Data []struct {
			Name, Source string
			Values       []string
			Used         bool
		}
	}
	body := client.WithToken(admin.Token).Get("/api/v1/organizations/members/" + user.ULID + "/attributes").AssertOK().Body
	if err := json.Unmarshal([]byte(body), &answer, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}
	var said []string
	for _, a := range answer.Data {
		one := fmt.Sprintf("%s=%s of %s", a.Name, strings.Join(a.Values, ","), a.Source)
		if !a.Used {
			one += " covered"
		}
		said = append(said, one)
	}

	return strings.Join(said, "; ")
}

func TestWhoWritesTheAttributesOfAMember(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bob := tests.Join(t, client, "bob@example.com", models.Admin, &ana.Organization)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	address, all := "/api/v1/organizations/members/"+eva.User.ULID+"/attributes", "/api/v1/organizations/current/attributes"
	body := func(name string, values ...string) map[string]any {
		return map[string]any{"attributes": []any{map[string]any{"name": name, "values": append([]string{}, values...)}}}
	}

	admin := client.WithToken(bob.Token)
	admin.PutJSON(address, body("region", "south", " south ", "north")).AssertOK()
	if got := attributesOf(t, client, ana, "eva@example.com"); got != "region=south,north of local" {
		t.Error(got)
	}
	contains(t, admin.Get(all).AssertOK().Body, `{"data":[{"name":"region","members":1}]}`)

	// Not even about themselves, and never about another organization.
	editor, stranger := client.WithToken(eva.Token), client.WithToken(bia.Token)
	refused(t, editor.Get(address), http.StatusForbidden, "auth.forbidden")
	refused(t, editor.PutJSON(address, body("region", "all")), http.StatusForbidden, "auth.forbidden")
	refused(t, editor.Get(all), http.StatusForbidden, "auth.forbidden")
	refused(t, stranger.Get(address), http.StatusNotFound, "resource.not_found")
	refused(t, stranger.PutJSON(address, body("region", "all")), http.StatusNotFound, "resource.not_found")
	contains(t, stranger.Get(all).AssertOK().Body, `{"data":[]}`)

	for name, sent := range map[string]any{
		"a name with spaces": body("the region", "x"), "a capital letter": body("Region", "x"), "a long value": body("region", strings.Repeat("a", 256)),
		"twice":   map[string]any{"attributes": []any{map[string]any{"name": "region", "values": []string{"a"}}, map[string]any{"name": "region", "values": []string{"b"}}}},
		"nothing": map[string]any{}, "no list": map[string]any{"attributes": "region"},
	} {
		t.Run(name, func(t *testing.T) {
			refused(t, admin.PutJSON(address, sent), http.StatusUnprocessableEntity, "validation.failed")
		})
	}
	if got := attributesOf(t, client, ana, "eva@example.com"); got != "region=south,north of local" {
		t.Error(got)
	}
	admin.PutJSON(address, map[string]any{"attributes": []any{}}).AssertOK()
	if got := attributesOf(t, client, ana, "eva@example.com"); got != "" {
		t.Error(got)
	}
}

// The first origin that has an attribute gives all of its values, and nothing opens for who
// has none.
func TestWhichOriginOpensTheRows(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Viewer, &ana.Organization)
	source := connect(t, client, ana, nil)
	url, _ := modeled(t, client, ana, source, sales())
	owner := client.WithToken(ana.Token)
	rules := policy{t, owner, "/api/v1/datasources/" + source.ULID + "/row-policy"}
	rules.save([]map[string]any{{"name": "orders", "mode": "filter", "column": "region", "attribute": "region", "grants": []any{}}})
	owner.PutJSON(rules.url+"/protection", map[string]any{"mode": "rules", "baseline": rules.baseline()}).AssertOK()

	set := func(origin models.Source, values ...string) {
		t.Helper()
		given := attributes.Values{}
		if values != nil {
			given["region"] = values
		}
		if err := attributes.Set(tenant.WithOrganization(client.Context(), &ana.Organization), eva.User.ID, origin, given); err != nil {
			t.Fatal(err)
		}
	}
	reads := func(when, want string) {
		t.Helper()
		body := client.WithToken(eva.Token).Get(url + "/field-values?field=region").AssertOK().Body
		if !strings.Contains(body, `"values":`+want) {
			t.Errorf("%s: %s, not %s", when, body, want)
		}
	}
	reads("nobody said anything", `[]`)
	set(models.OIDC, "south")
	reads("the provider of the installation", `["south"]`)
	set(models.LDAP, "north")
	reads("LDAP before it", `["north"]`)
	set(models.SAML, "south")
	reads("SAML before LDAP", `["south"]`)
	set(models.SCIM, "north")
	reads("SCIM before SAML", `["north"]`)
	set(models.Local, "south")
	reads("the screen before all", `["south"]`)
	if got := attributesOf(t, client, ana, "eva@example.com"); got !=
		"region=south of local; region=north of scim covered; region=south of saml covered; region=north of ldap covered; region=south of oidc covered" {
		t.Error(got)
	}
	set(models.Local)
	reads("the screen has nothing", `["north"]`)
	client.WithToken(ana.Token).PutJSON("/api/v1/organizations/members/"+eva.User.ULID+"/attributes",
		map[string]any{"attributes": []any{map[string]any{"name": "region", "values": []string{}}}}).AssertOK()
	reads("the screen says none", `[]`)
	set(models.Local, "south", "north", "nowhere")
	reads("more than one", `["north","south"]`)
}

func TestSCIMGivesAttributes(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@acme.test", models.Owner, nil)
	acme := directoryOf(t, client, ana)
	const ours, enterprise = "urn:ietf:params:scim:schemas:extension:maddash:2.0:User", "urn:ietf:params:scim:schemas:extension:enterprise:2.0:User"
	leo := acme.create("leo@acme.test", `,"`+ours+`":{"region":["south","north"],"level":3},"`+enterprise+`":{"department":"Sales"}`)
	is := func(want string) {
		t.Helper()
		if got := attributesOf(t, client, ana, "leo@acme.test"); got != want {
			t.Errorf("got %s, not %s", got, want)
		}
	}
	is("department=Sales of scim; level=3 of scim; region=south,north of scim")
	acme.patch("/Users/"+leo, `{"op":"replace","path":"`+ours+`:region","value":"north"}`).AssertOK()
	is("department=Sales of scim; level=3 of scim; region=north of scim")
	acme.patch("/Users/"+leo, `{"op":"remove","path":"`+enterprise+`:department"}`).AssertOK()
	is("level=3 of scim; region=north of scim")
	acme.send("PUT", "/Users/"+leo, `{"userName":"leo@acme.test","displayName":"Leo","active":true}`).AssertOK()
	is("")
}

func TestSAMLGivesAttributes(t *testing.T) {
	client := tests.New(t, samlVariables)
	acme := federate(t, client, "acme", map[string]any{
		"groupRoleMap": map[string]any{"BI": "viewer"}, "attributeMap": map[string]any{"name": "name", "groups": "groups", "others": map[string]any{"region": "https://idp/claims/area"}},
	})
	signsIn := func(more string) {
		t.Helper()
		b := visitor(t, client)
		request, state := acme.leave(b)
		answer := acme.answer(request, "ada@acme.test")
		answer.Groups = []string{"BI"}
		answer.Edit = func(assertion string) string {
			return strings.Replace(assertion, "</saml:AttributeStatement>", more+"</saml:AttributeStatement>", 1)
		}
		if token, failure := acme.deliver(b, acme.provider.Send(t, answer), state); token == "" {
			t.Fatalf("no session: %s", failure)
		}
	}
	signsIn(`<saml:Attribute Name="https://idp/claims/area"><saml:AttributeValue>south</saml:AttributeValue><saml:AttributeValue>north</saml:AttributeValue></saml:Attribute>` +
		`<saml:Attribute Name="other"><saml:AttributeValue>x</saml:AttributeValue></saml:Attribute>`)
	if got := attributesOf(t, client, acme.admin, "ada@acme.test"); got != "region=south,north of saml" {
		t.Error(got)
	}
	// What it does not send any more is gone.
	signsIn("")
	if got := attributesOf(t, client, acme.admin, "ada@acme.test"); got != "" {
		t.Error(got)
	}
}

func TestLDAPGivesAttributes(t *testing.T) {
	leo := inLDAP("leo", "Bosses")
	leo.Attributes["employeeNumber"], leo.Attributes["area"] = []string{"4711"}, []string{"south", "north"}
	client, server, owner := office(t, leo)
	data[struct{ Token string }](t, signIn(client, "leo@example.com", "leo knows"))
	if got := attributesOf(t, client, owner, "leo@example.com"); got != "region=south,north of ldap; seller_code=4711 of ldap" {
		t.Error(got)
	}
	server.Set(ldaptest.Entry{DN: "cn=finder", Password: "finds"}, inLDAP("leo", "Bosses"))
	data[struct{ Token string }](t, signIn(client, "leo@example.com", "leo knows"))
	if got := attributesOf(t, client, owner, "leo@example.com"); got != "" {
		t.Error(got)
	}
}

func TestOIDCGivesAttributes(t *testing.T) {
	provider := newIssuer(t)
	variables := provider.variables()
	variables["MD_OIDC_ATTRIBUTES"] = "region=area; seller_code"
	client := tests.New(t, variables)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	tests.Join(t, client, "ada@example.com", models.Viewer, &ana.Organization)
	for want, change := range map[string]func(map[string]any){
		"region=south,north of oidc; seller_code=42 of oidc": func(claims map[string]any) {
			claims["area"], claims["seller_code"] = []string{"south", "north"}, 42
		},
		"": nil,
	} {
		if token, failure := provider.signIn(t, client, "ada@example.com", change); token == "" {
			t.Fatalf("no session: %s", failure)
		}
		if got := attributesOf(t, client, ana, "ada@example.com"); got != want {
			t.Errorf("got %s, not %s", got, want)
		}
	}
}
