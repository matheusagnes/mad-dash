package transform

import (
	"errors"
	"slices"
	"testing"
)

func TestSinceKeepsTheStatementAsItWas(t *testing.T) {
	for _, test := range []struct{ engine, sql, want string }{
		{"lake", "SELECT day, total FROM sales;", "SELECT * FROM (SELECT day, total FROM sales\n) AS md_rows WHERE \"day\" >= :md_since"},
		{"mysql", "SELECT day FROM sales -- all", "SELECT * FROM (SELECT day FROM sales -- all\n) AS md_rows WHERE `day` >= :md_since"},
		{"pgsql", "WITH a AS (SELECT 1 AS day) SELECT day FROM a", "SELECT * FROM (WITH a AS (SELECT 1 AS day) SELECT day FROM a\n) AS md_rows WHERE \"day\" >= :md_since"},
	} {
		got, err := Since(test.sql, test.engine, "day")
		if err != nil {
			t.Fatalf("%s: %v", test.sql, err)
		}
		if got != test.want {
			t.Errorf("%s:\n got %q\nwant %q", test.sql, got, test.want)
		}
	}
}

func TestNamed(t *testing.T) {
	got, err := Named("WITH a AS (SELECT 1 AS d0) SELECT d0, 2 AS m0 FROM a ORDER BY 1", "sqlsrv", []Column{{"d0", "day"}, {"m0", "so]ld"}})
	if want := "WITH a AS (SELECT 1 AS d0) \nSELECT [d0] AS [day], [m0] AS [so]]ld] FROM (SELECT d0, 2 AS m0 FROM a \n) AS md_rows"; err != nil || got != want {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestReadsIsForTheOrderAndMentionsForWhoMaySee(t *testing.T) {
	known := []string{"orders", "people", "total"}
	sql := `SELECT sum(o.value) AS total FROM Orders o WHERE exists (SELECT 1 FROM main."people" p WHERE p.id = o.person)`
	if got := Reads(sql, "lake", known); !slices.Equal(got, []string{"orders", "people"}) {
		t.Errorf("it reads %v", got)
	}
	got, err := Mentions(sql, "lake", known)
	if err != nil || !slices.Equal(got, known) {
		t.Errorf("it mentions %v, %v", got, err)
	}
	if got, _ = Mentions(`SELECT * FROM "main.orders"`, "lake", known); !slices.Equal(got, []string{"orders"}) {
		t.Errorf("inside of quotes it mentions %v", got)
	}
}

func TestOrder(t *testing.T) {
	got, err := Order(map[string][]string{"a": {"b", "raw"}, "b": {"c"}, "c": nil, "d": {"a", "c"}})
	if err != nil || !slices.Equal(got, []string{"c", "b", "a", "d"}) {
		t.Errorf("the order is %v, %v", got, err)
	}
	for _, reads := range []map[string][]string{{"a": {"a"}}, {"a": {"b"}, "b": {"c"}, "c": {"a"}}} {
		if _, err := Order(reads); !errors.Is(err, ErrCycle) {
			t.Errorf("%v gave %v", reads, err)
		}
	}
}
