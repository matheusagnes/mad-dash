package feature_test

import (
	"encoding/base32"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mail"
	"go.laravel.com/mailtest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/factors"
	"app/mails"
	"app/models"
	"app/tests"
	"app/tokens"
)

const (
	myFactor = "/api/v1/me/second-factor"
	rules    = "/api/v1/organizations/current/sign-in-rules"
	here     = "/api/v1/organizations/current"
)

// phone is the app of a person, with the clock of the server.
type phone struct {
	client *laraveltest.Client
	secret string
}

func (p phone) code(t *testing.T) string {
	t.Helper()
	secret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(p.secret)
	if err != nil {
		t.Fatal(err)
	}

	return factors.Code(secret, factors.Step(date.Now(p.client.Context())))
}

// next is a code that was not used.
func (p phone) next(t *testing.T) string {
	t.Helper()
	p.client.Travel(30 * time.Second)

	return p.code(t)
}

// enroll turns on the second factor in the session of the client.
func enroll(t *testing.T, client *laraveltest.Client) (phone, []string) {
	t.Helper()
	begun := data[struct{ Secret, URI string }](t, client.PostJSON(myFactor, map[string]any{"currentPassword": tests.Password}))
	app := phone{client, begun.Secret}
	on := data[struct{ RecoveryCodes []string }](t, client.PostJSON(myFactor+"/confirm", map[string]any{"code": app.code(t)}))

	return app, on.RecoveryCodes
}

func challenge(t *testing.T, client *laraveltest.Client, email, password string) string {
	t.Helper()
	first := data[map[string]any](t, signIn(client, email, password))
	if first["token"] != nil || first["user"] != nil {
		t.Fatalf("the password alone gave %v", first)
	}

	return first["challenge"].(string)
}

func answer(client *laraveltest.Client, challenge, code string) *webtest.Response {
	return client.PostJSON("/api/v1/auth/login/code", map[string]any{"challenge": challenge, "code": code})
}

func invalid(t *testing.T, response *webtest.Response, field, rule string) {
	t.Helper()
	refused(t, response, http.StatusUnprocessableEntity, "validation.failed")
	if !strings.Contains(response.Body, `"`+field+`":["`+rule+`"]`) {
		t.Errorf("want %s on %s: %s", rule, field, response.Body)
	}
}

func TestTheSecondFactorAsksForACodeOnce(t *testing.T) {
	client := tests.New(t, nil)
	client.Freeze()
	ana := tests.Join(t, client, "ana@example.com", models.Viewer, nil)
	other := client.WithToken(another(t, client, &ana.User, nil))
	mine := client.WithToken(ana.Token)

	invalid(t, mine.PostJSON(myFactor, map[string]any{"currentPassword": "wrong"}), "currentPassword", "current_password")
	begun := data[struct{ Secret, URI string }](t, mine.PostJSON(myFactor, map[string]any{"currentPassword": tests.Password}))
	uri, err := url.Parse(begun.URI)
	if err != nil || uri.Scheme != "otpauth" || uri.Host != "totp" || uri.Query().Get("secret") != begun.Secret || uri.Path != "/mad-dash:ana@example.com" {
		t.Errorf("the QR code says %s", begun.URI)
	}
	// Nothing changed yet.
	if first := data[map[string]any](t, signIn(client, "ana@example.com", tests.Password)); first["token"] == nil {
		t.Error("asks for a code before the first one")
	}
	invalid(t, mine.PostJSON(myFactor+"/confirm", map[string]any{"code": "000000"}), "code", "second_factor")
	app := phone{client, begun.Secret}
	used := app.code(t)
	data[map[string]any](t, mine.PostJSON(myFactor+"/confirm", map[string]any{"code": used}))
	refused(t, other.Get(myself), http.StatusUnauthorized, "auth.unauthenticated")
	mine.Get(myself).AssertOK()
	refused(t, mine.PostJSON(myFactor, map[string]any{"currentPassword": tests.Password}), http.StatusConflict, "auth.forbidden")

	half := challenge(t, client, "ana@example.com", tests.Password)
	refused(t, client.WithToken(half).Get(myself), http.StatusUnauthorized, "auth.unauthenticated")
	invalid(t, answer(client, half, used), "code", "second_factor")
	fresh := app.next(t)
	session := data[struct{ Token string }](t, answer(client, half, fresh[:3]+" "+fresh[3:]))
	client.WithToken(session.Token).Get(myself).AssertOK()
	invalid(t, answer(client, half, fresh), "code", "second_factor")

	stored, err := db.Table("second_factors").Pluck[string](client.Context(), "secret")
	if err != nil || len(stored) != 1 || strings.Contains(stored[0], begun.Secret) {
		t.Errorf("stored as %v, %v", stored, err)
	}
	outcomes := []string{}
	for _, one := range data[[]struct{ Outcome string }](t, mine.Get("/api/v1/me/sign-ins")) {
		outcomes = append(outcomes, one.Outcome)
	}
	if got := strings.Join(outcomes, " "); got != "wrong_code ok wrong_code factor_on ok" {
		t.Errorf("history: %s", got)
	}
}

func TestTheChallengeEnds(t *testing.T) {
	client := tests.New(t, nil)
	client.Freeze()
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	app, _ := enroll(t, client.WithToken(ana.Token))
	theirs, _ := enroll(t, client.WithToken(bia.Token))

	half := challenge(t, client, "ana@example.com", tests.Password)
	// The phone of somebody else opens nothing.
	invalid(t, answer(client, half, theirs.next(t)), "code", "second_factor")
	refused(t, answer(client, "made up", app.code(t)), http.StatusUnauthorized, "auth.unauthenticated")
	client.Travel(10 * time.Minute)
	refused(t, answer(client, half, app.code(t)), http.StatusUnauthorized, "auth.unauthenticated")

	half = challenge(t, client, "ana@example.com", tests.Password)
	client.WithToken(ana.Token).PutJSON("/api/v1/me/password", map[string]any{"currentPassword": tests.Password, "password": "another good one"}).AssertStatus(http.StatusNoContent)
	refused(t, answer(client, half, app.next(t)), http.StatusUnauthorized, "auth.unauthenticated")

	half = challenge(t, client, "bia@example.com", tests.Password)
	if err := model.Update(client.Context(), &bia.User, db.Values{"deactivated_at": date.Now(client.Context())}); err != nil {
		t.Fatal(err)
	}
	refused(t, answer(client, half, theirs.next(t)), http.StatusUnauthorized, "auth.unauthenticated")
}

func TestARecoveryCodeWorksOnce(t *testing.T) {
	client := tests.New(t, nil)
	client.Freeze()
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	mine := client.WithToken(ana.Token)
	app, codes := enroll(t, mine)
	if len(codes) != 10 {
		t.Fatalf("%d codes", len(codes))
	}
	left := func() int {
		return data[struct {
			SecondFactor struct{ RecoveryCodesLeft int }
		}](t, mine.Get("/api/v1/me/account")).SecondFactor.RecoveryCodesLeft
	}

	half := challenge(t, client, "ana@example.com", tests.Password)
	data[map[string]any](t, answer(client, half, " "+strings.ToUpper(codes[3])))
	invalid(t, answer(client, half, codes[3]), "code", "second_factor")
	if left() != 9 {
		t.Errorf("%d left", left())
	}
	hashes, err := db.Table("recovery_codes").Pluck[string](client.Context(), "hash")
	if err != nil || len(hashes) != 9 || strings.Contains(strings.Join(hashes, " "), strings.ReplaceAll(codes[0], "-", "")) {
		t.Errorf("stored %v, %v", hashes, err)
	}

	invalid(t, mine.PostJSON(myFactor+"/recovery-codes", map[string]any{"currentPassword": "wrong", "code": app.next(t)}), "currentPassword", "current_password")
	data[map[string]any](t, mine.PostJSON(myFactor+"/recovery-codes", map[string]any{"currentPassword": tests.Password, "code": app.code(t)}))
	if left() != 10 {
		t.Errorf("%d left after asking for new ones", left())
	}
	invalid(t, answer(client, half, codes[0]), "code", "second_factor")
}

func TestTurningItOffAsksForBoth(t *testing.T) {
	client := tests.New(t, withEmail)
	emails := mailtest.New(client)
	client.Freeze()
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	mine := client.WithToken(ana.Token)
	app, _ := enroll(t, mine)
	off := func(password, code string) *webtest.Response {
		return mine.PostJSON(myFactor+"/remove", map[string]any{"currentPassword": password, "code": code})
	}

	invalid(t, off("wrong", app.next(t)), "currentPassword", "current_password")
	invalid(t, off(tests.Password, "123456"), "code", "second_factor")
	challenge(t, client, "ana@example.com", tests.Password)
	off(tests.Password, app.code(t)).AssertStatus(http.StatusNoContent)
	if first := data[map[string]any](t, signIn(client, "ana@example.com", tests.Password)); first["token"] == nil {
		t.Error("still asks for a code")
	}
	left(t, client, "recovery_codes", 0)
	emails.AssertQueuedTimes[mails.Account](2)

	// A provider of one organization does not decide what opens the account everywhere.
	saml := client.WithToken(another(t, client, &ana.User, &ana.Organization.ID))
	refused(t, saml.PostJSON(myFactor, map[string]any{"currentPassword": tests.Password}), http.StatusForbidden, "auth.forbidden")
}

// Who knows the password could otherwise try every code from many networks.
func TestCodesAreCountedForTheAccount(t *testing.T) {
	client := tests.New(t, map[string]string{"MD_AUTH_PER_MINUTE": "1000"})
	client.Freeze()
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)

	// This browser was known before the second factor, so that does not count.
	before := client.NewBrowser()
	data[map[string]any](t, signIn(before, "ana@example.com", tests.Password))
	app, _ := enroll(t, client.WithToken(ana.Token))
	mine := client.NewBrowser()
	data[map[string]any](t, answer(mine, challenge(t, mine, "ana@example.com", tests.Password), app.next(t)))

	for i := range 5 {
		stranger := client.NewBrowser().WithIP("203.0.113." + string(rune('1'+i)))
		invalid(t, answer(stranger, challenge(t, stranger, "ana@example.com", tests.Password), "000000"), "code", "second_factor")
	}
	code := app.next(t)
	far := client.NewBrowser().WithIP("198.51.100.9")
	refused(t, answer(far, challenge(t, far, "ana@example.com", tests.Password), code), http.StatusTooManyRequests, "auth.too_many_attempts")
	refused(t, answer(before, challenge(t, before, "ana@example.com", tests.Password), code), http.StatusTooManyRequests, "auth.too_many_attempts")
	data[map[string]any](t, answer(mine, challenge(t, mine, "ana@example.com", tests.Password), code))
}

func TestANewPasswordStillNeedsTheCode(t *testing.T) {
	client := tests.New(t, withEmail)
	emails := mailtest.New(client)
	client.Freeze()
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	app, _ := enroll(t, client.WithToken(ana.Token))

	client.PostJSON("/api/v1/auth/password/forgot", map[string]any{"email": "ana@example.com"}).AssertStatus(http.StatusNoContent)
	link := links(emails)[0]
	client.PostJSON("/api/v1/auth/password/reset", map[string]any{"token": link, "password": "another good one"}).AssertStatus(http.StatusNoContent)
	half := challenge(t, client, "ana@example.com", "another good one")
	data[map[string]any](t, answer(client, half, app.next(t)))
}

func TestAnOrganizationCanRequireIt(t *testing.T) {
	client := tests.New(t, nil)
	client.Freeze()
	owner := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	editor := tests.Join(t, client, "bia@example.com", models.Editor, &owner.Organization)
	theirs := tests.Join(t, client, "carla@example.com", models.Owner, nil)
	also(t, client, &editor.User, theirs.Organization, models.Editor)
	_, _ = db.Table("organization_user").WhereEq("user_id", editor.User.ID).Update(client.Context(), db.Values{"operational_monitoring": true})
	boss, worker := client.WithToken(owner.Token), client.WithToken(editor.Token)

	refused(t, worker.Get(rules), http.StatusForbidden, "auth.forbidden")
	refused(t, worker.PutJSON(rules, map[string]any{"requireSecondFactor": true}), http.StatusForbidden, "auth.forbidden")
	enroll(t, boss)
	shown := data[struct {
		RequireSecondFactor bool
		WithoutSecondFactor int
	}](t, boss.PutJSON(rules, map[string]any{"requireSecondFactor": true}))
	if !shown.RequireSecondFactor || shown.WithoutSecondFactor != 1 {
		t.Errorf("rules: %+v", shown)
	}

	boss.Get(here).AssertOK()
	for _, path := range []string{here, "/api/v1/dashboards", "/api/v1/organizations/members", "/api/v1/search?q=a"} {
		refused(t, worker.WithHeader("X-Organization", owner.Organization.ULID).Get(path), http.StatusForbidden, "auth.second_factor_required")
	}
	// The other organization of the same person did not ask for it.
	worker.WithHeader("X-Organization", theirs.Organization.ULID).Get(here).AssertOK()
	client.WithToken(theirs.Token).Get(here).AssertOK()
	seen := worker.Get("/api/v1/operations/organizations").AssertOK().Body
	if strings.Contains(seen, owner.Organization.ULID) || !strings.Contains(seen, theirs.Organization.ULID) {
		t.Errorf("the totals say %s", seen)
	}
	missing := func() bool {
		for _, one := range data[struct {
			Organizations []struct {
				ULID                string
				SecondFactorMissing bool
			}
		}](t, worker.Get(myself)).Organizations {
			if one.ULID == owner.Organization.ULID {
				return one.SecondFactorMissing
			}
		}
		t.Fatal("the organization is not in the list")

		return false
	}
	if !missing() {
		t.Error("the studio is not told")
	}
	// A provider takes care of its own people.
	client.WithToken(another(t, client, &editor.User, &owner.Organization.ID)).Get(here).AssertOK()

	enroll(t, worker)
	worker.WithHeader("X-Organization", owner.Organization.ULID).Get(here).AssertOK()
	if missing() {
		t.Error("still missing after turning it on")
	}
}

func TestProgramsOfAPersonWaitForTheSecondFactorToo(t *testing.T) {
	client := tests.New(t, nil)
	client.Freeze()
	owner := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	boss := client.WithToken(owner.Token)
	program := connected(t, client, owner)
	key := keyOf(t, client, owner, "Portal", models.Viewer, nil)
	ask := func() *webtest.Response {
		return client.WithToken(program.secret).PostJSON("/mcp/v1", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"})
	}
	ask().AssertOK()
	if _, err := db.Table("organizations").Update(client.Context(), db.Values{"requires_second_factor": true}); err != nil {
		t.Fatal(err)
	}
	refused(t, ask(), http.StatusForbidden, "auth.second_factor_required")
	// A key has no phone, and was made by somebody who may enter.
	client.WithToken(key.Key).Get(here).AssertOK()
	enroll(t, boss)
	ask().AssertOK()
}

func TestAnAdministratorResetsTheOneOfAMember(t *testing.T) {
	client := tests.New(t, withEmail)
	emails := mailtest.New(client)
	client.Freeze()
	owner := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	second := tests.Join(t, client, "dora@example.com", models.Owner, &owner.Organization)
	admin := tests.Join(t, client, "bia@example.com", models.Admin, &owner.Organization)
	editor := tests.Join(t, client, "carla@example.com", models.Editor, &owner.Organization)
	stranger := tests.Join(t, client, "eva@example.com", models.Owner, nil)
	for _, one := range []tests.Person{owner, second, admin, editor, stranger} {
		enroll(t, client.WithToken(one.Token))
	}
	at := func(person tests.Person) string {
		return "/api/v1/organizations/members/" + person.User.ULID + "/second-factor"
	}
	reason := func(by, of tests.Person, want string) {
		t.Helper()
		response := client.WithToken(by.Token).Delete(at(of))
		refused(t, response, http.StatusForbidden, "auth.forbidden")
		if !strings.Contains(response.Body, `"reason":"`+want+`"`) {
			t.Errorf("refused with %s, want %s", response.Body, want)
		}
	}

	refused(t, client.WithToken(editor.Token).Delete(at(admin)), http.StatusForbidden, "auth.forbidden")
	refused(t, client.WithToken(stranger.Token).Delete(at(editor)), http.StatusNotFound, "resource.not_found")
	reason(admin, owner, "owner")
	reason(admin, admin, "yourself")
	reason(owner, owner, "yourself")
	client.WithToken(second.Token).Delete(at(owner)).AssertStatus(http.StatusNoContent)

	// It also opens another organization, whose administrators were not asked.
	also(t, client, &editor.User, stranger.Organization, models.Viewer)
	reason(admin, editor, "elsewhere")
	if _, err := db.Table("organization_user").WhereEq("user_id", editor.User.ID).WhereEq("organization_id", stranger.Organization.ID).Delete(client.Context()); err != nil {
		t.Fatal(err)
	}
	client.WithToken(admin.Token).Delete(at(editor)).AssertStatus(http.StatusNoContent)
	refused(t, client.WithToken(admin.Token).Delete(at(editor)), http.StatusNotFound, "resource.not_found")
	if first := data[map[string]any](t, signIn(client, "carla@example.com", tests.Password)); first["token"] == nil {
		t.Error("the member is still asked for a code")
	}
	emails.AssertQueued(func(m mails.Account, email mail.QueuedEmail) bool {
		return email.HasTo("carla@example.com") && strings.Contains(m.Text[0], "administrator")
	})

	history := data[[]struct {
		Outcome string
		User    struct{ Email string }
		By      *struct{ Email string }
	}](t, client.WithToken(admin.Token).Get("/api/v1/organizations/current/sign-ins?member="+editor.User.ULID))
	if one := history[1]; one.Outcome != "factor_reset" || one.By == nil || one.By.Email != "bia@example.com" {
		t.Errorf("the history says %+v", history)
	}
	for _, one := range data[[]struct{ Outcome string }](t, client.WithToken(admin.Token).Get("/api/v1/organizations/current/sign-ins?outcome=refused")) {
		t.Errorf("%s is listed as refused", one.Outcome)
	}
}

func TestTheServerUnlocksAnOwner(t *testing.T) {
	client := tests.New(t, nil)
	client.Freeze()
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	enroll(t, client.WithToken(ana.Token))
	client.CommandArgs([]string{"mad-dash:reset-second-factor", "nobody@example.com"}).AssertExitCode(2)
	client.CommandArgs([]string{"mad-dash:reset-second-factor", "ANA@example.com"}).AssertSuccessful()
	if first := data[map[string]any](t, signIn(client, "ana@example.com", tests.Password)); first["token"] == nil {
		t.Error("still asks for a code")
	}
	client.CommandArgs([]string{"mad-dash:reset-second-factor", "ana@example.com"}).AssertSuccessful().AssertErrorOutputContains("no second factor")
}

func TestWhoEntersByAProviderHasNoSecondFactorHere(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	if _, err := db.Table("users").Update(client.Context(), db.Values{"password": ""}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Table("organizations").Update(client.Context(), db.Values{"requires_second_factor": true}); err != nil {
		t.Fatal(err)
	}
	token, err := tokens.Issue(client.Context(), &ana.User, tokens.Session{Method: models.ByOIDC})
	if err != nil {
		t.Fatal(err)
	}
	client.WithToken(token).Get(here).AssertOK()
	refused(t, client.WithToken(token).PostJSON(myFactor, map[string]any{"currentPassword": "x"}), http.StatusForbidden, "auth.forbidden")
}

func TestTwoRequestsCannotUseTheSameCode(t *testing.T) {
	client := tests.New(t, nil)
	client.Freeze()
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	app, codes := enroll(t, client.WithToken(ana.Token))
	// Both read it before either took the code.
	factor, err := factors.Of(client.Context(), ana.User.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{app.next(t), codes[0]} {
		for i, want := range []bool{true, false} {
			one := *factor
			if ok, err := factors.Check(client.Context(), &one, code); ok != want || err != nil {
				t.Errorf("request %d with %s: %t, %v", i+1, code, ok, err)
			}
		}
	}
}
