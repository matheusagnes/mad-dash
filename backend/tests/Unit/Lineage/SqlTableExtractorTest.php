<?php

namespace Tests\Unit\Lineage;

use App\Services\Lineage\SqlTableExtractor;
use PHPUnit\Framework\TestCase;

/**
 * The extractor's contract is asymmetric on purpose: MISSING a table is a
 * cosmetic loss (one lineage edge fewer, all of them labelled `inferred`),
 * while INVENTING one is a correctness bug that would send an editor chasing a
 * dependency that does not exist. Every test below therefore asserts either an
 * exact expected set or — for the hostile inputs — that the result is a SUBSET
 * of the tables the statement genuinely touches.
 */
class SqlTableExtractorTest extends TestCase
{
    private SqlTableExtractor $extractor;

    protected function setUp(): void
    {
        parent::setUp();
        $this->extractor = new SqlTableExtractor;
    }

    /** @param  list<string>  $allowed */
    private function assertNeverInvents(string $sql, array $allowed, ?string $engine = null): array
    {
        $found = $this->extractor->extract($sql, $engine);

        foreach ($found as $table) {
            $this->assertContains(
                $table,
                $allowed,
                "Extractor invented '$table', which is not a table of this statement.",
            );
        }

        return $found;
    }

    public function test_simple_select_with_joins_and_aliases(): void
    {
        $sql = 'SELECT o.id, c.country FROM orders o
                LEFT JOIN customers AS c ON c.id = o.customer_id
                INNER JOIN order_items i ON i.order_id = o.id
                WHERE o.status = :status';

        $this->assertSame(
            ['customers', 'order_items', 'orders'],
            $this->extractor->extract($sql),
        );
    }

    public function test_comma_separated_from_list(): void
    {
        $this->assertSame(
            ['customers', 'orders'],
            $this->extractor->extract('SELECT * FROM orders o, customers c WHERE c.id = o.customer_id'),
        );
    }

    public function test_schema_qualified_and_quoted_identifiers(): void
    {
        $sql = 'SELECT * FROM "analytics"."Daily Orders" d JOIN `raw`.`events` e ON e.id = d.id';

        $this->assertSame(
            ['analytics.daily orders', 'raw.events'],
            $this->extractor->extract($sql),
        );
    }

    public function test_sqlsrv_bracket_identifiers_are_only_identifiers_on_sqlsrv(): void
    {
        $sql = 'SELECT * FROM [dbo].[Orders]';

        $this->assertSame(['dbo.orders'], $this->extractor->extract($sql, 'sqlsrv'));
        // On any other engine `[` is not a quoting character, so the parser
        // refuses to read a name there rather than guessing one.
        $this->assertNeverInvents($sql, ['dbo.orders'], 'mysql');
    }

    public function test_cte_names_are_not_reported_as_tables(): void
    {
        $sql = 'WITH recent AS (SELECT * FROM orders WHERE order_date > :since),
                     totals AS (SELECT customer_id, SUM(total) AS t FROM recent GROUP BY customer_id)
                SELECT * FROM totals JOIN customers c ON c.id = totals.customer_id';

        $found = $this->assertNeverInvents($sql, ['orders', 'customers']);

        $this->assertContains('orders', $found);
        $this->assertContains('customers', $found);
        $this->assertNotContains('recent', $found);
        $this->assertNotContains('totals', $found);
    }

    public function test_recursive_cte_with_a_column_list_is_not_a_table(): void
    {
        $sql = 'WITH RECURSIVE tree(id, parent_id) AS (
                    SELECT id, parent_id FROM categories WHERE parent_id IS NULL
                    UNION ALL
                    SELECT c.id, c.parent_id FROM categories c JOIN tree ON tree.id = c.parent_id
                )
                SELECT * FROM tree';

        $found = $this->assertNeverInvents($sql, ['categories']);

        $this->assertSame(['categories'], $found);
    }

    public function test_derived_tables_and_table_functions_are_not_tables(): void
    {
        $sql = 'SELECT * FROM (SELECT id FROM orders) AS sub
                JOIN generate_series(1, 10) g ON g.value = sub.id';

        $found = $this->assertNeverInvents($sql, ['orders']);

        $this->assertSame(['orders'], $found);
    }

    public function test_from_inside_a_function_call_never_becomes_a_table(): void
    {
        // The classic trap: EXTRACT/SUBSTRING/TRIM all take a FROM.
        $sql = "SELECT EXTRACT(YEAR FROM order_date) AS y,
                       SUBSTRING(name FROM 1 FOR 3) AS initials,
                       TRIM(BOTH ' ' FROM status) AS s
                FROM orders";

        $this->assertSame(['orders'], $this->extractor->extract($sql));
    }

    public function test_subqueries_in_where_are_still_read(): void
    {
        $sql = 'SELECT * FROM orders
                WHERE customer_id IN (SELECT id FROM customers WHERE country = :c)
                  AND EXISTS (SELECT 1 FROM order_items i WHERE i.order_id = orders.id)';

        $this->assertSame(
            ['customers', 'order_items', 'orders'],
            $this->extractor->extract($sql),
        );
    }

    public function test_comments_are_not_read_as_sql(): void
    {
        $sql = '-- FROM ghost_table
                /* JOIN other_ghost ON 1=1 */
                SELECT 1 AS n # FROM third_ghost
                FROM orders';

        $this->assertSame(['orders'], $this->extractor->extract($sql));
    }

    public function test_string_literals_are_not_read_as_sql(): void
    {
        $sql = "SELECT 'FROM ghost_table' AS label, 'it''s FROM another_ghost' AS q FROM orders";

        $this->assertSame(['orders'], $this->extractor->extract($sql));
    }

    public function test_an_unterminated_literal_yields_nothing_at_all(): void
    {
        $this->assertSame([], $this->extractor->extract("SELECT 'oops FROM orders"));
        $this->assertSame([], $this->extractor->extract('SELECT /* oops FROM orders'));
        $this->assertSame([], $this->extractor->extract('SELECT * FROM "oops'));
    }

    public function test_postgres_dollar_quoting_hides_its_body(): void
    {
        $sql = 'SELECT $tag$ FROM ghost_table $tag$ AS s FROM public.orders';

        $found = $this->assertNeverInvents($sql, ['public.orders'], 'pgsql');
        $this->assertSame(['public.orders'], $found);
    }

    public function test_union_of_two_selects(): void
    {
        $sql = 'SELECT id FROM orders UNION ALL SELECT id FROM archived_orders';

        $this->assertSame(['archived_orders', 'orders'], $this->extractor->extract($sql));
    }

    public function test_hostile_inputs_never_invent_a_table(): void
    {
        // Every one of these is either nonsense or exotic; the only acceptable
        // answers are "nothing" or a subset of the real tables.
        $cases = [
            ['SELECT 1', []],
            ['', []],
            ['SELECT * FROM', []],
            ['FROM FROM FROM', []],
            ['SELECT * FROM orders /* unterminated', []],
            ['SELECT CAST(x AS INT) FROM orders', ['orders']],
            ['SELECT COUNT(*) FROM orders GROUP BY status HAVING COUNT(*) > 1', ['orders']],
            ['SELECT * FROM orders o CROSS JOIN LATERAL (SELECT 1 FROM items) x', ['orders', 'items']],
            ['SELECT o.* FROM orders o', ['orders']],
            ['SELECT * FROM dual', []],
            ['select * from db.schema.table_name', ['db.schema.table_name']],
        ];

        foreach ($cases as [$sql, $allowed]) {
            $this->assertNeverInvents($sql, $allowed);
        }
    }

    public function test_result_is_deduped_sorted_and_capped(): void
    {
        $this->assertSame(
            ['orders'],
            $this->extractor->extract('SELECT * FROM orders UNION SELECT * FROM ORDERS'),
        );

        $parts = [];
        for ($i = 0; $i < SqlTableExtractor::MAX_TABLES + 20; $i++) {
            $parts[] = "SELECT id FROM t{$i}";
        }

        $this->assertCount(
            SqlTableExtractor::MAX_TABLES,
            $this->extractor->extract(implode(' UNION ALL ', $parts)),
        );
    }
}
