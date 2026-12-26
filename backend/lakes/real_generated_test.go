package lakes_test

import (
	"math"
	"net/http"
	"testing"

	"go.laravel.com/model"

	"app/lakes"
	"app/models"
	"app/transforms"
)

func (p *place) generate(name, sql string, more map[string]any) models.TransformSummary {
	p.t.Helper()
	home, err := model.Query[models.DataSource]().WhereEq("organization_id", p.ana.Organization.ID).WhereEq("engine", models.LakeEngine).First(p.client.Context())
	if err != nil {
		p.t.Fatal(err)
	}
	made := data[models.TransformSummary](p.t, p.as().PostJSON(made, merged(map[string]any{
		"dataSourceUlid": home.ULID, "name": name, "label": name, "mode": "whole", "sql": sql, "key": []string{},
	}, more)).AssertStatus(http.StatusCreated))

	return p.generated(made)
}

func (p *place) generated(one models.TransformSummary) models.TransformSummary {
	p.t.Helper()

	return data[models.TransformSummary](p.t, p.as().Get(made+"/"+one.ULID).AssertOK())
}

func (p *place) again(one models.TransformSummary) models.TransformSummary {
	p.t.Helper()
	p.as().PostJSON(made+"/"+one.ULID+"/runs", nil).AssertOK()

	return p.generated(one)
}

// What DuckDB answers goes back to it as it was, whatever the type.
func TestAGeneratedTableHasTheValuesOfItsQuery(t *testing.T) {
	d := databases(t)[0]
	d.grow(t, "lake_made", 20_000)
	p := settle(t, d, nil)
	p.make("lake_made", nil)
	for name, sql := range map[string]string{
		"same": "SELECT * FROM lake_made",
		"summed": `SELECT state, count(*) AS n, sum(total) AS money, sum(id) AS huge, avg(total) AS mean, min(CAST(updated_at AS DATE)) AS day, max(updated_at) AS moment,
			max(updated_at)::TIMESTAMPTZ AS zoned, bool_or(id > 5) AS late FROM lake_made GROUP BY state`,
		"words": `SELECT 'ação "x" \ 日本 🙂' || chr(10) || 'new line' AS words, NULL AS nothing, '' AS empty, 1e300::DOUBLE AS large, (-1)::TINYINT AS small, 18446744073709551615::UBIGINT AS big`,
		"none":  "SELECT id, total, updated_at FROM lake_made WHERE id < 0",
	} {
		if one := p.generate(name, sql, nil); ended(one) != "published" {
			t.Errorf("%s: %s %v", name, ended(one), one.LastRun.Said)

			continue
		}
		both := func(sql, table string) string {
			return "(SELECT * FROM " + sql + " EXCEPT ALL SELECT * FROM " + table + ") UNION ALL (SELECT * FROM " + table + " EXCEPT ALL SELECT * FROM " + sql + ")"
		}
		if other := p.query("SELECT count(*) FROM (" + both("("+sql+")", name) + ")"); other != "0" {
			t.Errorf("%s has %s other rows", name, other)
		}
	}
	const kinds = "SELECT string_agg(DISTINCT typeof(money) || ' ' || typeof(n) || ' ' || typeof(day) || ' ' || typeof(moment) || ' ' || typeof(zoned) || ' ' || typeof(late) || ' ' || typeof(mean), ',') FROM summed"
	if got := p.query(kinds); got != "DECIMAL(38,2) BIGINT DATE TIMESTAMP TIMESTAMP WITH TIME ZONE BOOLEAN DOUBLE" {
		t.Errorf("the types are %s", got)
	}
}

func TestOnlyWhatChangedOfAGeneratedTable(t *testing.T) {
	for _, d := range databases(t) {
		t.Run(d.name, func(t *testing.T) {
			d.grow(t, "lake_made", 20_000)
			p := settle(t, d, nil)
			table := p.make("lake_made", nil)
			moment := p.generate("by_moment", "SELECT id, state, total, updated_at FROM lake_made WHERE total > 10", map[string]any{
				"mode": "changed", "changedColumn": "updated_at", "key": []string{"id"}, "overlap": 1,
			})
			number := p.generate("by_number", "WITH chosen AS (SELECT * FROM lake_made) SELECT customer, max(id) AS last FROM chosen GROUP BY customer ORDER BY 1", map[string]any{
				"mode": "changed", "changedColumn": "last", "key": []string{"customer"}, "overlap": 100,
			})
			day := p.generate("by_day", "SELECT CAST(updated_at AS DATE) AS day, count(*) AS n FROM lake_made GROUP BY 1", map[string]any{
				"mode": "changed", "changedColumn": "day", "key": []string{"day"},
			})
			d.run(t, "INSERT INTO lake_made VALUES (30001, 7, 99, 'XX', '2026-01-02 00:00:00')", "UPDATE lake_made SET state = 'YY', updated_at = '2026-01-02 00:00:01' WHERE id = 19999")
			p.copy(table, map[string]any{"whole": true})
			for name, one := range map[string]models.TransformSummary{"by_moment": moment, "by_number": number, "by_day": day} {
				if ended(one) != "published" {
					t.Fatalf("%s: %s %v", name, ended(one), one.LastRun.Said)
				}
				after := p.again(one)
				if ended(after) != "published" || after.LastRun.Kind != models.TransformChanged || after.LastRun.RowsRead == 0 || after.LastRun.RowsRead >= *after.Rows && name != "by_day" {
					t.Errorf("%s: %s, %d rows of %d, %v", name, ended(after), after.LastRun.RowsRead, *after.Rows, after.LastRun.Said)
				}
			}
			for sql, want := range map[string]string{
				"SELECT count(*), sum(id), count(*) FILTER (state IN ('XX', 'YY')) FROM by_moment": p.query("SELECT count(*), sum(id), 2 FROM lake_made WHERE total > 10"),
				"SELECT count(*), sum(last) FROM by_number":                                        p.query("SELECT count(*), sum(last) FROM (SELECT max(id) AS last FROM lake_made GROUP BY customer)"),
				"SELECT string_agg(n, ',' ORDER BY day) FROM by_day":                               p.query("SELECT string_agg(n, ',' ORDER BY day) FROM (SELECT CAST(updated_at AS DATE) AS day, count(*) AS n FROM lake_made GROUP BY 1)"),
			} {
				if got := p.query(sql); got != want {
					t.Errorf("%s\ngot  %s\nwant %s", sql, got, want)
				}
			}
		})
	}
}

// The engine looks for what is left of a person in the files too.
func TestAPersonIsErasedFromTheTablesMadeOfOthers(t *testing.T) {
	lakes.SayFarewellIn(t, 0)
	d := databases(t)[0]
	d.run(t, "DROP TABLE IF EXISTS lake_clients", "CREATE TABLE lake_clients (id BIGINT PRIMARY KEY, email VARCHAR(100), name VARCHAR(100))",
		"INSERT INTO lake_clients VALUES (1, 'aaaa.first@example.com', 'Aaaa First'), (2, 'bia@example.com', 'Bia')")
	p := settle(t, d, nil)
	table := p.make("lake_clients", nil)
	names := p.generate("names", "SELECT id, name, email AS contact FROM lake_clients", nil)
	upper := p.generate("upper", "SELECT upper(name) AS shown FROM names", nil)
	if ended(names) != "published" || ended(upper) != "published" {
		t.Fatalf("%s, %s", ended(names), ended(upper))
	}
	p.as().PostJSON(erasures, map[string]any{"values": []string{"aaaa.first@example.com"}, "places": []any{map[string]any{"tableUlid": table.ULID, "column": "email"}}}).AssertStatus(http.StatusAccepted)
	if done := data[[]models.LakeErasureSummary](t, p.as().Get(erasures).AssertOK())[0]; done.Status != models.LakeErased {
		t.Fatalf("%+v", done)
	}
	if err := transforms.Tick(p.client.Context()); err != nil {
		t.Fatal(err)
	}
	if got := p.query("SELECT shown FROM upper"); got != "BIA" {
		t.Errorf("the table made of the other has %q", got)
	}
	if got := p.query("SELECT contact FROM names"); got != "bia@example.com" {
		t.Errorf("the table has %q", got)
	}
}

// A larger table is read by a sample, and the values of a join are the same ones on both sides.
func TestAnInspectionOfTheRealEngine(t *testing.T) {
	d := databases(t)[0]
	d.grow(t, "lake_made", 20_000)
	p := settle(t, d, map[string]string{"MD_INSPECT_ROWS": "5000"})
	p.make("lake_made", nil)
	// Each of the first 5000 customers has four orders, and the ones below 1000 are here twice.
	people := p.generate("people", "SELECT i AS code, 'P' || i AS name FROM range(2500) r(i) UNION ALL SELECT i, 'again' FROM range(1000) r(i)", nil)
	if ended(people) != "published" {
		t.Fatalf("%s %v", ended(people), people.LastRun.Said)
	}
	bought := p.generate("bought", "SELECT o.id, o.state, o.updated_at AS day, p.name FROM lake_made o LEFT JOIN people p ON p.code = o.customer", nil)
	if ended(bought) != "published" {
		t.Fatalf("%s %v", ended(bought), bought.LastRun.Said)
	}
	seen := data[transforms.Inspection](t, p.as().Get(made+"/"+bought.ULID+"/inspection").AssertOK())
	if seen.Problem != nil || seen.SampledRows == nil || *seen.SampledRows != 5000 || len(seen.Joins) != 1 || seen.Joins[0].Found == nil {
		t.Fatalf("got %+v", seen)
	}
	near := func(what string, got, want, by float64) {
		t.Helper()
		if math.Abs(got-want) > by {
			t.Errorf("%s is %v, and not near %v", what, got, want)
		}
	}
	found := seen.Joins[0].Found
	if found.OneIn != 4 || found.Left.Rows != 20_000 || found.Left.Most != 2 || found.Right.Most != 4 || found.Right.Matched != found.Right.Rows {
		t.Errorf("the join found %+v", found)
	}
	near("the rows with a pair", float64(found.Left.Matched), 10_000, 1500)
	near("the rows with two", float64(found.Left.Many), 4000, 1000)
	near("the rows after it", float64(found.After), 24_000, 2000)
	near("the empty states", columnOf(t, seen, "state").EmptyPercent, 33.3, 5)
	day := columnOf(t, seen, "day")
	rows := int64(0)
	for _, part := range day.Spread {
		rows += part.Rows
		near("a part of the days", float64(part.Rows), 5000.0/12, 150)
	}
	if rows != 5000 || day.Origin == nil || day.Origin.Filled == nil {
		t.Errorf("day is %+v", day)
	}
}
