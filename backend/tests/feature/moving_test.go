package feature_test

import (
	"database/sql"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/boards"
	"app/models"
	"app/moving"
	"app/tenant"
	"app/tests"
)

func TestEverythingReadsAnotherConnection(t *testing.T) {
	w := tell(t, nil)
	owner := w.client.WithToken(w.ana.Token)
	next := connect(t, w.client, w.ana, func(source *models.DataSource) { source.Name = "New server" })
	before := "/api/v1/datasources/" + w.source.ULID + "/replacement"
	typed := w.make(map[string]any{
		"name": "Typed", "kind": "sql", "dataSourceUlid": w.source.ULID,
		"spec": map[string]any{"sql": "SELECT region, total FROM orders", "display": map[string]any{"type": "table"}},
	})
	// What was sold there is not what was sold here.
	alter(t, *next.Database, "UPDATE orders SET total = 1000")

	plan := data[moving.Plan](t, owner.PostJSON(before+"/plan", map[string]any{"to": next.ULID}).AssertOK())
	if plan.Models != 1 || plan.Cards != 2 || plan.Dashboards != 1 || len(plan.Problems) != 0 {
		t.Errorf("got %+v", plan)
	}
	if shown := owner.Get(rendered(w.widget, w.board)).AssertOK().Body; strings.Contains(shown, "1000") {
		t.Fatal("a plan changes what is read")
	}

	// Only administrators, and only what is of the organization.
	refused(t, w.client.WithToken(w.eva.Token).PostJSON(before, map[string]any{"to": next.ULID, "review": plan.Review}), http.StatusForbidden, "auth.forbidden")
	other := connect(t, w.client, outsider(t, w), nil)
	refused(t, owner.PostJSON(before+"/plan", map[string]any{"to": other.ULID}), http.StatusNotFound, "resource.not_found")
	owner.PostJSON(before+"/plan", map[string]any{"to": w.source.ULID}).AssertStatus(http.StatusUnprocessableEntity)
	contains(t, owner.PostJSON(before, map[string]any{"to": next.ULID, "review": strings.Repeat("0", 64)}).AssertStatus(http.StatusConflict).Body, "review_stale")

	owner.PostJSON(before, map[string]any{"to": next.ULID, "review": plan.Review}).AssertOK()
	for name, address := range map[string]string{
		"the published dashboard": rendered(w.widget, w.board), "the card": widgets + "/" + w.widget + "/render", "the card of SQL": widgets + "/" + typed + "/render",
	} {
		if shown := owner.Get(address).AssertOK().Body; !strings.Contains(shown, "000") {
			t.Errorf("%s still reads the other one: %s", name, shown)
		}
	}
	w.client.AssertDatabaseMissing("datasets", db.Values{"data_source_id": w.source.ID})
	w.client.AssertDatabaseHas("audit_events", db.Values{"action": models.SourceReplaced})
	owner.Delete("/api/v1/datasources/" + w.source.ULID).AssertNoContent()
	contains(t, owner.Get(rendered(w.widget, w.board)).AssertOK().Body, "000")
}

func TestWhatWouldBreakIsSaidBefore(t *testing.T) {
	w := tell(t, nil)
	owner := w.client.WithToken(w.ana.Token)
	before := "/api/v1/datasources/" + w.source.ULID + "/replacement"
	next := connect(t, w.client, w.ana, func(source *models.DataSource) { source.Name = "Without a column" })
	alter(t, *next.Database, "ALTER TABLE orders DROP COLUMN region")

	plan := data[moving.Plan](t, owner.PostJSON(before+"/plan", map[string]any{"to": next.ULID}).AssertOK())
	if len(plan.Problems) != 1 || plan.Problems[0].Reason != moving.MissingColumns || !strings.HasSuffix(plan.Problems[0].Missing[0], ".region") {
		t.Fatalf("got %+v", plan.Problems)
	}
	contains(t, owner.PostJSON(before, map[string]any{"to": next.ULID, "review": plan.Review}).AssertStatus(http.StatusUnprocessableEntity).Body, `"reason":"problems"`)
	owner.PostJSON(before, map[string]any{"to": next.ULID, "review": plan.Review, "allowBroken": true}).AssertOK()

	empty := connect(t, w.client, w.ana, func(source *models.DataSource) { source.Name = "Empty" })
	alter(t, *empty.Database, "ALTER TABLE orders RENAME TO purchases")
	plan = data[moving.Plan](t, owner.PostJSON("/api/v1/datasources/"+next.ULID+"/replacement/plan", map[string]any{"to": empty.ULID}).AssertOK())
	if len(plan.Problems) != 1 || plan.Problems[0].Reason != moving.MissingTables {
		t.Errorf("got %+v", plan.Problems)
	}
}

// The links and the subscriptions stay, so they would show the numbers of one customer to another.
func TestTheContentOfACustomerDoesNotReadTheConnectionOfAnother(t *testing.T) {
	w := tell(t, nil)
	owner := w.client.WithToken(w.ana.Token)
	of := map[string]models.DataSource{"house": w.source}
	for _, name := range []string{"kilo", "zulu"} {
		customer := ulidOf(t, owner.PostJSON("/api/v1/customers", map[string]any{"name": name}).AssertStatus(http.StatusCreated).Body)
		for _, one := range []string{name, name + " too"} {
			source := connect(t, w.client, w.ana, func(source *models.DataSource) { source.Name = one })
			owner.PatchJSON("/api/v1/datasources/"+source.ULID, map[string]any{"customerUlid": customer}).AssertOK()
			of[one] = source
		}
	}
	for move, allowed := range map[[2]string]bool{
		{"kilo", "zulu"}: false, {"house", "zulu"}: false, {"kilo", "kilo too"}: true, {"kilo", "house"}: true,
	} {
		answer := owner.PostJSON("/api/v1/datasources/"+of[move[0]].ULID+"/replacement/plan", map[string]any{"to": of[move[1]].ULID})
		if allowed {
			answer.AssertOK()
		} else {
			contains(t, answer.AssertStatus(http.StatusUnprocessableEntity).Body, `"reason":"other_customer"`)
		}
	}
}

// Rules about rows are of a connection. Another one without any would show them all.
func TestRowsWithRulesDoNotMoveToWhereThereAreNone(t *testing.T) {
	w := tell(t, nil)
	next := connect(t, w.client, w.ana, func(source *models.DataSource) { source.Name = "Open" })
	if err := model.Update(w.client.Context(), &w.source, db.Values{"row_security_enabled": true}); err != nil {
		t.Fatal(err)
	}
	answer := w.client.WithToken(w.ana.Token).PostJSON("/api/v1/datasources/"+w.source.ULID+"/replacement/plan", map[string]any{"to": next.ULID})
	contains(t, answer.AssertStatus(http.StatusUnprocessableEntity).Body, `"reason":"unprotected"`)
}

// Rules in both connections are not the same rules. The plan says which table is read otherwise,
// and nobody agrees to showing more, not even who says that they know the problems.
func TestRulesAreComparedTableByTable(t *testing.T) {
	w := tell(t, nil)
	owner := w.client.WithToken(w.ana.Token)
	next := connect(t, w.client, w.ana, func(source *models.DataSource) { source.Name = "New server" })
	group := ulidOf(t, owner.PostJSON("/api/v1/organizations/current/groups", map[string]any{
		"name": "Sales", "userIds": []string{w.eva.User.ULID}, "description": "",
	}).AssertStatus(http.StatusCreated).Body)
	of := func(source models.DataSource) policy {
		return policy{t, owner, "/api/v1/datasources/" + source.ULID + "/row-policy"}
	}
	south := only("region", to("user", w.eva.User.ULID, "south"))
	south[0]["hidden"] = []map[string]any{{"column": "total", "everyone": false, "groups": []string{group}}}
	of(w.source).save(south)
	for _, source := range []models.DataSource{w.source, next} {
		rules := of(source)
		owner.PutJSON(rules.url+"/protection", map[string]any{"mode": "rules", "baseline": rules.baseline(), "open": []any{}}).AssertOK()
	}
	before := "/api/v1/datasources/" + w.source.ULID + "/replacement"
	plan := func() moving.Plan {
		t.Helper()

		return data[moving.Plan](t, owner.PostJSON(before+"/plan", map[string]any{"to": next.ULID}).AssertOK())
	}
	apply := func(plan moving.Plan) *webtest.Response {
		w.client.Travel(time.Minute) // there is a limit of requests

		return owner.PostJSON(before, map[string]any{"to": next.ULID, "review": plan.Review, "allowBroken": true})
	}

	// Without a rule nobody reads the table there, which is said, and shows nothing.
	if access := plan().Access; len(access) != 1 || access[0].Table != "orders" || access[0].Change != moving.ClosedTable {
		t.Errorf("without a rule there: %+v", access)
	}

	open := func(change func(rule map[string]any)) []map[string]any {
		rules := only("region", to("user", w.eva.User.ULID, "south"))
		rules[0]["hidden"] = south[0]["hidden"]
		change(rules[0])

		return rules
	}
	for name, one := range map[string]struct {
		change func(rule map[string]any)
		want   string
	}{
		"every row": {func(rule map[string]any) {
			rule["mode"] = "all"
			delete(rule, "column")
			delete(rule, "grants")
		}, moving.MoreRows},
		"another value": {func(rule map[string]any) { rule["grants"] = []any{to("user", w.eva.User.ULID, "south", "north")} }, moving.MoreRows},
		"another person": {func(rule map[string]any) {
			rule["grants"] = []any{to("user", w.eva.User.ULID, "south"), to("group", group, "south")}
		}, moving.MoreRows},
		"an attribute":  {func(rule map[string]any) { rule["attribute"] = "area" }, moving.MoreRows},
		"no hidden one": {func(rule map[string]any) { rule["hidden"] = []any{} }, moving.MoreColumns},
	} {
		of(next).save(open(one.change))
		found := plan()
		if len(found.Access) != 1 || found.Access[0].Change != one.want {
			t.Errorf("%s: %+v", name, found.Access)
		}
		if one.want == moving.MoreColumns && !slices.Equal(found.Access[0].Columns, []string{"total"}) {
			t.Errorf("%s: %+v", name, found.Access)
		}
		contains(t, apply(found).AssertStatus(http.StatusUnprocessableEntity).Body, `"reason":"unprotected"`)
	}

	// The same rules, or narrower ones, are fine. What changed since the plan is not.
	of(next).save(open(func(map[string]any) {}))
	same := plan()
	if len(same.Access) != 0 {
		t.Errorf("with the same rules: %+v", same.Access)
	}
	of(next).save(open(func(rule map[string]any) { rule["hidden"] = []any{} }))
	contains(t, apply(same).AssertStatus(http.StatusConflict).Body, "review_stale")
	of(next).save(open(func(rule map[string]any) { rule["grants"] = []any{} }))
	apply(plan()).AssertOK()
}

func TestWhatWasHiddenInTheNamesIsAProblem(t *testing.T) {
	w := tell(t, nil)
	owner := w.client.WithToken(w.ana.Token)
	next := connect(t, w.client, w.ana, func(source *models.DataSource) { source.Name = "New server" })
	ctx := tenant.WithOrganization(w.client.Context(), &w.ana.Organization)
	hide := func(source models.DataSource) {
		t.Helper()
		if err := tenant.Create(ctx, &models.ColumnMetadata{DataSourceID: source.ID, Table: "orders", Column: "total", Hidden: true}); err != nil {
			t.Fatal(err)
		}
	}
	hide(w.source)
	before := "/api/v1/datasources/" + w.source.ULID + "/replacement"
	plan := func() moving.Plan {
		t.Helper()

		return data[moving.Plan](t, owner.PostJSON(before+"/plan", map[string]any{"to": next.ULID}).AssertOK())
	}
	found := plan()
	if len(found.Problems) != 1 || found.Problems[0].Kind != moving.TableKind || found.Problems[0].Reason != moving.ShowsHidden || !slices.Equal(found.Problems[0].Missing, []string{"total"}) {
		t.Errorf("got %+v", found.Problems)
	}
	contains(t, owner.PostJSON(before, map[string]any{"to": next.ULID, "review": found.Review}).AssertStatus(http.StatusUnprocessableEntity).Body, `"reason":"problems"`)
	hide(next)
	if found = plan(); len(found.Problems) != 0 {
		t.Errorf("hidden there too: %+v", found.Problems)
	}
}

// Somebody goes on editing a card while everything moves back and forth. What they saved is
// there afterwards, and the card reads what it should.
func TestAnEditDuringTheMoveSurvives(t *testing.T) {
	w := tell(t, nil)
	next := connect(t, w.client, w.ana, func(source *models.DataSource) { source.Name = "New server" })
	ctx := tenant.WithMembership(w.client.Context(), &models.Membership{
		OrganizationID: w.ana.Organization.ID, Organization: &w.ana.Organization, UserID: w.ana.User.ID, Role: models.Owner,
	})
	card := func() models.Widget {
		found, err := tenant.Query[models.Widget](ctx).WhereEq("ulid", w.widget).First(ctx)
		if err != nil {
			t.Error(err)
		}

		return found
	}

	stop, saved := make(chan struct{}), make(chan string, 1)
	go func() {
		last := ""
		defer func() { saved <- last }()
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			now := card()
			edited := now
			edited.Name = "Edit " + strconv.Itoa(i)
			if err := boards.SaveWidget(ctx, &now, &edited); err != nil {
				t.Error(err)

				return
			}
			last = edited.Name
		}
	}()
	from, to := &w.source, &next
	for range 20 {
		plan, err := moving.NewPlan(ctx, from, to)
		if err == nil {
			_, err = moving.Apply(ctx, from, to, plan.Review, false)
		}
		if err != nil {
			t.Error(err)

			break
		}
		if reads := card().DataSourceID; reads != to.ID {
			t.Errorf("the card reads %d, not %d", reads, to.ID)
		}
		from, to = to, from
	}
	close(stop)
	if want := <-saved; card().Name != want {
		t.Errorf("the card is %q, and the last edit was %q", card().Name, want)
	}
}

// alter changes a database as its owner would.
func alter(t *testing.T, path, statement string) {
	t.Helper()
	file, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err := file.Exec(statement); err != nil {
		t.Fatal(err)
	}
}

func outsider(t *testing.T, w *told) tests.Person {
	t.Helper()

	return tests.Join(t, w.client, "bia@example.com", models.Owner, nil)
}

// A card may read a table by itself, with no model to say so.
func TestATableThatACardReadsIsLookedAt(t *testing.T) {
	r := reused(t, nil)
	r.make(t, "Tables", joinedTo(map[string]any{"table": "regions"}, "name", "boss"), map[string]any{"datasetUlid": r.sales.ULID})
	r.owner.Delete("/api/v1/datasets/" + r.regions.ULID)
	next := connect(t, r.client, r.ana, func(source *models.DataSource) { source.Name = "New server" })
	plan := func() moving.Plan {
		t.Helper()
		r.client.Travel(time.Minute)

		return data[moving.Plan](t, r.owner.PostJSON("/api/v1/datasources/"+r.source.ULID+"/replacement/plan", map[string]any{"to": next.ULID}).AssertOK())
	}
	of := func() (cards []moving.Problem) {
		for _, one := range plan().Problems {
			if one.Kind == models.WidgetKind {
				cards = append(cards, one)
			}
		}

		return cards
	}
	if found := of(); len(found) != 1 || found[0].Reason != moving.MissingTables || !slices.Equal(found[0].Missing, []string{"regions"}) {
		t.Errorf("without the table: %+v", found)
	}
	alter(t, *next.Database, "CREATE TABLE regions (name TEXT)")
	if found := of(); len(found) != 1 || found[0].Reason != moving.MissingColumns || !slices.Equal(found[0].Missing, []string{"regions.boss"}) {
		t.Errorf("without the column: %+v", found)
	}
	alter(t, *next.Database, "ALTER TABLE regions ADD COLUMN boss TEXT")
	if found := of(); len(found) != 0 {
		t.Errorf("with everything: %+v", found)
	}

	// Its rules count too.
	for _, source := range []models.DataSource{r.source, next} {
		rules := policy{t, r.owner, "/api/v1/datasources/" + source.ULID + "/row-policy"}
		r.owner.PutJSON(rules.url+"/protection", map[string]any{"mode": "rules", "baseline": rules.baseline(), "open": []any{}}).AssertOK()
	}
	here := policy{t, r.owner, "/api/v1/datasources/" + r.source.ULID + "/row-policy"}
	rules := only("name", to("user", r.eva.User.ULID, "south"))
	rules[0]["name"] = "regions"
	here.save(rules)
	if access := plan().Access; !slices.ContainsFunc(access, func(one moving.Access) bool { return one.Table == "regions" && one.Change == moving.ClosedTable }) {
		t.Errorf("nobody is told that the table closes: %+v", access)
	}
}
