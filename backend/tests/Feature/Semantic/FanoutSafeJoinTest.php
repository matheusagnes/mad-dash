<?php

namespace Tests\Feature\Semantic;

use App\Exceptions\ApiException;
use App\Services\Semantic\CompiledDataset;
use App\Services\Semantic\CompiledQuery;
use App\Services\Semantic\DatasetCompiler;
use App\Services\Semantic\SqlBuilder;
use App\Support\ErrorCodes;
use PDO;
use Tests\ClientDatabaseTestCase;

/**
 * Fan-out-safe aggregation over a real 1:N fixture.
 *
 * `orders` (6 rows) joined to `order_items` (7 rows) repeats order #1 twice —
 * so a naive `sum(orders.total)` over the joined set returns 763.65 instead
 * of the true 643.15. Every "correct number" assertion here EXECUTES the
 * compiled SQL against the SQLite file: the numbers are the proof, the SQL
 * shape is only the explanation.
 */
class FanoutSafeJoinTest extends ClientDatabaseTestCase
{
    /** Σ orders.total — what `revenue` must report whatever is joined in. */
    private const TRUE_REVENUE = 643.15;

    /** Σ orders.total inflated by the items join (order #1 counted twice). */
    private const FANNED_REVENUE = 763.65;

    private SqlBuilder $builder;

    protected function setUp(): void
    {
        parent::setUp();
        $this->seedSales();
        $this->builder = new SqlBuilder;
    }

    /**
     * orders(primary) ─many→ order_items, orders ─one→ customers.
     *
     * @param  array<string, mixed>  $overrides  definition keys to replace
     */
    private function dataset(array $overrides = []): CompiledDataset
    {
        return (new DatasetCompiler)->compile(array_merge([
            'primary' => 'o',
            'tables' => [
                ['alias' => 'o', 'name' => 'orders', 'key' => 'id'],
                ['alias' => 'c', 'name' => 'customers', 'key' => ['id']],
                ['alias' => 'i', 'name' => 'order_items', 'key' => 'id'],
            ],
            'joins' => [
                ['left' => 'o', 'right' => 'c', 'type' => 'left', 'cardinality' => 'one',
                    'on' => [['left' => 'customer_id', 'right' => 'id']]],
                ['left' => 'o', 'right' => 'i', 'type' => 'left', 'cardinality' => 'many',
                    'on' => [['left' => 'id', 'right' => 'order_id']]],
            ],
            'fields' => [
                ['name' => 'order_date', 'type' => 'date', 'table' => 'o', 'column' => 'order_date'],
                ['name' => 'status', 'type' => 'string', 'table' => 'o', 'column' => 'status'],
                ['name' => 'total', 'type' => 'number', 'table' => 'o', 'column' => 'total'],
                ['name' => 'country', 'type' => 'string', 'table' => 'c', 'column' => 'country'],
                ['name' => 'product', 'type' => 'string', 'table' => 'i', 'column' => 'product'],
                ['name' => 'qty', 'type' => 'number', 'table' => 'i', 'column' => 'qty'],
                ['name' => 'price', 'type' => 'number', 'table' => 'i', 'column' => 'price'],
                ['name' => 'item_amount', 'type' => 'number', 'expression' => 'qty * price'],
            ],
            'metrics' => [
                ['name' => 'revenue', 'agg' => 'sum', 'field' => 'total'],
                ['name' => 'avg_total', 'agg' => 'avg', 'field' => 'total'],
                ['name' => 'orders_count', 'agg' => 'count', 'field' => '*'],
                ['name' => 'max_total', 'agg' => 'max', 'field' => 'total'],
                ['name' => 'min_total', 'agg' => 'min', 'field' => 'total'],
                ['name' => 'countries', 'agg' => 'countDistinct', 'field' => 'country'],
                ['name' => 'items_value', 'agg' => 'sum', 'field' => 'item_amount'],
                ['name' => 'units', 'agg' => 'sum', 'field' => 'qty'],
                ['name' => 'paid_revenue', 'agg' => 'sum', 'field' => 'total',
                    'filter' => [['field' => 'status', 'op' => '=', 'value' => 'paid']]],
            ],
        ], $overrides));
    }

    private function build(array $query, ?CompiledDataset $dataset = null): CompiledQuery
    {
        return $this->builder->build($dataset ?? $this->dataset(), $query, 'sqlite');
    }

    /** Execute the compiled query against the client SQLite fixture. */
    private function rows(CompiledQuery $compiled): array
    {
        $statement = $this->clientPdo->prepare($compiled->sql);
        $statement->execute($compiled->bindings);

        return $statement->fetchAll(PDO::FETCH_ASSOC);
    }

    private function assertApi(callable $fn, string $errorCode): ApiException
    {
        try {
            $fn();
            $this->fail('Expected ApiException '.$errorCode);
        } catch (ApiException $e) {
            $this->assertSame($errorCode, $e->errorCode);
            $this->assertSame(422, $e->status);

            return $e;
        }
    }

    // ── (a) the number itself ────────────────────────────────────────────────

    public function test_sum_over_a_to_many_join_is_not_double_counted(): void
    {
        // `product` drags order_items into the plan; `revenue` sums orders.
        $compiled = $this->build([
            'dimensions' => [['field' => 'product']],
            'metrics' => ['revenue'],
        ]);

        $total = array_sum(array_map(fn (array $row) => (float) $row['m0'], $this->rows($compiled)));

        // Each order counted once PER PRODUCT (symmetric aggregate): order #1
        // (120.50) appears under both 'Café ☕' and 'Filter'.
        $this->assertEqualsWithDelta(self::TRUE_REVENUE + 120.5, $total, 0.001);

        $byProduct = [];
        foreach ($this->rows($compiled) as $row) {
            $byProduct[$row['d0']] = (float) $row['m0'];
        }
        $this->assertEqualsWithDelta(120.5, $byProduct['Café ☕'], 0.001);
        $this->assertEqualsWithDelta(120.5, $byProduct['Filter'], 0.001);
        $this->assertEqualsWithDelta(300.75, $byProduct['Espresso Machine'], 0.001);
    }

    public function test_grand_total_over_a_to_many_join_matches_the_source_table(): void
    {
        // No dimension: one row, and it must equal Σ orders.total exactly.
        $compiled = $this->build([
            'filters' => [['field' => 'product', 'op' => 'is_not_null']],
            'metrics' => ['revenue', 'orders_count', 'avg_total'],
        ]);

        $this->assertTrue($compiled->fanoutSafe);
        $this->assertSame(['o'], $compiled->deduplicatedAliases);
        $this->assertSame([], $compiled->warnings);

        $rows = $this->rows($compiled);
        $this->assertCount(1, $rows);
        $this->assertEqualsWithDelta(self::TRUE_REVENUE, (float) $rows[0]['m0'], 0.001);
        // 6 orders, not 7 joined rows.
        $this->assertSame(6, (int) $rows[0]['m1']);
        // avg over the 5 non-NULL totals, undisturbed by the duplicate.
        $this->assertEqualsWithDelta(self::TRUE_REVENUE / 5, (float) $rows[0]['m2'], 0.001);
    }

    public function test_the_undeduplicated_shape_is_the_bug_this_prevents(): void
    {
        // Same query on a model that declares NOTHING: legacy behaviour, the
        // inflated number, and an honest advisory instead of a silent lie.
        $legacy = $this->dataset([
            'tables' => [
                ['alias' => 'o', 'name' => 'orders'],
                ['alias' => 'c', 'name' => 'customers'],
                ['alias' => 'i', 'name' => 'order_items'],
            ],
            'joins' => [
                ['left' => 'o', 'right' => 'c', 'type' => 'left',
                    'on' => [['left' => 'customer_id', 'right' => 'id']]],
                ['left' => 'o', 'right' => 'i', 'type' => 'left',
                    'on' => [['left' => 'id', 'right' => 'order_id']]],
            ],
        ]);

        $compiled = $this->build([
            'filters' => [['field' => 'product', 'op' => 'is_not_null']],
            'metrics' => ['revenue'],
        ], $legacy);

        $this->assertFalse($compiled->fanoutSafe);
        $this->assertSame(['fanout'], $compiled->warnings);
        $this->assertEqualsWithDelta(self::FANNED_REVENUE, (float) $this->rows($compiled)[0]['m0'], 0.001);
    }

    public function test_filtered_metric_is_deduplicated_too(): void
    {
        $compiled = $this->build([
            'filters' => [['field' => 'product', 'op' => 'is_not_null']],
            'metrics' => ['paid_revenue'],
        ]);

        // Orders 1, 2 and 4 are paid: 120.50 + 80.00 + 300.75.
        $this->assertEqualsWithDelta(501.25, (float) $this->rows($compiled)[0]['m0'], 0.001);
    }

    public function test_having_on_a_deduplicated_metric_filters_on_the_correct_value(): void
    {
        // Paid orders total 501.25 truly and 621.75 double counted, so a
        // `< 600` HAVING keeps the group ONLY if the guard reached the HAVING
        // clause too — an outer aggregate that lost it would drop the row.
        $compiled = $this->build([
            'dimensions' => [['field' => 'status']],
            'metrics' => ['revenue'],
            'filters' => [
                ['field' => 'status', 'op' => '=', 'value' => 'paid'],
                // Drags order_items into the plan — every order has items.
                ['field' => 'product', 'op' => 'is_not_null'],
                ['field' => 'revenue', 'op' => '<', 'value' => 600],
            ],
        ]);

        $this->assertStringContainsString(
            'having (sum(case when "__md_fan"."__md_rn_0" = 1 then "__md_fan"."e0" end) <',
            $compiled->sql,
        );

        $rows = $this->rows($compiled);
        $this->assertCount(1, $rows);
        $this->assertSame('paid', $rows[0]['d0']);
        $this->assertEqualsWithDelta(501.25, (float) $rows[0]['m0'], 0.001);
    }

    // ── (b) the plain path pays nothing ──────────────────────────────────────

    public function test_a_query_that_cannot_fan_out_emits_no_extra_subquery(): void
    {
        // customers is declared to-one: nothing multiplies orders.
        $compiled = $this->build([
            'dimensions' => [['field' => 'country']],
            'metrics' => ['revenue'],
        ]);

        $this->assertStringNotContainsString(SqlBuilder::FAN_ALIAS, $compiled->sql);
        $this->assertStringNotContainsString('row_number', $compiled->sql);
        $this->assertStringNotContainsString('select * from (select', $compiled->sql);
        $this->assertTrue($compiled->fanoutSafe);
        $this->assertSame([], $compiled->deduplicatedAliases);
        $this->assertEqualsWithDelta(
            self::TRUE_REVENUE,
            array_sum(array_map(fn (array $r) => (float) $r['m0'], $this->rows($compiled))),
            0.001,
        );
    }

    public function test_the_hot_path_sql_is_byte_identical_to_the_undeclared_model(): void
    {
        // Declaring cardinality/keys must not perturb a query that never
        // needed them: same text, same bindings, down to the byte.
        $declared = $this->build([
            'dimensions' => [['field' => 'country']],
            'metrics' => ['revenue'],
            'filters' => [['field' => 'status', 'op' => '=', 'value' => 'paid']],
        ]);
        $undeclared = $this->build([
            'dimensions' => [['field' => 'country']],
            'metrics' => ['revenue'],
            'filters' => [['field' => 'status', 'op' => '=', 'value' => 'paid']],
        ], $this->dataset([
            'tables' => [
                ['alias' => 'o', 'name' => 'orders'],
                ['alias' => 'c', 'name' => 'customers'],
                ['alias' => 'i', 'name' => 'order_items'],
            ],
            'joins' => [
                ['left' => 'o', 'right' => 'c', 'type' => 'left',
                    'on' => [['left' => 'customer_id', 'right' => 'id']]],
                ['left' => 'o', 'right' => 'i', 'type' => 'left',
                    'on' => [['left' => 'id', 'right' => 'order_id']]],
            ],
        ]));

        $this->assertSame($undeclared->sql, $declared->sql);
        $this->assertSame($undeclared->bindings, $declared->bindings);
    }

    public function test_a_metric_at_the_query_grain_is_never_wrapped(): void
    {
        // order_items IS the fanned side — summing its own columns is already
        // correct, so it must not pay for a subquery.
        $compiled = $this->build([
            'dimensions' => [['field' => 'status']],
            'metrics' => ['units', 'items_value'],
        ]);

        $this->assertStringNotContainsString(SqlBuilder::FAN_ALIAS, $compiled->sql);
        $this->assertTrue($compiled->fanoutSafe);

        $units = array_sum(array_map(fn (array $r) => (int) $r['m0'], $this->rows($compiled)));
        $this->assertSame(14, $units, 'Σ order_items.qty');
    }

    // ── (e) duplication-immune aggregates stay unwrapped ─────────────────────

    public function test_count_distinct_min_and_max_are_not_guarded(): void
    {
        $compiled = $this->build([
            'filters' => [['field' => 'product', 'op' => 'is_not_null']],
            'metrics' => ['countries', 'min_total', 'max_total'],
        ]);

        $this->assertStringNotContainsString(SqlBuilder::FAN_ALIAS, $compiled->sql);
        $this->assertStringNotContainsString('row_number', $compiled->sql);
        $this->assertTrue($compiled->fanoutSafe);

        $row = $this->rows($compiled)[0];
        $this->assertSame(3, (int) $row['m0'], 'BR, DE, JP (NULL not counted)');
        $this->assertEqualsWithDelta(42.0, (float) $row['m1'], 0.001);
        $this->assertEqualsWithDelta(300.75, (float) $row['m2'], 0.001);
    }

    public function test_only_the_vulnerable_metric_is_guarded_in_a_mixed_query(): void
    {
        $compiled = $this->build([
            'filters' => [['field' => 'product', 'op' => 'is_not_null']],
            'metrics' => ['revenue', 'max_total'],
        ]);

        $this->assertStringContainsString(SqlBuilder::FAN_ALIAS, $compiled->sql);
        // m0 (sum) is guarded, m1 (max) is not.
        $this->assertMatchesRegularExpression(
            '/sum\(case when "__md_fan"\."__md_rn_0" = 1 then "__md_fan"\."e0" end\) as "m0"/',
            $compiled->sql,
        );
        $this->assertMatchesRegularExpression('/max\("__md_fan"\."e1"\) as "m1"/', $compiled->sql);

        $row = $this->rows($compiled)[0];
        $this->assertEqualsWithDelta(self::TRUE_REVENUE, (float) $row['m0'], 0.001);
        $this->assertEqualsWithDelta(300.75, (float) $row['m1'], 0.001);
    }

    // ── the generated shape ──────────────────────────────────────────────────

    public function test_the_generated_shape_partitions_by_dimensions_and_key(): void
    {
        $compiled = $this->build([
            'dimensions' => [['field' => 'product']],
            'metrics' => ['revenue'],
        ]);

        $this->assertStringContainsString(
            'row_number() over (partition by "i"."product", "o"."id") as "__md_rn_0"',
            $compiled->sql,
        );
        $this->assertStringContainsString('as "__md_fan"', $compiled->sql);
        $this->assertStringContainsString('group by "__md_fan"."d0"', $compiled->sql);
    }

    public function test_a_composite_key_partitions_by_every_column(): void
    {
        $compiled = $this->build([
            'dimensions' => [['field' => 'product']],
            'metrics' => ['revenue'],
        ], $this->dataset([
            'tables' => [
                ['alias' => 'o', 'name' => 'orders', 'key' => ['customer_id', 'order_date']],
                ['alias' => 'c', 'name' => 'customers', 'key' => 'id'],
                ['alias' => 'i', 'name' => 'order_items', 'key' => 'id'],
            ],
        ]));

        $this->assertStringContainsString(
            'partition by "i"."product", "o"."customer_id", "o"."order_date"',
            $compiled->sql,
        );
    }

    public function test_two_metrics_over_the_same_alias_share_one_window(): void
    {
        $compiled = $this->build([
            'filters' => [['field' => 'product', 'op' => 'is_not_null']],
            'metrics' => ['revenue', 'orders_count'],
        ]);

        $this->assertSame(1, substr_count($compiled->sql, 'row_number()'));
        $this->assertStringContainsString('"__md_rn_0"', $compiled->sql);
        $this->assertStringNotContainsString('"__md_rn_1"', $compiled->sql);
    }

    public function test_order_by_and_limit_stay_on_the_outer_query(): void
    {
        $compiled = $this->build([
            'dimensions' => [['field' => 'product']],
            'metrics' => ['revenue'],
            'orderBy' => [['ref' => 'revenue', 'dir' => 'desc']],
            'limit' => 2,
        ]);

        $this->assertStringEndsWith('order by "m0" desc limit 3', $compiled->sql);

        $rows = $this->rows($compiled);
        $this->assertSame('Espresso Machine', $rows[0]['d0']);
        $this->assertEqualsWithDelta(300.75, (float) $rows[0]['m0'], 0.001);
    }

    public function test_a_dimension_carrying_bindings_repeats_them_in_the_window(): void
    {
        // A calculated dimension with a literal puts bindings in BOTH the
        // select list and the PARTITION BY — in that textual order.
        $compiled = $this->build([
            'dimensions' => [['field' => 'bucket']],
            'metrics' => ['revenue'],
        ], $this->dataset([
            'fields' => [
                ['name' => 'status', 'type' => 'string', 'table' => 'o', 'column' => 'status'],
                ['name' => 'total', 'type' => 'number', 'table' => 'o', 'column' => 'total'],
                ['name' => 'product', 'type' => 'string', 'table' => 'i', 'column' => 'product'],
                ['name' => 'bucket', 'type' => 'number', 'expression' => 'total * 2'],
            ],
            'metrics' => [
                ['name' => 'revenue', 'agg' => 'sum', 'field' => 'total'],
            ],
        ]));

        $this->assertSame([2, 2], $compiled->bindings);

        // Executes, and every order still counts once.
        $total = array_sum(array_map(fn (array $r) => (float) $r['m0'], $this->rows($compiled)));
        $this->assertEqualsWithDelta(self::TRUE_REVENUE, $total, 0.001);
    }

    public function test_a_metric_only_used_in_having_is_projected_and_guarded(): void
    {
        // `revenue` is filtered on but never selected — its argument still has
        // to reach the derived table for the outer HAVING to guard it.
        $compiled = $this->build([
            'dimensions' => [['field' => 'status']],
            'metrics' => ['max_total'],
            'filters' => [
                ['field' => 'product', 'op' => 'is_not_null'],
                ['field' => 'revenue', 'op' => '>', 'value' => 200],
            ],
        ]);

        $this->assertStringContainsString('as "e1"', $compiled->sql);
        $this->assertStringContainsString(
            'having (sum(case when "__md_fan"."__md_rn_0" = 1 then "__md_fan"."e1" end) >',
            $compiled->sql,
        );

        // paid = 501.25 (> 200) survives; pending/refunded/NULL do not.
        $statuses = array_map(fn (array $r) => $r['d0'], $this->rows($compiled));
        $this->assertSame(['paid'], $statuses);
    }

    // ── (d) missing key ──────────────────────────────────────────────────────

    public function test_declared_to_many_without_a_key_is_an_actionable_error(): void
    {
        $keyless = $this->dataset([
            'tables' => [
                ['alias' => 'o', 'name' => 'orders'],
                ['alias' => 'c', 'name' => 'customers'],
                ['alias' => 'i', 'name' => 'order_items'],
            ],
        ]);

        $error = $this->assertApi(
            fn () => $this->build([
                'dimensions' => [['field' => 'product']],
                'metrics' => ['revenue'],
            ], $keyless),
            ErrorCodes::SEMANTIC_FANOUT_KEY_MISSING,
        );

        $this->assertStringContainsString("'o'", $error->getMessage());
        $this->assertSame('o', $error->details['alias']);
        $this->assertSame('orders', $error->details['table']);
        $this->assertSame(['i'], $error->details['fannedBy']);
    }

    public function test_a_keyless_model_still_answers_queries_that_cannot_fan_out(): void
    {
        $keyless = $this->dataset([
            'tables' => [
                ['alias' => 'o', 'name' => 'orders'],
                ['alias' => 'c', 'name' => 'customers'],
                ['alias' => 'i', 'name' => 'order_items'],
            ],
        ]);

        // order_items is never joined in, so nothing multiplies orders.
        $compiled = $this->build([
            'dimensions' => [['field' => 'country']],
            'metrics' => ['revenue'],
        ], $keyless);

        $this->assertTrue($compiled->fanoutSafe);
        $this->assertEqualsWithDelta(
            self::TRUE_REVENUE,
            array_sum(array_map(fn (array $r) => (float) $r['m0'], $this->rows($compiled))),
            0.001,
        );
    }

    // ── (f) backwards compatibility ──────────────────────────────────────────

    public function test_a_model_without_the_new_metadata_compiles_exactly_as_before(): void
    {
        $legacy = (new DatasetCompiler)->compile([
            'primary' => 'o',
            'tables' => [
                ['alias' => 'o', 'name' => 'orders'],
                ['alias' => 'i', 'name' => 'order_items'],
            ],
            'joins' => [
                ['left' => 'o', 'right' => 'i', 'type' => 'left',
                    'on' => [['left' => 'id', 'right' => 'order_id']]],
            ],
            'fields' => [
                ['name' => 'total', 'type' => 'number', 'table' => 'o', 'column' => 'total'],
                ['name' => 'product', 'type' => 'string', 'table' => 'i', 'column' => 'product'],
            ],
            'metrics' => [['name' => 'revenue', 'agg' => 'sum', 'field' => 'total']],
        ]);

        $compiled = $this->build([
            'dimensions' => [['field' => 'product']],
            'metrics' => ['revenue'],
        ], $legacy);

        $this->assertSame(
            'select "i"."product" as "d0", sum("o"."total") as "m0" from "orders" as "o" '
                .'left join "order_items" as "i" on "o"."id" = "i"."order_id" '
                .'group by "i"."product" limit 1001',
            $compiled->sql,
        );
        $this->assertSame([], $compiled->bindings);
        // Honest about the risk it cannot fix without a key.
        $this->assertFalse($compiled->fanoutSafe);
        $this->assertSame(['fanout'], $compiled->warnings);
    }

    public function test_the_normalized_definition_keeps_absent_keys_absent(): void
    {
        $legacy = (new DatasetCompiler)->compile([
            'primary' => 'o',
            'tables' => [['alias' => 'o', 'name' => 'orders']],
            'joins' => [],
            'fields' => [['name' => 'total', 'type' => 'number', 'table' => 'o', 'column' => 'total']],
            'metrics' => [],
        ]);

        $this->assertSame(
            [['alias' => 'o', 'name' => 'orders', 'schema' => null]],
            $legacy->definition['tables'],
        );
    }
}
