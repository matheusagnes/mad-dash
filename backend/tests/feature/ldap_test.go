package feature_test

import (
	"net/http"
	"slices"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/ldap/ldaptest"
	"app/models"
	"app/tests"
)

func inLDAP(name string, groups ...string) ldaptest.Entry {
	for i, group := range groups {
		groups[i] = "cn=" + group + ",ou=groups,dc=example,dc=com"
	}

	return ldaptest.Entry{DN: "uid=" + name + ",ou=people,dc=example,dc=com", Password: name + " knows", Attributes: map[string][]string{
		"objectClass": {"person"}, "mail": {name + "@example.com"}, "displayName": {name + " of LDAP"}, "memberOf": groups,
	}}
}

// office is an installation with a directory, and who owns the organization that it fills.
func office(t *testing.T, entries ...ldaptest.Entry) (*laraveltest.Client, *ldaptest.Server, tests.Person) {
	t.Helper()
	finder := ldaptest.Entry{DN: "cn=finder", Password: "finds"}
	server := ldaptest.New(t, append(entries, finder)...)
	client := tests.New(t, map[string]string{
		"MD_LDAP_URL": server.URL, "MD_LDAP_BASE_DN": "dc=example,dc=com", "MD_LDAP_BIND_DN": finder.DN, "MD_LDAP_BIND_PASSWORD": finder.Password,
		"MD_LDAP_ORGANIZATION": "acme", "MD_LDAP_GROUP_ROLES": "Bosses=admin; Analysts=editor", "MD_LDAP_ATTRIBUTES": "seller_code=employeeNumber; region=area", "MD_AUTH_PER_MINUTE": "100",
	})
	owner := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	if err := model.Update(client.Context(), &owner.Organization, db.Values{"slug": "acme"}); err != nil {
		t.Fatal(err)
	}

	return client, server, owner
}

func roleOf(t *testing.T, client *laraveltest.Client, email string) (role models.Role, source models.Source) {
	t.Helper()
	found, err := model.Query[models.Membership]().WhereIn("user_id", db.Table("users").WhereEq("email", email).Select("id")).Get(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 {
		t.Fatalf("%s is in %d organizations", email, len(found))
	}

	return found[0].Role, found[0].ProvisionSource
}

func TestSigningInWithThePasswordOfTheDirectory(t *testing.T) {
	client, server, owner := office(t, inLDAP("leo", "Analysts", "Bosses"), inLDAP("bia", "Analysts"), inLDAP("caio", "Kitchen"))
	theirs := tests.Join(t, client, "carla@example.com", models.Owner, nil)

	opened := data[struct{ Token string }](t, signIn(client, "leo@example.com", "leo knows"))
	for _, part := range []string{owner.Organization.ULID, `"role":"admin"`, `"name":"leo of LDAP"`} {
		contains(t, client.WithToken(opened.Token).Get(myself).AssertOK().Body, part)
	}
	account := client.WithToken(opened.Token).Get("/api/v1/me/account").AssertOK().Body
	contains(t, account, `"method":"ldap"`)
	contains(t, account, `"canChangePassword":false`)
	client.WithToken(opened.Token).WithHeader("X-Organization", theirs.Organization.ULID).Get(here).AssertNotFound()
	if role, source := roleOf(t, client, "leo@example.com"); role != models.Admin || source != models.LDAP {
		t.Errorf("%s from %s", role, source)
	}

	before := accountsOf(t, client)
	for name, c := range map[string][2]string{
		"another password":   {"leo@example.com", "bia knows"},
		"nobody":             {"stranger@example.com", "leo knows"},
		"none of the groups": {"caio@example.com", "caio knows"},
	} {
		t.Run(name, func(t *testing.T) {
			refused(t, signIn(client, c[0], c[1]), http.StatusUnauthorized, "auth.unauthenticated")
		})
	}
	if after := accountsOf(t, client); after != before {
		t.Errorf("%d accounts, and there were %d", after, before)
	}

	// The groups are read again each time.
	server.Set(ldaptest.Entry{DN: "cn=finder", Password: "finds"}, inLDAP("leo", "Analysts"))
	data[struct{ Token string }](t, signIn(client, "leo@example.com", "leo knows"))
	if role, _ := roleOf(t, client, "leo@example.com"); role != models.Editor {
		t.Errorf("still %s", role)
	}
	server.Set(ldaptest.Entry{DN: "cn=finder", Password: "finds"}, inLDAP("leo"))
	refused(t, signIn(client, "leo@example.com", "leo knows"), http.StatusUnauthorized, "auth.unauthenticated")

	// Whoever lost the access here does not get it back there.
	server.Set(ldaptest.Entry{DN: "cn=finder", Password: "finds"}, inLDAP("leo", "Bosses"))
	if _, err := db.Table("organization_user").WhereEq("provision_source", models.LDAP).Update(client.Context(), db.Values{"deactivated_at": "2026-01-01 00:00:00"}); err != nil {
		t.Fatal(err)
	}
	refused(t, signIn(client, "leo@example.com", "leo knows"), http.StatusUnauthorized, "auth.unauthenticated")
}

func TestTheDirectoryOnlyAnswersForItsOwnPeople(t *testing.T) {
	client, server, owner := office(t, inLDAP("ana", "Analysts"), inLDAP("bia", "Bosses"), inLDAP("caio", "Bosses"), inLDAP("carla", "Bosses"))
	tests.Join(t, client, "bia@example.com", models.Viewer, &owner.Organization)
	caio := tests.Join(t, client, "caio@example.com", models.Viewer, &owner.Organization)
	if _, err := db.Table("organization_user").WhereEq("user_id", caio.User.ID).Update(client.Context(), db.Values{"provision_source": models.SCIM}); err != nil {
		t.Fatal(err)
	}
	carla := tests.Join(t, client, "carla@example.com", models.Owner, nil)

	// The role of who was not put there by it stays.
	data[struct{ Token string }](t, signIn(client, "ana@example.com", "ana knows"))
	if role, source := roleOf(t, client, "ana@example.com"); role != models.Owner || source != models.Local {
		t.Errorf("%s from %s", role, source)
	}
	for _, name := range []string{"bia", "caio"} {
		data[struct{ Token string }](t, signIn(client, name+"@example.com", name+" knows"))
		if role, source := roleOf(t, client, name+"@example.com"); role != models.Viewer || source == models.LDAP {
			t.Errorf("%s: %s from %s", name, role, source)
		}
	}
	// Somebody of another organization has to be invited.
	refused(t, signIn(client, "carla@example.com", "carla knows"), http.StatusUnauthorized, "auth.unauthenticated")
	client.WithToken(carla.Token).Get(here).AssertOK()

	// A password of here needs no directory.
	server.Break(true)
	signIn(client, "ana@example.com", tests.Password).AssertOK()
	refused(t, signIn(client, "ana@example.com", "wrong"), http.StatusServiceUnavailable, "auth.directory_unavailable")
	refused(t, signIn(client, "stranger@example.com", "wrong"), http.StatusServiceUnavailable, "auth.directory_unavailable")
}

func TestThePasswordsAreCountedBeforeTheDirectoryIsAsked(t *testing.T) {
	client, server, _ := office(t, inLDAP("leo", "Bosses"))
	for range 5 {
		refused(t, signIn(client, "leo@example.com", "wrong"), http.StatusUnauthorized, "auth.unauthenticated")
	}
	asked := len(server.Binds())
	refused(t, signIn(client, "leo@example.com", "leo knows"), http.StatusTooManyRequests, "auth.too_many_attempts")
	if tried := server.Binds(); len(tried) != asked {
		t.Errorf("the directory was asked again: %v", tried[asked:])
	}
}

func TestAPersonOfTheDirectoryHasASecondFactor(t *testing.T) {
	client, _, owner := office(t, inLDAP("leo", "Bosses"))
	client.Freeze()
	leo := client.WithToken(data[struct{ Token string }](t, signIn(client, "leo@example.com", "leo knows")).Token)
	if _, err := db.Table("organizations").Update(client.Context(), db.Values{"requires_second_factor": true}); err != nil {
		t.Fatal(err)
	}
	refused(t, leo.Get(here), http.StatusForbidden, "auth.second_factor_required")
	app, _ := enroll(t, leo)
	leo.Get(here).AssertOK()
	half := challenge(t, client, "leo@example.com", "leo knows")
	data[struct{ Token string }](t, answer(client, half, app.next(t)))

	enroll(t, client.WithToken(owner.Token))
	if without := data[struct{ WithoutSecondFactor int }](t, client.WithToken(owner.Token).Get(rules)); without.WithoutSecondFactor != 0 {
		t.Errorf("%+v", without)
	}
}

func TestTheDirectoryIsAskedAboutEverybody(t *testing.T) {
	client, server, _ := office(t)
	signIn(client, "stranger@example.com", "x")
	signIn(client, "ana@example.com", "x")
	if binds := server.Binds(); len(binds) != 4 || !slices.Equal(binds[:2], binds[2:]) {
		t.Errorf("the time tells who has an account: %v", binds)
	}
}
