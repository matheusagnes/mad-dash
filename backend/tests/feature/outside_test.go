package feature_test

import (
	"encoding/base64"
	"encoding/json/v2"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"app/models"
	"app/tests"
)

const (
	embed  = "/api/embed/v1"
	public = "/api/public/v1/dashboards/"
)

// shown publishes a dashboard with the revenue by region and a filter called place, and
// returns its ULID and the one of its widget.
func shown(t *testing.T, client *laraveltest.Client, as tests.Person, dataset models.Dataset) (board, widget string) {
	t.Helper()
	widget = drawn(t, client, as, dataset)
	address := arranged(t, client, as, "Sales")
	layout := showing(widget)
	layout["items"].([]any)[0].(map[string]any)["bindings"] = map[string]any{
		"place": map[string]string{"target": "field", "field": "region", "op": "="},
	}
	owner := client.WithToken(as.Token)
	owner.PatchJSON(address, map[string]any{
		"layout": layout, "filters": []any{map[string]any{"key": "place", "label": "Place", "type": "text"}},
	}).AssertOK()
	owner.PostJSON(address+"/publish", nil).AssertOK()

	return strings.TrimPrefix(address, dashboards+"/"), widget
}

func issued(t *testing.T, client *laraveltest.Client, as tests.Person, board string, terms map[string]any) (token, jti string) {
	t.Helper()
	var answer struct {
		Data struct{ Token, JTI string } `json:"data"`
	}
	body := client.WithToken(as.Token).PostJSON(dashboards+"/"+board+"/embed-token", terms).AssertStatus(http.StatusCreated).Body
	if err := json.Unmarshal([]byte(body), &answer, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}

	return answer.Data.Token, answer.Data.JTI
}

func bySending(name, value string) string {
	return "?filters=" + url.QueryEscape(`{"`+name+`":"`+value+`"}`) + "&params=" + url.QueryEscape(`{"`+name+`":"`+value+`"}`)
}

func TestAnEmbedTokenOpensOneDashboardAsItWasIssued(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	_, dataset := modeled(t, client, ana, connect(t, client, ana, nil), sales())
	board, widget := shown(t, client, ana, dataset)
	other, another := shown(t, client, ana, dataset)
	owner := client.WithToken(ana.Token)

	north, _ := issued(t, client, ana, board, map[string]any{"params": map[string]string{"place": "north"}, "allow": []string{"place"}})
	visitor := client.WithToken(north)
	page := visitor.Get(embed + "/dashboards/" + board).AssertOK()
	contains(t, page.Body, `"locked":true`)
	contains(t, page.Body, `"allow":["place"]`)
	render := embed + "/widgets/" + widget + "/render"
	for _, sent := range []string{"", bySending("place", "south"), "?filters[place]=south", "?params[place]=south", "?refresh=1&mode=draft"} {
		body := visitor.Get(render + sent).AssertOK().Body
		contains(t, body, `"label":"north"`)
		if strings.Contains(body, "south") {
			t.Errorf("%s: the lock was opened: %s", sent, body)
		}
		if strings.Contains(strings.ToLower(body), "select ") {
			t.Errorf("a visitor sees SQL: %s", body)
		}
	}

	// A filter that was not allowed stays as it is, and one that was changes.
	closed, _ := issued(t, client, ana, board, nil)
	contains(t, client.WithToken(closed).Get(render+bySending("place", "north")).AssertOK().Body, `"label":"south"`)
	loose, _ := issued(t, client, ana, board, map[string]any{"allow": []string{"place"}})
	if body := client.WithToken(loose).Get(render + bySending("place", "north")).AssertOK().Body; strings.Contains(body, "south") {
		t.Errorf("the filter did nothing: %s", body)
	}

	refused(t, visitor.Get(embed+"/dashboards/"+other), http.StatusUnauthorized, "embed.invalid_token")
	refused(t, visitor.Get(embed+"/widgets/"+another+"/render"), http.StatusForbidden, "embed.widget_out_of_scope")
	refused(t, visitor.Get(dashboards), http.StatusUnauthorized, "auth.unauthenticated")
	refused(t, owner.Get(embed+"/dashboards/"+board), http.StatusUnauthorized, "embed.invalid_token")
	refused(t, client.Get(embed+"/dashboards/"+board), http.StatusUnauthorized, "embed.invalid_token")

	// It shows what was published when it was issued, unless it follows the newest.
	latest, _ := issued(t, client, ana, board, map[string]any{"latest": true})
	owner.PatchJSON(dashboards+"/"+board, map[string]any{"name": "Renamed"}).AssertOK()
	contains(t, client.WithToken(latest).Get(embed+"/dashboards/"+board).AssertOK().Body, `"name":"Sales"`)
	owner.PostJSON(dashboards+"/"+board+"/publish", nil).AssertOK()
	contains(t, visitor.Get(embed+"/dashboards/"+board).AssertOK().Body, `"name":"Sales"`)
	contains(t, client.WithToken(latest).Get(embed+"/dashboards/"+board).AssertOK().Body, `"name":"Renamed"`)

	owner.Delete(dashboards + "/" + board).AssertNoContent()
	refused(t, visitor.Get(render), http.StatusUnauthorized, "embed.invalid_token")
}

func TestAnEmbedTokenStopsWorking(t *testing.T) {
	const secret, previous = "a secret of more than thirty-two characters", "the one before it, just as long as the other"

	client := tests.New(t, map[string]string{"MD_EMBED_SECRET": secret, "MD_EMBED_PREVIOUS_SECRET": previous})
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	_, dataset := modeled(t, client, ana, connect(t, client, ana, nil), sales())
	board, _ := shown(t, client, ana, dataset)
	open := func(token string) *webtest.Response {
		return client.WithToken(token).Get(embed + "/dashboards/" + board)
	}
	invalid := func(token string) {
		t.Helper()
		refused(t, open(token), http.StatusUnauthorized, "embed.invalid_token")
	}

	token, jti := issued(t, client, ana, board, nil)
	open(token).AssertOK()
	payload, err := base64.RawURLEncoding.DecodeString(strings.Split(token, ".")[1])
	if err != nil {
		t.Fatal(err)
	}
	signed := func(algorithm jose.SignatureAlgorithm, key, payload string) string {
		t.Helper()
		signer, err := jose.NewSigner(jose.SigningKey{Algorithm: algorithm, Key: []byte(key)}, nil)
		if err != nil {
			t.Fatal(err)
		}
		made, err := signer.Sign([]byte(payload))
		if err != nil {
			t.Fatal(err)
		}
		text, err := made.CompactSerialize()
		if err != nil {
			t.Fatal(err)
		}

		return text
	}
	open(signed(jose.HS256, previous, string(payload))).AssertOK()
	invalid(signed(jose.HS256, "somebody else's secret, which is long too", string(payload)))
	invalid(signed(jose.HS512, secret+secret, string(payload)))
	invalid(base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none"}`)) + "." + strings.Split(token, ".")[1] + ".")
	invalid(token[:len(token)-4] + "AAAA")
	invalid("not a token")
	for _, change := range [][2]string{{`"aud":"embed"`, `"aud":"api"`}, {`"iss":"mad-dash"`, `"iss":"other"`}, {`"sub":"embed:`, `"sub":"other:`}, {jti, strings.Repeat("0", 26)}} {
		changed := strings.Replace(string(payload), change[0], change[1], 1)
		if changed == string(payload) {
			t.Fatalf("%s is not in %s", change[0], payload)
		}
		invalid(signed(jose.HS256, secret, changed))
	}

	// Only who may change the dashboard manages its tokens.
	contains(t, client.WithToken(eva.Token).Get("/api/v1/embed-tokens").AssertOK().Body, jti)
	refused(t, client.WithToken(bia.Token).Delete("/api/v1/embed-tokens/"+jti), http.StatusNotFound, "resource.not_found")
	folder := filed(t, client, ana, "Finance")
	owner := client.WithToken(ana.Token)
	owner.PatchJSON(dashboards+"/"+board, map[string]any{"collectionUlid": folder}).AssertOK()
	owner.PutJSON("/api/v1/collections/"+folder+"/access", map[string]any{"restricted": true}).AssertOK()
	contains(t, client.WithToken(eva.Token).Get("/api/v1/embed-tokens").AssertOK().Body, `"data":[]`)
	refused(t, client.WithToken(eva.Token).Delete("/api/v1/embed-tokens/"+jti), http.StatusNotFound, "resource.not_found")
	open(token).AssertOK()
	owner.Delete("/api/v1/embed-tokens/" + jti).AssertNoContent()
	invalid(token)
	contains(t, owner.Get("/api/v1/embed-tokens").AssertOK().Body, `"data":[]`)

	brief, _ := issued(t, client, ana, board, map[string]any{"ttl": 60})
	client.Travel(59 * time.Second)
	open(brief).AssertOK()
	client.Travel(2 * time.Second)
	invalid(brief)
}

// Whoever writes a lock with a wrong name thinks that a customer sees only their part.
func TestALockThatWouldHoldNothingIsRefused(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	_, dataset := modeled(t, client, ana, connect(t, client, ana, nil), sales())
	board, widget := shown(t, client, ana, dataset)
	owner := client.WithToken(ana.Token)

	wrong := owner.PostJSON(dashboards+"/"+board+"/embed-token", map[string]any{"params": map[string]string{"plaec": "north"}})
	refused(t, wrong, http.StatusUnprocessableEntity, "validation.failed")
	contains(t, wrong.Body, `"plaec"`)

	pinned, _ := issued(t, client, ana, board, map[string]any{"params": map[string]string{"place": "north"}})
	latest, _ := issued(t, client, ana, board, map[string]any{"params": map[string]string{"place": "north"}, "latest": true})
	client.WithToken(latest).Get(embed + "/dashboards/" + board).AssertOK()
	owner.PatchJSON(dashboards+"/"+board, map[string]any{"filters": []any{}, "layout": showing(widget)}).AssertOK()
	owner.PostJSON(dashboards+"/"+board+"/publish", nil).AssertOK()
	refused(t, client.WithToken(latest).Get(embed+"/dashboards/"+board), http.StatusUnauthorized, "embed.invalid_token")
	client.WithToken(pinned).Get(embed + "/dashboards/" + board).AssertOK()
}

func TestNobodyOpensToOthersWhatTheyCannotSee(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	source := connect(t, client, ana, nil)
	_, dataset := modeled(t, client, ana, source, sales())
	board, _ := shown(t, client, ana, dataset)
	address := dashboards + "/" + board

	reader, editor := client.WithToken(leo.Token), client.WithToken(eva.Token)
	for _, path := range []string{"/embed-token", "/public-link", "/integration-preview"} {
		refused(t, reader.PostJSON(address+path, nil), http.StatusForbidden, "auth.forbidden")
	}
	refused(t, reader.Get("/api/v1/embed-tokens"), http.StatusForbidden, "auth.forbidden")
	contains(t, reader.Get(address+"/public-link").AssertOK().Body, `"data":null`)

	client.WithToken(ana.Token).PutJSON("/api/v1/datasources/"+source.ULID+"/access", map[string]any{"restricted": true}).AssertOK()
	editor.Get(address).AssertOK()
	for _, path := range []string{"/embed-token", "/public-link", "/integration-preview"} {
		refused(t, editor.PostJSON(address+path, nil), http.StatusNotFound, "resource.not_found")
	}
	refused(t, editor.Get(address+"/integration"), http.StatusNotFound, "resource.not_found")
	client.WithToken(ana.Token).PostJSON(address+"/public-link", nil).AssertStatus(http.StatusCreated)
}

func TestOnlyTheSitesOfADashboardReadIt(t *testing.T) {
	const site, listed, evil = "https://portal.example.com", "https://other.example.com:8443", "https://evil.example.com"

	client := tests.New(t, map[string]string{"MD_EMBED_ALLOWED_ORIGINS": listed + "/, https://third.example.com"})
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	_, dataset := modeled(t, client, ana, connect(t, client, ana, nil), sales())
	board, widget := shown(t, client, ana, dataset)
	free, _ := shown(t, client, ana, dataset)
	client.WithToken(ana.Token).PutJSON(dashboards+"/"+board+"/share", map[string]any{"embedOrigins": []string{site}}).AssertOK()
	token, _ := issued(t, client, ana, board, nil)
	loose, _ := issued(t, client, ana, free, nil)

	allowed := func(response *webtest.Response, want string) {
		t.Helper()
		if got := response.Header.Get("Access-Control-Allow-Origin"); got != want {
			t.Errorf("allowed %q, want %q", got, want)
		}
		if vary := response.Header.Get("Vary"); !strings.Contains(vary, "Origin") {
			t.Errorf("a proxy may give this answer to another site: Vary %q", vary)
		}
	}
	page := embed + "/dashboards/" + board
	for origin, want := range map[string]string{site: site, strings.ToUpper(site): site, listed: "", evil: "", "null": "", "": ""} {
		allowed(client.WithToken(token).WithHeader("Origin", origin).Get(page).AssertOK(), want)
	}
	allowed(client.WithToken(loose).WithHeader("Origin", listed).Get(embed+"/dashboards/"+free).AssertOK(), listed)
	allowed(client.WithToken(loose).WithHeader("Origin", site).Get(embed+"/dashboards/"+free).AssertOK(), "")

	// The reason of a refusal can be read too, but nowhere else.
	allowed(client.WithHeader("Origin", site).Get(page).AssertStatus(http.StatusUnauthorized), site)
	allowed(client.WithHeader("Origin", evil).Get(page).AssertStatus(http.StatusUnauthorized), "")

	for origin, want := range map[string]string{site: site, listed: listed, evil: "", `https://%`: "", `https://portal_example.com`: ""} {
		request, err := http.NewRequest(http.MethodOptions, embed+"/widgets/"+widget+"/render", nil)
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Origin", origin)
		request.Header.Set("Access-Control-Request-Method", "GET")
		response := client.Do(request).AssertNoContent()
		allowed(response, want)
		if got := response.Header.Get("Access-Control-Allow-Headers") != ""; got != (want != "") {
			t.Errorf("%s: headers allowed: %t", origin, got)
		}
	}
}

func TestAPublicLinkOpensWhatIsPublished(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	_, dataset := modeled(t, client, ana, connect(t, client, ana, nil), sales())
	board, widget := shown(t, client, ana, dataset)
	_, another := shown(t, client, ana, dataset)
	owner, link := client.WithToken(ana.Token), dashboards+"/"+board+"/public-link"
	token := func(response *webtest.Response) string {
		t.Helper()
		var answer struct {
			Data struct{ Token string } `json:"data"`
		}
		if err := json.Unmarshal([]byte(response.Body), &answer, json.MatchCaseInsensitiveNames(true)); err != nil {
			t.Fatal(err)
		}

		return answer.Data.Token
	}

	first := token(owner.PostJSON(link, nil).AssertStatus(http.StatusCreated))
	if again := token(owner.PostJSON(link, map[string]any{"ai": true}).AssertOK()); again != first {
		t.Fatal("the copies of the address stopped working")
	}
	page := client.Get(public + first).AssertOK()
	contains(t, page.Body, `"key":"place"`)
	if strings.Contains(page.Body, board) {
		t.Errorf("the page tells the ULID of the dashboard: %s", page.Body)
	}
	render := public + first + "/widgets/" + widget + "/render"
	contains(t, client.Get(render).AssertOK().Body, `"label":"south"`)
	if body := client.Get(render + bySending("place", "north")).AssertOK().Body; strings.Contains(body, "south") {
		t.Errorf("the filter did nothing: %s", body)
	}

	gone := func(address string) {
		t.Helper()
		refused(t, client.Get(address), http.StatusNotFound, "resource.not_found")
	}
	gone(public + first + "/widgets/" + another + "/render")
	gone(public + strings.Repeat("0", 64))
	gone(public + first[:63])
	gone(public + board)

	owner.Delete(dashboards + "/" + board).AssertNoContent()
	gone(public + first)
	gone(render)
	owner.PostJSON("/api/v1/trash/dashboard/"+board+"/restore", nil).AssertOK()
	client.Get(public + first).AssertOK()

	owner.Delete(link).AssertNoContent()
	gone(public + first)
	contains(t, owner.Get(link).AssertOK().Body, `"data":null`)
	if second := token(owner.PostJSON(link, nil).AssertStatus(http.StatusCreated)); second == first {
		t.Fatal("a link that was withdrawn works again")
	}
	gone(public + first)
}

func TestTheDemonstrationHasNoVisitors(t *testing.T) {
	client := tests.New(t, map[string]string{"MD_DEMO_MODE": "true"})
	refused(t, client.Get(public+strings.Repeat("0", 64)), http.StatusForbidden, "auth.forbidden")
	refused(t, client.WithToken("any").Get(embed+"/dashboards/"+strings.Repeat("0", 26)), http.StatusForbidden, "auth.forbidden")
}

// A color, a goal or a format may come from a column that the author does not show.
func TestAVisitorNeverReadsTheColumnBehindARule(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	source := connect(t, client, ana, nil)
	owner := client.WithToken(ana.Token)
	const name, value = "secret_quota", "987654"
	style := map[string]any{
		"conditions": []any{map[string]any{"col": "total", "kind": "rule", "op": "<", "valueCol": name, "tone": "neg", "label": "Low"}},
		"formats":    map[string]any{name: map[string]any{"kind": "currency", "currency": "BRL"}},
	}
	aimed := map[string]any{"goals": []any{map[string]any{"col": name, "of": "total"}}}
	var cards []string
	for _, c := range []struct {
		chart  string
		style  map[string]any
		mapped map[string]any
	}{
		{"table", style, map[string]any{"columns": []any{map[string]any{"key": "region", "label": "Region"}, map[string]any{"key": "total", "label": "Total"}}}},
		{"table", aimed, map[string]any{"columns": []any{map[string]any{"key": "total", "label": "Total"}}}},
		{"kpis", style, map[string]any{"items": []any{map[string]any{"col": "total", "label": "Total"}}}},
		{"bars", aimed, map[string]any{"labelCol": "region", "series": []any{map[string]any{"col": "total", "name": "Total"}}}},
	} {
		cards = append(cards, ulidOf(t, owner.PostJSON(widgets, map[string]any{
			"name": "Revenue", "kind": "sql", "dataSourceUlid": source.ULID, "spec": map[string]any{
				"sql": "SELECT region, total, " + value + " AS " + name + " FROM orders", "map": c.mapped,
				"display": map[string]any{"type": c.chart, "style": c.style},
			},
		}).AssertStatus(http.StatusCreated).Body))
	}
	address := arranged(t, client, ana, "Sales", cards...)
	owner.PostJSON(address+"/publish", nil).AssertOK()
	board := strings.TrimPrefix(address, dashboards+"/")
	token, _ := issued(t, client, ana, board, map[string]any{})
	var link struct {
		Data struct{ Token string } `json:"data"`
	}
	if err := json.Unmarshal([]byte(owner.PostJSON(address+"/public-link", nil).AssertStatus(http.StatusCreated).Body), &link,
		json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}

	for channel, c := range map[string]struct {
		visitor    *laraveltest.Client
		page, card string
	}{
		"embed":  {client.WithToken(token), embed + "/dashboards/" + board, embed + "/widgets/"},
		"public": {client, public + link.Data.Token, public + link.Data.Token + "/widgets/"},
	} {
		bodies := []string{c.visitor.Get(c.page).AssertOK().Body}
		for _, card := range cards {
			bodies = append(bodies, c.visitor.Get(c.card+card+"/render").AssertOK().Body)
		}
		contains(t, bodies[1], `"tone":"neg","label":"Low"`)
		contains(t, bodies[2], `"label":"%"`)
		contains(t, bodies[3], `"tone":"neg","label":"Low"`)
		// The line of a goal is there to be read: only the name of its column is not.
		contains(t, bodies[4], `"goals":[{"values":[`+value)
		for i, body := range bodies {
			if strings.Contains(body, name) || i < 4 && strings.Contains(body, value) {
				t.Errorf("%s: %d tells what is behind a rule: %s", channel, i, body)
			}
		}
	}
	contains(t, owner.Get(rendered(cards[0], address)).AssertOK().Body, `"name":"`+name+`"`)
}
