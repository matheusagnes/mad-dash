package feature_test

import (
	"database/sql"
	"net/http"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/moving"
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
	inside(t, *next.Database, "UPDATE orders SET total = 1000")

	plan := data[moving.Plan](t, owner.PostJSON(before+"/plan", map[string]any{"to": next.ULID}).AssertOK())
	if plan.Models != 1 || plan.Cards != 1 || plan.Dashboards != 1 || len(plan.Problems) != 0 {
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
	inside(t, *next.Database, "ALTER TABLE orders DROP COLUMN region")

	plan := data[moving.Plan](t, owner.PostJSON(before+"/plan", map[string]any{"to": next.ULID}).AssertOK())
	if len(plan.Problems) != 1 || plan.Problems[0].Reason != moving.MissingColumns || !strings.HasSuffix(plan.Problems[0].Missing[0], ".region") {
		t.Fatalf("got %+v", plan.Problems)
	}
	contains(t, owner.PostJSON(before, map[string]any{"to": next.ULID, "review": plan.Review}).AssertStatus(http.StatusUnprocessableEntity).Body, `"reason":"problems"`)
	owner.PostJSON(before, map[string]any{"to": next.ULID, "review": plan.Review, "allowBroken": true}).AssertOK()

	empty := connect(t, w.client, w.ana, func(source *models.DataSource) { source.Name = "Empty" })
	inside(t, *empty.Database, "ALTER TABLE orders RENAME TO purchases")
	plan = data[moving.Plan](t, owner.PostJSON("/api/v1/datasources/"+next.ULID+"/replacement/plan", map[string]any{"to": empty.ULID}).AssertOK())
	if len(plan.Problems) != 1 || plan.Problems[0].Reason != moving.MissingTables {
		t.Errorf("got %+v", plan.Problems)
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

// inside changes a database as its owner would.
func inside(t *testing.T, path, statement string) {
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
