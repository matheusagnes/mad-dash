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
 * SqlBuilder over a SQL-BASED dataset (base 'sql'): the raw SELECT compiles
 * as `FROM (…) AS "__md_base"` with its resolved param values bound in the
 * 'from' bucket. Every result-shaped assertion EXECUTES the compiled SQL +
 * bindings against the real SQLite fixture — correct rows are the proof that
 * the flattened binding order (select → from → where → groupBy → having)
 * corresponds positionally to the SQL text.
 */
class SqlBaseBuilderTest extends ClientDatabaseTestCase
{
    private SqlBuilder $builder;

    private CompiledDataset $dataset;

    protected function setUp(): void
    {
        parent::setUp();
        $this->seedSales();

        $this->builder = new SqlBuilder;
        $this->dataset = (new DatasetCompiler)->compile([
            'base' => 'sql',
            'sql' => 'SELECT o.id AS id, o.order_date AS order_date, o.status AS status, '
                .'o.total AS total, c.country AS country '
                .'FROM orders o LEFT JOIN customers c ON c.id = o.customer_id '
                .'WHERE (:country IS NULL OR c.country = :country) '
                .'AND (:status IS NULL OR o.status = :status)',
            'params' => [
                ['name' => 'country', 'type' => 'string'],
                ['name' => 'status', 'type' => 'string'],
            ],
            'fields' => [
                ['name' => 'order_date', 'type' => 'date', 'column' => 'order_date'],
                ['name' => 'status', 'type' => 'string', 'column' => 'status'],
                ['name' => 'total', 'type' => 'number', 'column' => 'total'],
                ['name' => 'country', 'type' => 'string', 'column' => 'country'],
                ['name' => 'total_with_tax', 'type' => 'number', 'expression' => 'total * 1.1'],
            ],
            'metrics' => [
                ['name' => 'revenue', 'agg' => 'sum', 'field' => 'total'],
                ['name' => 'orders_count', 'agg' => 'count', 'field' => '*'],
                ['name' => 'paid_revenue', 'agg' => 'sum', 'field' => 'total',
                    'filter' => ['field' => 'status', 'op' => '=', 'value' => 'paid']],
            ],
        ], 'sqlite');
    }

    /** Build with base params resolved exactly like the render pipeline does. */
    private function build(array $query, array $requestParams = [], ?int $rowCap = null): CompiledQuery
    {
        return $this->builder->build(
            $this->dataset,
            $query,
            'sqlite',
            null,
            $rowCap,
            $this->builder->resolveBaseParams($this->dataset, $requestParams),
        );
    }

    /** Execute the compiled query against the client SQLite fixture. */
    private function rows(CompiledQuery $compiled): array
    {
        $stmt = $this->clientPdo->prepare($compiled->sql);
        $stmt->execute($compiled->bindings);

        return $stmt->fetchAll(PDO::FETCH_ASSOC);
    }

    // ── base subquery ───────────────────────────────────────────────────────

    public function test_aggregates_execute_correctly_over_the_sql_base(): void
    {
        $compiled = $this->build([
            'dimensions' => [['field' => 'country']],
            'metrics' => ['revenue'],
            'orderBy' => [['ref' => 'revenue', 'dir' => 'desc']],
        ]);

        // The base SELECT is a derived table aliased to the reserved name;
        // field refs address it through the grammar-wrapped alias.
        $this->assertStringContainsString('as "__md_base"', $compiled->sql);
        $this->assertStringContainsString('"__md_base"."country"', $compiled->sql);

        // Both optional params resolve to null → the base passes every row.
        $this->assertSame([
            ['d0' => 'JP', 'm0' => 300.75],
            ['d0' => 'BR', 'm0' => 200.5],
            ['d0' => 'DE', 'm0' => 99.9],
            ['d0' => null, 'm0' => 42.0],
        ], $this->rows($compiled));

        // No join graph → never a fanout advisory.
        $this->assertSame([], $compiled->warnings);
    }

    public function test_filtered_metric_compiles_over_the_base(): void
    {
        $compiled = $this->build(['metrics' => ['paid_revenue']]);

        $this->assertStringContainsString('sum(case when', $compiled->sql);
        $this->assertEqualsWithDelta(501.25, $this->rows($compiled)[0]['m0'], 0.001);
    }

    // ── dataset params ──────────────────────────────────────────────────────

    public function test_dataset_param_filters_base_rows(): void
    {
        $query = [
            'dimensions' => [['field' => 'status']],
            'metrics' => ['orders_count'],
            'orderBy' => [['ref' => 'status', 'dir' => 'asc']],
        ];

        // No params: all six orders → four status groups.
        $this->assertCount(4, $this->rows($this->build($query)));

        // country=BR narrows the BASE relation before grouping: two paid rows.
        $this->assertSame(
            [['d0' => 'paid', 'm0' => 2]],
            $this->rows($this->build($query, ['country' => 'BR'])),
        );
    }

    public function test_required_base_param_missing_is_422_params_invalid(): void
    {
        $dataset = (new DatasetCompiler)->compile([
            'base' => 'sql',
            'sql' => 'SELECT o.total AS total FROM orders o WHERE o.status = :status',
            'params' => [['name' => 'status', 'type' => 'string', 'required' => true]],
            'fields' => [['name' => 'total', 'type' => 'number', 'column' => 'total']],
            'metrics' => [],
        ], 'sqlite');

        try {
            $this->builder->resolveBaseParams($dataset, []);
            $this->fail('Expected ApiException params.invalid');
        } catch (ApiException $e) {
            $this->assertSame(ErrorCodes::PARAMS_INVALID, $e->errorCode);
            $this->assertSame(422, $e->status);
            $this->assertSame('status', $e->details['param']);
        }

        // With a value supplied the base filters: three distinct paid totals.
        $compiled = $this->builder->build(
            $dataset,
            ['dimensions' => [['field' => 'total']]],
            'sqlite',
            null,
            null,
            $this->builder->resolveBaseParams($dataset, ['status' => 'paid']),
        );
        $this->assertCount(3, $this->rows($compiled));
    }

    // ── binding order ───────────────────────────────────────────────────────

    public function test_bindings_flatten_in_sql_text_order_across_all_buckets(): void
    {
        // select (calculated dim literal 1.1) + from (base params) + where
        // (field filter) + groupBy (dim repeat) + having (metric filter),
        // simultaneously.
        $compiled = $this->build([
            'dimensions' => [['field' => 'total_with_tax']],
            'metrics' => ['orders_count'],
            'filters' => [
                ['field' => 'country', 'op' => '=', 'value' => 'BR'],
                ['field' => 'revenue', 'op' => '>', 'value' => 100],
            ],
        ], ['status' => 'paid']);

        // select → from (:country ×2, :status ×2 in occurrence order) →
        // where → groupBy → having: exactly the SQL text order.
        $this->assertSame(
            [1.1, null, null, 'paid', 'paid', 'BR', 1.1, 100],
            $compiled->bindings,
        );

        // Executing proves the positional correspondence: paid ∧ BR leaves
        // orders 120.5 and 80; grouped by total*1.1, HAVING revenue > 100
        // keeps only the 132.55 group with a single order.
        $rows = $this->rows($compiled);
        $this->assertCount(1, $rows);
        $this->assertEqualsWithDelta(132.55, $rows[0]['d0'], 0.001);
        $this->assertSame(1, $rows[0]['m0']);
    }

    // ── robustness ──────────────────────────────────────────────────────────

    public function test_trailing_semicolon_and_comment_in_the_base_are_tolerated(): void
    {
        $dataset = (new DatasetCompiler)->compile([
            'base' => 'sql',
            'sql' => 'SELECT o.total AS total FROM orders o; -- note',
            'params' => [],
            'fields' => [['name' => 'total', 'type' => 'number', 'column' => 'total']],
            'metrics' => [],
        ], 'sqlite');

        $compiled = $this->builder->build(
            $dataset,
            ['dimensions' => [['field' => 'total']]],
            'sqlite',
        );

        // Six distinct totals incl. the NULL group — the embed stripped the
        // trailing `;` and the newline kept the comment from swallowing `)`.
        $this->assertCount(6, $this->rows($compiled));
    }

    public function test_mysql_and_pgsql_dialects_compile_the_base_alias(): void
    {
        $query = ['dimensions' => [['field' => 'country']], 'metrics' => ['revenue']];
        $params = $this->builder->resolveBaseParams($this->dataset, []);

        $mysql = $this->builder->build($this->dataset, $query, 'mysql', null, null, $params);
        $this->assertStringContainsString('`__md_base`', $mysql->sql);

        $pgsql = $this->builder->build($this->dataset, $query, 'pgsql', null, null, $params);
        $this->assertStringContainsString('"__md_base"', $pgsql->sql);
    }

    public function test_distinct_base_param_values_fingerprint_distinctly(): void
    {
        $query = ['dimensions' => [['field' => 'country']], 'metrics' => ['revenue']];

        $br = $this->build($query, ['country' => 'BR']);
        $jp = $this->build($query, ['country' => 'JP']);
        $brAgain = $this->build($query, ['country' => 'BR']);

        $this->assertNotSame($br->fingerprint, $jp->fingerprint);
        $this->assertSame($br->fingerprint, $brAgain->fingerprint);
    }
}
