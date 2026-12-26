package feature_test

import (
	stdmaps "maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mailtest"
	"go.laravel.com/model"

	"app/ldap/ldaptest"
	"app/mails"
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

	return officeWith(t, nil, entries...)
}

func officeWith(t *testing.T, variables map[string]string, entries ...ldaptest.Entry) (*laraveltest.Client, *ldaptest.Server, tests.Person) {
	t.Helper()
	finder := ldaptest.Entry{DN: "cn=finder", Password: "finds"}
	server := ldaptest.New(t, append(entries, finder)...)
	settings := map[string]string{
		"MD_LDAP_URL": server.URL, "MD_LDAP_BASE_DN": "dc=example,dc=com", "MD_LDAP_BIND_DN": finder.DN, "MD_LDAP_BIND_PASSWORD": finder.Password,
		"MD_LDAP_ORGANIZATION": "acme", "MD_LDAP_GROUP_ROLES": "Bosses=admin; Analysts=editor", "MD_LDAP_ATTRIBUTES": "seller_code=employeeNumber; region=area", "MD_AUTH_PER_MINUTE": "100",
	}
	stdmaps.Copy(settings, variables)
	client := tests.New(t, settings)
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

func isMember(t *testing.T, client *laraveltest.Client, email string) bool {
	t.Helper()
	found, err := model.Query[models.Membership]().WhereIn("user_id", db.Table("users").WhereEq("email", email).Select("id")).First(client.Context())
	if err != nil {
		t.Fatal(err)
	}

	return found.DeactivatedAt == nil
}

const checkDirectory = "mad-dash:check-directory"

func TestWhoLeavesTheDirectoryLosesTheAccess(t *testing.T) {
	finder := ldaptest.Entry{DN: "cn=finder", Password: "finds"}
	leo, bia, caio, dora := inLDAP("leo", "Bosses"), inLDAP("bia", "Analysts"), inLDAP("caio", "Analysts"), inLDAP("dora", "Analysts")
	client, server, owner := office(t, leo, bia, caio, dora, inLDAP("eva", "Analysts"))
	invited := tests.Join(t, client, "eva@example.com", models.Viewer, &owner.Organization)
	sessions := map[string]*laraveltest.Client{}
	for _, name := range []string{"leo", "bia", "caio", "dora"} {
		sessions[name] = client.WithToken(data[struct{ Token string }](t, signIn(client, name+"@example.com", name+" knows")).Token)
	}

	// A directory that does not answer says nothing about anybody.
	server.Break(true)
	client.Command(checkDirectory).AssertFailed()
	server.Break(false)
	for name, session := range sessions {
		if session.Get(here).Status != http.StatusOK {
			t.Errorf("%s lost the access when the directory did not answer", name)
		}
	}

	off := inLDAP("bia", "Analysts")
	off.Attributes["userAccountControl"] = []string{"514"}
	moved := inLDAP("dora", "Bosses")
	moved.Attributes["area"] = []string{"South"}
	server.Set(finder, off, inLDAP("caio", "Kitchen"), moved)
	client.Command(checkDirectory).AssertSuccessful()
	for name, wants := range map[string]bool{"leo": false, "bia": false, "caio": false, "dora": true} {
		if is := isMember(t, client, name+"@example.com"); is != wants {
			t.Errorf("%s is a member: %v", name, is)
		}
		if in := sessions[name].Get(here).Status == http.StatusOK; in != wants {
			t.Errorf("the session of %s works: %v", name, in)
		}
	}
	if role, _ := roleOf(t, client, "dora@example.com"); role != models.Admin {
		t.Errorf("the new group gives %s", role)
	}
	contains(t, client.WithToken(owner.Token).Get("/api/v1/organizations/members/"+userOf(t, client, "dora@example.com").ULID+"/attributes").AssertOK().Body, "South")
	// Who was invited, and the owner, are not of the directory.
	client.WithToken(invited.Token).Get(here).AssertOK()
	client.WithToken(owner.Token).Get(here).AssertOK()
	contains(t, client.WithToken(owner.Token).Get("/api/v1/organizations/current/audit").AssertOK().Body, `"member_removed"`)

	// The directory gives back only what it took: by itself, and at the next sign-in.
	server.Set(finder, leo, bia, caio, dora)
	data[struct{ Token string }](t, signIn(client, "leo@example.com", "leo knows"))
	client.Command(checkDirectory).AssertSuccessful()
	for _, name := range []string{"leo", "bia", "caio"} {
		if !isMember(t, client, name+"@example.com") {
			t.Errorf("%s came back and has no access", name)
		}
	}
	if _, err := db.Table("organization_user").WhereEq("user_id", userOf(t, client, "bia@example.com").ID).
		Update(client.Context(), db.Values{"deactivated_at": "2026-01-01 00:00:00"}); err != nil {
		t.Fatal(err)
	}
	client.Command(checkDirectory).AssertSuccessful()
	if isMember(t, client, "bia@example.com") {
		t.Error("the directory gave back an access that it did not take")
	}
}

func userOf(t *testing.T, client *laraveltest.Client, email string) models.User {
	t.Helper()
	user, err := model.Query[models.User]().WhereEq("email", email).First(client.Context())
	if err != nil {
		t.Fatal(err)
	}

	return user
}

func TestTooManyPeopleMissingIsAMistakeOfTheDirectory(t *testing.T) {
	finder := ldaptest.Entry{DN: "cn=finder", Password: "finds"}
	var all []ldaptest.Entry
	for i := range 31 {
		all = append(all, inLDAP("p"+strconv.Itoa(i), "Analysts"))
	}
	client, server, owner := officeWith(t, map[string]string{"MAIL_MAILER": "smtp"}, all...)
	admin := tests.Join(t, client, "admin@example.com", models.Admin, &owner.Organization)
	emails := mailtest.New(client)
	for i := range all {
		signIn(client, "p"+strconv.Itoa(i)+"@example.com", "p"+strconv.Itoa(i)+" knows").AssertOK()
	}
	members := func() (count int) {
		for i := range all {
			if isMember(t, client, "p"+strconv.Itoa(i)+"@example.com") {
				count++
			}
		}

		return count
	}

	// Six of 31 is less than one in five.
	server.Set(append(all[6:], finder)...)
	client.Command(checkDirectory).AssertSuccessful()
	if left := members(); left != 25 {
		t.Fatalf("%d are left", left)
	}
	// Six of 25 is more.
	server.Set(append(all[12:], finder)...)
	client.Command(checkDirectory)
	client.Command(checkDirectory)
	if left := members(); left != 25 {
		t.Fatalf("%d are left, and nobody should have lost the access", left)
	}
	told := map[string]int{}
	for _, sent := range emails.Queued[mails.Account]() {
		if !strings.Contains(sent.Mailable.Subject, "missing from the directory") {
			continue
		}
		for _, who := range []string{owner.User.Email, admin.User.Email, "p20@example.com"} {
			if sent.HasTo(who) {
				told[who]++
			}
		}
		contains(t, sent.HTML, "6 of the 25")
	}
	if told[owner.User.Email] != 1 || told[admin.User.Email] != 1 || len(told) != 2 {
		t.Errorf("told %v", told)
	}
	client.Command(checkDirectory + " --all").AssertSuccessful()
	if left := members(); left != 19 {
		t.Errorf("%d are left", left)
	}
	// Five at once is a small company on a bad day.
	server.Set(append(all[17:], finder)...)
	client.Command(checkDirectory).AssertSuccessful()
	if left := members(); left != 14 {
		t.Errorf("%d are left", left)
	}
}
