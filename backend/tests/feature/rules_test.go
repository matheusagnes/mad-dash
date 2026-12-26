package feature_test

import (
	"net/http"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"app/models"
	"app/tests"
	"app/tokens"
)

func sessionBy(t *testing.T, client *laraveltest.Client, user *models.User, method models.Method) *laraveltest.Client {
	t.Helper()
	token, err := tokens.Issue(client.Context(), user, tokens.Session{Method: method})
	if err != nil {
		t.Fatal(err)
	}

	return client.WithToken(token)
}

func TestAnOrganizationClosesAtNight(t *testing.T) {
	client := tests.New(t, nil)
	client.TravelTo(time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)) // Monday, 09:00 there
	client.Freeze()
	owner := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	admin := tests.Join(t, client, "leo@example.com", models.Admin, &owner.Organization)
	theirs := tests.Join(t, client, "carla@example.com", models.Editor, nil)
	program, own := connected(t, client, admin), connected(t, client, owner)
	key := keyOf(t, client, owner, "Portal", models.Viewer, nil)
	boss, worker := client.WithToken(owner.Token), client.WithToken(admin.Token)
	list := map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}

	boss.PatchJSON(here, map[string]any{"timezone": "America/Sao_Paulo"}).AssertOK()
	week := []any{map[string]any{"days": []int{1, 2, 3, 4, 5}, "from": "08:00", "to": "18:00"}}
	shown := data[struct {
		OpenHours []models.Hours `json:"openHours"`
	}](t, worker.PutJSON(rules, map[string]any{"openHours": week}))
	if len(shown.OpenHours) != 1 || shown.OpenHours[0].To != "18:00" || len(shown.OpenHours[0].Days) != 5 {
		t.Errorf("rules: %+v", shown)
	}
	worker.Get(here).AssertOK()

	client.Travel(9 * time.Hour)
	refused(t, worker.Get(here), http.StatusForbidden, "auth.outside_hours")
	refused(t, client.WithToken(program.secret).PostJSON("/mcp/v1", list), http.StatusForbidden, "auth.outside_hours")
	contains(t, worker.Get(myself).AssertOK().Body, `"refusedBy":"auth.outside_hours"`)
	// An owner corrects it, and a key works for a system.
	boss.Get(rules).AssertOK()
	client.WithToken(own.secret).PostJSON("/mcp/v1", list).AssertOK()
	client.WithToken(key.Key).Get(here).AssertOK()
	client.WithToken(theirs.Token).Get(here).AssertOK()

	for name, wrong := range map[string]any{
		"no days":     map[string]any{"days": []int{}, "from": "08:00", "to": "18:00"},
		"another day": map[string]any{"days": []int{7}, "from": "08:00", "to": "18:00"},
		"no hour":     map[string]any{"days": []int{1}, "from": "8h", "to": "18:00"},
		"no end":      map[string]any{"days": []int{1}, "from": "08:00"},
	} {
		t.Run(name, func(t *testing.T) {
			boss.PutJSON(rules, map[string]any{"openHours": []any{wrong}}).AssertStatus(http.StatusUnprocessableEntity)
		})
	}
	boss.PutJSON(rules, map[string]any{"openHours": []any{}}).AssertOK()
	worker.Get(here).AssertOK()
}

func TestAnOrganizationWithSSOTurnsPasswordsOff(t *testing.T) {
	client := tests.New(t, samlVariables)
	company := federate(t, client, "acme", nil)
	home := company.admin.Organization
	owner := tests.Join(t, client, "ana@example.com", models.Owner, &home)
	editor := tests.Join(t, client, "bia@example.com", models.Editor, &home)
	theirs := tests.Join(t, client, "carla@example.com", models.Owner, nil)
	also(t, client, &editor.User, theirs.Organization, models.Editor)
	off := map[string]any{"refusePasswords": true}
	at := func(from *laraveltest.Client) *webtest.Response {
		return from.WithHeader("X-Organization", home.ULID).Get(here)
	}

	invalid(t, client.WithToken(theirs.Token).PutJSON(rules, off), "refusePasswords", "no_sign_on")
	// They would be the first ones out.
	invalid(t, client.WithToken(company.admin.Token).PutJSON(rules, off), "refusePasswords", "own_session")
	at(client.WithToken(editor.Token)).AssertOK()
	sessionBy(t, client, &company.admin.User, models.BySAML).PutJSON(rules, off).AssertOK()

	for _, method := range []models.Method{models.ByPassword, models.ByGoogle, models.ByMicrosoft, models.ByGitHub, models.ByPasskey} {
		refused(t, at(sessionBy(t, client, &editor.User, method)), http.StatusForbidden, "auth.sso_required")
	}
	for _, method := range []models.Method{models.BySAML, models.ByOIDC, models.ByLDAP} {
		at(sessionBy(t, client, &editor.User, method)).AssertOK()
	}
	contains(t, client.WithToken(editor.Token).Get(myself).AssertOK().Body, `"refusedBy":"auth.sso_required"`)
	client.WithToken(editor.Token).WithHeader("X-Organization", theirs.Organization.ULID).Get(here).AssertOK()
	// The provider may stop working, and somebody has to be able to correct it.
	at(client.WithToken(owner.Token)).AssertOK()

	// Without the provider there is no other way in.
	client.CommandArgs([]string{"mad-dash:sso-disable"}).AssertSuccessful()
	at(client.WithToken(editor.Token)).AssertOK()
	contains(t, client.WithToken(owner.Token).Get(rules).AssertOK().Body, `"signOn":false`)
}
