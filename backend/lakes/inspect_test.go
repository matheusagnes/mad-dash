package lakes_test

import (
	"database/sql/driver"
	"fmt"
	"hash/fnv"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"modernc.org/sqlite"

	"app/engine/transform"
	"app/models"
	"app/transforms"
)

// What the real engine has and SQLite does not, for the queries of an inspection.
func init() {
	sqlite.MustRegisterDeterministicScalarFunction("epoch", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		words, _ := args[0].(string)
		at, err := time.Parse(time.DateTime, words)
		if err != nil {
			return nil, nil
		}

		return float64(at.Unix()), nil
	})
	sqlite.MustRegisterDeterministicScalarFunction("hash", -1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		sum := fnv.New32a()
		for _, arg := range args {
			fmt.Fprint(sum, arg, " ")
		}

		return int64(sum.Sum32()), nil
	})
}

var sampling = regexp.MustCompile(`using sample reservoir\((\d+) rows\) repeatable \(1\)`)

func inSQLite(query string) string { return sampling.ReplaceAllString(query, "limit $1") }

const joined = `SELECT o.id, o.customer AS who, o.total, p.code, o.total * 2 AS twice, o.updated_at FROM orders o LEFT JOIN people p ON p.name = o.customer`

// joins has a table made of five orders and of four people, where two have the same name.
func (s *shop) joins() models.TransformSummary {
	s.t.Helper()
	s.exec(s.source, `INSERT INTO orders (id, customer, total, updated_at) VALUES (4, 'Ana', 30, '2026-01-04 10:00:00'), (5, 'Caio', 40, '2026-01-05 10:00:00')`)
	s.make(nil)
	s.generate(map[string]any{"name": "people", "label": "People", "sql": `SELECT 'Ana' AS name, 1 AS code UNION ALL SELECT 'Bia', 2 UNION ALL SELECT 'Ana', 99 UNION ALL SELECT 'Zoe', 100`})

	return s.generated(s.generate(map[string]any{"sql": joined}))
}

func (s *shop) inspect(one models.TransformSummary) transforms.Inspection {
	s.t.Helper()

	return data[transforms.Inspection](s.t, s.as(s.ana).Get(made+"/"+one.ULID+"/inspection").AssertOK())
}

func columnOf(t *testing.T, seen transforms.Inspection, name string) transforms.InspectedColumn {
	t.Helper()
	for _, column := range seen.Columns {
		if column.Name == name {
			return column
		}
	}
	t.Fatalf("there is no column %s in %+v", name, seen.Columns)

	return transforms.InspectedColumn{}
}

func TestAnInspectionTellsWhatCameOut(t *testing.T) {
	s := open(t, nil)
	sales := s.joins()
	seen := s.inspect(sales)
	if seen.Query != transforms.QueryRead || seen.Problem != nil || seen.SampledRows != nil || seen.OtherJoins != 0 || seen.HiddenColumns+seen.MoreColumns != 0 {
		t.Fatalf("got %+v", seen)
	}
	if len(seen.From) != 2 || seen.From[0].Name != "orders" || *seen.From[0].Rows != 5 || seen.From[1].Name != "people" || seen.From[1].Columns != 2 || *seen.Table.Rows != 7 || seen.Table.Columns != 6 {
		t.Errorf("it is made of %+v, and is %+v", seen.From, seen.Table)
	}

	who := columnOf(t, seen, "who")
	if who.Rows != 7 || who.EmptyPercent != 14.3 || who.Distinct != 3 || len(who.Common) != 3 || who.Common[0] != (transforms.CommonValue{Value: "Ana", Rows: 4}) || who.Min != nil {
		t.Errorf("who is %+v", who)
	}
	if from := who.Origin; from == nil || from.Table != "orders" || from.Column != "customer" || from.Filled == nil || from.Filled.Rows != 5 || from.Filled.EmptyPercent != 20 || from.Filled.Distinct != 3 {
		t.Errorf("who came from %+v", from)
	}
	if total := columnOf(t, seen, "total"); *total.Min != "10.5" || !strings.HasPrefix(*total.Max, "40") || total.Origin == nil {
		t.Errorf("total is %+v", total)
	}
	if twice := columnOf(t, seen, "twice"); twice.Origin != nil {
		t.Errorf("twice is no column of another table, and came from %+v", twice.Origin)
	}

	if len(seen.Joins) != 1 || seen.Joins[0].Found == nil {
		t.Fatalf("the joins are %+v", seen.Joins)
	}
	if on := seen.Joins[0].On; len(on) != 1 || on[0] != (transform.Pair{Left: "customer", Right: "name"}) {
		t.Errorf("it compares %+v", on)
	}
	want := transforms.JoinedFound{
		Left:  transforms.JoinedSide{Rows: 5, Empty: 1, Matched: 3, Many: 2, Most: 2},
		Right: transforms.JoinedSide{Rows: 4, Matched: 3, Many: 2, Most: 2},
		After: 7, OneIn: 1,
	}
	if got := *seen.Joins[0].Found; got != want {
		t.Errorf("the join found %+v, and not %+v", got, want)
	}
}

func TestAnInspectionIsKeptUntilATableIsPublished(t *testing.T) {
	s := open(t, nil)
	sales := s.joins()
	asked := func() int {
		t.Helper()
		before := s.engine.questions
		s.inspect(sales)

		return s.engine.questions - before
	}
	// One for its columns, one for its join, and one for each table that they came from.
	if first, again := asked(), asked(); first != 4 || again != 0 {
		t.Errorf("it asked %d times, and then %d", first, again)
	}
	s.exec(s.source, `UPDATE orders SET customer = 'Bia', updated_at = '2026-01-06 10:00:00' WHERE id = 5`)
	s.copy(models.LakeTableSummary{ULID: s.row("orders").ULID}, nil)
	seen := s.inspect(sales)
	if !seen.From[0].Newer || seen.From[1].Newer || seen.Joins[0].Found.Left.Matched != 4 {
		t.Errorf("got %+v and %+v", seen.From, seen.Joins[0].Found)
	}
}

func TestAnInspectionOfALargeTableSaysThatItIsASample(t *testing.T) {
	s := open(t, map[string]string{"MD_INSPECT_ROWS": "100", "MD_INSPECT_COLUMNS": "2"})
	s.exec(s.source, `DELETE FROM orders; WITH RECURSIVE n (i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 400)
		INSERT INTO orders (id, customer, total, updated_at) SELECT i, 'c' || (i % 50), i, datetime('2026-01-01', '+' || i || ' hours') FROM n`)
	s.make(nil)
	s.generate(map[string]any{"name": "few", "label": "Few", "sql": "SELECT id AS code, updated_at AS day FROM orders WHERE id <= 60"})
	seen := s.inspect(s.generate(map[string]any{"sql": "SELECT o.id, o.updated_at, o.total FROM orders o LEFT JOIN orders p ON p.id = o.id"}))
	if seen.SampledRows == nil || *seen.SampledRows != 100 || seen.MoreColumns != 1 || len(seen.Columns) != 2 {
		t.Fatalf("got %+v", seen)
	}
	if id := columnOf(t, seen, "id"); id.Rows != 100 || id.Origin.SampledRows == nil || len(id.Spread) != 12 || len(id.Common) != 0 {
		t.Errorf("id is %+v", id)
	}
	// Each side reads the same values, so all of them find their pair.
	if found := seen.Joins[0].Found; found.OneIn != 4 || found.Left.Rows != 400 || found.Left.Matched != 400 || found.Left.Many != 0 {
		t.Errorf("the join found %+v", found)
	}

	few := s.inspect(s.generate(map[string]any{"name": "same", "label": "Same", "sql": "SELECT code, day FROM few"}))
	if few.SampledRows != nil {
		t.Errorf("all of the rows were read, and it says %d", *few.SampledRows)
	}
	code := columnOf(t, few, "code")
	if len(code.Spread) != 12 || code.Spread[0].From != 1.0 || code.Spread[11].To != 60.0 {
		t.Fatalf("code is spread as %+v", code.Spread)
	}
	for at, part := range code.Spread {
		if part.Rows != 5 { // the highest value is in the last part, and not in one of its own
			t.Errorf("part %d has %d rows", at, part.Rows)
		}
	}
}

func TestAnInspectionSaysWhatItDoesNotKnow(t *testing.T) {
	s := open(t, nil)
	s.joins()
	unknown := func(name, sql string) (transforms.Inspection, string) {
		t.Helper()
		seen := s.inspect(s.generate(map[string]any{"name": name, "label": name, "sql": sql}))
		if len(seen.Joins) == 0 || seen.Joins[0].Unknown == nil {
			return seen, ""
		}

		return seen, *seen.Joins[0].Unknown
	}
	for name, one := range map[string][2]string{
		"ranges": {"SELECT o.id FROM orders o JOIN people p ON p.code > o.id", "condition"},
		"every":  {"SELECT o.id FROM orders o CROSS JOIN people p", "cross"},
		"types":  {"SELECT o.id FROM orders o JOIN people p ON p.code = o.customer", "types"},
		"part":   {"SELECT o.id FROM orders o JOIN (SELECT max(code) AS code FROM people) p ON p.code = o.id", "part"},
	} {
		if seen, why := unknown(name, one[0]); why != one[1] || seen.Joins[0].Found != nil {
			t.Errorf("%s: %+v", name, seen.Joins)
		}
	}
	if seen, _ := unknown("inside", "SELECT id FROM orders WHERE id IN (SELECT o.id FROM orders o JOIN people p ON p.code = o.id)"); seen.OtherJoins != 1 || len(seen.Joins) != 0 {
		t.Errorf("got %+v", seen)
	}

	// The rows are still of the query from before.
	later := s.generate(map[string]any{"name": "later", "label": "Later", "sql": joined})
	if _, err := model.Query[models.Transform]().WhereEq("ulid", later.ULID).Update(s.client.Context(), db.Values{"sql": "SELECT total AS who FROM orders"}); err != nil {
		t.Fatal(err)
	}
	if seen := s.inspect(later); seen.Query != transforms.QueryChanged || len(seen.Joins) != 0 || len(seen.From) != 0 || columnOf(t, seen, "who").Origin != nil {
		t.Errorf("got %+v", seen)
	}

	// The engine is out for one of the parts, and the others are there.
	s.engine.broken = "full join"
	later = s.generate(map[string]any{"name": "broken", "label": "Broken", "sql": strings.Replace(joined, "LEFT", "INNER", 1)})
	if _, err := model.Query[models.LakeTable]().WhereEq("name", "broken").Update(s.client.Context(), db.Values{"published_at": time.Now()}); err != nil {
		t.Fatal(err)
	}
	if seen := s.inspect(later); len(seen.Columns) != 6 || seen.Joins[0].Unknown == nil || !strings.HasPrefix(*seen.Joins[0].Unknown, "query.") {
		t.Errorf("got %+v", seen.Joins)
	}
}

func TestAnInspectionLeavesOutWhatIsNotShown(t *testing.T) {
	s := open(t, nil)
	sales := s.joins()
	hide := func(table, column string) {
		t.Helper()
		if err := model.Create(s.client.Context(), &models.ColumnMetadata{OrganizationID: s.ana.Organization.ID, DataSourceID: s.home().ID, Table: table, Column: column, Hidden: true}); err != nil {
			t.Fatal(err)
		}
	}
	hide("sales", "total")
	hide("orders", "customer")
	response := s.as(s.ana).Get(made + "/" + sales.ULID + "/inspection").AssertOK()
	seen := data[transforms.Inspection](t, response)
	if seen.HiddenColumns != 1 || strings.Contains(response.Body, `"total"`) || columnOf(t, seen, "who").Origin != nil {
		t.Errorf("got %s", response.Body)
	}
	if join := seen.Joins[0]; join.Found != nil || join.Unknown == nil || *join.Unknown != "hidden" || len(join.On) != 0 {
		t.Errorf("the join is %+v", join)
	}
}

// Whoever may not open the table gets no number of it, by name, by count or by value.
func TestAnInspectionIsForWhoMayOpenTheTable(t *testing.T) {
	s := open(t, nil)
	sales := s.joins()
	at := made + "/" + sales.ULID + "/inspection"
	nothing := func(who, body string, status, want int) {
		t.Helper()
		if status != want {
			t.Errorf("%s got %d", who, status)
		}
		for _, word := range []string{"Ana", "distinct", "customer", "orders", "rows"} {
			if strings.Contains(body, word) {
				t.Errorf("%s reads %q in %s", who, word, body)
			}
		}
	}
	eva := s.as(s.eva).Get(at)
	nothing("an editor without the permission", eva.Body, eva.Status, http.StatusForbidden)
	bia := s.as(s.bia).Get(at)
	nothing("another organization", bia.Body, bia.Status, http.StatusNotFound)
	s.client.Get(at).AssertStatus(http.StatusUnauthorized)

	s.lend(s.eva)
	s.as(s.eva).Get(at).AssertOK()
	s.as(s.ana).PutJSON("/api/v1/datasources/"+s.source.ULID+"/access", map[string]any{"restricted": true, "grants": []any{}}).AssertOK()
	eva = s.as(s.eva).Get(at)
	nothing("who does not see the origin", eva.Body, eva.Status, http.StatusForbidden)
	s.as(s.ana).PutJSON("/api/v1/datasources/"+s.source.ULID+"/access", map[string]any{"restricted": false, "grants": []any{}}).AssertOK()
	s.as(s.eva).Get(at).AssertOK()
	if err := model.Update(s.client.Context(), &s.source, db.Values{"row_security_enabled": true}); err != nil {
		t.Fatal(err)
	}
	eva = s.as(s.eva).Get(at)
	nothing("who has rules for the rows of the origin", eva.Body, eva.Status, http.StatusForbidden)
}

func TestATableThatWasNotMadeIsNotInspected(t *testing.T) {
	s := open(t, nil)
	s.make(nil)
	sales := s.generate(nil)
	if _, err := model.Query[models.LakeTable]().WhereEq("name", "sales").Update(s.client.Context(), db.Values{"published_at": nil}); err != nil {
		t.Fatal(err)
	}
	refusedWith(t, s.as(s.ana).Get(made+"/"+sales.ULID+"/inspection"), http.StatusConflict, "transform.invalid", "empty")
}
