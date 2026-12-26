package feature_test

import (
	"net/http"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/models"
	"app/tests"
)

type networkRules struct {
	RequireSecondFactor bool
	AllowedIPs          []string
	You                 struct {
		Address, Network string
		ProxyUnknown     bool
	}
}

func allow(networks ...string) map[string]any {
	if networks == nil {
		networks = []string{}
	}

	return map[string]any{"allowedIps": networks}
}

func TestAnOrganizationOnlyOpensFromItsNetworks(t *testing.T) {
	client := tests.New(t, nil)
	owner := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	editor := tests.Join(t, client, "bia@example.com", models.Editor, &owner.Organization)
	theirs := tests.Join(t, client, "carla@example.com", models.Owner, nil)
	also(t, client, &editor.User, theirs.Organization, models.Editor)
	_, _ = db.Table("organization_user").WhereEq("user_id", editor.User.ID).Update(client.Context(), db.Values{"operational_monitoring": true})
	program := connected(t, client, owner)
	key := keyOf(t, client, owner, "Portal", models.Viewer, nil)
	office, home := client.WithIP("203.0.113.7"), client.WithIP("198.51.100.4")

	refused(t, office.WithToken(editor.Token).PutJSON(rules, allow("203.0.113.0/24")), http.StatusForbidden, "auth.forbidden")
	shown := data[networkRules](t, office.WithToken(owner.Token).PutJSON(rules, allow("203.0.113.9/24", "203.0.113.0/24", "2001:db8::1")))
	if strings.Join(shown.AllowedIPs, " ") != "203.0.113.0/24 2001:db8::1" || shown.You.Address != "203.0.113.7" {
		t.Errorf("rules: %+v", shown)
	}

	list := map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}
	office.WithToken(program.secret).PostJSON("/mcp/v1", list).AssertOK()
	refused(t, home.WithToken(program.secret).PostJSON("/mcp/v1", list), http.StatusForbidden, "auth.network_refused")
	for name, token := range map[string]string{"the owner": owner.Token, "an editor": editor.Token, "a key": key.Key} {
		t.Run(name, func(t *testing.T) {
			ask := func(from *laraveltest.Client) *laraveltest.Client {
				return from.WithToken(token).WithHeader("X-Organization", owner.Organization.ULID)
			}
			ask(office).Get(here).AssertOK()
			for _, path := range []string{here, "/api/v1/dashboards", "/api/v1/search?q=a"} {
				refused(t, ask(home).Get(path), http.StatusForbidden, "auth.network_refused")
			}
		})
	}

	// The other organization did not ask for it, and the person sees why one is closed.
	worker := home.WithToken(editor.Token)
	worker.WithHeader("X-Organization", theirs.Organization.ULID).Get(here).AssertOK()
	seen := worker.Get("/api/v1/operations/organizations").AssertOK().Body
	if strings.Contains(seen, owner.Organization.ULID) || !strings.Contains(seen, theirs.Organization.ULID) {
		t.Errorf("the totals say %s", seen)
	}
	for _, one := range data[struct {
		Organizations []struct {
			ULID      string
			RefusedBy string
		}
	}](t, worker.Get(myself)).Organizations {
		if (one.RefusedBy == "auth.network_refused") != (one.ULID == owner.Organization.ULID) {
			t.Errorf("the studio is told %+v", one)
		}
	}
}

func TestAnAdministratorIsNotLockedOut(t *testing.T) {
	client := tests.New(t, nil)
	owner := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	boss := client.WithIP("203.0.113.7").WithToken(owner.Token)

	invalid(t, boss.PutJSON(rules, allow("198.51.100.0/24")), "allowedIps", "own_address:203.0.113.7")
	for _, wrong := range []string{"office", "0.0.0.0/0", "203.0.113.7/40", ""} {
		boss.PutJSON(rules, allow("203.0.113.7", wrong)).AssertStatus(http.StatusUnprocessableEntity)
	}
	boss.Get(here).AssertOK()

	// The other rule stays as it was, whichever is sent.
	boss.PutJSON(rules, map[string]any{"requireSecondFactor": false, "allowedIps": []string{"203.0.113.7"}}).AssertOK()
	if shown := data[networkRules](t, boss.PutJSON(rules, map[string]any{"requireSecondFactor": false})); len(shown.AllowedIPs) != 1 {
		t.Errorf("rules: %+v", shown)
	}
	if shown := data[networkRules](t, boss.PutJSON(rules, allow())); len(shown.AllowedIPs) != 0 {
		t.Errorf("rules: %+v", shown)
	}
	client.WithIP("198.51.100.4").WithToken(owner.Token).Get(here).AssertOK()

	// The office moved.
	boss.PutJSON(rules, allow("203.0.113.7")).AssertOK()
	moved := client.WithIP("198.51.100.4").WithToken(owner.Token)
	refused(t, moved.Get(rules), http.StatusForbidden, "auth.network_refused")
	client.CommandArgs([]string{"mad-dash:allow-any-address", "--org", "nobody"}).AssertExitCode(2)
	client.CommandArgs([]string{"mad-dash:allow-any-address"}).AssertSuccessful().AssertOutputContains("203.0.113.7")
	moved.Get(rules).AssertOK()
}

func TestTheAddressOnlyComesFromAKnownProxy(t *testing.T) {
	for name, c := range map[string]struct {
		proxies string
		status  int
		unknown bool
	}{
		"no proxy was configured":   {"", http.StatusForbidden, true},
		"it comes from another one": {"10.9.0.0/16", http.StatusForbidden, false},
		"it comes from the proxy":   {"10.1.0.0/16", http.StatusOK, false},
	} {
		t.Run(name, func(t *testing.T) {
			client := tests.New(t, map[string]string{"MD_TRUSTED_PROXIES": c.proxies})
			owner := tests.Join(t, client, "ana@example.com", models.Owner, nil)
			from := client.WithIP("10.1.2.3").WithToken(owner.Token)
			if shown := data[networkRules](t, from.Get(rules)); shown.You.ProxyUnknown != c.unknown {
				t.Errorf("rules: %+v", shown)
			}
			if _, err := db.Table("organizations").Update(client.Context(), db.Values{"allowed_ips": `["203.0.113.7"]`}); err != nil {
				t.Fatal(err)
			}
			from.WithHeader("X-Forwarded-For", "203.0.113.7").Get(here).AssertStatus(c.status)
			// What the visitor wrote comes before what the proxy adds.
			from.WithHeader("X-Forwarded-For", "203.0.113.7, 198.51.100.4").Get(here).AssertForbidden()
		})
	}
}
