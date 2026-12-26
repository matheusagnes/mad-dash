package feature_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/tests"
	"app/tokens"
)

const (
	monitored = "/api/v1/operations/organizations"
	diagnosed = "/api/v1/organizations/current/operational-diagnostics?state=all&category="
)

func TestMonitoringTakesPermissionAndShowsOnlyTotals(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	both := models.Membership{OrganizationID: bia.Organization.ID, UserID: leo.User.ID, Role: models.Viewer}
	if err := model.Create(client.Context(), &both); err != nil {
		t.Fatal(err)
	}
	connect(t, client, ana, func(s *models.DataSource) { s.Name, s.Status = "Payroll", "error" })
	allow := func(as tests.Person, enabled bool) string {
		return client.WithToken(as.Token).PutJSON("/api/v1/organizations/members/"+leo.User.ULID+"/operational-monitoring",
			map[string]any{"enabled": enabled}).Body
	}

	// Being a member is not enough, not even the owner.
	for _, person := range []tests.Person{ana, leo} {
		contains(t, client.WithToken(person.Token).Get(monitored).AssertOK().Body, `"data":[]`)
		refused(t, client.WithToken(person.Token).Get(diagnosed+"connections"), http.StatusNotFound, "resource.not_found")
	}
	contains(t, allow(leo, true), "auth.forbidden")
	contains(t, allow(ana, true), `"operationalMonitoring":true`)
	contains(t, allow(bia, true), `"operationalMonitoring":true`)

	body := client.WithToken(leo.Token).Get(monitored).AssertOK().Body
	contains(t, body, `"total":2`)
	contains(t, body, `"connections":{"total":1,"failed":1,"unverified":0}`)
	contains(t, body, `"status":"attention","issues":1`)
	if strings.Contains(body, "Payroll") {
		t.Errorf("the totals name a source: %s", body)
	}

	// Who came in through the provider of one organization works only in that one.
	narrow, err := tokens.Issue(client.Context(), &leo.User, tokens.Session{Method: models.BySAML, OnlyIn: &bia.Organization.ID})
	if err != nil {
		t.Fatal(err)
	}
	body = client.WithToken(narrow).Get(monitored).AssertOK().Body
	contains(t, body, `"total":1`)
	contains(t, body, bia.Organization.ULID)

	contains(t, allow(ana, false), `"operationalMonitoring":false`)
	contains(t, client.WithToken(leo.Token).Get(monitored).AssertOK().Body, `"total":1`)
	if err := model.Update(client.Context(), &leo.User, db.Values{"deactivated_at": date.Now(client.Context())}); err != nil {
		t.Fatal(err)
	}
	refused(t, client.WithToken(leo.Token).Get(monitored), http.StatusUnauthorized, "auth.unauthenticated")
}

func TestDiagnosticsNameOnlyWhatTheMemberSees(t *testing.T) {
	w := tell(t, nil)
	client, now := w.client, date.Now(w.client.Context())
	for _, person := range []tests.Person{w.ana, w.eva} {
		if err := model.Update(client.Context(), &person.Membership, db.Values{"operational_monitoring": true}); err != nil {
			t.Fatal(err)
		}
	}
	collection := filed(t, client, w.ana, "Finance")
	_, dataset := modeled(t, client, w.ana, w.source, sales())
	widget := drawn(t, client, w.ana, dataset)
	client.WithToken(w.ana.Token).PatchJSON(widgets+"/"+widget, map[string]any{"collectionUlid": collection}).AssertOK()
	var stored models.Widget
	stored, err := model.Query[models.Widget]().WhereEq("ulid", widget).First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	alert := models.WidgetAlert{
		OrganizationID: w.ana.Organization.ID, WidgetID: stored.ID, MetricPath: "revenue", Aggregation: "last", Operator: "gt",
		Enabled: true, RunAsUserID: &w.ana.User.ID, ExecutionBound: true, CooldownMinutes: 60,
	}
	if err := model.Create(client.Context(), &alert); err != nil {
		t.Fatal(err)
	}
	was := func(outcome string, minutes int) {
		t.Helper()
		change(t, client, "widget_alerts", alert.ULID, db.Values{
			"last_evaluation": `{"runId":"x","scopeHash":null,"status":"` + outcome + `","startedAt":"` + now.UTC().Add(-time.Duration(minutes)*time.Minute).Format(time.RFC3339) + `","finishedAt":null}`,
		})
	}
	shown := func(as tests.Person) string {
		return client.WithToken(as.Token).Get(diagnosed + "alerts").AssertOK().Body
	}
	for outcome, codes := range map[string][2]string{
		"started": {"delivery_running", "delivery_stalled"},
		"quiet":   {"delivery_quiet", "alert_overdue"}, // nobody looked at it since
		"failed":  {"delivery_failed", "delivery_failed"},
	} {
		was(outcome, 1)
		contains(t, shown(w.eva), `"code":"`+codes[0]+`"`)
		was(outcome, 45)
		contains(t, shown(w.eva), `"code":"`+codes[1]+`"`)
	}

	was("failed", 1)
	restrict(t, client, w.ana, collection, "view")
	contains(t, shown(w.eva), `"data":[]`)
	contains(t, shown(w.ana), `"code":"delivery_failed"`)

	// How it went says something of the rows, so with rules it is only for whoever saved it.
	restrict(t, client, w.ana, collection, "view", w.eva)
	change(t, client, "organizations", w.ana.Organization.ULID, db.Values{"row_security_enforced": true})
	contains(t, shown(w.eva), `"code":"delivery_unverified","checkedAt":null`)
}

func TestTheHealthOfTheLakeIsPartOfIt(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	for _, person := range []tests.Person{ana, eva} {
		if err := model.Update(client.Context(), &person.Membership, db.Values{"operational_monitoring": true}); err != nil {
			t.Fatal(err)
		}
	}
	source := connect(t, client, ana, func(s *models.DataSource) { s.Name = "Shop" })
	connect(t, client, ana, func(s *models.DataSource) { s.Name, s.Engine = "Lake", models.LakeEngine })
	now := date.Now(client.Context())
	table := models.LakeTable{
		OrganizationID: ana.Organization.ID, DataSourceID: source.ID, SourceTable: "orders", Name: "orders", Label: "Orders of the shop", Mode: models.LakeWhole,
		PublishedAt: &now, NextAt: new(now.Add(time.Hour)),
	}
	if err := model.Create(client.Context(), &table); err != nil {
		t.Fatal(err)
	}
	totals, details := func() string { return client.WithToken(eva.Token).Get(monitored).AssertOK().Body },
		func() string { return client.WithToken(eva.Token).Get(diagnosed + "lake").AssertOK().Body }
	contains(t, totals(), `"connections":{"total":1,`)
	contains(t, totals(), `"lake":{"total":1,"needsReview":0,"running":0,"unverified":0}`)
	contains(t, details(), `"code":"lake_ok"`)
	if err := model.Update(client.Context(), &table, db.Values{"next_at": now.Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	contains(t, totals(), `"lake":{"total":1,"needsReview":1,"running":0,"unverified":0}`)
	contains(t, details(), `"name":"Orders of the shop"`)
	contains(t, details(), `"state":"attention","code":"lake_late"`)

	// Whoever does not see the connection only has the total.
	client.WithToken(ana.Token).PutJSON("/api/v1/datasources/"+source.ULID+"/access", map[string]any{"restricted": true, "grants": []any{}}).AssertOK()
	contains(t, details(), `"data":[]`)
	contains(t, totals(), `"needsReview":1`)
}
