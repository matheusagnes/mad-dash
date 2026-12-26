package feature_test

import (
	"encoding/json/v2"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/models"
	"app/rowaccess"
	"app/tests"
)

const queries = "/api/v1/query-runs"

// found gives the ids of the runs in a list.
func found(t *testing.T, client *laraveltest.Client, as tests.Person, filter string) []int64 {
	t.Helper()
	body := client.WithToken(as.Token).Get(queries + filter).AssertOK().Body
	if strings.Contains(body, "SELECT") || strings.Contains(body, "no such column") {
		t.Errorf("a list says what ran: %s", body)
	}
	var list struct {
		Data []struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &list); err != nil {
		t.Fatal(err)
	}
	ids := []int64{}
	for _, run := range list.Data {
		ids = append(ids, run.ID)
	}

	return ids
}

func ran(t *testing.T, client *laraveltest.Client, as tests.Person, run models.QueryRun) string {
	t.Helper()
	run.OrganizationID, run.UserID, run.Source = as.Organization.ID, &as.User.ID, "render"
	if run.Status == "" {
		run.Status = "ok"
	}
	if err := model.Create(client.Context(), &run); err != nil {
		t.Fatal(err)
	}

	return queries + "/" + strconv.FormatInt(run.ID, 10)
}

func TestTheHistoryShowsSQLOnlyToWhoWritesIt(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	stranger := tests.Join(t, client, "stranger@example.com", models.Owner, nil)
	source := connect(t, client, ana, nil)
	run := models.QueryRun{DataSourceID: source.ID, SQL: "SELECT salary FROM people", RowCount: new(3), ExecMS: new(int64(5))}
	ofEva, ofLeo := ran(t, client, eva, run), ran(t, client, leo, run)

	for _, url := range []string{ofEva, ofLeo} {
		contains(t, client.WithToken(ana.Token).Get(url).AssertOK().Body, `"statement":"SELECT salary FROM people"`)
		refused(t, client.WithToken(stranger.Token).Get(url), http.StatusNotFound, "resource.not_found")
	}
	contains(t, client.WithToken(eva.Token).Get(ofEva).AssertOK().Body, `"statement":"SELECT salary FROM people"`)
	refused(t, client.WithToken(eva.Token).Get(ofLeo), http.StatusNotFound, "resource.not_found")
	// Leo opened a widget. The SQL in it is of who made it, and searching would find it.
	contains(t, client.WithToken(leo.Token).Get(ofLeo).AssertOK().Body, `"statement":null`)
	for person, want := range map[*tests.Person]int{&ana: 2, &eva: 1, &leo: 0, &stranger: 0} {
		if got := found(t, client, *person, "?search=salary"); len(got) != want {
			t.Errorf("%s finds %v", person.User.Email, got)
		}
	}
	if got := found(t, client, leo, "?search=shop"); len(got) != 1 {
		t.Errorf("by the name of the source: %v", got)
	}

	// Without the source there is no history of it either.
	client.WithToken(ana.Token).PutJSON("/api/v1/datasources/"+source.ULID+"/access", map[string]any{"restricted": true}).AssertOK()
	refused(t, client.WithToken(eva.Token).Get(ofEva), http.StatusNotFound, "resource.not_found")
	refused(t, client.WithToken(eva.Token).Get(queries+"?dataSource="+source.ULID), http.StatusNotFound, "resource.not_found")
	if got := found(t, client, eva, ""); len(got) != 0 {
		t.Errorf("Eva still sees %v", got)
	}
}

func TestTheHistoryOfProtectedRowsOnlySaysThatItHappened(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	source := connect(t, client, ana, nil)
	fingerprint, err := rowaccess.Fingerprint(&source)
	if err != nil {
		t.Fatal(err)
	}
	run := models.QueryRun{DataSourceID: source.ID, SQL: "SELECT salary FROM people", RowCount: new(3), SourceFingerprint: &fingerprint}
	url := ran(t, client, eva, run)
	change(t, client, "data_sources", source.ULID, db.Values{"row_security_enabled": true, "row_security_connection_hash": fingerprint})

	body := client.WithToken(eva.Token).Get(url).AssertOK().Body
	for _, want := range []string{`"detailsRestricted":true`, `"statement":null`, `"rowCount":null`, `"bindingsCount":null`} {
		contains(t, body, want)
	}
	if got := found(t, client, eva, "?search=salary"); len(got) != 0 {
		t.Errorf("searching tells what ran: %v", got)
	}
	contains(t, client.WithToken(ana.Token).Get(url).AssertOK().Body, `"statement":"SELECT salary`)

	// Reviewed and open to all: the same connection may be read whole again.
	change(t, client, "data_sources", source.ULID, db.Values{"row_security_enabled": false})
	change(t, client, "organizations", ana.Organization.ULID, db.Values{"row_security_enforced": true})
	contains(t, client.WithToken(eva.Token).Get(url).AssertOK().Body, `"statement":"SELECT salary`)
	change(t, client, "data_sources", source.ULID, db.Values{"username": "somebody else"})
	contains(t, client.WithToken(eva.Token).Get(url).AssertOK().Body, `"statement":null`)
}

func TestTheHistorySaysWhyAQueryFailed(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	source := connect(t, client, ana, nil)
	client.WithToken(eva.Token).PostJSON("/api/v1/datasources/"+source.ULID+"/query", map[string]any{"sql": "SELECT profit FROM orders"}).
		AssertStatus(http.StatusUnprocessableEntity)

	runs := found(t, client, eva, "?status=error&sort=slowest")
	if len(runs) != 1 {
		t.Fatalf("the failure is not among the slowest: %v", runs)
	}
	url := queries + "/" + strconv.FormatInt(runs[0], 10)
	body := client.WithToken(eva.Token).Get(url).AssertOK().Body
	contains(t, body, `"errorCode":"query.failed","errorHint":"unknown_column"`)
	contains(t, body, `"error":null`)
	contains(t, client.WithToken(ana.Token).Get(url).AssertOK().Body, "no such column")
}

func TestOldRecordsAreForgotten(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	now := date.Now(client.Context())
	client.WithToken(ana.Token).PostJSON(agentTokens, map[string]any{"name": "Agent"}).AssertStatus(http.StatusCreated)
	token, err := db.Table("mcp_access_tokens").Pluck[int64](client.Context(), "id")
	if err != nil || len(token) != 1 {
		t.Fatal(token, err)
	}
	for _, age := range []int{1, 89, 91, 400} {
		at := now.AddDate(0, 0, -age)
		ran(t, client, ana, models.QueryRun{SQL: "SELECT 1", CreatedAt: at})
		if err := model.Create(client.Context(), &models.UsageEvent{
			OrganizationID: ana.Organization.ID, Channel: models.StudioChannel, Kind: "dashboard_view",
			SubjectType: models.DashboardKind, SubjectID: 1, OccurredAt: at,
		}); err != nil {
			t.Fatal(err)
		}
		insert(t, client, "mcp_access_logs", db.Values{
			"organization_id": ana.Organization.ID, "token_id": token[0], "tool": "list_dashboards", "created_at": at,
		})
		insert(t, client, "dashboard_cache_stats", db.Values{
			"organization_id": ana.Organization.ID, "dashboard_id": 1, "day": at.Format(time.DateOnly), "hits": 1, "misses": 0, "render_ms": 0,
		})
	}
	client.Command("mad-dash:prune-agent-calls --dry-run").AssertSuccessful()
	left(t, client, "mcp_access_logs", 4)
	client.Command("mad-dash:prune-agent-calls").AssertSuccessful()
	left(t, client, "mcp_access_logs", 2)
	client.Command("mad-dash:prune-usage --dry-run").AssertSuccessful()
	left(t, client, "usage_events", 4)
	client.Command("mad-dash:prune-usage").AssertSuccessful()
	client.Command("mad-dash:prune-query-runs --days=30").AssertSuccessful()
	left(t, client, "usage_events", 2)
	left(t, client, "dashboard_cache_stats", 2)
	left(t, client, "query_runs", 1)
	client.Command("mad-dash:prune-usage --days=-1").AssertFailed() // what is still to come
	left(t, client, "usage_events", 2)
}
