package lineage_test

import (
	"slices"
	"strings"
	"testing"

	"app/engine/lineage"
)

func TestTheTablesOfASelect(t *testing.T) {
	for _, c := range []struct{ engine, sql, want string }{
		{"pgsql", `SELECT o.id FROM orders o LEFT JOIN customers AS c ON c.id = o.customer_id INNER JOIN items i ON true`, "customers items orders"},
		{"pgsql", `SELECT * FROM orders o, customers c WHERE c.id = o.customer_id`, "customers orders"},
		{"pgsql", `SELECT * FROM "Analytics"."daily_orders" d JOIN raw . events e ON true`, "analytics.daily_orders raw.events"},
		{"sqlsrv", `SELECT * FROM [dbo].[Orders] WITH (NOLOCK)`, "dbo.orders"},
		{"mysql", `SELECT * FROM [dbo].[Orders]`, ""},
		{"bigquery", "SELECT * FROM `my-project.sales.orders`", "my-project.sales.orders"},
		{"pgsql", `SELECT * FROM a.b.c UNION SELECT * FROM ORDERS UNION ALL SELECT * FROM orders`, "a.b.c orders"},
		{"pgsql", `SELECT * FROM pedidos_região, ações`, "ações pedidos_região"},
		{"pgsql", `SELECT * FROM ONLY orders; `, "orders"},

		// Names of queries.
		{"pgsql", `WITH recent AS (SELECT * FROM orders), totals AS MATERIALIZED (SELECT * FROM recent) SELECT * FROM totals JOIN customers c ON true`, "customers orders"},
		{"pgsql", `WITH RECURSIVE tree(id, parent) AS (SELECT id, coalesce(parent, 0) FROM categories UNION ALL SELECT 1 FROM tree) SELECT * FROM tree`, "categories"},
		{"pgsql", `SELECT * FROM (SELECT id FROM orders) AS sub JOIN generate_series(1, 10) g ON true CROSS JOIN LATERAL (SELECT 1 FROM items) x`, "items orders"},

		// FROM and JOIN that read no table.
		{"pgsql", `SELECT EXTRACT(YEAR FROM day), substring(name FROM 1 FOR 3), trim(BOTH ' ' FROM status) FROM orders`, "orders"},
		{"pgsql", `SELECT coalesce((SELECT max(id) FROM items), 0) FROM orders WHERE id IN (SELECT id FROM audit) AND EXISTS (SELECT 1 FROM log)`, "audit items log orders"},
		{"pgsql", `SELECT * FROM orders WHERE status IS DISTINCT FROM previous AND a IS NOT DISTINCT FROM b`, "orders"},
		{"clickhouse", `SELECT * FROM orders ARRAY JOIN tags LEFT ARRAY JOIN labels AS l`, "orders"},
		{"bigquery", `SELECT * FROM orders AS o, o.items, UNNEST(o.tags) JOIN o.lines ON true`, "orders"},

		// Text and comments.
		{"mysql", "-- FROM ghost\n/* JOIN other */ SELECT 1 AS n # FROM third\nFROM orders", "orders"},
		{"pgsql", `SELECT 'FROM ghost', 'it''s FROM another' FROM orders`, "orders"},
		{"pgsql", `SELECT $tag$ FROM ghost $tag$ FROM public.orders`, "public.orders"},
		{"mysql", `SELECT * FROM "orders"`, ""},

		// What cannot be read.
		{"pgsql", `SELECT 'oops FROM orders`, ""},
		{"pgsql", `SELECT * FROM orders /* unterminated`, ""},
		{"pgsql", `FROM FROM FROM`, ""},
		{"pgsql", `SELECT * FROM`, ""},
		{"pgsql", ``, ""},
		{"bigquery", `SELECT * FROM my-project.sales.orders`, ""},
		{"pgsql", `SELECT * FROM {{table}}`, ""},
		{"mysql", `SELECT * FROM dual`, ""},
		{"pgsql", `SELECT * FROM a.b.c.d`, ""},
	} {
		if got := lineage.Tables(c.sql, c.engine); !slices.Equal(got, strings.Fields(c.want)) {
			t.Errorf("%s: %s\n\tgot %q, want %q", c.engine, c.sql, got, c.want)
		}
	}
}
