package feature_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/httpclienttest"
	"go.laravel.com/mailtest"
	"go.laravel.com/model"

	"app/captcha"
	"app/models"
	"app/tests"
)

const day = 24 * time.Hour

func TestAnOldPasswordOnlyOpensANewOne(t *testing.T) {
	client := tests.New(t, map[string]string{"MD_PASSWORD_MAX_DAYS": "90", "MD_AUTH_PER_MINUTE": "100"})
	client.Freeze()
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	client.Travel(89 * day)
	data[struct{ Token string }](t, signIn(client, "ana@example.com", tests.Password))
	client.Travel(day)

	refused(t, signIn(client, "ana@example.com", "wrong"), http.StatusUnauthorized, "auth.unauthenticated")
	old := data[map[string]string](t, signIn(client, "ana@example.com", tests.Password))
	if old["renewal"] == "" || len(old) != 1 {
		t.Fatalf("an old password got %v", old)
	}
	reset := func(password string) map[string]any {
		return map[string]any{"token": old["renewal"], "password": password}
	}
	invalid(t, client.PostJSON("/api/v1/auth/password/reset", reset(tests.Password)), "password", "different")
	client.PostJSON("/api/v1/auth/password/reset", reset("another horse")).AssertNoContent()
	refused(t, client.PostJSON("/api/v1/auth/password/reset", reset("a third horse")), http.StatusUnprocessableEntity, "auth.reset_invalid")
	data[struct{ Token string }](t, signIn(client, "ana@example.com", "another horse"))

	// Knowing a password says nothing about the address.
	user, err := model.Find[models.User](client.Context(), ana.User.ID)
	if err != nil {
		t.Fatal(err)
	}
	if user.EmailVerifiedAt != nil {
		t.Error("the address counts as checked")
	}
}

func TestTheSecondFactorComesBeforeTheNewPassword(t *testing.T) {
	client := tests.New(t, map[string]string{"MD_PASSWORD_MAX_DAYS": "90"})
	client.Freeze()
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	app, _ := enroll(t, client.WithToken(ana.Token))
	client.Travel(90 * day)
	half := challenge(t, client, "ana@example.com", tests.Password)
	if renewal := data[map[string]string](t, answer(client, half, app.next(t))); renewal["renewal"] == "" {
		t.Errorf("got %v", renewal)
	}
}

func TestPasswordsDoNotGetOldByDefault(t *testing.T) {
	client := tests.New(t, nil)
	client.Freeze()
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	client.WithToken(ana.Token).PutJSON("/api/v1/me/password", map[string]any{"currentPassword": tests.Password, "password": tests.Password}).AssertNoContent()
	client.Travel(3000 * day)
	data[struct{ Token string }](t, signIn(client, "ana@example.com", tests.Password))
}

func TestTheCaptcha(t *testing.T) {
	client := tests.New(t, map[string]string{
		"MD_CAPTCHA_PROVIDER": "turnstile", "MD_CAPTCHA_SITE_KEY": "public", "MD_CAPTCHA_SECRET": "very secret",
		"MD_AUTH_PER_MINUTE": "100", "MAIL_MAILER": "smtp",
	})
	tests.Join(t, client, "ana@example.com", models.Owner, nil)
	mailtest.New(client)
	service := httpclienttest.New(client)
	verdict := `{"success":true}`
	service.Respond("https://challenges.cloudflare.com/turnstile/v0/siteverify", httpclienttest.AnswerFunc(func(*httpclienttest.Request) httpclienttest.Answer {
		return httpclienttest.Text(verdict)
	}))
	shown := client.Get("/api/v1/auth/sso-config").AssertOK().Body
	contains(t, shown, `"captcha":{"provider":"turnstile","siteKey":"public"}`)
	if strings.Contains(shown, "very secret") {
		t.Error("the secret is shown")
	}

	forms := map[string]map[string]any{
		"/api/v1/auth/login":           {"email": "ana@example.com", "password": tests.Password},
		"/api/v1/auth/register":        {"name": "B", "email": "b@example.com", "organizationName": "B", "password": "correct horse"},
		"/api/v1/auth/password/forgot": {"email": "ana@example.com"},
	}
	for path, form := range forms {
		refused(t, client.PostJSON(path, form), http.StatusUnprocessableEntity, "auth.captcha_refused")
		form["captcha"] = "an answer"
		verdict = `{"success":false,"error-codes":["timeout-or-duplicate"]}`
		refused(t, client.PostJSON(path, form), http.StatusUnprocessableEntity, "auth.captcha_refused")
		// It is not the fault of the person.
		verdict = `{"success":false,"error-codes":["invalid-input-secret"]}`
		refused(t, client.PostJSON(path, form), http.StatusServiceUnavailable, "auth.captcha_unavailable")
		verdict = `{"success":true}`
		client.PostJSON(path, form).AssertSuccessful()
	}
	service.AssertSent(func(request *httpclienttest.Request) bool {
		sent, err := url.ParseQuery(string(request.Body))

		return err == nil && sent.Get("secret") == "very secret" && sent.Get("response") == "an answer" && !sent.Has("remoteip")
	})
}

func TestACaptchaIsWholeOrOff(t *testing.T) {
	for settings, works := range map[captcha.Settings]bool{
		{}: true,
		{Provider: "turnstile", SiteKey: "a", Secret: "b"}: true,
		{Provider: "hcaptcha", SiteKey: "a", Secret: "b"}:  true,
		{Provider: "turnstile", SiteKey: "a"}:              false,
		{Provider: "turnstile", Secret: "b"}:               false,
		{Provider: "other", SiteKey: "a", Secret: "b"}:     false,
	} {
		if err := settings.Problem(); (err == nil) != works {
			t.Errorf("%+v: %v", settings, err)
		}
	}
}
