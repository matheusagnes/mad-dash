package lakes_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"go.laravel.com/model"

	"app/engine/lake"
	"app/lakes"
	"app/models"
	"app/tenant"
)

const spent = `CREATE TABLE spent (account_id TEXT, account_name TEXT, day TEXT, clicks INTEGER);
	INSERT INTO spent VALUES ('111', 'Shoes', '2026-01-01', 1), ('111', 'Shoes', '2026-01-02', 2), ('222', 'Bakery', '2026-01-01', 10)`

// spending has the rows of two accounts of a service, copied once a day.
func (s *shop) spending(change map[string]any) models.LakeTableSummary {
	s.t.Helper()
	columns := []any{}
	for _, name := range []string{"account_id", "account_name", "day", "clicks"} {
		columns = append(columns, map[string]any{"name": name, "treatment": "keep"})
	}
	wish := map[string]any{"sourceTable": "spent", "label": "Spent", "mode": "whole", "changedColumn": nil, "columns": columns, "schedule": map[string]any{"kind": "daily", "hour": 3}}
	for name, value := range change {
		wish[name] = value
	}

	return s.make(wish)
}

func (s *shop) inside() context.Context {
	organization := s.ana.Organization

	return tenant.WithMembership(s.client.Context(), &models.Membership{OrganizationID: organization.ID, Organization: &organization, Role: models.Admin})
}

func (s *shop) read(account string) {
	s.t.Helper()
	if err := lakes.AccountRead(s.inside(), s.source.ID, "spent", account); err != nil {
		s.t.Fatal(err)
	}
}

func (s *shop) leaves(account string) {
	s.t.Helper()
	if err := lakes.AccountGone(s.inside(), s.source.ID, "spent", account); err != nil {
		s.t.Fatal(err)
	}
}

func (s *shop) arrivals(want int) {
	s.t.Helper()
	if count, err := model.Query[models.LakeArrival]().Count(s.client.Context()); err != nil || count != want {
		s.t.Errorf("%d arrivals wait, and not %d (%v)", count, want, err)
	}
}

func TestAnAccountBringsOnlyItsRows(t *testing.T) {
	s := open(t, nil)
	s.exec(s.source, spent)
	table := s.spending(nil)
	s.holds("spent", "clicks", "1 10 2")

	// Both changed, and one of them was read.
	s.exec(s.source, `DELETE FROM spent WHERE account_id = '111' AND clicks = 1; UPDATE spent SET clicks = clicks + 5`)
	s.read("111")
	s.holds("spent", "clicks", "10 7")
	s.is(table, "published")
	delivery := s.engine.got[len(s.engine.got)-1]
	if delivery.Of["account_id"] != "111" || delivery.Mode != lake.ModeReplace || len(s.engine.got) != 2 {
		t.Errorf("%+v", delivery)
	}
	if now := s.show(table); now.LastRun.Kind != models.LakeAccount || now.LastRun.RowsRead != 1 || *now.Rows != 2 {
		t.Errorf("%+v", now.LastRun)
	}
	if len(s.engine.tidied) > 0 {
		t.Error("the versions from before went away, and nobody left")
	}
	s.arrivals(0)
	s.read("222")
	s.holds("spent", "clicks", "15 7")

	// Another table of the source has nothing to do with it.
	if err := lakes.AccountRead(s.inside(), s.source.ID, "orders", "111"); err != nil {
		t.Fatal(err)
	}
	s.arrivals(0)
}

func TestAnAccountThatLeavesTakesItsRows(t *testing.T) {
	s := open(t, nil)
	s.exec(s.source, spent)
	table := s.spending(map[string]any{"schedule": nil})

	// Nobody asked for this table by itself, but what leaves does not wait for that.
	s.read("111")
	if len(s.engine.got) != 1 {
		t.Error("a table that is copied when somebody asks was copied")
	}
	s.exec(s.source, `DELETE FROM spent WHERE account_id = '222'; UPDATE spent SET clicks = 100`)
	s.leaves("222")
	s.holds("spent", "clicks", "1 2")
	if len(s.engine.tidied) != 1 {
		t.Errorf("the versions from before still have it: %+v", s.engine.tidied)
	}
	s.arrivals(0)

	// The last one leaves with the table.
	s.exec(s.source, `DROP TABLE spent`)
	s.leaves("111")
	s.is(table, "published")
	s.holds("spent", "clicks", "")
	if *s.show(table).Rows != 0 || len(s.engine.tidied) != 2 {
		t.Errorf("%+v", s.show(table))
	}
}

func TestWhatLeavesIsNotForgottenWhenTheLakeRefuses(t *testing.T) {
	s := open(t, nil)
	s.exec(s.source, spent)
	table := s.spending(nil)
	s.exec(s.source, `DELETE FROM spent WHERE account_id = '222'`)
	s.engine.refuse = []lake.Failure{{Code: lake.Refused, Message: "no"}}
	s.leaves("222")
	s.is(table, "failed lake.engine_failed")
	s.holds("spent", "clicks", "1 10 2")
	s.arrivals(1)
	s.client.Travel(61 * time.Minute)
	if err := lakes.Tick(s.client.Context()); err != nil {
		t.Fatal(err)
	}
	s.is(table, "published")
	s.holds("spent", "clicks", "1 2")
	s.arrivals(0)

	// Rows that only arrive are asked for again the next time that the account is read.
	s.engine.refuse = []lake.Failure{{Code: lake.Refused, Message: "no"}}
	s.read("111")
	s.is(table, "failed lake.engine_failed")
	s.arrivals(0)
}

func TestAccountsWaitForTheTableToBeFree(t *testing.T) {
	s := open(t, map[string]string{"MD_LAKE_PART_ROWS": "1"})
	s.exec(s.source, strings.Replace(spent, "account_id TEXT, account_name TEXT, day TEXT", "account_id TEXT NOT NULL, account_name TEXT, day TEXT NOT NULL", 1)+
		`; CREATE UNIQUE INDEX one ON spent (account_id, day)`)
	table := s.spending(nil)
	for range 10 {
		s.wake()
	}
	s.is(table, "published")
	s.exec(s.source, `UPDATE spent SET clicks = clicks + 5`)
	s.read("111")
	s.is(table, "reading")
	s.exec(s.source, `DELETE FROM spent WHERE account_id = '222'`)
	s.leaves("222")
	s.read("111")
	s.arrivals(2)
	for range 30 {
		s.wake()
	}
	s.arrivals(0)
	s.is(table, "published")
	s.holds("spent", "clicks", "6 7")
}

func TestWithoutKnowingWhoseARowIsAllOfThemComeAgain(t *testing.T) {
	s := open(t, nil)
	s.exec(s.source, spent)
	column := func(name, treatment string) map[string]any {
		return map[string]any{"name": name, "treatment": treatment}
	}
	table := s.spending(map[string]any{"columns": []any{column("account_id", "leave_out"), column("day", "keep"), column("clicks", "keep")}})
	s.exec(s.source, `UPDATE spent SET clicks = clicks + 5`)
	s.read("111")
	s.holds("spent", "clicks", "15 6 7")
	if kind := s.show(table).LastRun.Kind; kind != models.LakeWhole {
		t.Errorf("it was %s", kind)
	}
	s.exec(s.source, `DELETE FROM spent WHERE account_id = '222'`)
	s.leaves("222")
	s.holds("spent", "clicks", "6 7")
	if len(s.engine.tidied) != 1 {
		t.Errorf("the versions from before still have it: %+v", s.engine.tidied)
	}
}

func TestAColumnThatIsNotReadAnyMoreLeavesTheLake(t *testing.T) {
	s := open(t, nil)
	s.exec(s.source, spent)
	s.spending(nil)
	s.exec(s.source, `UPDATE spent SET account_name = NULL`)
	for column, tidied := range map[string]int{"email": 0, "account_name": 1} {
		s.engine.tidied = nil
		if err := lakes.ColumnGone(s.inside(), s.source.ID, "spent", column); err != nil {
			t.Fatal(err)
		}
		if len(s.engine.tidied) != tidied {
			t.Errorf("%s: %+v", column, s.engine.tidied)
		}
	}
	s.holds("spent", "account_name", "<nil> <nil> <nil>")
}

// Without accounts in it, a table loses the column itself. Whoever chose that does not have to decide
// it again, and the other columns stay.
func TestAColumnThatLeftItsTableWaitsForNobody(t *testing.T) {
	s := open(t, nil)
	s.exec(s.source, spent)
	table := s.spending(nil)
	s.exec(s.source, `ALTER TABLE spent DROP COLUMN account_name`)
	if err := lakes.ColumnGone(s.inside(), s.source.ID, "spent", "account_name"); err != nil {
		t.Fatal(err)
	}
	s.holds("spent", "account_name", "<nil> <nil> <nil>")
	s.holds("spent", "clicks", "1 10 2")
	s.waits(table)
	s.is(s.later(table, `UPDATE spent SET clicks = clicks + 5`), "published")
	s.holds("spent", "clicks", "15 6 7")
	s.waits(table)
}
