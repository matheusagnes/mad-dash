package transform

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
)

var shop = Known{
	"orders":    {"id", "customer_id", "Total", "day"},
	"customers": {"id", "name", "region_id", "code"},
	"regions":   {"id", "region_id", "name"},
	"ações":     {"id", "preço"},
}

var statements = []struct{ sql, columns, joins string }{
	{"SELECT id, o.total AS value, sum(day) AS days, o.day d FROM orders o", "d=orders.day id=orders.id value=orders.Total", ""},
	{`SELECT "ID" FROM "Orders";`, "id=orders.id", ""},
	{"SELECT preço AS p FROM ações", "p=ações.preço", ""},
	{"SELECT * FROM orders", "customer_id=orders.customer_id day=orders.day id=orders.id total=orders.Total", ""},

	{"SELECT o.id, name FROM orders o LEFT JOIN customers c ON c.id = o.customer_id AND o.id = c.code WHERE o.day > '2026'",
		"id=orders.id name=customers.name", "left orders customers customer_id=id id=code"},
	{"SELECT total FROM orders JOIN customers ON (customer_id = customers.id) FULL OUTER JOIN regions USING (region_id)",
		"total=orders.Total", "inner orders customers customer_id=id; full customers regions region_id=region_id"},
	{"SELECT a.name FROM regions a RIGHT JOIN regions b ON a.region_id = b.id", "name=regions.name", "right regions regions region_id=id"},

	// Two of them have the name, or what is there is not known.
	{"SELECT name FROM customers c JOIN regions r ON r.id = c.region_id", "", "inner customers regions region_id=id"},
	{"SELECT * FROM customers c JOIN regions r ON r.id = c.region_id", "code=customers.code", "inner customers regions region_id=id"},
	{"SELECT total FROM orders, other", "", "inner orders other ?condition"},
	{"SELECT o.total, x.y FROM orders o JOIN other x ON x.id = o.id", "total=orders.Total", "inner orders x ?part"},

	// A query inside of another one keeps what the column is.
	{"WITH some AS (SELECT id AS n, total, total * 2 AS twice FROM orders WHERE total > 1), more AS (SELECT n, twice FROM some) SELECT n AS key, twice FROM more", "key=orders.id", ""},
	{"SELECT s.total FROM (SELECT total, day FROM orders) AS s", "total=orders.Total", ""},
	{"WITH orders AS (SELECT 1 AS id) SELECT id FROM orders", "", ""},
	{"WITH a(x) AS (SELECT id FROM orders) SELECT x FROM a", "", ""},
	{"WITH RECURSIVE t AS (SELECT id FROM regions UNION ALL SELECT r.id FROM regions r JOIN t ON t.id = r.region_id) SELECT id FROM t", "", "inner regions t ?part"},
	{"WITH a AS (SELECT * FROM orders o JOIN customers c ON c.id = o.customer_id) SELECT total, id FROM a JOIN regions r ON r.id = a.region_id",
		"", "inner orders customers customer_id=id; inner a regions ?part"},
	{`SELECT "d0" AS "day" FROM (SELECT "t0"."day" AS "d0", count(*) AS "m0" FROM "orders" AS "t0" LEFT JOIN "customers" AS "t1" ON "t0"."customer_id" = "t1"."id" GROUP BY 1
) AS md_rows`, "day=orders.day", "left orders customers customer_id=id"},
	{"SELECT id FROM orders UNION ALL SELECT o.id FROM orders o JOIN customers c ON c.id = o.customer_id", "", "inner orders customers customer_id=id"},

	// Joins that say something else than equal columns of two tables.
	{"SELECT o.id FROM orders o CROSS JOIN regions", "id=orders.id", "inner orders regions ?cross"},
	{"SELECT o.id FROM orders o JOIN customers c ON c.id = o.customer_id AND c.code = 'x'", "id=orders.id", "inner orders customers ?condition"},
	{"SELECT o.id FROM orders o JOIN customers c ON c.id = o.customer_id OR c.id = o.id", "id=orders.id", "inner orders customers ?condition"},
	{"SELECT o.id FROM orders o JOIN customers c ON lower(c.id) = o.customer_id", "id=orders.id", "inner orders customers ?condition"},
	{"SELECT o.id FROM orders o JOIN customers c ON c.id >= o.customer_id", "id=orders.id", "inner orders customers ?condition"},
	{"SELECT o.id FROM orders o JOIN customers c ON c.id = c.code", "id=orders.id", "inner orders customers ?condition"},
	{"SELECT o.id FROM orders o JOIN customers c ON c.id = o.customer_id JOIN regions r ON r.id = c.region_id AND r.region_id = o.id",
		"id=orders.id", "inner orders customers customer_id=id; inner orders, customers regions ?condition"},
	{"SELECT o.id FROM orders o NATURAL JOIN regions r", "id=orders.id", "inner orders regions ?condition"},
	{"SELECT o.id FROM orders o SEMI JOIN regions r ON r.id = o.id", "id=orders.id", "inner orders regions ?kind"},

	// Where nobody looks.
	{"SELECT id FROM orders WHERE id IN (SELECT o.id FROM orders o JOIN customers c ON c.id = o.customer_id)", "id=orders.id", "+1"},
	{"SELECT id FROM (orders JOIN customers ON true) JOIN regions ON true", "", "+2"},
	{"SELECT o.id FROM orders o JOIN unnest([1]) u ON true JOIN regions r ON r.id = o.id", "", "inner orders  ?part; +1"},
	{"FROM orders SELECT id", "", ""},
	{"PIVOT orders ON day USING sum(total)", "", ""},
	{"SELECT 1", "", ""},
}

func said(reading *Reading) (columns, joins string) {
	var all []string
	for _, name := range slices.Sorted(maps.Keys(reading.Columns)) {
		place := reading.Columns[name]
		all = append(all, fmt.Sprintf("%s=%s.%s", name, place.Table, place.Column))
	}
	columns, all = strings.Join(all, " "), nil
	for _, join := range reading.Joins {
		one := fmt.Sprintf("%s %s %s", join.Kind, join.Left, join.Right)
		for _, pair := range join.On {
			one += fmt.Sprintf(" %s=%s", pair.Left, pair.Right)
		}
		if join.Unread != "" {
			one += " ?" + string(join.Unread)
		}
		all = append(all, one)
	}
	if reading.Others > 0 {
		all = append(all, fmt.Sprintf("+%d", reading.Others))
	}

	return columns, strings.Join(all, "; ")
}

func TestReadSaysOnlyWhatIsCertain(t *testing.T) {
	for _, test := range statements {
		reading, err := Read(test.sql, "lake", shop)
		if err != nil {
			t.Fatalf("%s: %v", test.sql, err)
		}
		if columns, joins := said(reading); columns != test.columns || joins != test.joins {
			t.Errorf("%s\n got %q %q\nwant %q %q", test.sql, columns, joins, test.columns, test.joins)
		}
	}
}

// A statement comes from a person, and may stop anywhere.
func TestReadStandsAPieceOfAStatement(t *testing.T) {
	for _, test := range statements {
		words := strings.Fields(strings.NewReplacer("(", " ( ", ")", " ) ", ",", " , ", ".", " . ").Replace(test.sql))
		for i := range words {
			for _, piece := range [][]string{words[:i], words[i:], slices.Delete(slices.Clone(words), i, i+1)} {
				Read(strings.Join(piece, " "), "lake", shop)
			}
		}
	}
}
