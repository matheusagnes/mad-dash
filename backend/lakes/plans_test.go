package lakes_test

import (
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/engine/lake"
	"app/models"
	"app/tests"
)

const plansAt = "/api/v1/lake/plans"

func (s *shop) propose(as tests.Person, change map[string]any) *webtest.Response {
	body := map[string]any{"dataSourceUlid": s.source.ULID, "sourceTable": "orders"}
	maps.Copy(body, change)

	return s.as(as).PostJSON(plansAt, body)
}

func (s *shop) planned(change map[string]any) models.LakePlanSummary {
	s.t.Helper()

	return data[models.LakePlanSummary](s.t, s.propose(s.eva, change).AssertStatus(http.StatusCreated))
}

func (s *shop) approve(as tests.Person, plan models.LakePlanSummary) *webtest.Response {
	return s.as(as).PostJSON(plansAt+"/"+plan.ULID+"/approve", map[string]any{"seal": plan.Seal})
}

func (s *shop) copies() int {
	s.t.Helper()

	return len(data[[]models.LakeTableSummary](s.t, s.as(s.ana).Get(tables).AssertOK()))
}

func treatments(choice models.LakeChoice) string {
	var all []string
	for _, column := range choice.Columns {
		all = append(all, column.Name+":"+string(column.Treatment))
	}

	return strings.Join(all, " ")
}

func TestAPlanIsOnlyDoneWhenAPersonApprovesIt(t *testing.T) {
	s := open(t, nil)
	plan := s.planned(nil)
	if got := treatments(plan.Choice); got != "id: customer: email:leave_out cpf:leave_out total: updated_at:" {
		t.Errorf("nobody chose, and it is %s", got)
	}
	if plan.Status != "waiting" || plan.Choice.Mode != "whole" || *plan.ProposedBy != "eva@example.com" || s.copies() != 0 {
		t.Errorf("%+v, with %d copies", plan, s.copies())
	}
	made := data[models.LakePlanSummary](t, s.approve(s.ana, plan).AssertOK())
	if made.Status != "approved" || made.TableULID == nil || *made.DecidedBy != "ana@example.com" {
		t.Fatalf("%+v", made)
	}
	table := s.show(models.LakeTableSummary{ULID: *made.TableULID})
	s.is(table, "published")
	s.has("id", "1 2 3")
	s.has("email", "<nil> <nil> <nil>")

	// The rest of what an agent may say, over the same table.
	plan = s.planned(map[string]any{
		"tableUlid": table.ULID, "mode": "changed", "changedColumn": "updated_at", "schedule": map[string]any{"kind": "interval", "minutes": 60},
		"columns": []any{map[string]any{"name": "cpf", "treatment": "code"}}, "checks": []any{map[string]any{"kind": "filled", "columns": []any{"id"}, "holds": true}},
	})
	if got := treatments(plan.Choice); got != "id: customer: email:leave_out cpf:code total: updated_at:" || !plan.Changes || plan.Before == nil || plan.Before.Mode != "whole" {
		t.Errorf("%s, %+v", got, plan)
	}
	var kinds []string
	for _, check := range plan.Choice.Checks {
		kinds = append(kinds, check.ID+check.Kind)
	}
	if !slices.Equal(kinds, []string{"dropdrop", "keyunique", "3filled"}) {
		t.Errorf("the checks are %v", kinds)
	}
	s.client.Travel(time.Minute)
	s.approve(s.eva, plan).AssertOK()
	if table = s.show(table); table.Mode != "changed" || table.Schedule == nil || len(table.Checks) != 3 {
		t.Errorf("%+v", table)
	}
	s.is(table, "published")
}

func TestAPlanCannotOpenWhatIsPersonalNorTakeAnythingAway(t *testing.T) {
	s := open(t, nil)
	keep := func(name string) []any { return []any{map[string]any{"name": name, "treatment": "keep"}} }
	refused := func(change map[string]any, why string) {
		t.Helper()
		// Ana may do all of it in the screen of a table. A plan of hers may not.
		body := s.propose(s.ana, change).AssertStatus(http.StatusUnprocessableEntity).Body
		if !strings.Contains(body, why) {
			t.Error(body)
		}
	}
	refused(map[string]any{"columns": keep("cpf")}, "only a person")
	refused(map[string]any{"columns": []any{map[string]any{"name": "email", "treatment": "keep", "personal": ""}}}, "only a person")
	table := s.make(map[string]any{"checks": []any{map[string]any{"kind": "filled", "columns": []any{"total"}, "holds": true}}})
	refused(map[string]any{"tableUlid": table.ULID, "columns": keep("email")}, "only a person")
	plan := s.planned(map[string]any{"tableUlid": table.ULID, "checks": []any{}, "label": "Other"})
	if len(plan.Choice.Checks) != 1 || plan.Choice.Label != "Other" {
		t.Errorf("%+v", plan.Choice)
	}
	if s.copies() != 1 {
		t.Error("a plan was done by itself")
	}
}

func TestWhatWasApprovedIsWhatWasRead(t *testing.T) {
	s := open(t, nil)
	conflict := func(response *webtest.Response, code string) {
		t.Helper()
		if body := response.AssertStatus(http.StatusConflict).Body; !strings.Contains(body, code) {
			t.Error(body)
		}
	}
	plan := s.planned(nil)
	other := plan
	other.Seal = strings.Repeat("0", 64)
	conflict(s.approve(s.ana, other), "lake.plan_changed")

	// The database is not the same any more: a column that says who people are, and that was not one.
	s.exec(s.source, "UPDATE orders SET customer = '529.982.247-25'; ALTER TABLE orders ADD COLUMN phone TEXT")
	s.client.Travel(2 * time.Minute)
	conflict(s.approve(s.ana, plan), "lake.plan_changed")
	if s.copies() != 0 {
		t.Fatal("it was copied")
	}
	again := data[models.LakePlanSummary](t, s.as(s.ana).Get(plansAt+"/"+plan.ULID).AssertOK())
	if got := treatments(again.Choice); again.Seal == plan.Seal || got != "id: customer:leave_out email:leave_out cpf:leave_out total: updated_at: phone:leave_out" {
		t.Errorf("the new one is %s", got)
	}
	table := *data[models.LakePlanSummary](t, s.approve(s.ana, again).AssertOK()).TableULID
	conflict(s.approve(s.ana, again), "lake.plan_over")

	// Somebody changed the table while the plan waited.
	plan = s.planned(map[string]any{"tableUlid": table, "label": "Sales"})
	s.client.Travel(time.Minute)
	s.as(s.ana).PutJSON(tables+"/"+table, s.wish(map[string]any{"mode": "whole", "changedColumn": nil, "columns": []any{map[string]any{"name": "id", "treatment": "keep"}}})).AssertOK()
	conflict(s.approve(s.ana, plan), "lake.plan_changed")

	// And a table that is gone has no plan.
	plan = data[models.LakePlanSummary](t, s.as(s.ana).Get(plansAt+"/"+plan.ULID).AssertOK())
	s.as(s.ana).Delete(tables + "/" + table).AssertStatus(http.StatusNoContent)
	conflict(s.approve(s.ana, plan), "lake.plan_over")
}

func TestAPlanEnds(t *testing.T) {
	s := open(t, nil)
	old := s.planned(nil)
	s.client.Travel(24 * time.Hour)
	if body := s.approve(s.ana, old).AssertStatus(http.StatusConflict).Body; !strings.Contains(body, "lake.plan_over") {
		t.Error(body)
	}
	var plans []models.LakePlanSummary
	for range 10 {
		s.client.Travel(time.Second)
		plans = append(plans, s.planned(nil))
	}
	if body := s.propose(s.eva, nil).AssertStatus(http.StatusConflict).Body; !strings.Contains(body, "lake.many_plans") {
		t.Error(body)
	}
	refuse := func() *webtest.Response { return s.as(s.eva).PostJSON(plansAt+"/"+plans[0].ULID+"/refuse", nil) }
	refuse().AssertOK()
	refuse().AssertStatus(http.StatusConflict)
	s.approve(s.ana, plans[0]).AssertStatus(http.StatusConflict)
	s.propose(s.eva, nil).AssertStatus(http.StatusCreated)
	got := map[string]int{}
	for _, plan := range data[[]models.LakePlanSummary](t, s.as(s.ana).Get(plansAt).AssertOK()) {
		got[plan.Status]++
	}
	if got["waiting"] != 10 || got["refused"] != 1 || got["expired"] != 1 || s.copies() != 0 {
		t.Errorf("%v, and %d copies", got, s.copies())
	}
}

func TestWhoMayDecideAPlan(t *testing.T) {
	s := open(t, nil)
	plan := s.planned(nil)
	at := plansAt + "/" + plan.ULID
	leo := tests.Join(t, s.client, "leo@example.com", models.Viewer, &s.ana.Organization)
	asks := map[string]func(*laraveltest.Client) *webtest.Response{
		"show":   func(c *laraveltest.Client) *webtest.Response { return c.Get(at) },
		"refuse": func(c *laraveltest.Client) *webtest.Response { return c.PostJSON(at+"/refuse", nil) },
		"approve": func(c *laraveltest.Client) *webtest.Response {
			return c.PostJSON(at+"/approve", map[string]any{"seal": plan.Seal})
		},
		"propose": func(c *laraveltest.Client) *webtest.Response {
			return c.PostJSON(plansAt, map[string]any{"dataSourceUlid": s.source.ULID, "sourceTable": "orders"})
		},
	}
	for name, ask := range asks {
		if code := ask(s.as(leo)).Status; code != http.StatusForbidden {
			t.Errorf("a reader gets %d of %s", code, name)
		}
		if code := ask(s.as(s.bia)).Status; code != http.StatusNotFound {
			t.Errorf("another organization gets %d of %s", code, name)
		}
	}
	// A program with a key is not a person, whatever the role of the key is.
	made := s.as(s.ana).PostJSON("/api/v1/organizations/current/api-keys", map[string]any{"name": "Robot", "role": "admin", "ttlDays": 30})
	key := data[struct {
		Key string `json:"key"`
	}](t, made.AssertStatus(http.StatusCreated)).Key
	robot := s.client.WithToken(key)
	robot.Get(at).AssertOK()
	if body := robot.PostJSON(at+"/approve", map[string]any{"seal": plan.Seal}).AssertStatus(http.StatusForbidden).Body; !strings.Contains(body, "api_key") {
		t.Error(body)
	}
	// Whoever lost the data source since then does not decide about it either.
	s.as(s.ana).PutJSON("/api/v1/datasources/"+s.source.ULID+"/access", map[string]any{"restricted": true, "grants": []any{}}).AssertOK()
	for name, ask := range asks {
		if code := ask(s.as(s.eva)).Status; code != http.StatusNotFound {
			t.Errorf("without the data source, %s gives %d", name, code)
		}
	}
	if s.copies() != 0 {
		t.Error("it was copied")
	}
}

func TestWhatIsPublishedSaysWhatIsPersonal(t *testing.T) {
	s := open(t, nil)
	table := s.make(map[string]any{"columns": []any{
		map[string]any{"name": "id", "treatment": "keep"}, map[string]any{"name": "email", "treatment": "keep"},
		map[string]any{"name": "cpf", "treatment": "code"}, map[string]any{"name": "updated_at", "treatment": "keep"},
	}})
	found, err := model.Query[models.LakeTable]().WhereEq("ulid", table.ULID).First(s.client.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range found.Fields.V {
		want := lake.Personal("")
		if field.Name == "email" {
			want = lake.Email
		}
		if field.Open != want {
			t.Errorf("%s is %q", field.Name, field.Open)
		}
	}
}
