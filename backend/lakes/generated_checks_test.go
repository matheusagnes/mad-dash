package lakes_test

import (
	"net/http"
	"testing"
)

func TestACheckHoldsATable(t *testing.T) {
	s := open(t, nil)
	s.make(nil)
	checks := []any{
		map[string]any{"kind": "rows", "limit": 1, "holds": true},
		map[string]any{"kind": "filled", "columns": []string{"customer"}, "holds": false},
	}
	sales := s.generated(s.generate(map[string]any{"checks": checks}))
	if ended(sales) != "published" || len(sales.Checks) != 2 || len(sales.LastRun.Checks) != 2 || !sales.LastRun.Checks[1].OK || sales.LastRun.Checks[0].Found != 2 {
		t.Fatalf("%s %+v", ended(sales), sales.LastRun)
	}
	s.holds("sales", "customer", "Ana Bia")

	// One that does not hold only tells.
	s.as(s.ana).PutJSON(made+"/"+sales.ULID, s.recipe(map[string]any{"checks": checks, "sql": "SELECT id, customer FROM orders"})).AssertOK()
	sales = s.generated(sales)
	if found := sales.LastRun.Checks; ended(sales) != "published" || len(found) != 2 || found[1].OK || found[1].Found != 1 || found[1].Kind != "filled" || found[1].Columns[0] != "customer" {
		t.Fatalf("%s %+v", ended(sales), sales.LastRun)
	}

	// One that holds leaves the rows of before, and who sees them as it was.
	origins := func() []int64 { return s.row("sales").Origins.V }
	before := origins()
	s.as(s.ana).PutJSON(made+"/"+sales.ULID, s.recipe(map[string]any{"checks": checks, "sql": "SELECT id, customer FROM orders WHERE total > 1000"})).AssertOK()
	sales = s.generated(sales)
	if found := sales.LastRun.Checks; ended(sales) != "failed transform.check_failed" || found[0].OK || found[0].Found != 0 {
		t.Fatalf("%s %+v", ended(sales), sales.LastRun)
	}
	s.holds("sales", "customer", "<nil> Ana Bia")
	if *sales.Rows != 3 || len(origins()) != len(before) {
		t.Errorf("the table says it has %d rows, of %v", *sales.Rows, origins())
	}
	// They are the rows of before, so they can be opened as they are.
	s.as(s.ana).PutJSON(made+"/"+sales.ULID+"/opening", map[string]any{"open": true}).AssertOK()
	s.as(s.ana).PutJSON(made+"/"+sales.ULID+"/opening", map[string]any{"open": false}).AssertOK()
	if files := s.engine.files(); len(files) > 0 {
		t.Errorf("what was held is still there: %v", files)
	}
	if again := s.again(sales, nil); ended(again) != "failed transform.check_failed" {
		t.Errorf("the second time it was %s", ended(again))
	}

	// Somebody looks and wants it as it is, this time only.
	if anyway := s.again(sales, map[string]any{"anyway": true}); ended(anyway) != "published" || anyway.LastRun.Checks[0].OK || *anyway.Rows != 0 {
		t.Errorf("%s %+v", ended(anyway), anyway.LastRun)
	}
	s.holds("sales", "customer", "")
	if again := s.again(sales, nil); ended(again) != "failed transform.check_failed" {
		t.Errorf("after it was let in, the next one was %s", ended(again))
	}
}

func TestACheckIsAboutWhatTheTableHas(t *testing.T) {
	s := open(t, nil)
	s.make(nil)
	for _, wrong := range []map[string]any{
		{"kind": "filled", "columns": []string{"nothing"}}, {"kind": "filled"}, {"kind": "unique"},
		{"kind": "rows", "columns": []string{"id"}}, {"kind": "drop", "limit": 101},
	} {
		refusedWith(t, s.as(s.ana).PostJSON(made, s.recipe(map[string]any{"checks": []any{wrong}})), http.StatusUnprocessableEntity, `"reason":"checks"`)
	}

	// A version brings its checks back.
	sales := s.generate(map[string]any{"checks": []any{map[string]any{"kind": "unique", "columns": []string{"id"}, "holds": true}}})
	s.as(s.ana).PutJSON(made+"/"+sales.ULID, s.recipe(nil)).AssertOK()
	if sales = s.generated(sales); len(sales.Checks) != 0 {
		t.Fatalf("%+v", sales.Checks)
	}
	s.as(s.ana).PostJSON(made+"/"+sales.ULID+"/versions/1/restore", nil).AssertOK()
	if sales = s.generated(sales); len(sales.Checks) != 1 || sales.Checks[0].Kind != "unique" || !sales.Checks[0].Holds {
		t.Errorf("%+v", sales.Checks)
	}
}
