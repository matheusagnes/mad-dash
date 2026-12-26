package lakes_test

import (
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"app/engine/flow"
	"app/models"
	"app/tests"
)

const intentions = "/api/v1/transform-plans"

func (s *shop) intend(as tests.Person, change map[string]any) *webtest.Response {
	s.t.Helper()

	return s.as(as).PostJSON(intentions, s.recipe(change))
}

func (s *shop) intended(change map[string]any) models.TransformPlanSummary {
	s.t.Helper()

	return data[models.TransformPlanSummary](s.t, s.intend(s.eva, change).AssertStatus(http.StatusCreated))
}

func (s *shop) allow(as tests.Person, plan models.TransformPlanSummary) *webtest.Response {
	s.t.Helper()

	return s.as(as).PostJSON(intentions+"/"+plan.ULID+"/approve", map[string]any{"seal": plan.Seal})
}

func (s *shop) generatedTables() int {
	s.t.Helper()

	return len(data[[]models.TransformSummary](s.t, s.as(s.ana).Get(made).AssertOK()))
}

// planning is a lake with a copy, where Eva may make tables of it.
func planning(t *testing.T) *shop {
	t.Helper()
	s := open(t, nil)
	s.make(nil)
	s.lend(s.eva)

	return s
}

func TestAGeneratedTableIsOnlyMadeWhenAPersonApprovesIt(t *testing.T) {
	s := planning(t)
	plan := s.intended(map[string]any{"sql": nil, "flow": big()})
	if plan.Status != "waiting" || plan.Changes || plan.Before != nil || s.generatedTables() != 0 || !slices.Equal(plan.Columns, []string{"customer", "bought"}) {
		t.Fatalf("%+v", plan)
	}
	if written, err := flow.Write(big()); err != nil || *plan.Wish.SQL != written {
		t.Errorf("the query is %s, %v", *plan.Wish.SQL, err)
	}
	approved := data[models.TransformPlanSummary](t, s.allow(s.ana, plan).AssertOK())
	if approved.Status != "approved" || approved.TransformULID == nil || *approved.DecidedBy != "ana@example.com" || *approved.ProposedBy != "eva@example.com" {
		t.Fatalf("%+v", approved)
	}
	sales := s.generated(models.TransformSummary{ULID: *approved.TransformULID})
	if ended(sales) != "published" || sales.Name != "sales" {
		t.Errorf("%s: %+v", ended(sales), sales)
	}
	s.holds("sales", "bought", "20")

	// Of a table that is there, only what was said is another, and no check goes away.
	s.as(s.ana).PutJSON(made+"/"+sales.ULID, s.recipe(map[string]any{
		"sql": *plan.Wish.SQL, "checks": []any{map[string]any{"kind": "filled", "columns": []any{"customer"}, "holds": true}},
	})).AssertOK()
	plan = data[models.TransformPlanSummary](t, s.as(s.eva).PostJSON(intentions, map[string]any{"transformUlid": sales.ULID, "label": "Bought", "checks": []any{}}).AssertStatus(http.StatusCreated))
	if !plan.Changes || plan.Before == nil || plan.Before.Label != "Sales" || plan.Wish.Label != "Bought" || *plan.Wish.SQL != *plan.Before.SQL || len(plan.Wish.Checks) != 1 {
		t.Fatalf("%+v", plan)
	}
	s.allow(s.eva, plan).AssertOK()
	if sales = s.generated(sales); sales.Label != "Bought" || len(sales.Checks) != 1 {
		t.Errorf("%+v", sales)
	}
}

func TestATableIsMadeAsItWasRead(t *testing.T) {
	s := planning(t)
	plan := s.intended(nil)
	other := plan
	other.Seal = strings.Repeat("0", 64)
	refusedWith(t, s.allow(s.ana, other), http.StatusConflict, "lake.plan_changed")
	if s.generatedTables() != 0 {
		t.Fatal("it was made")
	}
	sales := models.TransformSummary{ULID: *data[models.TransformPlanSummary](t, s.allow(s.ana, plan).AssertOK()).TransformULID}
	refusedWith(t, s.allow(s.ana, plan), http.StatusConflict, "lake.plan_over")

	// Somebody changed the table after the plan.
	change := func(more map[string]any) models.TransformPlanSummary {
		t.Helper()

		return data[models.TransformPlanSummary](t, s.as(s.eva).PostJSON(intentions, merged(map[string]any{"transformUlid": sales.ULID}, more)).AssertStatus(http.StatusCreated))
	}
	plan = change(map[string]any{"description": "What each one bought"})
	s.as(s.ana).PutJSON(made+"/"+sales.ULID, s.recipe(map[string]any{"label": "Mine"})).AssertOK()
	refusedWith(t, s.allow(s.ana, plan), http.StatusConflict, "lake.plan_changed")
	if now := s.generated(sales); now.Label != "Mine" || now.Description != nil {
		t.Errorf("the table is %+v", now)
	}
	again := data[models.TransformPlanSummary](t, s.as(s.ana).Get(intentions+"/"+plan.ULID).AssertOK())
	if again.Seal == plan.Seal || again.Before.Label != "Mine" || again.Status != "waiting" {
		t.Errorf("the plan is %+v", again)
	}
	s.allow(s.ana, again).AssertOK()

	plan = change(map[string]any{"label": "Other"})
	s.as(s.ana).Delete(made + "/" + sales.ULID).AssertStatus(http.StatusNoContent)
	refusedWith(t, s.allow(s.ana, plan), http.StatusConflict, "lake.plan_over")
}

func TestOnlyOnePersonApprovesAPlan(t *testing.T) {
	s := planning(t)
	plan := s.intended(nil)
	var group sync.WaitGroup
	codes := make([]int, 4)
	for i := range codes {
		group.Go(func() { codes[i] = s.allow(s.ana, plan).Status })
	}
	group.Wait()
	slices.Sort(codes)
	// Who comes last finds the name of the table taken, or the plan decided.
	if codes[0] != http.StatusOK || codes[1] < http.StatusConflict || codes[3] >= http.StatusInternalServerError || s.generatedTables() != 1 {
		t.Errorf("got %v, and %d tables", codes, s.generatedTables())
	}
}

func TestAPlanOfATableEnds(t *testing.T) {
	s := planning(t)
	old := s.intended(nil)
	s.client.Travel(24 * time.Hour)
	refusedWith(t, s.allow(s.ana, old), http.StatusConflict, "lake.plan_over")
	refusedWith(t, s.as(s.eva).PostJSON(intentions+"/"+old.ULID+"/refuse", nil), http.StatusConflict, "lake.plan_over")
	var last models.TransformPlanSummary
	for range 10 {
		s.client.Travel(10 * time.Second)
		last = s.intended(nil)
	}
	refusedWith(t, s.intend(s.eva, nil), http.StatusConflict, "lake.many_plans")
	s.as(s.eva).PostJSON(intentions+"/"+last.ULID+"/refuse", nil).AssertOK()
	refusedWith(t, s.allow(s.ana, last), http.StatusConflict, "lake.plan_over")
	s.intended(nil)
	got := map[string]int{}
	for _, plan := range data[[]models.TransformPlanSummary](t, s.as(s.ana).Get(intentions).AssertOK()) {
		got[plan.Status]++
	}
	if got["waiting"] != 10 || got["refused"] != 1 || got["expired"] != 1 || s.generatedTables() != 0 {
		t.Errorf("%v, and %d tables", got, s.generatedTables())
	}
}

func TestWhatAPlanCannotAskFor(t *testing.T) {
	s := planning(t)
	refusedWith(t, s.intend(s.eva, map[string]any{"name": "orders"}), http.StatusUnprocessableEntity, "transform.invalid", `"reason":"taken"`)
	refusedWith(t, s.intend(s.eva, map[string]any{"name": "Sales of 2026"}), http.StatusUnprocessableEntity, "transform.invalid", `"reason":"name"`)
	refusedWith(t, s.intend(s.eva, map[string]any{"sql": nil}), http.StatusUnprocessableEntity, "transform.invalid", `"reason":"result"`)
	refusedWith(t, s.intend(s.eva, map[string]any{"mode": "changed"}), http.StatusUnprocessableEntity, "transform.invalid")
	refusedWith(t, s.intend(s.eva, map[string]any{"sql": "DELETE FROM orders"}), http.StatusUnprocessableEntity, "query.")
	unfinished := big()
	unfinished.Find("big").Conditions = nil
	refusedWith(t, s.intend(s.eva, map[string]any{"sql": nil, "flow": unfinished}), http.StatusUnprocessableEntity, `"block":"big"`)
}

func TestWhoMayDecideAPlanOfATable(t *testing.T) {
	s := planning(t)
	plan := s.intended(nil)
	at, body := intentions+"/"+plan.ULID, s.recipe(nil)
	asks := map[string]func(*laraveltest.Client) *webtest.Response{
		"show":    func(c *laraveltest.Client) *webtest.Response { return c.Get(at) },
		"refuse":  func(c *laraveltest.Client) *webtest.Response { return c.PostJSON(at+"/refuse", nil) },
		"propose": func(c *laraveltest.Client) *webtest.Response { return c.PostJSON(intentions, body) },
		"approve": func(c *laraveltest.Client) *webtest.Response {
			return c.PostJSON(at+"/approve", map[string]any{"seal": plan.Seal})
		},
	}
	leo := tests.Join(t, s.client, "leo@example.com", models.Viewer, &s.ana.Organization)
	noa := tests.Join(t, s.client, "noa@example.com", models.Editor, &s.ana.Organization)
	for name, ask := range asks {
		for who, person := range map[string]tests.Person{"a reader": leo, "an editor without the permission": noa} {
			if response := ask(s.as(person)); response.Status != http.StatusForbidden || strings.Contains(response.Body, "SELECT") {
				t.Errorf("%s gets %d of %s", who, response.Status, name)
			}
		}
		if code := ask(s.as(s.bia)).Status; code != http.StatusNotFound {
			t.Errorf("another organization gets %d of %s", code, name)
		}
	}
	if all := data[[]models.TransformPlanSummary](t, s.as(s.bia).Get(intentions).AssertOK()); len(all) != 0 {
		t.Errorf("another organization sees %+v", all)
	}

	key := data[struct {
		Key string `json:"key"`
	}](t, s.as(s.ana).PostJSON("/api/v1/organizations/current/api-keys", map[string]any{"name": "Robot", "role": "admin", "ttlDays": 30}).AssertStatus(http.StatusCreated)).Key
	refusedWith(t, s.client.WithToken(key).PostJSON(at+"/approve", map[string]any{"seal": plan.Seal}), http.StatusForbidden, "api_key")

	// Eva stops seeing one of the connections that the tables came from: she proposed it, and does not
	// decide about it any more.
	s.as(s.ana).PutJSON("/api/v1/datasources/"+s.source.ULID+"/access", map[string]any{"restricted": true, "grants": []any{}}).AssertOK()
	for name, ask := range asks {
		if response := ask(s.as(s.eva)); response.Status != http.StatusForbidden && response.Status != http.StatusNotFound && response.Status != http.StatusUnprocessableEntity {
			t.Errorf("without the connection, %s gives %d %s", name, response.Status, response.Body)
		}
	}
	if s.generatedTables() != 0 {
		t.Error("it was made")
	}
	s.allow(s.ana, plan).AssertOK()
}
