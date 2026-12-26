package feature_test

import (
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"app/models"
	"app/tests"
)

// open are the routes of the API without a session, each one for a reason.
var open = []string{
	// Whoever watches the installation. The metrics have a token or a network of their own.
	"GET /api/v1/health", "GET /api/v1/ready", "GET /api/v1/metrics", "GET /api/v1/metrics/processes",
	// How to use the API, which the repository has too.
	"GET /api/v1/openapi.json",
	"POST /api/v1/auth/password/forgot", "POST /api/v1/auth/password/reset",
	"POST /api/v1/auth/login", "POST /api/v1/auth/login/code", "POST /api/v1/auth/register", "GET /api/v1/auth/sso-config",
	"GET /api/v1/auth/oidc/redirect", "GET /api/v1/auth/oidc/callback",
	"POST /api/v1/auth/passkey/question", "POST /api/v1/auth/passkey",
	"GET /api/v1/auth/social/{provider}/redirect", "GET /api/v1/auth/social/{provider}/callback",
	"GET /api/v1/auth/saml/{connection}/login", "GET /api/v1/auth/saml/{connection}/metadata", "POST /api/v1/auth/saml/{connection}/acs",
	// The own system of an organization signs who the person is.
	"POST /api/v1/auth/host",
	"GET /api/v1/auth/saml/{connection}/logout", "POST /api/v1/auth/saml/{connection}/logout",
	// Whoever has the address was invited.
	"GET /api/v1/invitations/{token}", "POST /api/v1/invitations/{token}/accept",
	// Refused unless the installation is a demonstration.
	"GET /api/v1/demo/config", "POST /api/v1/demo/sessions",
}

func eachRoute(t *testing.T, prefix string, check func(name, method, address string)) {
	t.Helper()
	count := 0
	for _, route := range tests.Routes(t) {
		if !strings.HasPrefix(route.URI, prefix) {
			continue
		}
		address := regexp.MustCompile(`\{[^}]+\}`).ReplaceAllString(route.URI, "01hzzzzzzzzzzzzzzzzzzzzzzz")
		for _, method := range route.Methods {
			if method != http.MethodHead && method != http.MethodOptions {
				count++
				check(method+" "+route.URI, method, address)
			}
		}
	}
	t.Logf("%d routes", count)
}

func TestEveryRouteAsksWhoIsCalling(t *testing.T) {
	client := tests.New(t, nil)
	var anybody []string
	eachRoute(t, "/api/v1/", func(name, method, address string) {
		request, _ := http.NewRequest(method, address, nil)
		answer := client.Do(request)
		switch {
		case slices.Contains(open, name):
			anybody = append(anybody, name)
		case answer.Status != http.StatusUnauthorized || !strings.Contains(answer.Body, `"auth.unauthenticated"`):
			t.Errorf("%s answers %d to nobody: %.200s", name, answer.Status, answer.Body)
		}
	})
	for _, name := range open {
		if !slices.Contains(anybody, name) {
			t.Errorf("%s does not exist", name)
		}
	}
	eachRoute(t, "/scim/v2/", func(name, method, address string) {
		request, _ := http.NewRequest(method, address, nil)
		if answer := client.Do(request); answer.Status != http.StatusUnauthorized || !strings.Contains(answer.Body, "scim:api:messages:2.0:Error") {
			t.Errorf("%s answers %d to nobody: %.200s", name, answer.Status, answer.Body)
		}
	})
	for _, prefix := range []string{"/api/embed/v1/", "/api/public/v1/"} {
		eachRoute(t, prefix, func(name, method, address string) {
			request, _ := http.NewRequest(method, address, nil)
			if answer := client.Do(request); answer.Status != http.StatusUnauthorized && answer.Status != http.StatusNotFound {
				t.Errorf("%s answers %d to nobody: %.200s", name, answer.Status, answer.Body)
			}
		})
	}
}

// A name of a route that is wrong in the list of the demonstration closes a page of it.
func TestTheRoutesOfTheDemonstration(t *testing.T) {
	client, _, _ := demonstration(t)
	visited := strings.Fields(`
		auth/me organizations/current organizations/current/themes organizations/timezones onboarding search search/records
		collections collections/{ulid} collections/unused timelines timelines/{ulid} timelines/events snippets snippets/{ulid} glossary goals regions
		widgets widgets/{ulid} widgets/{ulid}/render widgets/{ulid}/summary widgets/{ulid}/question questions/source questions/joins formulas/functions
		widgets/{ulid}/versions widgets/{ulid}/versions/{version} datasets/{ulid}/versions datasets/{ulid}/versions/{version}
		dashboards dashboards/{ulid} dashboards/{ulid}/filters/{key}/options dashboards/{ulid}/pictures/{picture} dashboards/{ulid}/figures widgets/{ulid}/figures dashboards/{ulid}/comments dashboards/{ulid}/comments/people dashboards/{ulid}/versions dashboards/{ulid}/versions/{version}
		datasets datasets/{ulid} datasets/{ulid}/materialization datasets/{ulid}/rollups datasets/{ulid}/field-values datasets/metrics datasets/{ulid}/metrics/{metric}
		datasources datasources/{ulid} datasources/{ulid}/schema
		browse/datasources browse/tables browse/tables/preview browse/tables/profile browse/tables/dictionary browse/business-kits/fields browse/xray/{ulid}
		metadata/datasources/{ulid} metadata/datasources/{ulid}/tables metadata/datasources/{ulid}/columns
		lineage/graph lineage/impact lineage/counts lineage/overview lineage/datasets/{ulid}/usage
		cache/organization cache/datasources/{ulid} cache/dashboards/{ulid}
		governance/home governance/favorites governance/recents governance/pins governance/verifications/{type}/{ulid}`)
	var opened []string
	eachRoute(t, "/api/v1/", func(name, method, address string) {
		if method != http.MethodGet || slices.Contains(open, name) {
			return
		}
		request, _ := http.NewRequest(method, address, nil)
		if !strings.Contains(client.Do(request).Body, "demo_action_unavailable") {
			opened = append(opened, strings.TrimPrefix(name, "GET /api/v1/"))
		}
	})
	slices.Sort(visited)
	slices.Sort(opened)
	if !slices.Equal(opened, visited) {
		t.Errorf("a visitor may open\n%q\nand not\n%q", opened, visited)
	}
}

// theirs are the routes that write, or ask a database again, and that whoever only reads
// may call too. What each one does is about that person, or refused after looking at it.
var theirs = []string{
	"POST /api/v1/auth/logout", "POST /api/v1/organizations/switch", "POST /api/v1/demo/reset",
	"POST /api/v1/me/second-factor", "POST /api/v1/me/second-factor/confirm",
	"POST /api/v1/me/second-factor/recovery-codes", "POST /api/v1/me/second-factor/remove",
	"POST /api/v1/me/passkeys/question", "POST /api/v1/me/passkeys", "DELETE /api/v1/me/passkeys/{id}",
	"POST /api/v1/me/providers/{provider}", "DELETE /api/v1/me/providers/{provider}",
	"POST /api/v1/me/devices", "PUT /api/v1/me/devices/{id}", "POST /api/v1/me/devices/{id}/test", "DELETE /api/v1/me/devices/{id}",
	"PUT /api/v1/me/password", "PUT /api/v1/me/emails", "PUT /api/v1/me/language", "DELETE /api/v1/me/sessions", "DELETE /api/v1/me/sessions/{id}",
	"PUT /api/v1/me/llm-keys/{provider}", "DELETE /api/v1/me/llm-keys/{provider}", "POST /api/v1/me/llm-keys/{provider}/test",
	"POST /api/v1/mcp/authorization", "DELETE /api/v1/mcp/tokens/{id}",
	"POST /api/v1/onboarding/start", "POST /api/v1/onboarding/intent", "POST /api/v1/onboarding/steps/{step}",
	"POST /api/v1/onboarding/skip", "POST /api/v1/onboarding/reset",
	"PUT /api/v1/governance/favorites/{type}/{ulid}", "DELETE /api/v1/governance/favorites/{type}/{ulid}",
	"POST /api/v1/trash/{type}/{ulid}/restore", "POST /api/v1/browse/datasources/{ulid}/sync",
	"POST /api/v1/datasets/{ulid}/preview", "POST /api/v1/widgets/preview", "POST /api/v1/formulas/check",
	"PUT /api/v1/dashboards/{dashboard}/notices/subscription", "DELETE /api/v1/dashboards/{dashboard}/notices/subscription",
	"POST /api/v1/dashboards/{dashboard}/notices/alerts", "PATCH /api/v1/dashboards/{dashboard}/notices/alerts/{alert}",
	"DELETE /api/v1/dashboards/{dashboard}/notices/alerts/{alert}",
	"PUT /api/v1/dashboards/{ulid}/chosen-filters", "DELETE /api/v1/dashboards/{ulid}/chosen-filters",
	// With a grant of their own, whatever the role.
	"POST /api/v1/writes/{ulid}/changes", "POST /api/v1/writes/{ulid}/calls", "POST /api/v1/writes/{ulid}/changes/{change}/undo",
	"POST /api/v1/dashboards/{ulid}/comments", "PATCH /api/v1/dashboards/{ulid}/comments/{comment}", "DELETE /api/v1/dashboards/{ulid}/comments/{comment}",
	"POST /api/v1/downloads", "POST /api/v1/widgets/{ulid}/exports", "POST /api/v1/dashboards/{ulid}/exports", "DELETE /api/v1/exports/{ulid}",
}

func TestAReaderOnlyWritesWhatIsTheirs(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	leo := client.WithToken(tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization).Token)
	eachRoute(t, "/api/v1/", func(name, method, address string) {
		if method == http.MethodGet || slices.Contains(open, name) || slices.Contains(theirs, name) {
			return
		}
		request, _ := http.NewRequest(method, address, nil)
		client.Travel(6 * time.Second) // some take only ten in a minute
		if answer := leo.Do(request); answer.Status != http.StatusForbidden || !strings.Contains(answer.Body, `"auth.forbidden"`) {
			t.Errorf("%s answers %d to a reader: %.200s", name, answer.Status, answer.Body)
		}
	})
	// So many routes are more than somebody asks for in a minute.
	client.Travel(61 * time.Second)
	refused(t, leo.PostJSON("/api/v1/me/llm-keys/openrouter/test", nil), http.StatusUnprocessableEntity, "ai.key_required") // of nobody else
}

// A dashboard asks for all of its cards again every minute. That is not somebody who tries
// one query after another.
func TestDrawingCardsDoesNotUseUpTheQueries(t *testing.T) {
	client := tests.New(t, nil)
	client = client.WithToken(tests.Join(t, client, "ana@example.com", models.Owner, nil).Token)
	for range 70 {
		if answer := client.Get("/api/v1/widgets/01hzzzzzzzzzzzzzzzzzzzzzzz/render"); answer.Status != http.StatusNotFound {
			t.Fatalf("got %d: %s", answer.Status, answer.Body)
		}
	}
	for i := range 61 {
		answer := client.PostJSON("/api/v1/widgets/preview", nil)
		if tooMany := answer.Status == http.StatusTooManyRequests; tooMany != (i == 60) {
			t.Fatalf("query %d got %d", i+1, answer.Status)
		}
	}
}
