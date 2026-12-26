package lakes_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/engine/lake"
	"app/lakes"
	"app/models"
	"app/rowaccess"
	"app/services"
	"app/tenant"
	"app/tests"
)

// times are the runs of a table, the last first.
func (s *shop) times(table models.LakeTableSummary) []models.LakeRunSummary {
	s.t.Helper()

	return data[[]models.LakeRunSummary](s.t, s.as(s.ana).Get(tables+"/"+table.ULID+"/runs").AssertOK())
}

func (s *shop) back(as tests.Person, table models.LakeTableSummary, run string, want int) {
	s.t.Helper()
	s.client.Travel(time.Minute)
	if answer := s.as(as).PostJSON(tables+"/"+table.ULID+"/runs/"+run+"/back", nil); answer.Status != want || want == http.StatusConflict && !strings.Contains(answer.Body, "lake.") {
		s.t.Errorf("going back gives %d and not %d: %s", answer.Status, want, answer.Body)
	}
}

// may tells which of the runs the table can go back to.
func (s *shop) may(table models.LakeTableSummary) string {
	s.t.Helper()
	said := []string{}
	for _, run := range s.times(table) {
		said = append(said, fmt.Sprint(run.Kind, " ", run.Back))
	}

	return strings.Join(said, ", ")
}

func TestATableGoesBackAndStaysThere(t *testing.T) {
	s := open(t, nil)
	table := s.make(map[string]any{"schedule": map[string]any{"kind": "interval", "minutes": 60}})
	first := s.show(table).LastRun
	s.exec(s.source, "UPDATE orders SET customer = 'wrong', updated_at = '2026-01-05 10:00:00'")
	s.copy(table, nil)
	s.has("customer", "wrong wrong wrong")
	if got := s.may(table); got != "changed false, whole true" {
		t.Errorf("got %s", got)
	}

	s.back(s.eva, table, first.ULID, http.StatusOK)
	s.has("customer", "<nil> Ana Bia")
	now := s.show(table)
	if last(now) != "published" || now.LastRun.Kind != models.LakeBack || now.KeptFrom == nil || *now.KeptFrom != *first.FinishedAt || *now.LastRun.From != *first.FinishedAt || *now.Rows != 3 {
		t.Fatalf("%+v", now)
	}
	if got := s.may(table); got != "back false, changed true, whole true" {
		t.Errorf("got %s", got)
	}

	// Its hours pass, and nobody brings what was wrong.
	times := len(s.times(table))
	for range 3 {
		s.client.Travel(time.Hour)
		s.client.Command("mad-dash:lake-tick").AssertSuccessful()
	}
	if len(s.times(table)) != times || s.show(table).State != models.LakeKept {
		t.Errorf("it was copied, or is late: %+v", s.show(table))
	}
	s.has("customer", "<nil> Ana Bia")

	// Back to the last one, and it is the same version of before.
	s.back(s.ana, table, s.times(table)[1].ULID, http.StatusOK)
	s.has("customer", "wrong wrong wrong")

	// A copy that somebody asks for reads all of it, and the schedule goes on.
	s.exec(s.source, "UPDATE orders SET customer = 'right' WHERE id = 1")
	s.copy(table, nil)
	s.has("customer", "right wrong wrong")
	if now := s.show(table); now.KeptFrom != nil || now.LastRun.Kind != models.LakeWhole {
		t.Errorf("%+v", now)
	}
	s.client.Travel(time.Hour)
	s.client.Command("mad-dash:lake-tick").AssertSuccessful()
	if s.show(table).LastRun.Kind != models.LakeChanged {
		t.Error("the schedule did not go on")
	}

	events, err := model.Query[models.AuditEvent]().WhereEq("action", models.LakeWentBack).Get(s.client.Context())
	if err != nil || len(events) != 2 || !strings.Contains(*events[0].Details, *first.FinishedAt) {
		t.Errorf("%+v, %v", events, err)
	}
}

func TestWhatIsGoneFromThePastDoesNotComeBack(t *testing.T) {
	for what, change := range map[string]func(s *shop, table models.LakeTableSummary){
		"a person was erased": func(s *shop, table models.LakeTableSummary) { s.erase(table, "cpf", "529.982.247-25") },
		"a column is not copied any more": func(s *shop, table models.LakeTableSummary) {
			s.as(s.ana).PutJSON(tables+"/"+table.ULID, s.wish(map[string]any{"columns": []any{
				map[string]any{"name": "id", "treatment": "keep"}, map[string]any{"name": "updated_at", "treatment": "keep"},
			}})).AssertOK()
		},
		"the versions are old": func(s *shop, _ models.LakeTableSummary) { s.client.Travel(31 * 24 * time.Hour) },
		"another key makes the codes": func(s *shop, _ models.LakeTableSummary) {
			services.From(s.client.Context()).Settings.Key = "another one"
		},
	} {
		s := open(t, nil)
		table := s.make(nil)
		first := s.show(table).LastRun
		s.exec(s.source, "UPDATE orders SET customer = 'other', updated_at = '2026-01-05 10:00:00' WHERE id = 3")
		s.copy(table, nil)
		if !strings.HasSuffix(s.may(table), "whole true") {
			t.Fatalf("%s: before that it can go back: %s", what, s.may(table))
		}
		change(s, table)
		if got := s.may(table); strings.Contains(got, "true") {
			t.Errorf("%s, and it can go back: %s", what, got)
		}
		s.back(s.ana, table, first.ULID, http.StatusConflict)
	}
}

// The list is only what this application remembers, and the engine has the last word.
func TestAVersionThatTheEngineDoesNotHave(t *testing.T) {
	s := open(t, nil)
	table := s.make(nil)
	first := s.show(table).LastRun
	s.copy(table, map[string]any{"whole": true})
	clear(s.engine.past)
	s.back(s.ana, table, first.ULID, http.StatusOK)
	s.is(table, "failed lake.version_gone")
	if now := s.show(table); now.KeptFrom != nil || *now.Rows != 3 {
		t.Errorf("%+v", now)
	}
	// Nor is there one of another table.
	other := s.make(map[string]any{"sourceTable": "notes", "label": "Notes", "mode": "whole", "changedColumn": nil, "columns": []any{map[string]any{"name": "words", "treatment": "keep"}}})
	s.back(s.ana, other, first.ULID, http.StatusNotFound)
}

// A column that is known to be personal since then is so in the version from before too.
func TestAVersionKnowsWhatIsPersonalNow(t *testing.T) {
	s := open(t, nil)
	table := s.make(nil)
	first := s.show(table).LastRun
	columns := s.wish(nil)["columns"].([]any)
	columns[1] = map[string]any{"name": "customer", "treatment": "keep", "personal": "document"}
	s.as(s.ana).PutJSON(tables+"/"+table.ULID, s.wish(map[string]any{"columns": columns})).AssertOK()
	if !strings.Contains(s.may(table), "true") {
		t.Skip("it cannot go back, so there is nothing to see")
	}
	s.back(s.ana, table, first.ULID, http.StatusOK)
	row := s.row("orders")
	at := slices.IndexFunc(row.Fields.V, func(field lake.Field) bool { return field.Name == "customer" })
	if at < 0 || row.Fields.V[at].Open != "document" {
		t.Errorf("%+v", row.Fields.V)
	}
}

func TestOnlySomeDaysAreCopiedAgain(t *testing.T) {
	s := open(t, nil)
	table := s.make(nil)
	mark := s.row("orders").Mark
	// Nobody would see these: the date of change is the one of before.
	s.exec(s.source, `UPDATE orders SET customer = 'fixed' WHERE id = 1; UPDATE orders SET customer = 'also' WHERE id = 3; DELETE FROM orders WHERE id = 2`)
	days := func(from, to string) map[string]any {
		return map[string]any{"period": map[string]any{"column": "updated_at", "from": from, "to": to}}
	}
	if body := s.as(s.eva).Get(tables + "/" + table.ULID + "/period?column=updated_at&from=2026-01-01&to=2026-01-02").AssertOK().Body; !strings.Contains(body, `"rows":2`) {
		t.Errorf("got %s", body)
	}
	now := s.copy(table, days("2026-01-01", "2026-01-02"))
	s.has("customer", "<nil> fixed")
	if run := s.show(now).LastRun; run.Kind != models.LakePeriod || run.RowsRead != 1 || run.Period == nil || run.Period.To != "2026-01-03" {
		t.Errorf("%+v", run)
	}
	if delivery := s.engine.got[len(s.engine.got)-1]; delivery.Mode != lake.ModeWindow || delivery.Period.From != "2026-01-01" {
		t.Errorf("%+v", delivery)
	}
	if after := s.row("orders").Mark; after == nil || after.V != mark.V {
		t.Errorf("the next copy begins at %+v, and not at %+v", after, mark)
	}

	at := tables + "/" + table.ULID + "/runs"
	for what, body := range map[string]map[string]any{
		"the end before the beginning": days("2026-01-03", "2026-01-02"),
		"not a day":                    days("2026-13-03", "2026-13-04"),
		"a column that is no date":     {"period": map[string]any{"column": "customer", "from": "2026-01-01", "to": "2026-01-02"}},
		"a column that is a code":      {"period": map[string]any{"column": "cpf", "from": "2026-01-01", "to": "2026-01-02"}},
		"a column that is not there":   {"period": map[string]any{"column": "nothing", "from": "2026-01-01", "to": "2026-01-02"}},
		"no column":                    {"period": map[string]any{"from": "2026-01-01", "to": "2026-01-02"}},
	} {
		if answer := s.as(s.ana).PostJSON(at, body); answer.Status != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s", what, answer.Status, answer.Body)
		}
	}
}

func TestAMoveForgetsTheVersions(t *testing.T) {
	s := open(t, nil)
	table := s.make(nil)
	first := s.show(table).LastRun
	s.exec(s.source, "UPDATE orders SET customer = 'other', updated_at = '2026-01-05 10:00:00'")
	s.copy(table, nil)
	if got := s.may(table); got != "changed false, whole true" {
		t.Fatalf("before the move it offers %s", got)
	}
	s.client.Travel(time.Minute)
	if err := lakes.Move(s.client.Context(), lake.ToStore, func(string, *lake.Moved) {}); err != nil {
		t.Fatal(err)
	}
	if got := s.may(table); strings.Contains(got, "true") {
		t.Errorf("after the move it still offers %s", got)
	}
	s.back(s.eva, table, first.ULID, http.StatusConflict)
}

// A rule is about what somebody reads now, whichever version of the table that is.
func TestAnEarlierVersionFollowsTheRulesOfNow(t *testing.T) {
	s := open(t, nil)
	table := s.make(nil)
	first := s.show(table).LastRun
	s.exec(s.source, "UPDATE orders SET customer = 'Zoe', updated_at = '2026-01-05 10:00:00' WHERE customer = 'Bia'")
	s.copy(table, nil)
	s.lend(s.eva)
	inspection := made + "/" + s.generate(nil).ULID + "/inspection"
	s.as(s.eva).Get(inspection).AssertOK()

	ctx := tenant.WithOrganization(s.client.Context(), &s.ana.Organization)
	home := s.home()
	rule := s.protect(&models.DataSourceRowRule{Mode: "filter", ColumnName: new("customer"), ColumnType: new("TEXT")})
	if err := tenant.Create(ctx, &models.DataSourceRowGrant{RowRuleID: rule.ID, UserID: &s.eva.User.ID, AllowedValues: `["Ana"]`}); err != nil {
		t.Fatal(err)
	}
	rows := func(person tests.Person) string {
		t.Helper()

		return s.as(person).Get("/api/v1/browse/tables/preview?datasource=" + home.ULID + "&table=orders").AssertOK().Body
	}
	for _, version := range []string{"Zoe", "Bia"} {
		if version == "Bia" {
			s.back(s.ana, table, first.ULID, http.StatusOK)
		}
		if all := rows(s.ana); !strings.Contains(all, version) {
			t.Fatalf("it is not the version with %s: %s", version, all)
		}
		if some := rows(s.eva); !strings.Contains(some, `"Ana"`) || strings.Contains(some, version) {
			t.Errorf("with %s she reads %s", version, some)
		}
	}
	// How many rows there are says something of the ones that are not hers.
	s.as(s.eva).Get(inspection).AssertForbidden()
	s.as(s.ana).Get(inspection).AssertOK()
	s.back(s.eva, table, first.ULID, http.StatusNotFound)
	s.as(s.eva).Get(tables + "/" + table.ULID + "/period?column=updated_at&from=2026-01-01&to=2026-01-09").AssertNotFound()
	s.as(s.ana).Get(tables + "/" + table.ULID + "/period?column=updated_at&from=2026-01-01&to=2026-01-09").AssertOK()
}

// protect gives the source of the orders a rule, with the lake open to who has one.
func (s *shop) protect(rule *models.DataSourceRowRule) *models.DataSourceRowRule {
	s.t.Helper()
	ctx := tenant.WithOrganization(s.client.Context(), &s.ana.Organization)
	home := s.home()
	for _, source := range []*models.DataSource{&s.source, &home} {
		reviewed, err := rowaccess.Fingerprint(source)
		if err != nil {
			s.t.Fatal(err)
		}
		if err := model.Update(ctx, source, db.Values{"row_security_connection_hash": reviewed, "row_security_enabled": source == &s.source}); err != nil {
			s.t.Fatal(err)
		}
	}
	rule.DataSourceID, rule.Table = s.source.ID, "orders"
	if err := tenant.Create(ctx, rule); err != nil {
		s.t.Fatal(err)
	}

	return rule
}

// The lake calls a column total that has the pay of now, and then another one of the database.
func TestTheRowsThatAreThereKeepTheRulesOfWhereTheyCameFrom(t *testing.T) {
	s := open(t, nil)
	table := s.make(map[string]any{"mode": "whole", "changedColumn": nil})
	first := s.show(table).LastRun
	rule := s.protect(&models.DataSourceRowRule{Mode: "all", KnownColumns: new(`["id","customer","total","updated_at","floor"]`)})
	if err := tenant.Create(tenant.WithOrganization(s.client.Context(), &s.ana.Organization), &models.DataSourceHiddenColumn{RowRuleID: rule.ID, ColumnName: "total", Everyone: true}); err != nil {
		t.Fatal(err)
	}
	reads := func(when string, want bool) {
		t.Helper()
		page := s.as(s.eva).Get("/api/v1/browse/tables/preview?datasource=" + s.home().ULID + "&table=orders").AssertOK().Body
		if got := strings.Contains(page, `"total"`); got != want || !strings.Contains(page, `"customer"`) {
			t.Errorf("%s: she reads the total: %v, in %s", when, got, page)
		}
	}
	reads("before", false)

	s.later(table, "ALTER TABLE orders DROP COLUMN total; ALTER TABLE orders ADD COLUMN floor DECIMAL(10,2)")
	s.waits(table, "gone total floor", "new floor")
	s.engine.refuse = []lake.Failure{{Code: lake.Refused, Message: "no"}}
	s.settle(s.ana, table, "total", "join", http.StatusOK)
	s.is(table, "failed lake.engine_failed") // so the choice changed, and the rows did not
	reads("with the rows of before", false)
	s.copy(table, nil)
	s.is(table, "published")
	reads("with the rows of now", true)
	s.back(s.ana, table, first.ULID, http.StatusOK)
	s.is(table, "published")
	reads("back to the rows of before", false)
}
