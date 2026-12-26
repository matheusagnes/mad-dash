package feature_test

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mail"
	"go.laravel.com/mailtest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/mails"
	"app/models"
	"app/tests"
	"app/tokens"
)

const (
	myself    = "/api/v1/auth/me"
	mySession = "/api/v1/me/sessions"
	firefox   = "Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0"
	chrome    = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36"
)

// data reads what is inside of the answer.
func data[T any](t *testing.T, response *webtest.Response) T {
	t.Helper()
	var body struct {
		Data T `json:"data"`
	}
	if err := json.Unmarshal([]byte(response.AssertOK().Body), &body, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}

	return body.Data
}

func signIn(client *laraveltest.Client, email, password string) *webtest.Response {
	return client.PostJSON("/api/v1/auth/login", map[string]any{"email": email, "password": password})
}

type shownSession struct {
	ID        int64   `json:"id"`
	Device    *string `json:"device"`
	IPAddress *string `json:"ipAddress"`
	Current   bool    `json:"current"`
}

func another(t *testing.T, client *laraveltest.Client, user *models.User, onlyIn *int64) string {
	t.Helper()
	method := models.ByPassword
	if onlyIn != nil {
		method = models.BySAML
	}
	token, err := tokens.Issue(client.Context(), user, tokens.Session{Method: method, OnlyIn: onlyIn})
	if err != nil {
		t.Fatal(err)
	}

	return token
}

func also(t *testing.T, client *laraveltest.Client, user *models.User, organization models.Organization, role models.Role) {
	t.Helper()
	if err := model.Create(client.Context(), &models.Membership{OrganizationID: organization.ID, UserID: user.ID, Role: role}); err != nil {
		t.Fatal(err)
	}
}

func TestASessionEndsByItself(t *testing.T) {
	client := tests.New(t, map[string]string{"MD_SESSION_IDLE_MINUTES": "60", "MD_SESSION_MAX_HOURS": "3"})
	idle := tests.Join(t, client, "ana@example.com", models.Owner, nil).Token
	busy := tests.Join(t, client, "bia@example.com", models.Owner, nil).Token
	client.WithToken(idle).Get(myself).AssertOK()

	for range 5 {
		client.Travel(30 * time.Minute)
		client.WithToken(busy).Get(myself).AssertOK()
	}
	refused(t, client.WithToken(idle).Get(myself), http.StatusUnauthorized, "auth.unauthenticated")
	client.Travel(30 * time.Minute)
	refused(t, client.WithToken(busy).Get(myself), http.StatusUnauthorized, "auth.unauthenticated")

	client.Command("mad-dash:prune-sign-ins").AssertSuccessful()
	left(t, client, "personal_access_tokens", 0)
}

func TestTheLastUseIsWrittenOnceAMinute(t *testing.T) {
	client := tests.New(t, nil)
	client.Freeze()
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	used := func() time.Time {
		client.WithToken(ana.Token).Get(myself).AssertOK()
		token, err := model.Query[models.AccessToken]().First(client.Context())
		if err != nil {
			t.Fatal(err)
		}

		return *token.LastUsedAt
	}
	first := used()
	client.Travel(59 * time.Second)
	if now := used(); !now.Equal(first) {
		t.Errorf("written again after %s", now.Sub(first))
	}
	client.Travel(time.Second)
	if now := used(); now.Sub(first) != time.Minute {
		t.Errorf("a minute later it says %s", now.Sub(first))
	}
}

func TestAPersonSeesAndEndsTheirSessions(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Viewer, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	office := client.WithToken(ana.Token).WithHeader("User-Agent", chrome).WithIP("203.0.113.7")
	home := client.WithToken(another(t, client, &ana.User, nil)).WithHeader("User-Agent", firefox).WithIP("198.51.100.4")
	third := client.WithToken(another(t, client, &ana.User, nil))
	home.Get(myself).AssertOK()

	sessions := data[[]shownSession](t, office.Get(mySession))
	if len(sessions) != 3 {
		t.Fatalf("%d sessions", len(sessions))
	}
	var homes shownSession
	for _, one := range sessions {
		switch {
		case one.Current:
			if *one.Device != "Chrome, Windows" || *one.IPAddress != "203.0.113.7" {
				t.Errorf("this one is %s in %s", *one.Device, *one.IPAddress)
			}
		case one.Device != nil && *one.Device == "Firefox, Linux":
			homes = one
		}
	}
	end := func(id int64) string { return fmt.Sprintf("%s/%d", mySession, id) }
	refused(t, client.WithToken(bia.Token).Delete(end(homes.ID)), http.StatusNotFound, "resource.not_found")
	home.Get(myself).AssertOK()
	office.Delete(end(homes.ID)).AssertNoContent()
	refused(t, home.Get(myself), http.StatusUnauthorized, "auth.unauthenticated")
	third.Get(myself).AssertOK()

	office.Delete(mySession).AssertNoContent()
	refused(t, third.Get(myself), http.StatusUnauthorized, "auth.unauthenticated")
	office.Get(myself).AssertOK()
	client.WithToken(bia.Token).Get(myself).AssertOK()
}

func TestAnAdministratorEndsSessionsOnlyInTheirOrganization(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	admin := client.WithToken(tests.Join(t, client, "admin@example.com", models.Admin, &ana.Organization).Token)
	editor := client.WithToken(tests.Join(t, client, "ed@example.com", models.Editor, &ana.Organization).Token)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	also(t, client, &leo.User, bia.Organization, models.Editor)
	eva := tests.Join(t, client, "eva@example.com", models.Viewer, &ana.Organization)

	in := func(token string, organization models.Organization) *webtest.Response {
		return client.WithToken(token).WithHeader("X-Organization", organization.ULID).Get("/api/v1/organizations/current")
	}
	of := func(person tests.Person) string {
		return "/api/v1/organizations/members/" + person.User.ULID + "/sessions"
	}
	provider := another(t, client, &leo.User, &bia.Organization.ID) // of the other organization
	here := another(t, client, &leo.User, &ana.Organization.ID)

	refused(t, editor.Get(of(leo)), http.StatusForbidden, "auth.forbidden")
	refused(t, editor.Delete(of(leo)), http.StatusForbidden, "auth.forbidden")
	refused(t, admin.Get(of(bia)), http.StatusNotFound, "resource.not_found")
	refused(t, admin.Delete(of(bia)), http.StatusNotFound, "resource.not_found")
	refused(t, admin.Get(of(ana)), http.StatusForbidden, "auth.forbidden")
	refused(t, admin.Delete(of(ana)), http.StatusForbidden, "auth.forbidden")
	if own := data[[]shownSession](t, client.WithToken(ana.Token).Get(of(ana))); len(own) != 1 || !own[0].Current {
		t.Errorf("an owner sees %v", own)
	}

	sessions := data[[]shownSession](t, admin.Get(of(leo)))
	if len(sessions) != 2 {
		t.Fatalf("the administrator sees %d sessions, and one is of the provider of another organization", len(sessions))
	}
	refused(t, admin.Delete(fmt.Sprintf("%s/%s", of(leo), strings.Split(provider, "|")[0])), http.StatusNotFound, "resource.not_found")
	admin.Delete(fmt.Sprintf("%s/%s", of(leo), strings.Split(leo.Token, "|")[0])).AssertNoContent()

	refused(t, in(leo.Token, ana.Organization), http.StatusUnauthorized, "auth.unauthenticated")
	in(leo.Token, bia.Organization).AssertOK()
	in(here, ana.Organization).AssertOK()
	if body := client.WithToken(leo.Token).Get(myself).AssertOK().Body; strings.Contains(body, ana.Organization.ULID) {
		t.Errorf("the session still lists the organization: %s", body)
	}
	// Signing in again opens both.
	in(another(t, client, &leo.User, nil), ana.Organization).AssertOK()

	admin.Delete(of(leo)).AssertNoContent()
	admin.Delete(of(eva)).AssertNoContent()
	refused(t, in(here, ana.Organization), http.StatusUnauthorized, "auth.unauthenticated")
	refused(t, in(eva.Token, ana.Organization), http.StatusUnauthorized, "auth.unauthenticated")
	in(provider, bia.Organization).AssertOK()
	in(leo.Token, bia.Organization).AssertOK()
	if sessions := data[[]shownSession](t, admin.Get(of(leo))); len(sessions) != 0 {
		t.Errorf("%d are left", len(sessions))
	}

	client.WithToken(bia.Token).Delete(of(leo)).AssertNoContent()
	refused(t, client.WithToken(leo.Token).Get("/api/v1/organizations/current"), http.StatusUnauthorized, "auth.unauthenticated")
}

// The provider of one organization says who anybody is there. That is not a way to the
// account of a member who is in others.
func TestAProviderOfOneOrganizationDoesNotReachTheAccount(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	also(t, client, &ana.User, bia.Organization, models.Viewer)
	narrow := client.WithToken(another(t, client, &ana.User, &bia.Organization.ID))
	signIn(client, "ana@example.com", tests.Password).AssertOK()

	if sessions := data[[]shownSession](t, narrow.Get(mySession)); len(sessions) != 1 || !sessions[0].Current {
		t.Errorf("it sees %v", sessions)
	}
	refused(t, narrow.Delete(mySession+"/"+strings.Split(ana.Token, "|")[0]), http.StatusNotFound, "resource.not_found")
	narrow.Delete(mySession).AssertNoContent()
	client.WithToken(ana.Token).Get(myself).AssertOK()
	refused(t, narrow.PutJSON("/api/v1/me/password", map[string]any{"currentPassword": tests.Password, "password": "another horse"}), http.StatusForbidden, "auth.forbidden")
	if body := narrow.Get("/api/v1/me/sign-ins").AssertOK().Body; !strings.Contains(body, `"total":0`) {
		t.Errorf("it sees where the person signed in: %s", body)
	}
}

const forgot, choose = "/api/v1/auth/password/forgot", "/api/v1/auth/password/reset"

var withEmail = map[string]string{"MAIL_MAILER": "smtp", "MD_AUTH_PER_MINUTE": "1000", "MD_STUDIO_URL": "https://bi.example.com"}

// links are the secrets that were sent, the last one last.
func links(emails *mailtest.Fake) []string {
	var found []string
	for _, sent := range emails.Queued[mails.Account]() {
		if _, secret, ok := strings.Cut(sent.Mailable.URL, "https://bi.example.com/reset-password#token="); ok {
			found = append(found, secret)
		}
	}

	return found
}

func TestALostPassword(t *testing.T) {
	client := tests.New(t, withEmail)
	emails := mailtest.New(client)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	provided := tests.Join(t, client, "sso@example.com", models.Viewer, &ana.Organization)
	gone := tests.Join(t, client, "gone@example.com", models.Viewer, &ana.Organization)
	for user, changes := range map[*models.User]db.Values{&provided.User: {"password": ""}, &gone.User: {"deactivated_at": time.Now()}} {
		if err := model.Update(client.Context(), user, changes); err != nil {
			t.Fatal(err)
		}
	}
	ask := func(email string) *webtest.Response { return client.PostJSON(forgot, map[string]any{"email": email}) }
	use := func(token, password string) *webtest.Response {
		return client.PostJSON(choose, map[string]any{"token": token, "password": password})
	}

	for _, email := range []string{"nobody@example.com", "sso@example.com", "gone@example.com"} {
		if answer := ask(email).AssertNoContent(); answer.Body != "" {
			t.Errorf("%s: %s", email, answer.Body)
		}
	}
	if sent := links(emails); len(sent) != 0 {
		t.Fatalf("%d links were sent", len(sent))
	}
	ask("Ana@Example.com").AssertNoContent()
	ask("ana@example.com").AssertNoContent()
	sent := links(emails)
	if len(sent) != 2 {
		t.Fatalf("%d links were sent", len(sent))
	}
	emails.AssertQueued(func(m mails.Account, email mail.QueuedEmail) bool {
		return email.HasTo("ana@example.com") && len(email.To) == 1 && strings.Contains(email.HTML, m.URL)
	})
	client.AssertDatabaseMissing("password_links", db.Values{"token_hash": sent[0]})

	refused(t, use("guess", "another horse"), http.StatusUnprocessableEntity, "auth.reset_invalid")
	refused(t, use(sent[0], "Senha@2026"), http.StatusUnprocessableEntity, "validation.failed")
	use(sent[0], "another horse").AssertNoContent()
	refused(t, client.WithToken(ana.Token).Get(myself), http.StatusUnauthorized, "auth.unauthenticated")
	signIn(client, "ana@example.com", tests.Password).AssertStatus(http.StatusUnauthorized)
	signIn(client, "ana@example.com", "another horse").AssertOK()
	// Neither the same one again, nor one from before the change.
	for _, secret := range sent {
		refused(t, use(secret, "a third horse"), http.StatusUnprocessableEntity, "auth.reset_invalid")
	}

	ask("ana@example.com")
	late := links(emails)[2]
	client.Travel(time.Hour)
	refused(t, use(late, "a third horse"), http.StatusUnprocessableEntity, "auth.reset_invalid")

	for range 5 {
		ask("ana@example.com").AssertNoContent()
	}
	if sent := links(emails); len(sent) != 6 {
		t.Errorf("%d emails for five questions in a row", len(sent)-3)
	}
}

func TestWithoutEmailNobodyIsPromisedALink(t *testing.T) {
	client := tests.New(t, nil)
	refused(t, client.PostJSON(forgot, map[string]any{"email": "ana@example.com"}), http.StatusForbidden, "auth.reset_unavailable")
	contains(t, client.Get("/api/v1/auth/sso-config").AssertOK().Body, `"passwordReset":false`)
	contains(t, tests.New(t, withEmail).Get("/api/v1/auth/sso-config").AssertOK().Body, `"passwordReset":true`)
}

func TestChangingThePassword(t *testing.T) {
	client := tests.New(t, withEmail)
	emails := mailtest.New(client)
	ana := tests.Join(t, client, "ana@example.com", models.Viewer, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	other := another(t, client, &ana.User, nil)
	change := func(current, password string) *webtest.Response {
		return client.WithToken(ana.Token).PutJSON("/api/v1/me/password", map[string]any{"currentPassword": current, "password": password})
	}

	contains(t, change("wrong", "another horse").AssertStatus(http.StatusUnprocessableEntity).Body, `"currentPassword":["current_password"]`)
	contains(t, change(tests.Password, "password1").AssertStatus(http.StatusUnprocessableEntity).Body, `"password":["common"]`)
	client.WithToken(other).Get(myself).AssertOK()
	change(tests.Password, "another horse").AssertNoContent()

	client.WithToken(ana.Token).Get(myself).AssertOK()
	refused(t, client.WithToken(other).Get(myself), http.StatusUnauthorized, "auth.unauthenticated")
	client.WithToken(bia.Token).Get(myself).AssertOK()
	signIn(client, "ana@example.com", "another horse").AssertOK()
	emails.AssertQueued(func(m mails.Account, email mail.QueuedEmail) bool {
		return email.HasTo("ana@example.com") && m.Subject == "Your password was changed"
	})

	// Whoever finds the session open does not get to guess.
	for range 5 {
		refused(t, change("guess", "a third horse"), http.StatusUnprocessableEntity, "validation.failed")
	}
	refused(t, change("another horse", "a third horse"), http.StatusTooManyRequests, "auth.too_many_attempts")
}

func TestTheRuleForPasswordsIsTheSameEverywhere(t *testing.T) {
	variables := map[string]string{"MD_PASSWORD_MIN": "12", "MD_AUTH_PER_MINUTE": "1000", "MAIL_MAILER": "smtp"}
	client := tests.New(t, variables)
	emails := mailtest.New(client)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	owner.PostJSON("/api/v1/organizations/current/invitations", map[string]any{"email": "new@example.com", "role": "viewer"}).AssertStatus(http.StatusCreated)
	_, invitation, _ := strings.Cut(emails.Queued[mails.OrganizationInvitation]()[0].Mailable.AcceptURL, "/invitations/")

	for password, rule := range map[string]string{"eleven char": `"min:12"`, "password2026": `"common"`} {
		for name, answer := range map[string]*webtest.Response{
			"signing up": client.PostJSON("/api/v1/auth/register", map[string]any{"name": "B", "email": "b@example.com", "organizationName": "B", "password": password}),
			"invited":    client.PostJSON("/api/v1/invitations/"+invitation+"/accept", map[string]any{"name": "New", "password": password}),
			"a link":     client.PostJSON(choose, map[string]any{"token": "any", "password": password}),
			"changing":   owner.PutJSON("/api/v1/me/password", map[string]any{"currentPassword": tests.Password, "password": password}),
		} {
			if answer.Status != http.StatusUnprocessableEntity || !strings.Contains(answer.Body, `"password":[`+rule) {
				t.Errorf("%s with %q got %d %s", name, password, answer.Status, answer.Body)
			}
		}
	}
	contains(t, client.Get("/api/v1/auth/sso-config").AssertOK().Body, `"passwordMin":12`)

	variables["MD_PASSWORD_REFUSE_COMMON"] = "false"
	tests.New(t, variables).PostJSON("/api/v1/auth/register",
		map[string]any{"name": "B", "email": "b@example.com", "organizationName": "B", "password": "password2026"}).AssertStatus(http.StatusCreated)
}

func TestThePersonChoosesTheirLanguage(t *testing.T) {
	client := tests.New(t, withEmail)
	emails := mailtest.New(client)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	choose := func(locale string) *webtest.Response {
		return client.WithToken(ana.Token).PutJSON("/api/v1/me/language", map[string]any{"locale": locale})
	}
	refused(t, choose("de"), http.StatusUnprocessableEntity, "validation.failed")
	choose("fr").AssertNoContent()
	contains(t, client.WithToken(ana.Token).Get("/api/v1/auth/me").AssertOK().Body, `"locale":"fr"`)
	contains(t, client.WithToken(bia.Token).Get("/api/v1/auth/me").AssertOK().Body, `"locale":"en"`)

	client.WithToken(ana.Token).PutJSON("/api/v1/me/password", map[string]any{"currentPassword": tests.Password, "password": "another horse"}).AssertNoContent()
	emails.AssertQueued(func(m mails.Account, _ mail.QueuedEmail) bool { return strings.Contains(m.Subject, "mot de passe") })
}

func TestWhoSignedIn(t *testing.T) {
	client := tests.New(t, nil)
	client.Freeze()
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	type attempt struct {
		Outcome string `json:"outcome"`
		Method  string `json:"method"`
		Device  string `json:"device"`
		User    *struct {
			Email string `json:"email"`
		} `json:"user"`
	}
	seen := func(token, path string) string {
		t.Helper()
		var lines []string
		for _, one := range data[[]attempt](t, client.WithToken(token).Get(path)) {
			line := one.Outcome + " " + one.Method + " " + one.Device
			if one.User != nil {
				line = one.User.Email + " " + line
			}
			lines = append(lines, line)
		}

		return strings.Join(lines, "; ")
	}
	const everybody, mine = "/api/v1/organizations/current/sign-ins", "/api/v1/me/sign-ins"
	browser := client.WithHeader("User-Agent", chrome)
	signIn(browser, "leo@example.com", "guess").AssertStatus(http.StatusUnauthorized)
	signIn(browser, "leo@example.com", tests.Password).AssertOK()
	signIn(browser, "nobody@example.com", "guess").AssertStatus(http.StatusUnauthorized)
	client.AssertDatabaseHas("sign_ins", db.Values{"user_id": nil, "outcome": "wrong_password"})

	want := "ok password Chrome, Windows; wrong_password password Chrome, Windows"
	if got := seen(leo.Token, mine); got != want {
		t.Errorf("the person sees %s", got)
	}
	want = "leo@example.com ok password Chrome, Windows; leo@example.com wrong_password password Chrome, Windows"
	if got := seen(ana.Token, everybody); got != want {
		t.Errorf("the administrator sees %s", got)
	}
	if got := seen(ana.Token, everybody+"?outcome=refused&member="+leo.User.ULID); got != "leo@example.com wrong_password password Chrome, Windows" {
		t.Errorf("of the refused ones, %s", got)
	}
	if got := seen(ana.Token, everybody+"?member="+bia.User.ULID) + seen(bia.Token, everybody); got != "" {
		t.Errorf("another organization sees %s", got)
	}
	refused(t, client.WithToken(leo.Token).Get(everybody), http.StatusForbidden, "auth.forbidden")

	// Whoever joins now does not bring their past, nor what the other provider said.
	client.Travel(time.Minute)
	also(t, client, &leo.User, bia.Organization, models.Viewer)
	if err := model.Create(client.Context(), &models.SignIn{UserID: &leo.User.ID, OnlyIn: &ana.Organization.ID, Method: models.BySAML, Outcome: models.SignedIn}); err != nil {
		t.Fatal(err)
	}
	if got := seen(bia.Token, everybody); got != "" {
		t.Errorf("the new organization sees %s", got)
	}
	signIn(browser, "leo@example.com", tests.Password).AssertOK()
	if got := seen(bia.Token, everybody); got != "leo@example.com ok password Chrome, Windows" {
		t.Errorf("then it sees %s", got)
	}

	client.Travel(91 * 24 * time.Hour)
	client.Command("mad-dash:prune-sign-ins").AssertSuccessful()
	left(t, client, "sign_ins", 0)
}

func TestNobodyIsLockedOutBySomebodyElse(t *testing.T) {
	client := tests.New(t, map[string]string{"MD_AUTH_PER_MINUTE": "1000"})
	client.Freeze()
	tests.Join(t, client, "ana@example.com", models.Owner, nil)
	const office = "203.0.113.7"
	hers := client.NewBrowser().WithIP(office)
	cookie := signIn(hers, "ana@example.com", tests.Password).AssertOK().Header.Get("Set-Cookie")
	if !strings.Contains(cookie, "HttpOnly") || !strings.Contains(cookie, "SameSite=Strict") {
		t.Errorf("the cookie is %q", cookie)
	}

	colleague := client.NewBrowser().WithIP(office)
	for _, email := range []string{"ana@example.com", "nobody@example.com"} {
		for range 5 {
			refused(t, signIn(colleague, email, "guess"), http.StatusUnauthorized, "auth.unauthenticated")
		}
		answer := signIn(colleague, email, tests.Password)
		refused(t, answer, http.StatusTooManyRequests, "auth.too_many_attempts")
		contains(t, answer.Body, `"retryAfterSeconds":60`)
	}
	// The person gets in from another network, and from this one in a browser of theirs.
	signIn(client.NewBrowser().WithIP("198.51.100.4"), "ana@example.com", tests.Password).AssertOK()
	signIn(hers, "ana@example.com", tests.Password).AssertOK()
	// That browser is not a way around for another account, and has a count of its own.
	refused(t, signIn(hers, "nobody@example.com", "guess"), http.StatusTooManyRequests, "auth.too_many_attempts")
	for range 5 {
		refused(t, signIn(hers, "ana@example.com", "guess"), http.StatusUnauthorized, "auth.unauthenticated")
	}
	refused(t, signIn(hers, "ana@example.com", tests.Password), http.StatusTooManyRequests, "auth.too_many_attempts")

	// Each time it takes longer: a minute was enough for one more, and then it is not.
	client.Travel(time.Minute)
	refused(t, signIn(colleague, "ana@example.com", "guess"), http.StatusUnauthorized, "auth.unauthenticated")
	client.Travel(5 * time.Minute)
	for range 5 {
		signIn(colleague, "ana@example.com", "guess")
	}
	client.Travel(time.Minute)
	refused(t, signIn(colleague, "ana@example.com", tests.Password), http.StatusTooManyRequests, "auth.too_many_attempts")
	client.Travel(time.Hour)
	signIn(colleague, "ana@example.com", tests.Password).AssertOK()
}

func TestASignInSomewhereNewIsTold(t *testing.T) {
	client := tests.New(t, withEmail)
	emails := mailtest.New(client)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	if err := model.Update(client.Context(), &ana.User, db.Values{"locale": "pt-BR"}); err != nil {
		t.Fatal(err)
	}
	told := func() int { return len(emails.Queued[mails.Account]()) }
	from := func(browser *laraveltest.Client, ip, agent string) {
		signIn(browser.WithIP(ip).WithHeader("User-Agent", agent), "ana@example.com", tests.Password).AssertOK()
	}
	hers := client.NewBrowser()

	from(hers, "203.0.113.7", chrome)
	from(client.NewBrowser(), "203.0.113.7", chrome) // it forgot its cookies
	from(hers, "198.51.100.4", chrome)
	if told() != 0 {
		t.Fatalf("%d emails for places that are known", told())
	}
	from(client.NewBrowser(), "192.0.2.1", firefox)
	if told() != 1 {
		t.Fatalf("%d emails for a new place", told())
	}
	emails.AssertQueued(func(m mails.Account, email mail.QueuedEmail) bool {
		return email.HasTo("ana@example.com") && email.Subject == "Novo acesso à sua conta" && strings.Contains(email.HTML, "Firefox, Linux · 192.0.2.1")
	})
}
