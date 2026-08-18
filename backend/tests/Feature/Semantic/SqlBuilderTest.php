<?php

namespace Tests\Feature\Semantic;

use App\Exceptions\ApiException;
use App\Services\Semantic\CompiledDataset;
use App\Services\Semantic\CompiledQuery;
use App\Services\Semantic\DatasetCompiler;
use App\Services\Semantic\HeadlessConnectionFactory;
use App\Services\Semantic\SqlBuilder;
use App\Support\ErrorCodes;
use PDO;
use Tests\ClientDatabaseTestCase;

/**
 * SqlBuilder end-to-end over the seeded sales fixture: every result-shaped
 * assertion EXECUTES the compiled SQL + bindings against a real SQLite file —
 * correct rows are the proof that binding order corresponds positionally.
 */
class SqlBuilderTest extends ClientDatabaseTestCase
{
    private SqlBuilder $builder;

    private CompiledDataset $dataset;

    protected function setUp(): void
    {
        parent::setUp();
        $this->seedSales();

        $this->builder = new SqlBuilder;
        $this->dataset = (new DatasetCompiler)->compile([
            'primary' => 'o',
            'tables' => [
                ['alias' => 'o', 'name' => 'orders'],
                ['alias' => 'c', 'name' => 'customers'],
                ['alias' => 'i', 'name' => 'order_items'],
            ],
            'joins' => [
                ['left' => 'o', 'right' => 'c', 'type' => 'left', 'on' => [['left' => 'customer_id', 'right' => 'id']]],
                ['left' => 'o', 'right' => 'i', 'type' => 'left', 'on' => [['left' => 'id', 'right' => 'order_id']]],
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
                ['name' => 'total_or_zero', 'type' => 'number', 'expression' => 'coalesce(total, 0)'],
            ],
            'metrics' => [
                ['name' => 'revenue', 'agg' => 'sum', 'field' => 'total'],
                ['name' => 'orders_count', 'agg' => 'count', 'field' => '*'],
                ['name' => 'buyers', 'agg' => 'countDistinct', 'field' => 'country'],
                ['name' => 'paid_revenue', 'agg' => 'sum', 'field' => 'total',
                    'filter' => ['field' => 'status', 'op' => '=', 'value' => 'paid']],
                ['name' => 'paid_buyers', 'agg' => 'countDistinct', 'field' => 'country',
                    'filter' => ['field' => 'status', 'op' => '=', 'value' => 'paid']],
                ['name' => 'max_total', 'agg' => 'max', 'field' => 'total'],
                ['name' => 'items_value', 'agg' => 'sum', 'field' => 'item_amount'],
            ],
        ]);
    }

    private function build(array $query, ?int $rowCap = null): CompiledQuery
    {
        return $this->builder->build($this->dataset, $query, 'sqlite', null, $rowCap);
    }

    /** Execute the compiled query against the client SQLite fixture. */
    private function rows(CompiledQuery $compiled): array
    {
        $stmt = $this->clientPdo->prepare($compiled->sql);
        $stmt->execute($compiled->bindings);

        return $stmt->fetchAll(PDO::FETCH_ASSOC);
    }

    private function assertApi(callable $fn, string $errorCode, ?string $messagePart = null): ApiException
    {
        try {
            $fn();
            $this->fail('Expected ApiException '.$errorCode);
        } catch (ApiException $e) {
            $this->assertSame($errorCode, $e->errorCode);
            $this->assertSame(422, $e->status);
            if ($messagePart !== null) {
                $this->assertStringContainsString($messagePart, $e->getMessage());
            }

            return $e;
        }
    }

    // ── join pruning ────────────────────────────────────────────────────────

    public function test_unused_joins_are_pruned_from_the_sql(): void
    {
        $compiled = $this->build([
            'dimensions' => [['field' => 'country']],
            'metrics' => ['revenue'],
            'orderBy' => [['ref' => 'revenue', 'dir' => 'desc']],
        ]);

        $this->assertStringContainsString('"customers"', $compiled->sql);
        $this->assertStringNotContainsString('order_items', $compiled->sql);

        $this->assertSame([
            ['d0' => 'JP', 'm0' => 300.75],
            ['d0' => 'BR', 'm0' => 200.5],
            ['d0' => 'DE', 'm0' => 99.9],
            ['d0' => null, 'm0' => 42.0],
        ], $this->rows($compiled));
    }

    public function test_primary_only_query_has_no_joins_at_all(): void
    {
        $compiled = $this->build([
            'dimensions' => [['field' => 'status']],
            'metrics' => ['orders_count'],
            'orderBy' => [['ref' => 'status', 'dir' => 'asc']],
        ]);

        $this->assertStringNotContainsString(' join ', $compiled->sql);

        $this->assertSame([
            ['d0' => null, 'm0' => 1],
            ['d0' => 'paid', 'm0' => 3],
            ['d0' => 'pending', 'm0' => 1],
            ['d0' => 'refunded', 'm0' => 1],
        ], $this->rows($compiled));
    }

    public function test_metric_on_calculated_item_field_joins_items_but_not_customers(): void
    {
        $compiled = $this->build(['metrics' => ['items_value']]);

        $this->assertStringContainsString('"order_items"', $compiled->sql);
        $this->assertStringNotContainsString('customers', $compiled->sql);
        // qty * price summed over all seven items.
        $this->assertEqualsWithDelta(793.15, $this->rows($compiled)[0]['m0'], 0.001);
    }

    // ── metrics ─────────────────────────────────────────────────────────────

    public function test_filtered_metric_uses_portable_conditional_aggregation(): void
    {
        $compiled = $this->build(['metrics' => ['paid_revenue']]);

        $this->assertStringContainsString('sum(case when', $compiled->sql);
        $this->assertStringNotContainsString('filter (where', strtolower($compiled->sql));
        $this->assertEqualsWithDelta(501.25, $this->rows($compiled)[0]['m0'], 0.001);
    }

    public function test_count_distinct_with_and_without_filter(): void
    {
        $compiled = $this->build(['metrics' => ['buyers']]);
        $this->assertStringContainsString('count(distinct "c"."country")', $compiled->sql);
        $this->assertSame(3, $this->rows($compiled)[0]['m0']); // BR, DE, JP — null ignored

        $compiled = $this->build(['metrics' => ['paid_buyers']]);
        $this->assertStringContainsString('count(distinct case when', $compiled->sql);
        $this->assertSame(2, $this->rows($compiled)[0]['m0']); // BR, JP paid
    }

    // ── filters: WHERE/HAVING split ─────────────────────────────────────────

    public function test_metric_filter_lands_in_having(): void
    {
        $compiled = $this->build([
            'dimensions' => [['field' => 'country']],
            'metrics' => ['revenue'],
            'filters' => [['field' => 'revenue', 'op' => '>', 'value' => 100]],
            'orderBy' => [['ref' => 'country', 'dir' => 'asc']],
        ]);

        $this->assertStringContainsString('having', $compiled->sql);
        $this->assertSame([
            ['d0' => 'BR', 'm0' => 200.5],
            ['d0' => 'JP', 'm0' => 300.75],
        ], $this->rows($compiled));
    }

    public function test_having_works_on_a_metric_that_is_not_selected(): void
    {
        $compiled = $this->build([
            'dimensions' => [['field' => 'country']],
            'metrics' => ['revenue'],
            'filters' => [['field' => 'orders_count', 'op' => '>', 'value' => 1]],
            'orderBy' => [['ref' => 'country', 'dir' => 'asc']],
        ]);

        $this->assertStringContainsString('having (count(*) >', $compiled->sql);
        // BR (orders 1+2) and DE (orders 3+6) have two orders each.
        $this->assertSame([
            ['d0' => 'BR', 'm0' => 200.5],
            ['d0' => 'DE', 'm0' => 99.9],
        ], $this->rows($compiled));
    }

    public function test_where_on_calculated_field(): void
    {
        $compiled = $this->build([
            'dimensions' => [['field' => 'status']],
            'metrics' => ['orders_count'],
            'filters' => [['field' => 'total_or_zero', 'op' => '>=', 'value' => 50]],
            'orderBy' => [['ref' => 'orders_count', 'dir' => 'desc']],
        ]);

        $this->assertSame([
            ['d0' => 'paid', 'm0' => 3],
            ['d0' => 'refunded', 'm0' => 1],
        ], $this->rows($compiled));
    }

    // ── binding order (THE invariant) ───────────────────────────────────────

    public function test_binding_order_across_select_where_and_having_executes_correctly(): void
    {
        // Bindings live simultaneously in SELECT (filtered metric), WHERE and
        // HAVING; correct rows prove positional correspondence.
        $compiled = $this->build([
            'dimensions' => [['field' => 'country']],
            'metrics' => ['paid_revenue'],
            'filters' => [
                ['field' => 'status', 'op' => '!=', 'value' => 'refunded'],
                ['field' => 'revenue', 'op' => '>', 'value' => 100],
            ],
            'orderBy' => [['ref' => 'paid_revenue', 'dir' => 'desc']],
        ]);

        // select('paid') → where('refunded') → having(100): SQL text order.
        $this->assertSame(['paid', 'refunded', 100], $compiled->bindings);

        $this->assertSame([
            ['d0' => 'JP', 'm0' => 300.75],
            ['d0' => 'BR', 'm0' => 200.5],
        ], $this->rows($compiled));
    }

    public function test_illuminate_flattens_select_join_where_having_buckets_in_sql_text_order(): void
    {
        // Lower-level proof for the machinery SqlBuilder relies on, with a
        // binding in EVERY bucket — select + join + where + having — executed
        // against the fixture. (SqlBuilder itself never emits join bindings:
        // dataset joins are column pairs; this pins the underlying contract.)
        $query = HeadlessConnectionFactory::for('sqlite')
            ->query()
            ->from('orders as o')
            ->selectRaw('? as tag', ['T'])
            ->selectRaw('"c"."country" as country, sum("o"."total") as total')
            ->join('customers as c', function ($join) {
                $join->on('c.id', '=', 'o.customer_id')->where('c.country', '<>', 'XX');
            })
            ->whereRaw('"o"."status" = ?', ['paid'])
            ->groupByRaw('"c"."country"')
            ->havingRaw('sum("o"."total") > cast(? as numeric)', [150])
            ->orderByRaw('"total" desc');

        $this->assertSame(['T', 'XX', 'paid', 150], $query->getBindings());

        $stmt = $this->clientPdo->prepare($query->toSql());
        $stmt->execute($query->getBindings());

        $this->assertSame([
            ['tag' => 'T', 'country' => 'JP', 'total' => 300.75],
            ['tag' => 'T', 'country' => 'BR', 'total' => 200.5],
        ], $stmt->fetchAll(PDO::FETCH_ASSOC));
    }

    // ── date buckets through the full pipeline ──────────────────────────────

    public function test_month_bucket_dimension_end_to_end(): void
    {
        $compiled = $this->build([
            'dimensions' => [['field' => 'order_date', 'bucket' => 'month']],
            'metrics' => ['revenue'],
            'orderBy' => [['ref' => 'order_date', 'dir' => 'asc']],
        ]);

        $this->assertSame([
            ['key' => 'd0', 'ref' => 'order_date', 'label' => 'order_date', 'type' => 'date', 'bucket' => 'month'],
            ['key' => 'm0', 'ref' => 'revenue', 'label' => 'revenue', 'type' => 'number'],
        ], array_map(fn (array $c) => array_merge(['key' => $c['key']], array_diff_key($c, ['key' => 0])), $compiled->columns));

        $this->assertSame([
            ['d0' => '2025-01-01', 'm0' => 120.5],
            ['d0' => '2025-02-01', 'm0' => 80.0],
            ['d0' => '2025-04-01', 'm0' => null],
            ['d0' => '2025-05-01', 'm0' => 300.75],
            ['d0' => '2025-07-01', 'm0' => 42.0],
            ['d0' => '2025-08-01', 'm0' => 99.9],
        ], $this->rows($compiled));
    }

    public function test_quarter_bucket_groups_by_the_full_expression_not_the_alias(): void
    {
        $compiled = $this->build([
            'dimensions' => [['field' => 'order_date', 'bucket' => 'quarter']],
            'metrics' => ['revenue'],
            'orderBy' => [['ref' => 'order_date', 'dir' => 'asc']],
        ]);

        $this->assertStringContainsString('group by date("o"."order_date", \'start of month\'', $compiled->sql);
        $this->assertStringNotContainsString('group by "d0"', $compiled->sql);

        $rows = $this->rows($compiled);
        $this->assertSame(['2025-01-01', '2025-04-01', '2025-07-01'], array_column($rows, 'd0'));
        $this->assertEqualsWithDelta(200.5, $rows[0]['m0'], 0.001);
        $this->assertEqualsWithDelta(300.75, $rows[1]['m0'], 0.001);
        $this->assertEqualsWithDelta(141.9, $rows[2]['m0'], 0.001);
    }

    public function test_bucket_requires_date_field_and_known_unit(): void
    {
        $this->assertApi(
            fn () => $this->build(['dimensions' => [['field' => 'country', 'bucket' => 'month']], 'metrics' => ['revenue']]),
            ErrorCodes::VALIDATION_FAILED,
            'Bucket requires a date field',
        );
        $this->assertApi(
            fn () => $this->build(['dimensions' => [['field' => 'order_date', 'bucket' => 'decade']], 'metrics' => ['revenue']]),
            ErrorCodes::VALIDATION_FAILED,
            'Unknown bucket',
        );
    }

    // ── refs by lookup only ─────────────────────────────────────────────────

    public function test_unknown_refs_are_422_with_suggestion(): void
    {
        $e = $this->assertApi(
            fn () => $this->build(['dimensions' => [['field' => 'countrry']], 'metrics' => ['revenue']]),
            ErrorCodes::DATASET_UNKNOWN_FIELD,
        );
        $this->assertSame('country', $e->details['suggestion']);

        $e = $this->assertApi(
            fn () => $this->build(['metrics' => ['revenu']]),
            ErrorCodes::DATASET_UNKNOWN_FIELD,
        );
        $this->assertSame('revenue', $e->details['suggestion']);

        $e = $this->assertApi(
            fn () => $this->build(['metrics' => ['revenue'], 'filters' => [['field' => 'sttus', 'op' => '=', 'value' => 'paid']]]),
            ErrorCodes::DATASET_UNKNOWN_FIELD,
        );
        $this->assertSame('status', $e->details['suggestion']);
    }

    public function test_metric_and_field_misplacement_get_pointed_messages(): void
    {
        $this->assertApi(
            fn () => $this->build(['dimensions' => [['field' => 'revenue']], 'metrics' => ['revenue']]),
            ErrorCodes::VALIDATION_FAILED,
            'is a metric',
        );
        $this->assertApi(
            fn () => $this->build(['metrics' => ['total']]),
            ErrorCodes::DATASET_UNKNOWN_FIELD,
            'is a field',
        );
    }

    public function test_order_by_only_declared_refs_with_clamped_direction(): void
    {
        // Hostile dir string clamps to asc.
        $compiled = $this->build([
            'dimensions' => [['field' => 'country']],
            'metrics' => ['revenue'],
            'orderBy' => [['ref' => 'revenue', 'dir' => 'sideways; drop table x']],
        ]);
        $this->assertStringContainsString('order by "m0" asc', $compiled->sql);

        // Declared in the dataset but not queried → refused.
        $this->assertApi(
            fn () => $this->build([
                'dimensions' => [['field' => 'country']],
                'metrics' => ['revenue'],
                'orderBy' => [['ref' => 'status']],
            ]),
            ErrorCodes::VALIDATION_FAILED,
            'queried dimensions or metrics',
        );

        // Unknown everywhere → unknown_field.
        $this->assertApi(
            fn () => $this->build([
                'dimensions' => [['field' => 'country']],
                'metrics' => ['revenue'],
                'orderBy' => [['ref' => 'zzz_bogus_9']],
            ]),
            ErrorCodes::DATASET_UNKNOWN_FIELD,
        );
    }

    // ── limits ──────────────────────────────────────────────────────────────

    public function test_limit_is_clamped_and_carries_the_sentinel_row(): void
    {
        $compiled = $this->build(['metrics' => ['revenue'], 'limit' => 999999]);
        $this->assertSame(1000, $compiled->limit); // render_rows default cap
        $this->assertStringContainsString('limit 1001', $compiled->sql);

        $compiled = $this->build(['metrics' => ['revenue'], 'limit' => -5]);
        $this->assertSame(1, $compiled->limit);
        $this->assertStringContainsString('limit 2', $compiled->sql);

        $compiled = $this->build(['metrics' => ['revenue'], 'limit' => 500], rowCap: 100);
        $this->assertSame(100, $compiled->limit);
        $this->assertStringContainsString('limit 101', $compiled->sql);
    }

    // ── filter semantics by row count ───────────────────────────────────────

    public function test_filter_semantics_asserted_by_row_counts(): void
    {
        // in
        $rows = $this->rows($this->build([
            'dimensions' => [['field' => 'country']],
            'metrics' => ['revenue'],
            'filters' => [['field' => 'country', 'op' => 'in', 'value' => ['BR', 'US']]],
        ]));
        $this->assertSame([['d0' => 'BR', 'm0' => 200.5]], $rows);

        // between on dates (Q1 only)
        $rows = $this->rows($this->build([
            'metrics' => ['orders_count'],
            'filters' => [['field' => 'order_date', 'op' => 'between', 'value' => ['2025-01-01', '2025-03-31']]],
        ]));
        $this->assertSame(2, $rows[0]['m0']);

        // starts_with
        $rows = $this->rows($this->build([
            'dimensions' => [['field' => 'status']],
            'metrics' => ['orders_count'],
            'filters' => [['field' => 'status', 'op' => 'starts_with', 'value' => 'p']],
        ]));
        $this->assertEqualsCanonicalizing(['paid', 'pending'], array_column($rows, 'd0'));

        // contains (unicode value, through the item join)
        $rows = $this->rows($this->build([
            'metrics' => ['orders_count'],
            'filters' => [['field' => 'product', 'op' => 'contains', 'value' => 'afé']],
        ]));
        $this->assertSame(1, $rows[0]['m0']);

        // is_null
        $rows = $this->rows($this->build([
            'metrics' => ['orders_count'],
            'filters' => [['field' => 'status', 'op' => 'is_null']],
        ]));
        $this->assertSame(1, $rows[0]['m0']);
    }

    public function test_like_wildcards_in_values_are_escaped(): void
    {
        // No product contains a literal '_' or '%'; unescaped they would
        // match everything. Zero rows proves the bound value is escaped.
        foreach (['_', '%', '100%'] as $needle) {
            $rows = $this->rows($this->build([
                'metrics' => ['orders_count'],
                'filters' => [['field' => 'product', 'op' => 'contains', 'value' => $needle]],
            ]));
            $this->assertSame(0, $rows[0]['m0'], "needle: $needle");
        }
    }

    public function test_filter_value_coercion_is_strict(): void
    {
        $this->assertApi(
            fn () => $this->build(['metrics' => ['revenue'], 'filters' => [['field' => 'total', 'op' => '>', 'value' => 'abc']]]),
            ErrorCodes::VALIDATION_FAILED,
            'must be numeric',
        );
        $this->assertApi(
            fn () => $this->build(['metrics' => ['revenue'], 'filters' => [['field' => 'order_date', 'op' => '=', 'value' => '15/01/2025']]]),
            ErrorCodes::VALIDATION_FAILED,
            'ISO date',
        );
        $this->assertApi(
            fn () => $this->build(['metrics' => ['revenue'], 'filters' => [['field' => 'order_date', 'op' => '=', 'value' => '2025-02-30']]]),
            ErrorCodes::VALIDATION_FAILED,
            'not a valid calendar date',
        );
        $this->assertApi(
            fn () => $this->build(['metrics' => ['revenue'], 'filters' => [['field' => 'status', 'op' => 'matches', 'value' => 'x']]]),
            ErrorCodes::VALIDATION_FAILED,
            'Unknown filter op',
        );
        $this->assertApi(
            fn () => $this->build(['metrics' => ['revenue'], 'filters' => [['field' => 'revenue', 'op' => 'contains', 'value' => 'x']]]),
            ErrorCodes::VALIDATION_FAILED,
            'numeric ops only',
        );
    }

    // ── misc invariants ─────────────────────────────────────────────────────

    public function test_empty_query_is_refused(): void
    {
        $this->assertApi(
            fn () => $this->build([]),
            ErrorCodes::VALIDATION_FAILED,
            'at least one dimension or metric',
        );
    }

    public function test_fanout_warning_only_for_additive_metrics_with_kept_joins(): void
    {
        $withJoin = $this->build(['dimensions' => [['field' => 'country']], 'metrics' => ['revenue']]);
        $this->assertSame(['fanout'], $withJoin->warnings);

        $noJoin = $this->build(['metrics' => ['revenue']]);
        $this->assertSame([], $noJoin->warnings);

        $nonAdditive = $this->build(['dimensions' => [['field' => 'country']], 'metrics' => ['max_total']]);
        $this->assertSame([], $nonAdditive->warnings);
    }

    public function test_fingerprint_is_stable_and_input_sensitive(): void
    {
        $query = ['dimensions' => [['field' => 'country']], 'metrics' => ['revenue'], 'limit' => 100];

        $a = $this->builder->build($this->dataset, $query, 'sqlite');
        $b = $this->builder->build($this->dataset, $query, 'sqlite');
        $this->assertSame($a->fingerprint, $b->fingerprint);

        $c = $this->builder->build($this->dataset, array_merge($query, ['limit' => 99]), 'sqlite');
        $this->assertNotSame($a->fingerprint, $c->fingerprint);

        $d = $this->builder->build($this->dataset, $query, 'pgsql');
        $this->assertNotSame($a->fingerprint, $d->fingerprint);
    }

    public function test_pgsql_and_mysql_compile_the_same_query_shape(): void
    {
        $query = [
            'dimensions' => [['field' => 'order_date', 'bucket' => 'month']],
            'metrics' => ['paid_revenue'],
            'filters' => [['field' => 'revenue', 'op' => '>', 'value' => 100]],
            'orderBy' => [['ref' => 'order_date', 'dir' => 'asc']],
            'limit' => 10,
        ];

        $pg = $this->builder->build($this->dataset, $query, 'pgsql');
        $this->assertSame(
            'select cast(date_trunc(\'month\', "o"."order_date") as date) as "d0", '
            .'sum(case when ("o"."status" = ?) then "o"."total" end) as "m0" '
            .'from "orders" as "o" '
            .'group by cast(date_trunc(\'month\', "o"."order_date") as date) '
            .'having (sum("o"."total") > ?) '
            .'order by "d0" asc limit 11',
            $pg->sql,
        );
        $this->assertSame(['paid', 100], $pg->bindings);

        $my = $this->builder->build($this->dataset, $query, 'mysql');
        $this->assertSame(
            'select date(date_format(`o`.`order_date`, \'%Y-%m-01\')) as `d0`, '
            .'sum(case when (`o`.`status` = ?) then `o`.`total` end) as `m0` '
            .'from `orders` as `o` '
            .'group by date(date_format(`o`.`order_date`, \'%Y-%m-01\')) '
            .'having (sum(`o`.`total`) > ?) '
            .'order by `d0` asc limit 11',
            $my->sql,
        );
        $this->assertSame(['paid', 100], $my->bindings);
    }
}
