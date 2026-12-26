package feature_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/auth/social"
	"go.laravel.com/laraveltest"

	"app/models"
	"app/tests"
)

const referrals = "/api/v1/referrals"

func signUp(t *testing.T, client *laraveltest.Client, name string, more map[string]any) {
	t.Helper()
	body := map[string]any{"name": name, "email": name + "@example.com", "password": "correct horse battery", "organizationName": "Work of " + name}
	for key, value := range more {
		body[key] = value
	}
	client.PostJSON("/api/v1/auth/register", body).AssertStatus(http.StatusCreated)
}

func TestAnOrganizationIsToldWhoCameWithItsLink(t *testing.T) {
	client := tests.New(t, map[string]string{"MD_REFERRALS": "true", "MD_STUDIO_URL": "https://studio.example.test", "MD_AUTH_PER_MINUTE": "100"})
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	contains(t, client.Get("/api/v1/auth/sso-config").AssertOK().Body, `"referrals":true`)
	client.WithToken(eva.Token).Get(referrals).AssertForbidden()
	client.WithToken(eva.Token).PostJSON(referrals, nil).AssertForbidden()
	contains(t, client.WithToken(ana.Token).Get(referrals).AssertOK().Body, `"url":null`)

	joined := client.WithToken(ana.Token).PostJSON(referrals, nil).AssertSuccessful().Body
	_, rest, found := strings.Cut(joined, `"url":"https://studio.example.test/register?ref=`)
	code, _, _ := strings.Cut(rest, `"`)
	if !found || len(code) != 16 {
		t.Fatal(joined)
	}
	// The link is out there already, so asking again gives the same.
	contains(t, client.WithToken(ana.Token).PostJSON(referrals, nil).AssertSuccessful().Body, "ref="+code+`"`)

	signUp(t, client, "rui", map[string]any{"referral": code})
	signUp(t, client, "leo", map[string]any{"referral": "of-nobody"})
	signUp(t, client, "gil", nil)
	seen := client.WithToken(ana.Token).Get(referrals).AssertOK().Body
	if strings.Count(seen, `"active":true`) != 1 || strings.Contains(seen, "rui") {
		t.Error(seen)
	}
	contains(t, client.WithToken(bia.Token).Get(referrals).AssertOK().Body, `"brought":[]`)
}

func TestTheCodeGoesThroughGoogle(t *testing.T) {
	client := tests.New(t, with(withSocial, "MD_REFERRALS", "true", "MD_SOCIAL_SIGN_UP", "true"))
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	joined := client.WithToken(ana.Token).PostJSON(referrals, nil).AssertSuccessful().Body
	_, rest, _ := strings.Cut(joined, "?ref=")
	code, _, _ := strings.Cut(rest, `"`)

	person := client.NewBrowser()
	from := installation + "/api/v1/auth/social/google/"
	browser{t, person}.visit(from + "redirect?ref=" + url.QueryEscape(code)).AssertStatus(http.StatusFound)
	browser{t, person.FakeSocial(social.Google, google("7", "stranger@example.com", true))}.visit(from + "callback").AssertStatus(http.StatusFound)
	contains(t, client.WithToken(ana.Token).Get(referrals).AssertOK().Body, `"active":true`)
}

func TestAnInstallationHasNoReferralsUnlessItWants(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	client.WithToken(ana.Token).Get(referrals).AssertNotFound()
	client.WithToken(ana.Token).PostJSON(referrals, nil).AssertNotFound()
	signUp(t, client, "rui", map[string]any{"referral": "anything"})
}
