package feature_test

import (
	"encoding/json/v2"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/models"
	"app/tests"
	"app/tools"
)

const agentTokens = "/api/v1/mcp/tokens"

// agent is a program with a token of a person.
type agent struct {
	t      *testing.T
	client *laraveltest.Client
	secret string
}

// connected creates a token. Without tools it has the ones of who does not choose.
func connected(t *testing.T, client *laraveltest.Client, as tests.Person, allowed ...string) agent {
	t.Helper()
	body := map[string]any{"name": "Claude"}
	if allowed != nil {
		body["allowedTools"] = allowed
	}
	var made struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	// Only an administrator makes one, and what it may do depends on the role of now.
	belongs := func() *db.Query {
		return db.Table("organization_user").WhereEq("user_id", as.User.ID).WhereEq("organization_id", as.Organization.ID)
	}
	role, err := belongs().Value[models.Role](client.Context(), "role")
	if err != nil {
		t.Fatal(err)
	}
	becomes := func(role models.Role) {
		t.Helper()
		if _, err := belongs().Update(client.Context(), db.Values{"role": role}); err != nil {
			t.Fatal(err)
		}
	}
	if role == models.Editor || role == models.Viewer {
		becomes(models.Admin)
		defer becomes(role)
	}
	answer := client.WithToken(as.Token).PostJSON(agentTokens, body).AssertStatus(http.StatusCreated).Body
	if err := json.Unmarshal([]byte(answer), &made); err != nil {
		t.Fatal(err)
	}

	return agent{t, client, made.Data.Token}
}

func everything() []string {
	names := make([]string, len(tools.All))
	for i, tool := range tools.All {
		names[i] = tool.Name
	}

	return names
}

// ask sends one message of the protocol, as a script without a library would.
func (a agent) ask(method string, params map[string]any) string {
	a.t.Helper()

	return a.client.WithToken(a.secret).PostJSON("/mcp/v1", map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": method, "params": params,
	}).AssertOK().Body
}

// use calls a tool and returns what it said, and the code of the error.
func (a agent) use(tool string, arguments map[string]any) (said map[string]any, code string) {
	a.t.Helper()
	var answer struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			Failed bool `json:"isError"`
		} `json:"result"`
	}
	body := a.ask("tools/call", map[string]any{"name": tool, "arguments": arguments})
	if err := json.Unmarshal([]byte(body), &answer); err != nil || len(answer.Result.Content) != 1 {
		a.t.Fatalf("%s: %v in %s", tool, err, body)
	}
	if err := json.Unmarshal([]byte(answer.Result.Content[0].Text), &said); err != nil {
		a.t.Fatal(err)
	}
	if failure, ok := said["error"].(map[string]any); ok {
		code = failure["code"].(string)
	}
	if answer.Result.Failed != (code != "") {
		a.t.Errorf("%s: failed is %t with the code %q", tool, answer.Result.Failed, code)
	}

	return said, code
}

// makes calls a tool that creates something, and returns its ULID.
func (a agent) makes(what string, arguments map[string]any) string {
	a.t.Helper()

	return a.must("create_"+what, arguments)[what].(map[string]any)["ulid"].(string)
}

func (a agent) must(tool string, arguments map[string]any) map[string]any {
	a.t.Helper()
	said, code := a.use(tool, arguments)
	if code != "" {
		a.t.Fatalf("%s: %v", tool, said)
	}

	return said
}

func (a agent) fails(want, tool string, arguments map[string]any) string {
	a.t.Helper()
	said, code := a.use(tool, arguments)
	if code != want {
		a.t.Errorf("%s answered %v, not %s", tool, said, want)
	}
	text, _ := json.Marshal(said)

	return string(text)
}

func TestAnAgentBuildsAndSharesADashboard(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	source := connect(t, client, ana, nil)
	claude := connected(t, client, ana, everything()...)

	schema, _ := json.Marshal(claude.must("get_data_source_schema", map[string]any{"dataSourceUlid": source.ULID}))
	contains(t, string(schema), `"orders"`)
	rows, _ := json.Marshal(claude.must("run_sql", map[string]any{
		"dataSourceUlid": source.ULID, "sql": "SELECT region FROM orders WHERE region = :region LIMIT 1", "params": map[string]any{"region": "north"},
	}))
	contains(t, string(rows), `"north"`)

	dataset := claude.makes("dataset", map[string]any{"name": "Sales", "dataSourceUlid": source.ULID, "definition": sales()})
	card := claude.makes("widget", map[string]any{
		"name": "Revenue", "kind": "model", "datasetUlid": dataset, "spec": bars("bar"),
	})
	claude.must("render_widget", map[string]any{"widgetUlid": card})
	board := claude.makes("dashboard", map[string]any{"name": "Sales"})
	claude.must("update_dashboard", map[string]any{"dashboardUlid": board, "addWidgetUlid": card})
	// Again is not twice.
	claude.must("update_dashboard", map[string]any{"dashboardUlid": board, "addWidgetUlid": card})
	client.AssertDatabaseCount("dashboard_versions", 0)

	claude.must("get_dashboard", map[string]any{"dashboardUlid": board})
	client.AssertDatabaseCount("usage_events", 0) // nobody looked at it yet

	shared := claude.must("share_dashboard", map[string]any{"dashboardUlid": board})
	link, _ := shared["link"].(map[string]any)["url"].(string)
	_, key, _ := strings.Cut(link, "/p/")
	public := client.Get("/api/public/v1/dashboards/" + key).AssertOK().Body
	if strings.Count(public, card) != 2 { // in the layout and in the list
		t.Error(public)
	}
	claude.must("revoke_public_link", map[string]any{"dashboardUlid": board})
	client.Get("/api/public/v1/dashboards/" + key).AssertStatus(http.StatusNotFound)

	// What it deletes goes to the trash, and only when it was asked.
	contains(t, claude.fails("validation.failed", "delete_dashboard", map[string]any{"dashboardUlid": board, "confirm": false}), "confirm")
	claude.must("delete_dashboard", map[string]any{"dashboardUlid": board, "confirm": true})
	client.WithToken(ana.Token).PostJSON("/api/v1/trash/dashboard/"+board+"/restore", nil).AssertOK()
}

func TestAnAgentIsWhoMadeItsToken(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Admin, &ana.Organization)
	zoe := tests.Join(t, client, "zoe@example.com", models.Owner, nil)
	source := connect(t, client, ana, nil)
	of, theirs := connected(t, client, bia, everything()...), connected(t, client, zoe, everything()...)

	theirs.fails("resource.not_found", "get_data_source_schema", map[string]any{"dataSourceUlid": source.ULID})
	theirs.fails("resource.not_found", "run_sql", map[string]any{"dataSourceUlid": source.ULID, "sql": "SELECT 1"})
	contains(t, theirs.ask("tools/call", map[string]any{"name": "list_data_sources", "arguments": map[string]any{}}), `\"dataSources\":[]`)

	// The role is the one of now, for each tool.
	for _, role := range []models.Role{models.Viewer, models.Editor, models.Admin} {
		if err := model.Update(client.Context(), &bia.Membership, db.Values{"role": role}); err != nil {
			t.Fatal(err)
		}
		listed := of.ask("tools/list", map[string]any{})
		for _, tool := range tools.All {
			may := role.Includes(tool.Minimum)
			if strings.Contains(listed, `"name":"`+tool.Name+`"`) != may {
				t.Errorf("%s in the list of a %s", tool.Name, role)
			}
			if !may {
				contains(t, of.fails("auth.forbidden", tool.Name, map[string]any{}), `"requiredRole":"`+string(tool.Minimum)+`"`)
			}
		}
	}

	for name, leave := range map[string]func() error{
		"left": func() error { return model.Delete(client.Context(), &bia.Membership) },
		"deactivated": func() error {
			return model.Update(client.Context(), &zoe.User, db.Values{"deactivated_at": client.Now()})
		},
	} {
		who := map[string]agent{"left": of, "deactivated": theirs}[name]
		if err := leave(); err != nil {
			t.Fatal(err)
		}
		refused(t, client.WithToken(who.secret).PostJSON("/mcp/v1", map[string]any{}), http.StatusUnauthorized, "auth.unauthenticated")
	}
}

func TestATokenOfAnAgentOpensOnlyItsOwnDoor(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	claude := connected(t, client, ana)

	refused(t, client.WithToken(claude.secret).Get("/api/v1/dashboards"), http.StatusUnauthorized, "auth.unauthenticated")
	refused(t, client.WithToken(ana.Token).PostJSON("/mcp/v1", map[string]any{}), http.StatusUnauthorized, "auth.unauthenticated")

	// Nothing that takes something away comes by itself.
	contains(t, claude.fails("auth.forbidden", "delete_widget", map[string]any{"widgetUlid": "x", "confirm": true}), "tool_not_allowed")
	if strings.Contains(claude.ask("tools/list", map[string]any{}), "delete_widget") {
		t.Error("a tool that the token does not allow is in the list")
	}

	url := agentTokens + "/1"
	refused(t, client.WithToken(eva.Token).PostJSON(agentTokens, map[string]any{"name": "Mine"}), http.StatusForbidden, "auth.forbidden")
	refused(t, client.WithToken(eva.Token).Get(url+"/logs"), http.StatusNotFound, "resource.not_found")
	contains(t, client.WithToken(ana.Token).Get(url+"/logs").AssertOK().Body, `"tool":"delete_widget"`)

	client.WithToken(ana.Token).PatchJSON(url, map[string]any{"allowedTools": []string{}}).AssertOK()
	contains(t, claude.fails("auth.forbidden", "whoami", map[string]any{}), "tool_not_allowed")
	client.WithToken(ana.Token).PatchJSON(url, map[string]any{"allowedTools": nil}).AssertOK()
	claude.must("whoami", map[string]any{})

	client.WithToken(ana.Token).Delete(url).AssertStatus(http.StatusNoContent)
	refused(t, client.WithToken(claude.secret).PostJSON("/mcp/v1", map[string]any{}), http.StatusUnauthorized, "auth.unauthenticated")
	refused(t, client.WithToken(ana.Token).PatchJSON(url, map[string]any{"name": "Back"}), http.StatusNotFound, "resource.not_found")
	client.WithToken(ana.Token).Get(url + "/logs").AssertOK()

	client.WithToken(ana.Token).PostJSON(agentTokens, map[string]any{"name": "Short", "ttlDays": 1}).AssertStatus(http.StatusCreated)
	short := connected(t, client, ana)
	client.WithToken(ana.Token).PostJSON(agentTokens, map[string]any{"name": "Wrong", "allowedTools": []string{"drop_everything"}}).
		AssertStatus(http.StatusUnprocessableEntity)
	if _, err := db.Table("mcp_access_tokens").WhereEq("id", 3).Update(client.Context(), db.Values{"expires_at": client.Now().Add(-time.Second)}); err != nil {
		t.Fatal(err)
	}
	refused(t, client.WithToken(short.secret).PostJSON("/mcp/v1", map[string]any{}), http.StatusUnauthorized, "auth.unauthenticated")
}

func TestTheLogOfAnAgentHasNoSecretsNorDocuments(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	claude := connected(t, client, ana)

	// It takes neither of the two, and says so.
	contains(t, claude.fails("validation.failed", "create_dashboard", map[string]any{
		"name": "Sales", "apiKey": "hush-hush", "layout": map[string]any{"items": []any{"a-document"}},
	}), "It takes: name, description, form.")
	log := client.WithToken(ana.Token).Get(agentTokens + "/1/logs").AssertOK().Body
	contains(t, log, `[redacted]`)
	contains(t, log, `bytes]`)
	for _, secret := range []string{"hush-hush", "a-document"} {
		if strings.Contains(log, secret) {
			t.Error(log)
		}
	}
	client.AssertDatabaseCount("dashboards", 0)
}

func TestAgentsThatAddCardsAtTheSameTimeLoseNone(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	_, dataset := modeled(t, client, ana, connect(t, client, ana, nil), sales())
	claude := connected(t, client, ana)
	board := claude.makes("dashboard", map[string]any{"name": "Sales"})
	var cards []string
	for range 4 {
		cards = append(cards, drawn(t, client, ana, dataset))
	}
	var all sync.WaitGroup
	for _, card := range cards {
		all.Go(func() { claude.must("update_dashboard", map[string]any{"dashboardUlid": board, "addWidgetUlid": card}) })
	}
	all.Wait()
	layout, _ := json.Marshal(claude.must("get_dashboard", map[string]any{"dashboardUlid": board}))
	for _, card := range cards {
		contains(t, string(layout), card)
	}
}

// The library that others use, with the protocol of today and the one before.
func TestClientsOfMCPConnect(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	claude := connected(t, client, ana)
	for _, version := range []string{"2026-07-28", "2025-11-25", "2025-06-18", "2025-03-26"} {
		session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(t.Context(), &mcp.StreamableClientTransport{
			Endpoint: "http://localhost/mcp/v1", HTTPClient: &http.Client{Transport: claude}, MaxRetries: -1,
		}, &mcp.ClientSessionOptions{ProtocolVersion: version})
		if err != nil {
			t.Fatalf("%s: %v", version, err)
		}
		listed, err := session.ListTools(t.Context(), nil)
		if err != nil || len(listed.Tools) != len(tools.Defaults()) {
			t.Errorf("%s: %v, %v", version, listed, err)
		}
		used, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "whoami"})
		if err != nil || used.IsError || !strings.Contains(used.Content[0].(*mcp.TextContent).Text, "ana@example.com") {
			t.Errorf("%s: %v, %v", version, used, err)
		}
		if _, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "drop_everything"}); err == nil {
			t.Error("a tool that does not exist answered")
		}
		resources, err := session.ListResources(t.Context(), nil)
		if err != nil || len(resources.Resources) != len(tools.References)+1 { // and the page that draws a card
			t.Fatalf("%s: %v, %v", version, resources, err)
		}
		for _, resource := range resources.Resources {
			read, err := session.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: resource.URI})
			start := map[bool]string{true: "<!doctype html>", false: "# "}[strings.HasPrefix(resource.URI, "ui://")]
			if err != nil || len(read.Contents) != 1 || !strings.Contains("\n"+read.Contents[0].Text, "\n"+start) {
				t.Errorf("%s: %v, %v", resource.URI, read, err)
			}
		}
		prompt, err := session.GetPrompt(t.Context(), &mcp.GetPromptParams{Name: "build_dashboard", Arguments: map[string]string{"brief": "How are sales?"}})
		if err != nil || !strings.Contains(prompt.Messages[0].Content.(*mcp.TextContent).Text, "How are sales?") {
			t.Errorf("%s: %v, %v", version, prompt, err)
		}
		if err := session.Close(); err != nil {
			t.Error(err)
		}
	}
}

// RoundTrip lets the library speak to the application of the test.
func (a agent) RoundTrip(r *http.Request) (*http.Response, error) {
	answer := a.client.WithToken(a.secret).Do(r.Clone(r.Context()))

	return &http.Response{
		StatusCode: answer.Status, Header: answer.Header, Body: io.NopCloser(strings.NewReader(answer.Body)), Request: r,
	}, nil
}
