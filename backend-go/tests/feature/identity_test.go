package feature_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/models"
	"app/tenant"
	"app/tests"
)

func refused(t *testing.T, response *webtest.Response, status int, code string) {
	t.Helper()
	if response.Status != status || !strings.Contains(response.Body, `"code":"`+code+`"`) {
		t.Errorf("got %d %s", response.Status, response.Body)
	}
}

func TestTokensThatShouldNotWork(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	number, secret, _ := strings.Cut(ana.Token, "|")
	other, _, _ := strings.Cut(bia.Token, "|")

	for name, token := range map[string]string{
		"nothing":            "",
		"unknown id":         "999|" + secret,
		"another user's id":  other + "|" + secret,
		"wrong secret":       number + "|" + strings.Repeat("a", 48),
		"no secret":          number + "|",
		"not a number":       "x|" + secret,
		"the id only":        number,
		"the stored digest":  "",
		"trailing character": ana.Token + "x",
	} {
		if name == "the stored digest" {
			stored, err := model.Query[models.AccessToken]().WhereEq("tokenable_id", ana.User.ID).First(client.Context())
			if err != nil {
				t.Fatal(err)
			}
			token = number + "|" + stored.Token
		}
		t.Run(name, func(t *testing.T) {
			refused(t, client.WithToken(token).Get("/api/v1/auth/me"), http.StatusUnauthorized, "auth.unauthenticated")
		})
	}

	client.WithToken(ana.Token).Get("/api/v1/auth/me").AssertOK()
	client.WithToken(secret).Get("/api/v1/auth/me").AssertOK()

	_, err := model.Query[models.AccessToken]().WhereEq("tokenable_id", ana.User.ID).
		Update(client.Context(), db.Values{"expires_at": date.Now(client.Context()).Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	client.WithToken(ana.Token).Get("/api/v1/auth/me").AssertOK()
	client.Travel(2 * time.Hour)
	refused(t, client.WithToken(ana.Token).Get("/api/v1/auth/me"), http.StatusUnauthorized, "auth.unauthenticated")
}

func TestSignUpSignInAndSignOut(t *testing.T) {
	client := tests.New(t, nil)
	long := strings.Repeat("ab", 60)
	body := map[string]any{"name": "Ana", "email": "ana@example.com", "password": long, "organizationName": "Café da Ana"}
	client.PostJSON("/api/v1/auth/register", body).AssertStatus(http.StatusCreated)
	refused(t, client.PostJSON("/api/v1/auth/register", body), http.StatusUnprocessableEntity, "validation.failed")

	session := client.PostJSON("/api/v1/auth/login", map[string]any{"email": "ana@example.com", "password": long})
	session.AssertOK()
	_, token, _ := strings.Cut(session.Body, `"token":"`)
	token, _, _ = strings.Cut(token, `"`)
	signedIn := client.WithToken(token)
	contains(t, signedIn.Get("/api/v1/organizations/current").AssertOK().Body, `"slug":"cafe-da-ana"`)
	signedIn.PostJSON("/api/v1/auth/logout", nil).AssertStatus(http.StatusNoContent)
	refused(t, signedIn.Get("/api/v1/auth/me"), http.StatusUnauthorized, "auth.unauthenticated")
}

func TestGuessingPasswordsIsSlow(t *testing.T) {
	client := tests.New(t, map[string]string{"MD_AUTH_PER_MINUTE": "3", "CACHE_STORE": "database"})
	tests.Join(t, client, "ana@example.com", models.Owner, nil)
	guess := map[string]any{"email": "ana@example.com", "password": "guess"}

	for range 3 {
		refused(t, client.PostJSON("/api/v1/auth/login", guess), http.StatusUnauthorized, "auth.unauthenticated")
	}
	response := client.PostJSON("/api/v1/auth/login", guess)
	refused(t, response, http.StatusTooManyRequests, "rate_limit.exceeded")
	if response.Header.Get("Retry-After") == "" {
		t.Error("the answer does not say when to try again")
	}
	// Sign-up shares the count, and another network does not.
	refused(t, client.PostJSON("/api/v1/auth/register", guess), http.StatusTooManyRequests, "rate_limit.exceeded")
	refused(t, client.WithIP("203.0.113.9").PostJSON("/api/v1/auth/login", guess), http.StatusUnauthorized, "auth.unauthenticated")
	client.Travel(time.Minute)
	refused(t, client.PostJSON("/api/v1/auth/login", guess), http.StatusUnauthorized, "auth.unauthenticated")
}

func TestOneOrganizationNeverSeesAnother(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	carl := tests.Join(t, client, "carl@example.com", models.Viewer, &bia.Organization)

	group := models.AccessGroup{Name: "Finance"}
	ctx := tenant.WithMembership(client.Context(), &models.Membership{Organization: &bia.Organization})
	if err := tenant.Create(ctx, &group); err != nil {
		t.Fatal(err)
	}

	intruder := client.WithToken(ana.Token)
	groupURL := "/api/v1/organizations/current/groups/" + group.ULID
	memberURL := "/api/v1/organizations/members/" + carl.User.ULID
	for name, response := range map[string]*webtest.Response{
		"entering":          intruder.WithHeader("X-Organization", bia.Organization.ULID).Get("/api/v1/organizations/current"),
		"switching":         intruder.PostJSON("/api/v1/organizations/switch", map[string]any{"organization": bia.Organization.ULID}),
		"changing a group":  intruder.PutJSON(groupURL, map[string]any{"name": "Mine", "userIds": []string{}}),
		"deleting a group":  intruder.DeleteJSON(groupURL),
		"changing a member": intruder.PatchJSON(memberURL, map[string]any{"role": "admin"}),
		"removing a member": intruder.DeleteJSON(memberURL),
	} {
		t.Run(name, func(t *testing.T) { refused(t, response, http.StatusNotFound, "resource.not_found") })
	}
	refused(t, intruder.PostJSON("/api/v1/organizations/current/groups", map[string]any{
		"name": "Mixed", "userIds": []string{carl.User.ULID},
	}), http.StatusUnprocessableEntity, "validation.failed")

	for _, path := range []string{"/api/v1/organizations/members", "/api/v1/organizations/current/groups", "/api/v1/auth/me"} {
		body := intruder.Get(path).AssertOK().Body
		if strings.Contains(body, "carl@") || strings.Contains(body, "Finance") || strings.Contains(body, bia.Organization.ULID) {
			t.Errorf("%s shows another organization: %s", path, body)
		}
	}
	client.AssertModelExists(&group).AssertModelExists(&carl.Membership)
	client.AssertDatabaseHas("organization_user", db.Values{"id": carl.Membership.ID, "role": "viewer"})
}

func TestAnErrorOnTheServerKeepsItsReason(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	if _, err := db.Exec(client.Context(), "ALTER TABLE access_groups RENAME TO hidden"); err != nil {
		t.Fatal(err)
	}

	response := client.WithToken(ana.Token).Get("/api/v1/organizations/current/groups")
	refused(t, response, http.StatusInternalServerError, "internal.unexpected")
	if strings.Contains(response.Body, "access_groups") {
		t.Errorf("the answer shows the query: %s", response.Body)
	}
}

func TestProductionAnswersOnAnyHost(t *testing.T) {
	client := tests.New(t, map[string]string{"APP_ENV": "production", "APP_URL": "https://analytics.example.com"})
	request, _ := http.NewRequest("GET", "http://10.0.0.7:8000/api/v1/health", nil)
	client.Do(request).AssertOK()
}

func demonstration(t *testing.T) (*laraveltest.Client, tests.Person, *models.DemoSession) {
	t.Helper()
	client := tests.New(t, map[string]string{"MD_DEMO_MODE": "true"})
	visitor := tests.Join(t, client, "visitor@example.com", models.Owner, nil)
	expires := date.Now(client.Context()).Add(30 * time.Minute)
	if err := model.Update(client.Context(), &visitor.User, db.Values{"demo_expires_at": expires}); err != nil {
		t.Fatal(err)
	}
	session := &models.DemoSession{
		OrganizationID: visitor.Organization.ID, UserID: visitor.User.ID,
		DatabasePath: "demo.sqlite", DashboardULID: "01maq5yyq37dg21t9exnp99z3c", ExpiresAt: expires,
	}
	if err := model.Create(client.Context(), session); err != nil {
		t.Fatal(err)
	}

	return client.WithToken(visitor.Token), visitor, session
}

func TestAVisitorOfTheDemonstrationStaysInside(t *testing.T) {
	client, visitor, _ := demonstration(t)
	credentials := map[string]any{"email": visitor.User.Email, "password": tests.Password}

	client.Get("/api/v1/health").AssertOK()
	if body := client.Get("/api/v1/auth/me").AssertOK().Body; !strings.Contains(body, `"demo":{"expiresAt":"`) {
		t.Errorf("the studio does not know this is a demonstration: %s", body)
	}
	client.Get("/api/v1/organizations/current").AssertOK()

	for name, response := range map[string]*webtest.Response{
		"members": client.Get("/api/v1/organizations/members"),
		"groups":  client.PostJSON("/api/v1/organizations/current/groups", map[string]any{"name": "x", "userIds": []string{}}),
		"sign in": client.PostJSON("/api/v1/auth/login", credentials),
	} {
		t.Run(name, func(t *testing.T) {
			refused(t, response, http.StatusForbidden, "auth.forbidden")
			if !strings.Contains(response.Body, "demo_action_unavailable") {
				t.Error(response.Body)
			}
		})
	}
	refused(t, client.WithToken("").PostJSON("/api/v1/auth/login", credentials), http.StatusUnauthorized, "auth.unauthenticated")

	client.Travel(time.Hour)
	response := client.Get("/api/v1/auth/me")
	refused(t, response, http.StatusUnauthorized, "auth.unauthenticated")
	if !strings.Contains(response.Body, "demo_expired") {
		t.Error(response.Body)
	}
}

func TestTheServerGivesANewPassword(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	signIn := func(email, password string) int {
		return client.PostJSON("/api/v1/auth/login", map[string]any{"email": email, "password": password}).Status
	}

	client.CommandArgs([]string{"mad-dash:password", "nobody@example.com"}).AssertExitCode(2)
	client.CommandArgs([]string{"mad-dash:password", "Ana@Example.com"}, laraveltest.Answer("New password", "another horse")).AssertSuccessful()

	if got := signIn("ana@example.com", tests.Password); got != http.StatusUnauthorized {
		t.Errorf("the old password got %d", got)
	}
	if got := signIn("ana@example.com", "another horse"); got != http.StatusOK {
		t.Errorf("the new password got %d", got)
	}
	refused(t, client.WithToken(ana.Token).Get("/api/v1/auth/me"), http.StatusUnauthorized, "auth.unauthenticated")
	client.WithToken(bia.Token).Get("/api/v1/auth/me").AssertOK()
	if got := signIn("bia@example.com", tests.Password); got != http.StatusOK {
		t.Errorf("somebody else got %d", got)
	}
}
