package lakes_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/mail"
	"go.laravel.com/mailtest"

	"app/engine/lake"
	"app/mails"
	"app/models"
	"app/tests"
)

func (s *shop) settle(as tests.Person, table models.LakeTableSummary, column, decision string, want int) {
	s.t.Helper()
	s.client.Travel(time.Minute)
	answer := s.as(as).PostJSON(tables+"/"+table.ULID+"/changes", map[string]any{"column": column, "decision": decision})
	if answer.Status != want {
		s.t.Errorf("%s of %s gives %d and not %d: %s", decision, column, answer.Status, want, answer.Body)
	}
}

// later is another day, when what is remembered of the source is too old, and copies the table.
func (s *shop) later(table models.LakeTableSummary, statement string) models.LakeTableSummary {
	s.t.Helper()
	s.exec(s.source, statement)
	s.client.Travel(25 * time.Hour)

	return s.show(s.copy(table, nil))
}

func (s *shop) waits(table models.LakeTableSummary, want ...string) {
	s.t.Helper()
	got := []string{}
	for _, change := range s.show(table).Changes {
		got = append(got, strings.TrimSpace(change.Kind+" "+change.Name+" "+change.Like))
	}
	if !slices.Equal(got, want) {
		s.t.Errorf("%q wait for a decision, and not %q", got, want)
	}
}

func TestANewColumnWaitsForSomebody(t *testing.T) {
	s := open(t, nil)
	table := s.make(nil)
	s.waits(table)
	table = s.later(table, `ALTER TABLE orders ADD COLUMN coupon TEXT; ALTER TABLE orders ADD COLUMN note TEXT;
		UPDATE orders SET coupon = 'X' || id, note = 'ana' || id || '@example.com'`)
	s.is(table, "published")
	s.has("coupon", "<nil> <nil> <nil>")
	s.waits(table, "new coupon", "new note")

	// Its name says nothing, and its values do.
	s.settle(s.ana, table, "note", "copy", http.StatusUnprocessableEntity)
	s.settle(s.ana, table, "note", "keep", http.StatusUnprocessableEntity)
	s.settle(s.ana, table, "total", "remove", http.StatusUnprocessableEntity)
	s.settle(s.eva, table, "coupon", "copy", http.StatusOK)
	s.has("coupon", "X1 X2 X3")
	s.waits(table, "new note")
	before := s.show(table).LastRun.ULID
	s.settle(s.eva, table, "note", "leave_out", http.StatusOK)
	s.waits(table)
	if s.show(table).LastRun.ULID != before {
		t.Error("nothing changed in the lake, and all of it was copied")
	}
	s.waits(s.later(table, "UPDATE orders SET note = 'other'"))
	s.has("note", "<nil> <nil> <nil>")
}

func TestATypeThatDoesNotFitStopsTheCopy(t *testing.T) {
	for _, change := range []map[string]any{nil, {"mode": "whole", "changedColumn": nil}} {
		s := open(t, nil)
		table := s.make(change)
		// More digits are only a larger place.
		table = s.later(table, `ALTER TABLE orders DROP COLUMN total; ALTER TABLE orders ADD COLUMN total DECIMAL(20,4); UPDATE orders SET total = 7`)
		s.is(table, "published")
		s.waits(table)

		s.exec(s.source, "UPDATE orders SET updated_at = '2026-02-01 10:00:00'")
		table = s.later(table, `ALTER TABLE orders DROP COLUMN total; ALTER TABLE orders ADD COLUMN total TEXT; UPDATE orders SET total = 'ten'`)
		s.is(table, "failed lake.types_changed")
		s.waits(table, "type total")
		if got := s.engine.has(s.ana.Organization.ULID, "orders", "total"); strings.Contains(got, "ten") {
			t.Errorf("the lake has %s", got)
		}
		s.settle(s.eva, table, "total", "keep", http.StatusUnprocessableEntity)
		s.settle(s.eva, table, "total", "accept", http.StatusOK)
		s.is(s.show(table), "published")
		s.has("total", "ten ten ten")
		s.waits(table)
	}
}

func TestAColumnThatGoesAwayStaysEmptyOrLeaves(t *testing.T) {
	for _, decision := range []string{"keep", "remove"} {
		s := open(t, nil)
		table := s.make(nil)
		table = s.later(table, `ALTER TABLE orders DROP COLUMN customer; INSERT INTO orders (id, updated_at) VALUES (4, '2026-01-04 10:00:00')`)
		s.is(table, "failed lake.source_changed")
		s.has("customer", "<nil> Ana Bia")
		s.waits(table, "gone customer")

		s.settle(s.eva, table, "customer", "join", http.StatusUnprocessableEntity)
		s.settle(s.eva, table, "customer", decision, http.StatusOK)
		s.is(table, "published")
		s.has("id", "1 2 3 4")
		if want := "<nil> <nil> Ana Bia"; decision == "keep" {
			s.has("customer", want)
		}
		s.waits(table)
		kept := slices.ContainsFunc(s.show(table).Columns, func(column lake.Column) bool { return column.Name == "customer" })
		if kept != (decision == "keep") {
			t.Errorf("after %s the column is there: %v", decision, kept)
		}
		// Whoever changes something else does not take it out by that.
		s.as(s.eva).PutJSON(tables+"/"+table.ULID, s.wish(map[string]any{"label": "Sales", "columns": []any{
			map[string]any{"name": "id", "treatment": "keep"}, map[string]any{"name": "updated_at", "treatment": "keep"},
		}})).AssertOK()
		has := slices.ContainsFunc(s.show(table).Columns, func(column lake.Column) bool { return column.Name == "customer" })
		if has != (decision == "keep") {
			t.Errorf("after %s and another choice the column is there: %v", decision, has)
		}
		s.waits(table)
	}
}

func TestPeopleAreToldOnceOfWhatStoppedACopy(t *testing.T) {
	s := open(t, nil)
	table := s.make(nil) // of Ana, and Eva is not an administrator
	emails := mailtest.New(s.client)
	s.later(table, "ALTER TABLE orders ADD COLUMN coupon TEXT")
	emails.AssertQueuedTimes[mails.Account](0)

	s.later(table, "ALTER TABLE orders DROP COLUMN customer")
	emails.AssertQueuedTimes[mails.Account](1)
	emails.AssertQueued(func(m mails.Account, _ mail.QueuedEmail) bool {
		return strings.Contains(m.Subject, "Orders") && strings.Contains(m.Text[0], "customer") && strings.HasSuffix(m.URL, "/lake/"+table.ULID)
	})
	s.later(table, "UPDATE orders SET total = 1")
	emails.AssertQueuedTimes[mails.Account](1)
	s.later(table, "ALTER TABLE orders DROP COLUMN total")
	emails.AssertQueuedTimes[mails.Account](2)

	s.settle(s.ana, table, "customer", "remove", http.StatusOK)
	emails.AssertQueuedTimes[mails.Account](2)
	s.settle(s.ana, table, "total", "remove", http.StatusOK)
	s.is(table, "published")

	// After it worked, the same thing is news again.
	s.later(table, "ALTER TABLE orders RENAME TO away")
	emails.AssertQueuedTimes[mails.Account](3)
	s.later(table, "ALTER TABLE away RENAME TO orders")
	s.is(table, "published")
	s.later(table, "ALTER TABLE orders RENAME TO away")
	emails.AssertQueuedTimes[mails.Account](4)
}

func TestAColumnWithAnotherNameGoesOn(t *testing.T) {
	s := open(t, nil)
	table := s.make(nil)
	table = s.later(table, "ALTER TABLE orders RENAME COLUMN customer TO client")
	s.waits(table, "gone customer client", "new client")
	s.settle(s.eva, table, "customer", "join", http.StatusOK)
	s.waits(table)
	s.has("customer", "<nil> Ana Bia")

	// It is still the same one after somebody chooses the columns again, and for what changes.
	s.as(s.eva).PutJSON(tables+"/"+table.ULID, s.wish(map[string]any{"label": "Sales"})).AssertOK()
	s.waits(table)
	table = s.later(table, "UPDATE orders SET client = 'Caio', updated_at = '2026-01-05 10:00:00' WHERE id = 3")
	s.is(table, "published")
	s.has("customer", "Ana Bia Caio")

	// Without the date of change nothing can be copied until somebody says which one it is.
	table = s.later(table, "ALTER TABLE orders RENAME COLUMN updated_at TO changed_at")
	s.is(table, "failed lake.source_changed")
	s.waits(table, "gone updated_at changed_at", "new changed_at")
	s.settle(s.eva, table, "updated_at", "remove", http.StatusUnprocessableEntity)
	s.settle(s.eva, table, "updated_at", "join", http.StatusOK)
	s.is(s.show(table), "published")
	table = s.later(table, "UPDATE orders SET client = 'Davi', changed_at = '2026-01-06 10:00:00' WHERE id = 1")
	s.has("customer", "Bia Caio Davi")
	if kind := s.engine.got[len(s.engine.got)-1].Mode; kind == "replace" {
		t.Error("it read all of it again")
	}
}

func TestATableThatGoesAwayStaysInTheLake(t *testing.T) {
	s := open(t, nil)
	table := s.later(s.make(nil), "ALTER TABLE orders RENAME TO sales")
	s.is(table, "failed lake.table_gone")
	s.has("customer", "<nil> Ana Bia")
}

func TestADecisionWaitsForTheCopyThatIsGoingOn(t *testing.T) {
	s := open(t, nil)
	table := s.later(s.make(nil), "ALTER TABLE orders ADD COLUMN coupon TEXT")
	s.engine.during = func() {
		s.settle(s.ana, table, "coupon", "leave_out", http.StatusConflict)
	}
	s.copy(table, map[string]any{"whole": true})
	s.waits(table, "new coupon")
}
