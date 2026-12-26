package feature_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/auth/social"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mail"
	"go.laravel.com/mailtest"

	"app/mails"
	"app/models"
	"app/tests"
	"app/tokens"
)

var withSocial = map[string]string{
	"APP_URL": installation, "MD_STUDIO_URL": "https://studio.example.test",
	"GOOGLE_CLIENT_ID": "g", "GOOGLE_CLIENT_SECRET": "g secret", "GITHUB_CLIENT_ID": "h", "GITHUB_CLIENT_SECRET": "h secret",
}

func with(variables map[string]string, more ...string) map[string]string {
	all := map[string]string{}
	for name, value := range variables {
		all[name] = value
	}
	for i := 0; i < len(more); i += 2 {
		all[more[i]] = more[i+1]
	}

	return all
}

// arrive comes back from a provider, and returns what the studio is told.
func arrive(t *testing.T, client *laraveltest.Client, provider social.Provider, profile *social.Profile) (what, value string) {
	t.Helper()
	response := browser{t, client.NewBrowser().FakeSocial(provider, profile)}.visit(installation + "/api/v1/auth/social/" + string(provider) + "/callback")
	response.AssertStatus(http.StatusFound)
	to := response.Header.Get("Location")
	rest, ok := strings.CutPrefix(to, "https://studio.example.test/sso/callback#")
	if !ok {
		t.Fatalf("sent to %s", to)
	}
	what, value, _ = strings.Cut(rest, "=")
	value, err := url.PathUnescape(value)
	if err != nil {
		t.Fatal(err)
	}

	return what, value
}

func google(id, email string, verified bool) *social.Profile {
	return &social.Profile{Provider: social.Google, ID: id, Name: "Somebody", Email: email, EmailVerified: verified}
}

func TestTheAccountOfAnAddressOpensWithGoogle(t *testing.T) {
	client := tests.New(t, withSocial)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	if _, err := db.Table("users").Update(client.Context(), db.Values{"email_verified_at": "2026-01-01 00:00:00"}); err != nil {
		t.Fatal(err)
	}

	what, token := arrive(t, client, social.Google, google("1", "ANA@example.com", true))
	if what != "token" {
		t.Fatalf("%s: %s", what, token)
	}
	contains(t, me(t, client, token), `"email":"ana@example.com"`)
	contains(t, client.WithToken(token).Get("/api/v1/me/account").AssertOK().Body, `"method":"google"`)
	client.WithToken(ana.Token).Get(here).AssertOK()

	// From here on it is the id that counts, on either side.
	if what, token := arrive(t, client, social.Google, google("1", "new@example.com", true)); what != "token" || !strings.Contains(me(t, client, token), `"email":"ana@example.com"`) {
		t.Errorf("the same account with another address: %s %s", what, token)
	}
	if what, failure := arrive(t, client, social.GitHub, &social.Profile{ID: "1", Email: "other@example.com", EmailVerified: true}); what != "error" || failure != "sso.no_account" {
		t.Errorf("the same id at another provider: %s %s", what, failure)
	}
	if _, err := db.Table("users").WhereEq("id", ana.User.ID).Update(client.Context(), db.Values{"deactivated_at": "2026-01-01 00:00:00"}); err != nil {
		t.Fatal(err)
	}
	if what, failure := arrive(t, client, social.Google, google("1", "ana@example.com", true)); what != "error" || failure != "sso.failed" {
		t.Errorf("a deactivated account: %s %s", what, failure)
	}
}

func TestStrangersGetNoAccountFromGoogle(t *testing.T) {
	client := tests.New(t, withSocial)
	tests.Join(t, client, "ana@example.com", models.Owner, nil)
	before := accountsOf(t, client)
	for name, c := range map[string]struct {
		profile *social.Profile
		failure string
	}{
		"nobody here":                  {google("7", "stranger@example.com", true), "sso.no_account"},
		"an address nobody checked":    {google("8", "ana@example.com", false), "sso.email_unverified"},
		"no address":                   {google("9", "", false), "sso.email_unverified"},
		"no id, which would be shared": {google("", "ana@example.com", true), "sso.email_unverified"},
	} {
		if what, failure := arrive(t, client, social.Google, c.profile); what != "error" || failure != c.failure {
			t.Errorf("%s: %s %s", name, what, failure)
		}
	}
	if after := accountsOf(t, client); after != before {
		t.Errorf("%d accounts, and there were %d", after, before)
	}

	open := tests.New(t, with(withSocial, "MD_SOCIAL_SIGN_UP", "true"))
	what, token := arrive(t, open, social.Google, google("7", "stranger@example.com", true))
	if what != "token" {
		t.Fatalf("%s: %s", what, token)
	}
	open.WithToken(token).Get(here).AssertOK()
}

func TestWhoWasInvitedIsNoStranger(t *testing.T) {
	client := tests.New(t, withSocial)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	client.WithToken(ana.Token).PostJSON("/api/v1/organizations/current/invitations", map[string]any{"email": "bia@example.com", "role": "editor"}).AssertSuccessful()
	what, token := arrive(t, client, social.Google, google("2", "bia@example.com", true))
	if what != "token" {
		t.Fatalf("%s: %s", what, token)
	}
	seen := client.WithToken(token).Get(myself).AssertOK().Body
	contains(t, seen, ana.Organization.ULID)
	contains(t, seen, `"role":"editor"`)
}

func TestAnUncheckedAccountIsTakenFromWhoMadeIt(t *testing.T) {
	client := tests.New(t, withSocial)
	made := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	if what, _ := arrive(t, client, social.Google, google("1", "ana@example.com", true)); what != "token" {
		t.Fatal(what)
	}
	refused(t, client.WithToken(made.Token).Get(here), http.StatusUnauthorized, "auth.unauthenticated")
	refused(t, signIn(client, "ana@example.com", tests.Password), http.StatusUnauthorized, "auth.unauthenticated")
}

func TestACompanyDecidesHowItsPeopleSignIn(t *testing.T) {
	client := tests.New(t, withSocial)
	owner := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Viewer, &owner.Organization)
	if what, _ := arrive(t, client, social.Google, google("2", "bia@example.com", true)); what != "token" {
		t.Fatal(what)
	}
	for _, source := range []models.Source{models.SCIM, models.SAML, models.LDAP} {
		if _, err := db.Table("organization_user").WhereEq("user_id", bia.User.ID).Update(client.Context(), db.Values{"provision_source": source}); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"2", "3"} { // one that is known, and one that is not
			if what, failure := arrive(t, client, social.Google, google(id, "bia@example.com", true)); what != "error" || failure != "sso.use_organization" {
				t.Errorf("%s with id %s: %s %s", source, id, what, failure)
			}
		}
	}
}

func TestGoogleDoesNotSkipTheSecondFactor(t *testing.T) {
	client := tests.New(t, withSocial)
	client.Freeze()
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	if _, err := db.Table("users").Update(client.Context(), db.Values{"email_verified_at": "2026-01-01 00:00:00"}); err != nil {
		t.Fatal(err)
	}
	app, _ := enroll(t, client.WithToken(ana.Token))
	what, half := arrive(t, client, social.Google, google("1", "ana@example.com", true))
	if what != "challenge" {
		t.Fatalf("%s: %s", what, half)
	}
	invalid(t, answer(client, half, "000000"), "code", "second_factor")
	opened := data[struct{ Token string }](t, answer(client, half, app.next(t)))
	contains(t, client.WithToken(opened.Token).Get("/api/v1/me/account").AssertOK().Body, `"method":"google"`)
}

func TestNothingChangesBeforeTheCode(t *testing.T) {
	client := tests.New(t, with(withSocial, "MD_AUTH_PER_MINUTE", "100"))
	client.Freeze()
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	enroll(t, client.WithToken(ana.Token))
	if what, value := arrive(t, client, social.Google, google("1", "ana@example.com", true)); what != "challenge" {
		t.Fatalf("%s: %s", what, value)
	}
	client.WithToken(ana.Token).Get(here).AssertOK()
	challenge(t, client, "ana@example.com", tests.Password)
	client.AssertDatabaseCount("social_accounts", 0)

	if _, err := db.Table("users").Update(client.Context(), db.Values{"deactivated_at": "2026-01-01 00:00:00"}); err != nil {
		t.Fatal(err)
	}
	if what, failure := arrive(t, client, social.Google, google("1", "ana@example.com", true)); what != "error" || failure != "sso.failed" {
		t.Errorf("a deactivated account: %s %s", what, failure)
	}
}

func TestWhoHasNoPasswordCanHaveASecondFactor(t *testing.T) {
	client := tests.New(t, withSocial)
	client.Freeze()
	owner := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	tests.Join(t, client, "bia@example.com", models.Viewer, &owner.Organization)
	_, token := arrive(t, client, social.Google, google("2", "bia@example.com", true)) // drops the password
	if _, err := db.Table("organizations").Update(client.Context(), db.Values{"requires_second_factor": true}); err != nil {
		t.Fatal(err)
	}
	bia := client.WithToken(token)
	refused(t, bia.Get(here), http.StatusForbidden, "auth.second_factor_required")

	client.Travel(11 * time.Minute)
	refused(t, bia.PostJSON(myFactor, nil), http.StatusForbidden, "auth.sign_in_again")
	_, token = arrive(t, client, social.Google, google("2", "bia@example.com", true))
	bia = client.WithToken(token)
	enroll(t, bia)
	bia.Get(here).AssertOK()
}

func TestAProgramOfWhoUsesGoogleWaitsForTheSecondFactor(t *testing.T) {
	client := tests.New(t, withSocial)
	owner := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	if what, _ := arrive(t, client, social.Google, google("1", "ana@example.com", true)); what != "token" {
		t.Fatal(what)
	}
	if _, err := db.Table("organizations").Update(client.Context(), db.Values{"requires_second_factor": true}); err != nil {
		t.Fatal(err)
	}
	token, err := tokens.Issue(client.Context(), &owner.User, tokens.Session{Method: models.ByOIDC})
	if err != nil {
		t.Fatal(err)
	}
	program := connected(t, client, tests.Person{User: owner.User, Organization: owner.Organization, Token: token})
	refused(t, client.WithToken(program.secret).PostJSON("/mcp/v1", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}),
		http.StatusForbidden, "auth.second_factor_required")
}

func TestTheWayToAProviderAndBack(t *testing.T) {
	client := tests.New(t, withSocial)
	contains(t, client.Get("/api/v1/auth/sso-config").AssertOK().Body, `"social":["google","github"]`)

	ana := visitor(t, client)
	left := ana.visit(installation + "/api/v1/auth/social/google/redirect")
	left.AssertStatus(http.StatusFound)
	to, err := url.Parse(left.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if to.Host != "accounts.google.com" || to.Query().Get("redirect_uri") != installation+"/api/v1/auth/social/google/callback" || to.Query().Get("state") == "" {
		t.Errorf("sent to %s", to)
	}
	cookie := left.Header.Get("Set-Cookie")
	for _, part := range []string{"md_social=", "Path=/api/v1/auth/social/", "HttpOnly", "Secure", "SameSite=Lax"} {
		if !strings.Contains(cookie, part) {
			t.Errorf("the cookie has no %s: %s", part, cookie)
		}
	}

	failed := func(from browser, path string) string {
		response := from.visit(installation + path)
		response.AssertStatus(http.StatusFound)
		_, failure, _ := strings.Cut(response.Header.Get("Location"), "#error=")

		return failure
	}
	// Somebody else started this one, and wants another person to end up in their account.
	callback := "/api/v1/auth/social/google/callback?code=x&state="
	if failure := failed(visitor(t, client), callback+to.Query().Get("state")); failure != "sso.failed" {
		t.Errorf("a stolen state: %q", failure)
	}
	if failure := failed(ana, callback+"made-up"); failure != "sso.failed" {
		t.Errorf("another state: %q", failure)
	}
	for _, provider := range []string{"microsoft", "nobody"} {
		if failure := failed(ana, "/api/v1/auth/social/"+provider+"/redirect"); failure != "sso.disabled" {
			t.Errorf("%s: %q", provider, failure)
		}
		if failure := failed(ana, "/api/v1/auth/social/"+provider+"/callback"); failure != "sso.disabled" {
			t.Errorf("back from %s: %q", provider, failure)
		}
	}
	if failure := failed(browser{t, client.NewBrowser().FakeSocialDenied(social.Google)}, callback); failure != "sso.cancelled" {
		t.Errorf("somebody who gave up: %q", failure)
	}
}

const myProviders = "/api/v1/me/providers"

type providers struct {
	Mine      bool
	Providers []struct {
		Provider string
		Opens    bool
		Email    *string
	}
}

func TestAPersonDecidesWhichProvidersOpenTheirAccount(t *testing.T) {
	client := tests.New(t, with(withSocial, "MAIL_MAILER", "smtp"))
	emails := mailtest.New(client)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Viewer, &ana.Organization)
	if _, err := db.Table("users").Update(client.Context(), db.Values{"email_verified_at": "2026-01-01 00:00:00"}); err != nil {
		t.Fatal(err)
	}
	told := func(part string) {
		t.Helper()
		emails.AssertQueued(func(m mails.Account, email mail.QueuedEmail) bool {
			return email.HasTo("ana@example.com") && strings.Contains(m.Subject, part) && strings.Contains(email.HTML, "Google · ana@example.com")
		})
	}
	mine := func() providers { return data[providers](t, client.WithToken(ana.Token).Get(myProviders)) }
	if all := mine(); !all.Mine || len(all.Providers) != 2 || !all.Providers[0].Opens || all.Providers[0].Email != nil {
		t.Errorf("before: %+v", all)
	}

	what, theirs := arrive(t, client, social.Google, google("1", "ana@example.com", true))
	if what != "token" {
		t.Fatalf("%s: %s", what, theirs)
	}
	told("was linked")
	contains(t, client.WithToken(ana.Token).Get("/api/v1/me/sign-ins").AssertOK().Body, `"provider_linked"`)
	if one := mine().Providers[0]; one.Provider != "google" || one.Email == nil || *one.Email != "ana@example.com" {
		t.Errorf("linked: %+v", one)
	}
	if other := data[providers](t, client.WithToken(bia.Token).Get(myProviders)).Providers[0]; other.Email != nil {
		t.Errorf("somebody else sees it: %+v", other)
	}
	_, onGitHub := arrive(t, client, social.GitHub, &social.Profile{ID: "9", Email: "ana@example.com", EmailVerified: true})

	refused(t, client.WithToken(ana.Token).Delete(myProviders+"/microsoft"), http.StatusNotFound, "resource.not_found")
	client.WithToken(ana.Token).Delete(myProviders + "/google").AssertNoContent()
	told("was unlinked")
	refused(t, client.WithToken(theirs).Get(here), http.StatusUnauthorized, "auth.unauthenticated")
	client.WithToken(ana.Token).Get(here).AssertOK()
	client.WithToken(onGitHub).Get(here).AssertOK()
	// Neither the same account nor another with the address comes back by itself.
	for _, id := range []string{"1", "2"} {
		if what, failure := arrive(t, client, social.Google, google(id, "ana@example.com", true)); what != "error" || failure != "sso.provider_refused" {
			t.Errorf("with id %s: %s %s", id, what, failure)
		}
	}
	if one := mine().Providers[0]; one.Opens || one.Email != nil {
		t.Errorf("unlinked: %+v", one)
	}
	if what, _ := arrive(t, client, social.Google, google("3", "bia@example.com", true)); what != "token" {
		t.Error("nobody else can enter either")
	}

	invalid(t, client.WithToken(ana.Token).PostJSON(myProviders+"/google", map[string]any{"currentPassword": "wrong"}), "currentPassword", "current_password")
	if what, _ := arrive(t, client, social.Google, google("1", "ana@example.com", true)); what != "error" {
		t.Error("it opens after a wrong password")
	}
	client.WithToken(ana.Token).PostJSON(myProviders+"/google", map[string]any{"currentPassword": tests.Password}).AssertNoContent()
	if what, failure := arrive(t, client, social.Google, google("1", "ana@example.com", true)); what != "token" {
		t.Errorf("allowed again: %s %s", what, failure)
	}
}

func TestNobodyGivesUpTheirLastWayIn(t *testing.T) {
	client := tests.New(t, withSocial)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	_, token := arrive(t, client, social.Google, google("1", "ana@example.com", true)) // drops the password
	mine := client.WithToken(token)
	invalid(t, mine.Delete(myProviders+"/google"), "provider", "only_way_in")
	arrive(t, client, social.GitHub, &social.Profile{ID: "9", Email: "ana@example.com", EmailVerified: true})
	mine.Delete(myProviders + "/google").AssertNoContent()
	mine.Get(here).AssertOK() // who asked stays
	invalid(t, mine.Delete(myProviders+"/github"), "provider", "only_way_in")

	// What a provider of one organization opens does not decide for the others.
	narrow, err := tokens.Issue(client.Context(), &ana.User, tokens.Session{Method: models.BySAML, OnlyIn: &ana.Organization.ID})
	if err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{http.MethodPost, http.MethodDelete} {
		request, _ := http.NewRequest(method, myProviders+"/google", strings.NewReader("{}"))
		refused(t, client.WithToken(narrow).Do(request), http.StatusForbidden, "auth.forbidden")
	}
}

// Whoever signs up with the address of somebody else could refuse every provider and wait.
func TestAFalseOwnerDoesNotCloseTheDoorToTheRealOne(t *testing.T) {
	client := tests.New(t, withSocial)
	made := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	client.WithToken(made.Token).Delete(myProviders + "/google").AssertNoContent()
	if what, failure := arrive(t, client, social.Google, google("1", "ana@example.com", true)); what != "token" {
		t.Errorf("%s: %s", what, failure)
	}
}
