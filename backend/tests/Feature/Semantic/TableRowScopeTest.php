<?php

namespace Tests\Feature\Semantic;

use App\Exceptions\ApiException;
use App\Services\Query\QueryCache;
use App\Services\Query\SqlGuard;
use App\Services\Semantic\CompiledDataset;
use App\Services\Semantic\CompiledQuery;
use App\Services\Semantic\DatasetCompiler;
use App\Services\Semantic\SqlBuilder;
use App\Services\Semantic\TableRowScope;
use App\Services\Widgets\PivotQueryPlanner;
use App\Support\ErrorCodes;
use App\Support\Json;
use InvalidArgumentException;
use PDO;
use PHPUnit\Framework\Attributes\DataProvider;
use Tests\ClientDatabaseTestCase;

/** Compiler/cache primitives only: these tests do not claim Studio enforcement. */
class TableRowScopeTest extends ClientDatabaseTestCase
{
    protected function setUp(): void
    {
        parent::setUp();
        $this->seedSales();
    }

    private function definition(): array
    {
        return [
            'primary' => 'o',
            'tables' => [
                ['alias' => 'o', 'name' => 'orders', 'key' => 'id'],
                ['alias' => 'c', 'name' => 'customers', 'key' => 'id'],
                ['alias' => 'i', 'name' => 'order_items', 'key' => 'id'],
            ],
            'joins' => [
                ['left' => 'o', 'right' => 'c', 'type' => 'left', 'cardinality' => 'one',
                    'on' => [['left' => 'customer_id', 'right' => 'id']]],
                ['left' => 'o', 'right' => 'i', 'type' => 'left', 'cardinality' => 'many',
                    'on' => [['left' => 'id', 'right' => 'order_id']]],
            ],
            'fields' => [
                ['name' => 'status', 'type' => 'string', 'table' => 'o', 'column' => 'status'],
                ['name' => 'total', 'type' => 'number', 'table' => 'o', 'column' => 'total'],
                ['name' => 'country', 'type' => 'string', 'table' => 'c', 'column' => 'country'],
                ['name' => 'product', 'type' => 'string', 'table' => 'i', 'column' => 'product'],
                ['name' => 'qty', 'type' => 'number', 'table' => 'i', 'column' => 'qty'],
            ],
            'metrics' => [
                ['name' => 'revenue', 'agg' => 'sum', 'field' => 'total'],
                ['name' => 'orders_count', 'agg' => 'count', 'field' => '*'],
                ['name' => 'avg_total', 'agg' => 'avg', 'field' => 'total'],
                ['name' => 'units', 'agg' => 'sum', 'field' => 'qty'],
                ['name' => 'paid_revenue', 'agg' => 'sum', 'field' => 'total',
                    'filter' => [['field' => 'status', 'op' => '=', 'value' => 'paid']]],
            ],
        ];
    }

    private function dataset(): CompiledDataset
    {
        return (new DatasetCompiler)->compile($this->definition(), 'sqlite');
    }

    private function orderScope(array $values): TableRowScope
    {
        return new TableRowScope([
            ['name' => 'orders', 'mode' => 'filter', 'column' => 'customer_id', 'values' => $values],
            ['name' => 'customers', 'mode' => 'all'],
            ['name' => 'order_items', 'mode' => 'all'],
        ]);
    }

    private function build(array $query, ?TableRowScope $scope): CompiledQuery
    {
        return (new SqlBuilder)->build($this->dataset(), $query, 'sqlite', rowScope: $scope);
    }

    private function rows(CompiledQuery $query): array
    {
        (new SqlGuard)->validate($query->sql, 'sqlite');
        $statement = $this->clientPdo->prepare($query->sql);
        $statement->execute($query->bindings);

        return $statement->fetchAll(PDO::FETCH_ASSOC);
    }

    private function assertDenied(callable $call, string $reason): void
    {
        try {
            $call();
            $this->fail('Expected a refused scoped compilation.');
        } catch (ApiException $exception) {
            $this->assertSame(403, $exception->status);
            $this->assertSame(ErrorCodes::AUTH_FORBIDDEN, $exception->errorCode);
            $this->assertSame($reason, $exception->details['reason']);
        }
    }

    public function test_primary_scope_applies_before_aggregation_and_cannot_be_overridden_by_query_input(): void
    {
        $query = ['metrics' => ['revenue', 'orders_count'], 'rowScope' => ['mode' => 'all']];
        $first = $this->build($query, $this->orderScope([1]));
        $second = $this->build($query, $this->orderScope([2]));

        $this->assertSame([['m0' => 200.5, 'm1' => 2]], $this->rows($first));
        $this->assertSame([['m0' => 99.9, 'm1' => 2]], $this->rows($second));
        $this->assertNotSame($first->fingerprint, $second->fingerprint);
        // The shared DatasetCompiler memo must never retain a previous caller's scope.
        $unscoped = $this->build($query, null);
        $this->assertEqualsWithDelta(643.15, $this->rows($unscoped)[0]['m0'], 0.001);
        $this->assertSame(6, $this->rows($unscoped)[0]['m1']);
        $this->assertSame($first->sql, $this->build($query, $this->orderScope([1]))->sql);
    }

    public function test_empty_values_deny_every_row_instead_of_removing_the_restriction(): void
    {
        $compiled = $this->build(['metrics' => ['revenue', 'orders_count']], $this->orderScope([]));
        $this->assertSame([['m0' => null, 'm1' => 0]], $this->rows($compiled));
        $this->assertSame([], $compiled->bindings);
    }

    public function test_missing_primary_or_used_join_policy_is_refused_but_unused_joins_are_pruned(): void
    {
        $this->assertDenied(
            fn () => $this->build(['metrics' => ['orders_count']], new TableRowScope([])),
            'row_scope_table_missing',
        );
        $primaryOnly = new TableRowScope([
            ['name' => 'orders', 'mode' => 'filter', 'column' => 'customer_id', 'values' => [1]],
        ]);
        $this->assertSame([['m0' => 2]], $this->rows($this->build(['metrics' => ['orders_count']], $primaryOnly)));
        $this->assertDenied(
            fn () => $this->build(['dimensions' => [['field' => 'country']], 'metrics' => ['orders_count']], $primaryOnly),
            'row_scope_table_missing',
        );
        $this->assertDenied(
            fn () => $this->build(['metrics' => ['revenue', 'units']], $primaryOnly),
            'row_scope_table_missing',
        );
    }

    public function test_join_scope_hides_related_rows_without_turning_a_left_join_into_an_inner_join(): void
    {
        $scope = new TableRowScope([
            ['name' => 'orders', 'mode' => 'all'],
            ['name' => 'customers', 'mode' => 'filter', 'column' => 'country', 'values' => ['BR']],
        ]);
        $query = ['dimensions' => [['field' => 'country']], 'metrics' => ['revenue', 'orders_count'],
            'orderBy' => [['ref' => 'country', 'dir' => 'asc']]];
        $rows = $this->rows($this->build($query, $scope));

        $this->assertCount(2, $rows);
        $this->assertNull($rows[0]['d0']);
        $this->assertEqualsWithDelta(442.65, $rows[0]['m0'], 0.001);
        $this->assertSame(4, $rows[0]['m1']);
        $this->assertSame(['d0' => 'BR', 'm0' => 200.5, 'm1' => 2], $rows[1]);
    }

    public function test_inner_join_scope_and_user_filters_intersect(): void
    {
        $definition = $this->definition();
        $definition['joins'][0]['type'] = 'inner';
        $dataset = (new DatasetCompiler)->compile($definition);
        $scope = new TableRowScope([
            ['name' => 'orders', 'mode' => 'filter', 'column' => 'customer_id', 'values' => [1, 2]],
            ['name' => 'customers', 'mode' => 'filter', 'column' => 'country', 'values' => ['BR']],
        ]);
        $compiled = (new SqlBuilder)->build($dataset, [
            'dimensions' => [['field' => 'country']], 'metrics' => ['revenue'],
            'filters' => [['field' => 'total', 'op' => '>', 'value' => 100]],
        ], 'sqlite', rowScope: $scope);

        $this->assertSame([['d0' => 'BR', 'm0' => 120.5]], $this->rows($compiled));
    }

    public function test_fanout_deduplication_sees_only_scoped_source_rows(): void
    {
        $compiled = $this->build([
            'metrics' => ['revenue', 'orders_count', 'avg_total', 'units'],
            'filters' => [['field' => 'product', 'op' => 'is_not_null']],
        ], $this->orderScope([1]));

        $this->assertSame(['o'], $compiled->deduplicatedAliases);
        $this->assertSame([['m0' => 200.5, 'm1' => 2, 'm2' => 100.25, 'm3' => 7]], $this->rows($compiled));
    }

    public function test_primary_join_select_where_and_having_bindings_keep_their_sql_order(): void
    {
        $scope = new TableRowScope([
            ['name' => 'orders', 'mode' => 'filter', 'column' => 'customer_id', 'values' => [1]],
            ['name' => 'customers', 'mode' => 'filter', 'column' => 'country', 'values' => ['BR']],
            ['name' => 'order_items', 'mode' => 'filter', 'column' => 'product', 'values' => ['Beans', 'Filter']],
        ]);
        foreach ([false, true] as $fanout) {
            $query = [
                'dimensions' => [['field' => 'country']],
                'metrics' => ['paid_revenue'],
                'filters' => [
                    ['field' => 'status', 'op' => '=', 'value' => 'paid'],
                    ['field' => 'paid_revenue', 'op' => '>', 'value' => 100],
                ],
            ];
            if ($fanout) {
                $query['metrics'][] = 'units';
            }
            $compiled = $this->build($query, $scope);
            $rows = $this->rows($compiled);
            $this->assertSame(200.5, $rows[0]['m0']);
            $this->assertSame('BR', $rows[0]['d0']);
            if ($fanout) {
                $this->assertSame(5, $rows[0]['m1']);
            }
        }
    }

    public function test_self_joins_cannot_evade_the_physical_table_scope_through_aliases(): void
    {
        $dataset = (new DatasetCompiler)->compile([
            'primary' => 'first_order',
            'tables' => [
                ['alias' => 'first_order', 'name' => 'orders'],
                ['alias' => 'second_order', 'name' => 'orders'],
            ],
            'joins' => [['left' => 'first_order', 'right' => 'second_order', 'type' => 'inner',
                'on' => [['left' => 'customer_id', 'right' => 'customer_id']]]],
            'fields' => [
                ['name' => 'first_id', 'type' => 'number', 'table' => 'first_order', 'column' => 'id'],
                ['name' => 'second_id', 'type' => 'number', 'table' => 'second_order', 'column' => 'id'],
            ], 'metrics' => [],
        ]);
        $compiled = (new SqlBuilder)->build($dataset, [
            'dimensions' => [['field' => 'first_id'], ['field' => 'second_id']],
            'orderBy' => [['ref' => 'first_id'], ['ref' => 'second_id']],
        ], 'sqlite', rowScope: $this->orderScope([1]));

        $this->assertSame([1, 1], $compiled->bindings);
        $this->assertSame([
            ['d0' => 1, 'd1' => 1], ['d0' => 1, 'd1' => 2],
            ['d0' => 2, 'd1' => 1], ['d0' => 2, 'd1' => 2],
        ], $this->rows($compiled));
    }

    public function test_schema_qualification_is_exact_and_not_a_way_to_reuse_another_table_policy(): void
    {
        $definition = $this->definition();
        $definition['tables'][0]['schema'] = 'main';
        $dataset = (new DatasetCompiler)->compile($definition);
        $query = ['metrics' => ['orders_count']];
        $this->assertDenied(
            fn () => (new SqlBuilder)->build($dataset, $query, 'sqlite', rowScope: $this->orderScope([1])),
            'row_scope_table_missing',
        );
        $scope = new TableRowScope([
            ['name' => 'orders', 'schema' => 'main', 'mode' => 'filter', 'column' => 'customer_id', 'values' => [1]],
        ]);
        $this->assertSame([['m0' => 2]], $this->rows((new SqlBuilder)->build($dataset, $query, 'sqlite', rowScope: $scope)));
    }

    public function test_values_are_bound_even_when_they_look_like_sql(): void
    {
        $value = "paid') OR 1=1 --";
        $scope = new TableRowScope([
            ['name' => 'orders', 'mode' => 'filter', 'column' => 'status', 'values' => [$value]],
        ]);
        $compiled = $this->build(['metrics' => ['orders_count']], $scope);
        $this->assertStringNotContainsString($value, $compiled->sql);
        $this->assertSame([$value], $compiled->bindings);
        $this->assertSame([['m0' => 0]], $this->rows($compiled));
    }

    public function test_sql_bases_are_refused_instead_of_post_filtering_aggregated_results(): void
    {
        $dataset = (new DatasetCompiler)->compile([
            'base' => 'sql', 'sql' => 'select sum(total) as total from orders',
            'fields' => [['name' => 'total', 'column' => 'total', 'type' => 'number']],
            'metrics' => [['name' => 'revenue', 'field' => 'total', 'agg' => 'sum']],
        ]);
        $this->assertDenied(
            fn () => (new SqlBuilder)->build($dataset, ['metrics' => ['revenue']], 'sqlite', rowScope: $this->orderScope([1])),
            'row_scope_sql_base',
        );
        $this->assertDenied(
            fn () => (new SqlBuilder)->build($dataset, ['metrics' => ['revenue']], 'sqlite', rowScope: new TableRowScope([])),
            'row_scope_sql_base',
        );
    }

    public function test_pivot_average_companions_use_the_same_row_population(): void
    {
        $plan = (new PivotQueryPlanner)->plan($this->dataset(), [
            'rows' => [['field' => 'status']], 'cols' => [],
            'values' => [['metric' => 'avg_total']],
        ], 'sqlite', rowScope: $this->orderScope([1]));

        $this->assertSame([['d0' => 'paid', 'm0' => 100.25, 'm1' => 200.5, 'm2' => 2]], $this->rows($plan['query']));
        $this->assertSame(2, $plan['measures'][0]['sumIndex']);
        $this->assertSame(3, $plan['measures'][0]['countIndex']);
    }

    public function test_scope_fingerprints_ignore_order_and_duplicates_but_preserve_value_types(): void
    {
        $first = new TableRowScope([
            ['name' => 'orders', 'mode' => 'filter', 'column' => 'customer_id', 'values' => [2, 1, 2]],
            ['name' => 'customers', 'mode' => 'all'],
        ]);
        $second = new TableRowScope([
            ['name' => 'customers', 'mode' => 'all'],
            ['name' => 'orders', 'mode' => 'filter', 'column' => 'customer_id', 'values' => [1, 2]],
        ]);
        $this->assertSame($first->fingerprint, $second->fingerprint);
        $query = ['metrics' => ['revenue']];
        $this->assertSame($this->build($query, $first)->bindings, $this->build($query, $second)->bindings);
        $hashes = array_map(fn ($value) => $this->orderScope([$value])->fingerprint, [1, '1', true, 1.0, '01']);
        $this->assertCount(5, array_unique($hashes));
    }

    public function test_optional_cache_scope_separates_payloads_and_bypasses_old_render_contracts(): void
    {
        $cache = new QueryCache;
        $key = fn (?TableRowScope $scope) => $cache->key(123, 'model', 'spec', 'dataset', [], 100, 'sqlite', rowScopeFingerprint: $scope?->fingerprint);
        $first = $key($this->orderScope([1]));
        $second = $key($this->orderScope([2]));
        $unscoped = $key(null);
        $ingredients = [
            'dataSourceId' => 123, 'kind' => 'model', 'specHash' => 'spec', 'dataset' => 'dataset',
            'params' => [], 'limit' => 100, 'dialect' => 'sqlite', 'timezone' => null,
        ];
        $legacy = 'md:qc:'.Json::hash($ingredients);
        $cache->put($legacy, ['block' => ['value' => 'old positional colors']], 60, ['datasource' => 123]);
        $this->assertNotSame($legacy, $unscoped);
        $this->assertNull($cache->get($unscoped));
        $this->assertSame('md:qc:'.Json::hash($ingredients + ['renderContract' => 'category-colors-v1']), $unscoped);
        $this->assertCount(3, array_unique([$first, $second, $unscoped]));
        $cache->put($first, ['block' => ['value' => 200.5], 'columns' => [], 'meta' => []], 60, ['datasource' => 123]);
        $this->assertNotNull($cache->get($first));
        $this->assertNull($cache->get($second));
        $this->assertNull($cache->get($unscoped));
        $cache->forgetDataSource(123);
        $this->assertNull($cache->get($first));
    }

    public static function engines(): array
    {
        return array_combine(
            ['sqlite', 'mysql', 'pgsql', 'sqlsrv', 'clickhouse', 'bigquery', 'snowflake'],
            array_map(fn ($engine) => [$engine], ['sqlite', 'mysql', 'pgsql', 'sqlsrv', 'clickhouse', 'bigquery', 'snowflake']),
        );
    }

    #[DataProvider('engines')]
    public function test_each_dialect_quotes_scoped_tables_and_keeps_positional_bindings(string $engine): void
    {
        $scope = new TableRowScope([
            ['name' => 'orders', 'mode' => 'filter', 'column' => 'customer_id', 'values' => [1]],
            ['name' => 'customers', 'mode' => 'filter', 'column' => 'country', 'values' => ['BR']],
            ['name' => 'order_items', 'mode' => 'filter', 'column' => 'order_id', 'values' => [1, 2]],
        ]);
        foreach ([false, true] as $fanout) {
            $compiled = (new SqlBuilder)->build($this->dataset(), [
                'dimensions' => [['field' => 'country']],
                'metrics' => $fanout ? ['revenue', 'units'] : ['revenue'],
            ], $engine, rowScope: $scope);
            (new SqlGuard)->validate($compiled->sql, $engine);
            $this->assertSame($fanout ? [1, 'BR', 1, 2] : [1, 'BR'], $compiled->bindings);
            $this->assertSame(count($compiled->bindings), substr_count($compiled->sql, '?'));
            $this->assertStringNotContainsString("'BR'", $compiled->sql);
            $this->assertStringContainsString('left join (select * from ', $compiled->sql);
        }
    }

    public static function malformedScopes(): array
    {
        $filter = ['name' => 'orders', 'mode' => 'filter', 'column' => 'customer_id', 'values' => [1]];

        return [
            'missing mode' => [[['name' => 'orders']]],
            'unknown mode' => [[['name' => 'orders', 'mode' => 'allow']]],
            'missing values' => [[['name' => 'orders', 'mode' => 'filter', 'column' => 'customer_id']]],
            'null is not a grant' => [[array_replace($filter, ['values' => [null]])]],
            'nested values' => [[array_replace($filter, ['values' => [[1]]])]],
            'infinite values' => [[array_replace($filter, ['values' => [INF]])]],
            'column injection' => [[array_replace($filter, ['column' => 'customer_id) or 1=1'])]],
            'name injection' => [[array_replace($filter, ['name' => 'orders; select 1'])]],
            'ambiguous dotted name' => [[array_replace($filter, ['name' => 'main.orders'])]],
            'unknown operator' => [[array_replace($filter, ['operator' => '!='])]],
            'all cannot silently discard values' => [[array_replace($filter, ['mode' => 'all'])]],
            'duplicate physical table' => [[$filter, ['name' => 'orders', 'mode' => 'all']]],
            'unbounded values' => [[array_replace($filter, ['values' => range(0, 1000)])]],
        ];
    }

    #[DataProvider('malformedScopes')]
    public function test_malformed_scope_input_is_refused_without_coercion(array $tables): void
    {
        $this->expectException(InvalidArgumentException::class);
        new TableRowScope($tables);
    }
}
