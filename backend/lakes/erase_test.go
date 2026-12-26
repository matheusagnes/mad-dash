package lakes_test

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/engine/lake"
	"app/lakes"
	"app/models"
	"app/services"
	"app/tests"
)

const erasures = "/api/v1/lake/erasures"

func (s *shop) where(values ...string) lakes.Trace {
	s.t.Helper()

	return data[lakes.Trace](s.t, s.as(s.ana).PostJSON("/api/v1/lake/people/search", map[string]any{"values": values}).AssertOK())
}

func (s *shop) erase(table models.LakeTableSummary, column string, values ...string) {
	s.t.Helper()
	s.as(s.ana).PostJSON(erasures, map[string]any{
		"values": values, "places": []any{map[string]any{"tableUlid": table.ULID, "column": column}},
	}).AssertStatus(http.StatusAccepted)
}

func (s *shop) erasure() models.LakeErasureSummary {
	s.t.Helper()
	found := data[[]models.LakeErasureSummary](s.t, s.as(s.ana).Get(erasures).AssertOK())
	if len(found) == 0 {
		s.t.Fatal("nobody was erased")
	}

	return found[0]
}

func TestAPersonIsErasedAndDoesNotComeBack(t *testing.T) {
	s := open(t, nil)
	table := s.show(s.make(nil))

	// The table has a code in the place of the document, and it is found with its dots or without them.
	found := s.where("52998224725")
	if len(found.Places) != 1 || found.Places[0].Column != "cpf" || found.Places[0].Rows != 1 || !found.Places[0].Sure || found.Places[0].Table != "Orders" {
		t.Fatalf("she is in %+v", found)
	}
	// A masked email is the one of many people, so nobody is found by it. A name is only maybe hers.
	if found := s.where("ana@example.com", "ana"); len(found.Places) != 1 || found.Places[0].Column != "customer" || found.Places[0].Sure {
		t.Errorf("she is in %+v", found)
	}
	s.has("customer", "<nil> Ana Bia")

	s.erase(table, "cpf", "529.982.247-25")
	if done := s.erasure(); done.Status != models.LakeErased || done.Columns[0].Rows != 1 || *done.By != s.ana.User.Name || done.FinishedAt == nil {
		t.Fatalf("%+v", done)
	}
	s.has("customer", "<nil> Bia")
	if rows := *s.show(table).Rows; rows != 2 {
		t.Errorf("the table has %d rows", rows)
	}
	if kept, err := model.Query[models.LakeErasure]().First(s.client.Context()); err != nil || kept.Sealed != nil || strings.Contains(fmt.Sprint(kept.Signs), "52998224725") || strings.Contains(fmt.Sprint(kept.Signs), "529.982") {
		t.Errorf("who it was is still written: %+v (%v)", kept, err)
	}

	// Her row is still in the database of the customer, and changes.
	s.exec(s.source, `UPDATE orders SET customer = 'Ana again', updated_at = '2026-01-09 10:00:00' WHERE id = 1;
		INSERT INTO orders (id, customer, cpf, updated_at) VALUES (9, 'Ana once more', '529.982.247-25', '2026-01-09 11:00:00'), (10, 'Caio', '111.111.111-11', '2026-01-09 11:00:00')`)
	s.copy(table, nil)
	s.has("customer", "<nil> Bia Caio")
	s.copy(table, map[string]any{"whole": true})
	s.has("customer", "<nil> Bia Caio")
	s.client.Travel(8 * 24 * time.Hour)
	s.copy(table, nil)
	for range 5 {
		s.wake()
	}
	s.is(table, "published")
	s.has("customer", "<nil> Bia Caio")

	// Not even with the table chosen again.
	s.as(s.ana).Delete(tables + "/" + table.ULID).AssertNoContent()
	s.show(s.make(nil))
	s.has("customer", "<nil> Bia Caio")
}

// What a copy had read before does not arrive after her.
func TestTheCopiesThatWereGoingOnBeginAgain(t *testing.T) {
	s := open(t, map[string]string{"MD_LAKE_PART_ROWS": "1"})
	table := s.make(nil)
	for range 10 {
		s.wake()
	}
	s.is(table, "published")
	s.copy(table, map[string]any{"whole": true})
	s.is(table, "reading")
	before := s.show(table).LastRun.ULID
	s.client.Travel(time.Second)
	s.erase(table, "id", "1")
	for range 10 {
		s.wake()
	}
	if last := s.show(table).LastRun; last.ULID == before || last.Status != models.LakePublished {
		t.Errorf("the copy from before went on: %+v", last)
	}
	s.has("customer", "<nil> Bia")
	if files := s.engine.files(); len(files) > 0 {
		t.Errorf("there are files left: %v", files)
	}
}

func TestErasingThatFailsIsAskedAgain(t *testing.T) {
	s := open(t, nil)
	table := s.show(s.make(nil))
	s.engine.refuse = slices.Repeat([]lake.Failure{{Code: lake.Left, Message: "a file"}}, 6)
	s.erase(table, "id", "1")
	for range 10 {
		s.client.Travel(10 * time.Minute)
		s.wake()
	}
	failed := s.erasure()
	if failed.Status != models.LakeNotErased || *failed.Error != "lake.something_left" {
		t.Fatalf("%+v", failed)
	}
	s.has("customer", "<nil> Ana Bia")
	s.as(s.bia).PostJSON(erasures+"/"+failed.ULID+"/again", nil).AssertNotFound()
	s.as(s.ana).PostJSON(erasures+"/"+failed.ULID+"/again", nil).AssertStatus(http.StatusAccepted)
	if done := s.erasure(); done.Status != models.LakeErased {
		t.Fatalf("%+v", done)
	}
	s.has("customer", "<nil> Bia")
	s.as(s.ana).PostJSON(erasures+"/"+failed.ULID+"/again", nil).AssertStatus(http.StatusConflict)
	if count, err := model.Query[models.AuditEvent]().WhereEq("action", models.LakePersonGone).Count(s.client.Context()); err != nil || count != 2 {
		t.Errorf("the trail has %d orders, %v", count, err)
	}
}

// Whoever runs the server changed APP_KEY. The codes are of the one from before.
func TestAnotherKeyDoesNotBringAPersonBack(t *testing.T) {
	s := open(t, nil)
	table := s.show(s.make(nil))
	settings := &services.From(s.client.Context()).Settings
	before := settings.Key
	coded := func() string {
		s.t.Helper()

		return s.engine.has(s.ana.Organization.ULID, "orders", "cpf")
	}
	old := coded()
	s.erase(table, "cpf", "529.982.247-25")

	settings.Key, settings.PreviousKeys = "another", []string{before}
	table = s.show(s.copy(table, nil))
	if last(table) != "published" || table.LastRun.Kind != models.LakeWhole {
		t.Errorf("codes of two keys are in one table: %s, %s", last(table), table.LastRun.Kind)
	}
	s.has("customer", "<nil> Bia")
	for _, code := range strings.Fields(coded()) {
		if code != "<nil>" && strings.Contains(old, code) {
			t.Errorf("the code %s is of the key from before", code)
		}
	}
	s.copy(table, nil)
	if again := s.show(table); again.LastRun.Kind == models.LakeWhole {
		t.Error("the whole table is copied each time")
	}

	// Without it nobody can tell who she is, so nothing is copied and nobody is looked for.
	settings.PreviousKeys = nil
	s.copy(table, map[string]any{"whole": true})
	s.is(table, "failed lake.key_unknown")
	s.has("customer", "<nil> Bia")
	owner := s.as(s.ana)
	owner.PutJSON("/api/v1/organizations/members/"+s.ana.User.ULID+"/operational-monitoring", map[string]any{"enabled": true}).AssertOK()
	if signals := owner.Get("/api/v1/organizations/current/operational-diagnostics?category=lake").AssertOK().Body; !strings.Contains(signals, "lake_key_unknown") {
		t.Errorf("nobody is told: %s", signals)
	}

	settings.Key, settings.PreviousKeys = "a third one", []string{before}
	s.as(s.ana).PostJSON("/api/v1/lake/people/search", map[string]any{"values": []string{"1"}}).AssertStatus(http.StatusConflict)
	s.copy(table, nil)
	s.is(table, "published")
	s.has("customer", "<nil> Bia")
	if found := s.where("52998224725"); len(found.Places) > 0 {
		t.Errorf("she is in %+v", found.Places)
	}

	// The list of who was erased is of no use without the key.
	settings.PreviousKeys = nil
	if _, err := lakes.Repeat(s.client.Context()); err == nil || !strings.Contains(err.Error(), "APP_PREVIOUS_KEYS") {
		t.Errorf("a backup would come back with her: %v", err)
	}
}

func TestACopyDoesNotMixTheCodesOfTwoKeys(t *testing.T) {
	s := open(t, map[string]string{"MD_LAKE_PART_ROWS": "1"})
	table := s.make(nil)
	s.wake()
	s.is(table, "reading")
	settings := &services.From(s.client.Context()).Settings
	settings.Key, settings.PreviousKeys = "another", []string{settings.Key}
	first := s.show(table).LastRun.ULID
	for range 10 {
		s.wake()
	}
	if run := s.show(table).LastRun; run.ULID == first || run.Status != models.LakePublished || run.Kind != models.LakeWhole {
		t.Errorf("%+v", run)
	}
}

func TestWhoMayEraseAPerson(t *testing.T) {
	s := open(t, nil)
	table := s.show(s.make(nil))
	key := data[struct {
		Key string `json:"key"`
	}](t, s.as(s.ana).PostJSON("/api/v1/organizations/current/api-keys", map[string]any{"name": "Server", "role": "admin"}).AssertStatus(http.StatusCreated)).Key
	search := map[string]any{"values": []string{"1"}}
	order := map[string]any{"values": []string{"1"}, "places": []any{map[string]any{"tableUlid": table.ULID, "column": "id"}}}
	for who, token := range map[string]string{"an editor": s.eva.Token, "an API key": key} {
		client := s.client.WithToken(token)
		client.PostJSON("/api/v1/lake/people/search", search).AssertForbidden()
		client.PostJSON(erasures, order).AssertForbidden()
		client.PostJSON(erasures+"/01ARZ3NDEKTSV4RRFFQ69G5FAV/again", nil).AssertForbidden()
		if status := client.Get(erasures).Status; status != http.StatusForbidden {
			t.Errorf("%s gets %d", who, status)
		}
	}
	// Another organization finds nobody, and erases nothing.
	if found := data[lakes.Trace](t, s.as(s.bia).PostJSON("/api/v1/lake/people/search", search).AssertOK()); len(found.Places) > 0 {
		t.Errorf("%+v", found)
	}
	s.as(s.bia).PostJSON(erasures, order).AssertStatus(http.StatusUnprocessableEntity)
	for _, column := range []string{"total", "email", "nothing"} {
		order["places"] = []any{map[string]any{"tableUlid": table.ULID, "column": column}}
		s.as(s.ana).PostJSON(erasures, order).AssertStatus(http.StatusUnprocessableEntity)
	}
	s.has("customer", "<nil> Ana Bia")
}

// Rules for the rows and hidden columns are for who is under an administrator: only an administrator
// asks where somebody is, and they read all of it anyway. Whoever has rules is refused before
// anything is looked for, so the answer does not say whether the person is there, nor in which column.
func TestAskingWhereSomebodyIsTellsNothingToWhoHasRules(t *testing.T) {
	s := open(t, nil)
	gil := tests.Join(t, s.client, "gil@example.com", models.Admin, &s.ana.Organization)
	s.make(nil)
	if err := model.Update(s.client.Context(), &s.source, db.Values{"row_security_enabled": true}); err != nil {
		t.Fatal(err)
	}
	rule := models.DataSourceRowRule{OrganizationID: s.ana.Organization.ID, DataSourceID: s.source.ID, Table: "orders", Mode: "filter", ColumnName: new("customer"), ColumnType: new("TEXT")}
	if err := model.Create(s.client.Context(), &rule); err != nil {
		t.Fatal(err)
	}
	hidden := models.DataSourceHiddenColumn{OrganizationID: s.ana.Organization.ID, RowRuleID: rule.ID, ColumnName: "customer", Everyone: true}
	if err := model.Create(s.client.Context(), &hidden); err != nil {
		t.Fatal(err)
	}
	ask := func(as tests.Person, value string) *webtest.Response {
		return s.as(as).PostJSON("/api/v1/lake/people/search", map[string]any{"values": []string{value}})
	}
	if found := data[lakes.Trace](t, ask(gil, "ana").AssertOK()); len(found.Places) != 1 || found.Places[0].Column != "customer" {
		t.Errorf("an administrator finds %+v", found)
	}

	// Gil is not an administrator any more, and has the rules that Eva has.
	s.as(s.ana).PatchJSON("/api/v1/organizations/members/"+gil.User.ULID, map[string]any{"role": "editor"}).AssertOK()
	s.engine.signs = nil
	for _, person := range []tests.Person{gil, s.eva} {
		there, nowhere := ask(person, "ana").AssertForbidden(), ask(person, "nobody at all").AssertForbidden()
		if there.Body != nowhere.Body || strings.Contains(there.Body, "customer") || strings.Contains(there.Body, "Orders") {
			t.Errorf("%s is told %s and %s", person.User.Email, there.Body, nowhere.Body)
		}
		s.as(person).Get(erasures).AssertForbidden()
	}
	if len(s.engine.signs) > 0 {
		t.Errorf("the lake was asked for %v", s.engine.signs)
	}
}

// A backup from before has her, and does not know that she was erased.
func TestAfterABackupEverybodyIsErasedAgain(t *testing.T) {
	s := open(t, nil)
	table := s.show(s.make(nil))
	s.erase(table, "cpf", "529.982.247-25")
	list := s.client.Command("mad-dash:lake-erasures").AssertSuccessful().Stdout
	var gone lakes.Gone
	if err := json.Unmarshal([]byte(strings.TrimSpace(list)), &gone); err != nil || strings.Contains(list, "529") || gone.Signs[0].Column != "cpf" {
		t.Fatalf("%v: %s", err, list)
	}
	if took, err := lakes.Remember(s.client.Context(), gone); took || err != nil {
		t.Errorf("one that is known was taken again (%v)", err)
	}
}
