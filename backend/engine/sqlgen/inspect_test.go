package sqlgen

import (
	"errors"
	"strings"
	"testing"

	"app/engine/result"
)

func TestInspectWritesOneQueryForAllOfTheColumns(t *testing.T) {
	query, err := Inspect(EveryRow, "sales", Lake, []Inspected{
		{Name: `preço "a"`, Type: result.Number, Closely: true}, {Name: "day", Type: result.Date}, {Name: "file", Type: result.Bytes, Closely: true},
	}, 500)
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{
		`with md_rows as materialized (select "preço ""a""", "day", "file" from "sales" using sample reservoir(500 rows) repeatable (1))`,
		`select 0, 'column', count("preço ""a"""), count(distinct "preço ""a"""), cast(min("preço ""a""") as varchar), cast(max("preço ""a""") as varchar) from md_rows`,
		`select 1, 'column', count("day"), count(distinct "day"), cast(min("day") as varchar), cast(max("day") as varchar) from md_rows`,
		`select 2, 'column', count("file"), count(distinct "file"), null, null from md_rows`,
	} {
		if !strings.Contains(query.SQL, part) {
			t.Errorf("there is no %s in\n%s", part, query.SQL)
		}
	}
	// Only the first one has values and a spread.
	if n := strings.Count(query.SQL, "union all"); n != 5 {
		t.Errorf("there are %d parts more in\n%s", n, query.SQL)
	}
	if query, _ = Inspect(EveryRow, "sales", Lake, nil, 0); strings.Contains(query.SQL, "sample") {
		t.Errorf("every row is read with %s", query.SQL)
	}
}

func TestMatchesReadsTheSameValuesOnBothSides(t *testing.T) {
	match := Pairing{Left: "orders", Right: "people", LeftColumns: []string{"who", "shop"}, RightColumns: []string{"id", "shop"}, Whole: []bool{true, false}, OneIn: 8}
	query, err := Matches(EveryRow, Lake, match)
	if err != nil {
		t.Fatal(err)
	}
	const read = "k0 is not null and k1 is not null and hash(cast(k0 as bigint), k1) % 8 = 0"
	if strings.Count(query.SQL, read) != 2 || !strings.Contains(query.SQL, `select "who" as k0, "shop" as k1 from "orders"`) || !strings.Contains(query.SQL, "on l.k0 = r.k0 and l.k1 = r.k1") {
		t.Errorf("got %s", query.SQL)
	}
	match.OneIn = 1
	if query, _ = Matches(EveryRow, Lake, match); strings.Contains(query.SQL, "hash") {
		t.Errorf("every value is read with %s", query.SQL)
	}
	if _, err := Matches(EveryRow, Lake, Pairing{Left: "a", Right: "b"}); err == nil {
		t.Error("nothing is compared")
	}
}

func TestAnInspectionIsUnderTheRowsOfThePerson(t *testing.T) {
	rows, err := NewRowScope([]TableRows{{Name: "sales", Column: "shop", Values: []any{int64(7)}, Columns: []string{"shop", "total"}}, {Name: "people", All: true}})
	if err != nil {
		t.Fatal(err)
	}
	total, id := []Inspected{{Name: "total", Type: result.Number}}, []Inspected{{Name: "id", Type: result.Number}}
	query, err := Inspect(rows, "sales", Lake, total, 0)
	if err != nil || !strings.Contains(query.SQL, `where "shop"`) || len(query.Args) != 1 || query.Rows != rows {
		t.Errorf("got %+v, %v", query, err)
	}
	match := func(left, column string) error {
		_, err := Matches(rows, Lake, Pairing{Left: left, Right: "people", LeftColumns: []string{column}, RightColumns: []string{"id"}, Whole: []bool{true}})

		return err
	}
	if err := match("sales", "total"); err != nil {
		t.Error(err)
	}
	if _, err := Inspect(rows, "sales", Lake, id, 0); !errors.Is(err, ErrHidden) {
		t.Errorf("a hidden column gave %v", err)
	}
	if err := match("sales", "id"); !errors.Is(err, ErrHidden) {
		t.Errorf("a hidden column gave %v", err)
	}
	if _, err := Inspect(rows, "wages", Lake, total, 0); err == nil {
		t.Error("a table of others was read")
	}
	if err := match("wages", "id"); err == nil {
		t.Error("a table of others was read")
	}
	if _, err := Inspect(EveryRow, "sales", "pgsql", total, 0); err == nil {
		t.Error("it was written for another engine")
	}
}
