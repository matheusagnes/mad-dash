package feature_test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"app/models"
	"app/tests"
	"app/tools"
)

const (
	authorization = "/api/v1/mcp/authorization"
	backThere     = "http://127.0.0.1:5000/callback"
	verifier      = "a-long-secret-that-only-the-program-has-1234567"
)

// program is one that connects with OAuth, as MCP asks for it.
type program struct {
	t      *testing.T
	client *laraveltest.Client
	id     string
}

func register(t *testing.T, client *laraveltest.Client, addresses ...string) program {
	t.Helper()
	answer := client.PostJSON("/oauth/register", map[string]any{"client_name": "Claude", "redirect_uris": addresses}).AssertCreated()

	return program{t, client, member(t, answer, "client_id")}
}

func member(t *testing.T, answer *webtest.Response, name string) string {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal([]byte(answer.Body), &body); err != nil {
		t.Fatal(err)
	}
	value, _ := body[name].(string)
	if value == "" {
		t.Fatalf("no %s in %s", name, answer.Body)
	}

	return value
}

func (p program) wants(more map[string]any) map[string]any {
	sum := sha256.Sum256([]byte(verifier))
	all := map[string]any{
		"client_id": p.id, "redirect_uri": backThere, "response_type": "code", "state": "abc", "scope": "read write",
		"code_challenge": base64.RawURLEncoding.EncodeToString(sum[:]), "code_challenge_method": "S256",
	}
	for name, value := range more {
		all[name] = value
	}

	return all
}

// agreed is the code that the browser takes to the program.
func (p program) agreed(as tests.Person, scopes ...string) string {
	p.t.Helper()
	answer := p.client.WithToken(as.Token).PostJSON(authorization, p.wants(map[string]any{"agree": true, "scopes": scopes})).AssertOK()
	back, err := url.Parse(data[struct {
		GoTo string `json:"goTo"`
	}](p.t, answer).GoTo)
	if err != nil {
		p.t.Fatal(err)
	}
	if got := back.Query(); back.Host != "127.0.0.1:5000" || got.Get("state") != "abc" || got.Get("iss") == "" || got.Get("code") == "" {
		p.t.Fatalf("the browser goes to %s", back)
	}

	return back.Query().Get("code")
}

func (p program) token(fields map[string]string) *webtest.Response {
	form := url.Values{"client_id": {p.id}}
	for name, value := range fields {
		form.Set(name, value)
	}
	request, _ := http.NewRequest(http.MethodPost, "/oauth/token", strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	return p.client.Do(request)
}

func (p program) exchange(code string) *webtest.Response {
	return p.token(map[string]string{"grant_type": "authorization_code", "code": code, "redirect_uri": backThere, "code_verifier": verifier})
}

func (p program) renew(secret string) *webtest.Response {
	return p.token(map[string]string{"grant_type": "refresh_token", "refresh_token": secret})
}

func (p program) as(answer *webtest.Response) agent {
	p.t.Helper()

	return agent{p.t, p.client, member(p.t, answer.AssertOK(), "access_token")}
}

// connect is the whole way of a program that does what it should.
func (p program) connect(as tests.Person, scopes ...string) agent {
	p.t.Helper()

	return p.as(p.exchange(p.agreed(as, scopes...)))
}

func wrong(t *testing.T, answer *webtest.Response, code string) {
	t.Helper()
	if answer.Status < 400 || answer.Status >= 500 || !strings.Contains(answer.Body, `"error":"`+code+`"`) {
		t.Errorf("answers %d %s, not %s", answer.Status, answer.Body, code)
	}
}

func TestAProgramFindsHowToConnect(t *testing.T) {
	client := tests.New(t, map[string]string{"MD_MCP_URL": "https://bi.example.com", "MD_STUDIO_URL": "https://studio.example.com"})
	refusedThere := client.PostJSON("/mcp/v1", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "ping"}).AssertUnauthorized()
	contains(t, refusedThere.Header.Get("WWW-Authenticate"),
		`resource_metadata="https://bi.example.com/.well-known/oauth-protected-resource/mcp/v1"`)
	contains(t, refusedThere.Header.Get("WWW-Authenticate"), `scope="read write"`)
	contains(t, client.Get("/.well-known/oauth-protected-resource/mcp/v1").AssertOK().Body,
		`"resource":"https://bi.example.com/mcp/v1","authorization_servers":["https://bi.example.com"]`)
	server := client.Get("/.well-known/oauth-authorization-server").AssertOK().Body
	contains(t, server, `"issuer":"https://bi.example.com"`)
	contains(t, server, `"authorization_endpoint":"https://studio.example.com/connect"`)
	contains(t, server, `"code_challenge_methods_supported":["S256"]`)

	for _, address := range []string{
		"http://evil.example.com/", "javascript://x/%0aalert(1)", "data:text/html,x", "https://user:pass@example.com/", "https://example.com/#a", "/relative", "",
	} {
		wrong(t, client.PostJSON("/oauth/register", map[string]any{"client_name": "X", "redirect_uris": []string{address}}), "invalid_redirect_uri")
	}
	wrong(t, client.PostJSON("/oauth/register", map[string]any{"client_name": "X"}), "invalid_redirect_uri")
	register(t, client, "https://claude.ai/api/mcp/auth_callback", "cursor://anysphere.cursor-retrieval/oauth/callback", "http://[::1]/callback")
}

func TestAPersonConnectsAProgram(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	claude := register(t, client, "http://127.0.0.1:41234/callback") // it takes another port each time

	query := url.Values{}
	for name, value := range claude.wants(nil) {
		query.Set(name, value.(string))
	}
	page := client.WithToken(ana.Token).Get(authorization + "?" + query.Encode()).AssertOK().Body
	contains(t, page, `"program":"Claude","goesTo":"http://127.0.0.1:5000","connects":true`)
	contains(t, page, `{"name":"write","asked":true`)
	contains(t, page, `{"name":"delete","asked":false`)

	first := claude.exchange(claude.agreed(ana, "read", "write"))
	if first.Header.Get("Cache-Control") != "no-store" {
		t.Error("a proxy may keep the token")
	}
	contains(t, first.Body, `"expires_in":3600`)
	contains(t, first.Body, `"scope":"read write"`)
	agent := claude.as(first)
	contains(t, agent.ask("tools/list", nil), `"create_dashboard"`)
	lacks(t, agent.ask("tools/list", nil), `"share_dashboard"`)
	folder := agent.makes("collection", map[string]any{"name": "Reports"})

	// It says which scope is missing, for the program to ask the person.
	answer := client.WithToken(agent.secret).PostJSON("/mcp/v1", map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": "delete_collection", "arguments": map[string]any{"collectionUlid": folder, "confirm": true}},
	}).AssertForbidden()
	contains(t, answer.Header.Get("WWW-Authenticate"), `error="insufficient_scope", scope="delete"`)
	client.WithToken(ana.Token).Get("/api/v1/collections/" + folder).AssertOK()

	acted := lines(t, client, ana, "action=agent_acted")
	if len(acted) != 1 || acted[0].Subject.Name != "Claude" || acted[0].Details["tool"] != "create_collection" || acted[0].Channel != "mcp" {
		t.Errorf("the trail has %+v", acted)
	}

	// Each secret works once. Two windows of a program may send the same one, and nobody is thrown
	// out for that. Later on it is somebody else who has it, and the connection ends.
	renewed := claude.renew(member(t, first, "refresh_token")).AssertOK()
	agent.client.WithToken(agent.secret).PostJSON("/mcp/v1", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "ping"}).AssertUnauthorized()
	claude.as(renewed).ask("ping", nil)
	client.Travel(59 * time.Second)
	wrong(t, claude.renew(member(t, first, "refresh_token")), "invalid_grant")
	claude.as(renewed).ask("ping", nil)
	client.Travel(2 * time.Second)
	wrong(t, claude.renew(member(t, first, "refresh_token")), "invalid_grant")
	client.WithToken(member(t, renewed, "access_token")).PostJSON("/mcp/v1", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "ping"}).AssertUnauthorized()
	wrong(t, claude.renew(member(t, renewed, "refresh_token")), "invalid_grant")

	stored, err := db.Table("oauth_grants").Get[struct{ CodeHash, RenewalHash string }](client.Context())
	if err != nil || len(stored) != 1 || strings.Contains(first.Body+renewed.Body, stored[0].RenewalHash) {
		t.Errorf("%+v %v", stored, err)
	}
}

func TestACodeIsOnlyForTheProgramThatAskedForIt(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	claude, other := register(t, client, backThere), register(t, client, backThere)

	code := claude.agreed(ana, "read")
	fields := func(change func(map[string]string)) map[string]string {
		all := map[string]string{"grant_type": "authorization_code", "code": code, "redirect_uri": backThere, "code_verifier": verifier}
		change(all)

		return all
	}
	wrong(t, other.exchange(code), "invalid_grant")
	wrong(t, claude.token(fields(func(f map[string]string) { f["code_verifier"] = "somebody-else-has-another-secret-0000000000000" })), "invalid_grant")
	wrong(t, claude.token(fields(func(f map[string]string) { f["redirect_uri"] = "http://127.0.0.1:5001/callback" })), "invalid_grant")
	wrong(t, claude.token(fields(func(f map[string]string) { f["resource"] = "https://another.example.com/mcp" })), "invalid_target")
	wrong(t, claude.token(map[string]string{"grant_type": "password"}), "unsupported_grant_type")

	// Whoever uses it for the second time ends what the first one got.
	agent := claude.as(claude.exchange(code))
	agent.ask("ping", nil)
	wrong(t, claude.exchange(code), "invalid_grant")
	ping := map[string]any{"jsonrpc": "2.0", "id": 1, "method": "ping"}
	client.WithToken(agent.secret).PostJSON("/mcp/v1", ping).AssertUnauthorized()

	late := claude.agreed(ana, "read")
	client.Travel(5*time.Minute + time.Second)
	wrong(t, claude.exchange(late), "invalid_grant")

	hour := claude.connect(ana, "read")
	client.Travel(time.Hour + time.Second)
	client.WithToken(hour.secret).PostJSON("/mcp/v1", ping).AssertUnauthorized()

	as := client.WithToken(ana.Token)
	for reason, change := range map[string]map[string]any{
		"invalid_client":            {"client_id": "01hzzzzzzzzzzzzzzzzzzzzzzz"},
		"invalid_redirect_uri":      {"redirect_uri": "https://evil.example.com/callback"},
		"unsupported_response_type": {"response_type": "token"},
		"invalid_request":           {"code_challenge_method": "plain"},
		"invalid_target":            {"resource": "https://another.example.com/mcp"},
	} {
		change["agree"] = true
		answer := as.PostJSON(authorization, claude.wants(change)).AssertStatus(http.StatusUnprocessableEntity).Body
		contains(t, answer, `"reason":"`+reason+`"`)
		lacks(t, answer, "goTo")
	}
	denied := as.PostJSON(authorization, claude.wants(map[string]any{"agree": false})).AssertOK().Body
	contains(t, denied, "error=access_denied")
	lacks(t, denied, "code=")
}

func TestWhoMayConnectAProgram(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Viewer, &ana.Organization)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	eva := tests.Join(t, client, "eva@example.com", models.Owner, nil)
	claude := register(t, client, backThere)
	ping := map[string]any{"jsonrpc": "2.0", "id": 1, "method": "ping"}

	refused(t, client.WithToken(bia.Token).PostJSON(authorization, claude.wants(map[string]any{"agree": true})), http.StatusForbidden, "auth.forbidden")
	refused(t, client.WithToken(bia.Token).PutJSON("/api/v1/mcp/config", map[string]any{"everyone": true}), http.StatusForbidden, "auth.forbidden")
	contains(t, client.WithToken(ana.Token).PutJSON("/api/v1/mcp/config", map[string]any{"everyone": true}).AssertOK().Body, `"everyone":true`)
	agent := claude.connect(bia, "read", "write", "delete")
	other := claude.connect(leo, "read")
	agent.ask("ping", nil)
	agent.fails("auth.forbidden", "create_collection", map[string]any{"name": "No"}) // the scope is not the role

	// Each one sees the connections, and ends only their own.
	var id int64
	tokens := data[[]models.AgentTokenSummary](t, client.WithToken(bia.Token).Get(agentTokens).AssertOK())
	for _, one := range tokens {
		if one.Mine {
			id = one.ID
			if one.Scopes == nil || !slices.Equal(*one.Scopes, []string{"read", "write", "delete"}) || one.ExpiresAt != nil {
				t.Errorf("got %+v", one)
			}
		}
	}
	address := agentTokens + "/" + fmt.Sprint(id)
	refused(t, client.WithToken(leo.Token).Delete(address), http.StatusForbidden, "auth.forbidden")
	client.WithToken(eva.Token).Delete(address).AssertNotFound()
	client.WithToken(bia.Token).Delete(address).AssertNoContent()
	client.WithToken(agent.secret).PostJSON("/mcp/v1", ping).AssertUnauthorized()

	// Nobody but the administrators any more.
	client.WithToken(ana.Token).PutJSON("/api/v1/mcp/config", map[string]any{"everyone": false}).AssertOK()
	client.WithToken(other.secret).PostJSON("/mcp/v1", ping).AssertUnauthorized()
	claude.connect(ana, "read").ask("ping", nil)
}

func TestAGroupChoosesTheToolsOfItsPrograms(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Admin, &ana.Organization)
	owner := client.WithToken(ana.Token)
	agent := connected(t, client, bia, everything()...)
	group := func(name string, allowed any) string {
		t.Helper()

		return ulidOf(t, owner.PostJSON(groupsOf, map[string]any{"name": name, "userIds": []string{bia.User.ULID}, "agentTools": allowed}).AssertCreated().Body)
	}
	first := group("Readers", []string{"whoami", "list_dashboards"})
	contains(t, owner.Get(groupsOf).AssertOK().Body, `"agentTools":["whoami","list_dashboards"]`)
	owner.PostJSON(groupsOf, map[string]any{"name": "Wrong", "userIds": []string{}, "agentTools": []string{"no_tool"}}).AssertUnprocessable()

	// Administrators are above their groups.
	agent.must("list_widgets", nil)
	owner.PatchJSON("/api/v1/organizations/members/"+bia.User.ULID, map[string]any{"role": "editor"}).AssertOK()
	agent.must("list_dashboards", nil)
	contains(t, agent.fails("auth.forbidden", "list_widgets", nil), "not_for_group")
	lacks(t, agent.ask("tools/list", nil), `"list_widgets"`)

	// Together, groups allow what any of them does, and one that says nothing changes nothing.
	group("Silent", nil)
	agent.fails("auth.forbidden", "list_widgets", nil)
	group("Widgets", []string{"list_widgets"})
	agent.must("list_widgets", nil)

	// An empty list is a choice too.
	owner.PutJSON(groupsOf+"/"+first, map[string]any{"name": "Readers", "userIds": []string{bia.User.ULID}, "agentTools": []string{}}).AssertOK()
	agent.fails("auth.forbidden", "whoami", nil)
}

func TestAnAgentTellsPeopleAndKeepsTheirThings(t *testing.T) {
	w := tell(t, nil)
	agent := connected(t, w.client, w.ana, everything()...)
	card := w.widget
	board := strings.TrimPrefix(w.board, dashboards+"/")

	seen := agent.must("preview_alert", map[string]any{"widgetUlid": card})
	metric := seen["metrics"].([]any)[0].(string)
	alert := agent.must("create_alert", map[string]any{
		"widgetUlid": card, "metricPath": metric, "operator": "gt", "threshold": 0.5, "recipients": []string{"boss@example.com"},
	})["alert"].(map[string]any)["ulid"].(string)
	agent.must("update_alert", map[string]any{"widgetUlid": card, "alertUlid": alert, "enabled": false})
	contains(t, w.client.WithToken(w.ana.Token).Get("/api/v1/widgets/"+card+"/alerts").AssertOK().Body, `"threshold":0.5`)
	agent.fails("notification.no_destination", "create_alert", map[string]any{"widgetUlid": card, "metricPath": metric, "operator": "gt", "threshold": 1})
	agent.fails("validation.failed", "delete_alert", map[string]any{"widgetUlid": card, "alertUlid": alert})
	agent.must("delete_alert", map[string]any{"widgetUlid": card, "alertUlid": alert, "confirm": true})

	sent := agent.must("create_subscription", map[string]any{
		"dashboardUlid": board, "scheduleKind": "weekly", "weekday": 1, "hour": 8, "recipients": []string{"boss@example.com"}, "attachments": []string{"csv"},
	})["subscription"].(map[string]any)["ulid"].(string)
	agent.must("update_subscription", map[string]any{"dashboardUlid": board, "subscriptionUlid": sent, "hour": 9})
	contains(t, w.client.WithToken(w.ana.Token).Get(w.board+"/subscriptions").AssertOK().Body, `"hour":9`)
	agent.must("delete_subscription", map[string]any{"dashboardUlid": board, "subscriptionUlid": sent, "confirm": true})

	term := agent.must("create_term", map[string]any{"name": "Churn", "definition": "Who left."})["term"].(map[string]any)["ulid"].(string)
	agent.must("update_term", map[string]any{"termUlid": term, "definition": "Who left this month."})
	contains(t, w.client.WithToken(w.ana.Token).Get("/api/v1/glossary").AssertOK().Body, "Who left this month.")

	folder := agent.makes("collection", map[string]any{"name": "Reports"})
	agent.must("move_to_collection", map[string]any{"collectionUlid": folder, "dashboardUlid": board})
	contains(t, w.client.WithToken(w.ana.Token).Get(w.board).AssertOK().Body, folder)
	agent.fails("validation.failed", "move_to_collection", map[string]any{"collectionUlid": folder, "dashboardUlid": board, "widgetUlid": card})
	agent.must("move_to_collection", map[string]any{"collectionUlid": "", "dashboardUlid": board})
	inner := agent.makes("collection", map[string]any{"name": "Inner", "parentUlid": folder})
	if found := fmt.Sprint(agent.must("list_collections", nil)); !strings.Contains(found, "parentUlid:"+folder) {
		t.Errorf("nothing says that one is in the other: %s", found)
	}
	w.client.WithToken(w.ana.Token).PutJSON("/api/v1/collections/"+inner+"/access", map[string]any{"restricted": true, "userIds": []string{}}).AssertOK()
	agent.must("move_to_collection", map[string]any{"collectionUlid": "", "innerUlid": inner}) // it is still closed there
	agent.must("move_to_collection", map[string]any{"collectionUlid": inner, "dashboardUlid": board})
	agent.fails("access.opens", "move_to_collection", map[string]any{"collectionUlid": "", "dashboardUlid": board})
	agent.must("move_to_collection", map[string]any{"collectionUlid": "", "dashboardUlid": board, "confirmAccess": true})
	lacks(t, w.client.WithToken(w.ana.Token).Get(w.board).AssertOK().Body, folder)

	timeline := agent.makes("timeline", map[string]any{"name": "Campaigns"})
	event := agent.must("create_event", map[string]any{"timelineUlid": timeline, "title": "Black Friday", "at": "2026-11-27"})["event"].(map[string]any)["ulid"].(string)
	agent.must("update_event", map[string]any{"eventUlid": event, "title": "Black Week"})
	if said := agent.must("list_events", map[string]any{"timelineUlid": timeline}); len(said["events"].([]any)) != 1 {
		t.Errorf("got %v", said)
	}
	agent.must("delete_event", map[string]any{"eventUlid": event, "confirm": true})

	// Whoever only reads, and another organization, change nothing.
	leo := tests.Join(t, w.client, "leo@example.com", models.Admin, &w.ana.Organization)
	eva := tests.Join(t, w.client, "eva-elsewhere@example.com", models.Owner, nil)
	reads, stranger := connected(t, w.client, leo, everything()...), connected(t, w.client, eva, everything()...)
	w.client.WithToken(w.ana.Token).PatchJSON("/api/v1/organizations/members/"+leo.User.ULID, map[string]any{"role": "viewer"}).AssertOK()
	for tool, arguments := range map[string]map[string]any{
		"create_alert":        {"widgetUlid": card, "metricPath": metric, "operator": "gt", "threshold": 1, "recipients": []string{"x@example.com"}},
		"create_subscription": {"dashboardUlid": board, "scheduleKind": "daily", "hour": 8, "recipients": []string{"x@example.com"}},
		"update_term":         {"termUlid": term, "definition": "Wrong."},
		"move_to_collection":  {"collectionUlid": folder, "dashboardUlid": board},
		"update_collection":   {"collectionUlid": folder, "name": "Wrong"},
		"create_event":        {"timelineUlid": timeline, "title": "Wrong", "at": "2026-11-27"},
	} {
		reads.fails("auth.forbidden", tool, arguments)
		stranger.fails("resource.not_found", tool, arguments)
	}
}

func TestAnAgentKeepsGoalsAndWebhooks(t *testing.T) {
	w := tell(t, nil)
	owner := w.client.WithToken(w.ana.Token)
	agent := connected(t, w.client, w.ana, everything()...)

	goal := agent.makes("goal", map[string]any{"datasetUlid": w.dated(), "name": "Team goal", "metric": "revenue", "field": "day"})
	january := map[string]any{"goalUlid": goal, "values": []any{map[string]any{"unit": "month", "startsOn": "2027-01-01", "value": 310}}}
	agent.must("set_goal_values", january)
	agent.must("update_goal", map[string]any{"goalUlid": goal, "name": "Of everybody"})
	kept, _ := json.Marshal(agent.must("get_goal", map[string]any{"goalUlid": goal}))
	contains(t, string(kept), "Of everybody")
	contains(t, string(kept), "310")
	contains(t, owner.Get(goals+"/"+goal).AssertOK().Body, `"value":310`)

	made := agent.ask("tools/call", map[string]any{"name": "create_webhook", "arguments": map[string]any{
		"name": "Stock", "url": w.hook.url, "events": []string{"dashboard.published"},
	}})
	contains(t, made, "dashboard.published")
	lacks(t, made, "mdwh_") // the secret is not for a model
	webhook := agent.must("list_webhooks", nil)["webhooks"].([]any)[0].(map[string]any)["ulid"].(string)
	agent.must("test_webhook", map[string]any{"webhookUlid": webhook})
	agent.must("update_webhook", map[string]any{"webhookUlid": webhook, "enabled": false})
	contains(t, owner.Get(hooks+"/"+webhook).AssertOK().Body, `"enabled":false`)

	// An editor has no webhooks, whoever only reads changes no goal, and another organization has neither.
	leo := tests.Join(t, w.client, "leo@example.com", models.Admin, &w.ana.Organization)
	bia := tests.Join(t, w.client, "bia@example.com", models.Owner, nil)
	now, stranger := connected(t, w.client, leo, everything()...), connected(t, w.client, bia, everything()...)
	becomes := func(role string) {
		owner.PatchJSON("/api/v1/organizations/members/"+leo.User.ULID, map[string]any{"role": role}).AssertOK()
	}
	becomes("editor")
	for tool, arguments := range map[string]map[string]any{
		"create_webhook": {"name": "Mine", "url": w.hook.url, "events": []string{"dashboard.published"}},
		"update_webhook": {"webhookUlid": webhook, "enabled": true}, "test_webhook": {"webhookUlid": webhook},
		"delete_webhook": {"webhookUlid": webhook, "confirm": true},
	} {
		now.fails("auth.forbidden", tool, arguments)
		if tool != "create_webhook" {
			stranger.fails("resource.not_found", tool, arguments)
		}
	}
	now.fails("auth.forbidden", "list_webhooks", nil)
	becomes("viewer")
	for tool, arguments := range map[string]map[string]any{
		"update_goal": {"goalUlid": goal, "name": "Mine"}, "set_goal_values": january, "delete_goal": {"goalUlid": goal, "confirm": true},
	} {
		now.fails("auth.forbidden", tool, arguments)
		stranger.fails("resource.not_found", tool, arguments)
	}
	stranger.fails("resource.not_found", "get_goal", map[string]any{"goalUlid": goal})

	agent.must("delete_goal", map[string]any{"goalUlid": goal, "confirm": true})
	agent.must("delete_webhook", map[string]any{"webhookUlid": webhook, "confirm": true})
	owner.Get(goals + "/" + goal).AssertStatus(http.StatusNotFound)
	owner.Get(hooks + "/" + webhook).AssertStatus(http.StatusNotFound)
}

// Nothing that changes something is only for reading, in what the person agrees to.
func TestEveryToolHasTheScopeOfWhatItDoes(t *testing.T) {
	// They are for editors, and change nothing.
	looks := []string{"run_sql", "test_data_source", "list_versions", "list_dashboard_versions", "list_notification_channels", "list_webhooks", "preview_alert",
		"list_recipient_groups", "preview_subscription_summary",
		"list_templates", "get_template", "read_content_files", "plan_content_files",
		"list_lake_tables", "get_lake_table", "inspect_lake_source", "query_lake", "get_lake_plan",
		"list_post_profiles", "list_posts", "get_post", "list_post_snippets", "list_post_choices",
		"check_ad_account", "list_ads", "list_ad_creatives", "list_ad_changes",
		"list_transforms", "get_transform", "inspect_transform", "get_transform_plan"}
	for i := range tools.All {
		tool := &tools.All[i]
		reads := tool.Scope() == tools.ToRead
		if verb, _, _ := strings.Cut(tool.Name, "_"); reads && slices.Contains([]string{"create", "duplicate", "update", "delete", "restore", "move", "publish", "share", "revoke"}, verb) {
			t.Errorf("%s is for reading", tool.Name)
		}
		if reads && tool.Minimum != models.Viewer && !slices.Contains(looks, tool.Name) {
			t.Errorf("%s is not for whoever only reads: say what it changes, or that it changes nothing", tool.Name)
		}
	}
}

func TestAChartIsShownInsideTheProgram(t *testing.T) {
	settings, _ := printer(t)
	w := tell(t, settings)
	agent := connected(t, w.client, w.ana)

	listed := agent.ask("tools/list", nil)
	if times := strings.Count(listed, `"_meta":{"ui":{"resourceUri":"ui://mad-dash/chart"}}`); times != 2 {
		t.Errorf("%d tools have the page of the chart", times)
	}
	page := agent.ask("resources/read", map[string]any{"uri": tools.ChartURI})
	contains(t, page, `"mimeType":"text/html;profile=mcp-app"`)
	lacks(t, page, "http") // it asks nobody for anything

	var answer struct {
		Result struct {
			Content []struct{ Type, MimeType, Data, Text string }
		}
	}
	draw := func(ulid string) int {
		t.Helper()
		answer.Result.Content = nil
		body := agent.ask("tools/call", map[string]any{"name": "render_widget", "arguments": map[string]any{"widgetUlid": ulid}})
		if err := json.Unmarshal([]byte(body), &answer, json.MatchCaseInsensitiveNames(true)); err != nil {
			t.Fatal(err)
		}
		contains(t, answer.Result.Content[0].Text, "truncated")

		return len(answer.Result.Content)
	}
	if draw(w.widget) != 2 {
		t.Fatal("no picture came")
	}
	picture := answer.Result.Content[1]
	drawn, err := base64.StdEncoding.DecodeString(picture.Data)
	if err != nil || picture.Type != "image" || picture.MimeType != "image/png" || !strings.HasPrefix(string(drawn), "\x89PNG") {
		t.Errorf("a %s of %d bytes as %s: %v", picture.Type, len(drawn), picture.MimeType, err)
	}
	table := w.make(map[string]any{"name": "Table", "kind": "model", "datasetUlid": w.dataset.ULID, "spec": bars("table")})
	if draw(table) != 1 {
		t.Error("a table came as a picture")
	}
}
