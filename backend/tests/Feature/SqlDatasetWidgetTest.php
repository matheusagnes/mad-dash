<?php

namespace Tests\Feature;

use App\Models\Dataset;
use App\Models\DataSource;
use Tests\ClientDatabaseTestCase;

/**
 * Model and pivot widgets over a SQL-BASED dataset, end-to-end through the
 * API: save-time dry-run (incl. required base params stubbed and {param}
 * filters targeting dataset params), rendering with dataset-param
 * passthrough (values asserted against the fixture), per-param-value result
 * cache keys, and the widget `params` metadata carrying the dataset's params.
 */
class SqlDatasetWidgetTest extends ClientDatabaseTestCase
{
    private function paidOrdersDefinition(array $overrides = []): array
    {
        return array_merge([
            'base' => 'sql',
            'sql' => 'SELECT o.id AS id, o.order_date AS order_date, o.total AS total, c.country AS country '
                .'FROM orders o LEFT JOIN customers c ON c.id = o.customer_id '
                ."WHERE o.status = 'paid' AND (:country IS NULL OR c.country = :country)",
            'params' => [
                ['name' => 'country', 'type' => 'string'],
            ],
            'fields' => [
                ['name' => 'order_date', 'label' => 'Order date', 'type' => 'date', 'column' => 'order_date'],
                ['name' => 'total', 'label' => 'Total', 'type' => 'number', 'column' => 'total'],
                ['name' => 'country', 'label' => 'Country', 'type' => 'string', 'column' => 'country'],
            ],
            'metrics' => [
                ['name' => 'revenue', 'label' => 'Revenue', 'agg' => 'sum', 'field' => 'total'],
                ['name' => 'orders_count', 'label' => 'Orders', 'agg' => 'count', 'field' => '*'],
            ],
        ], $overrides);
    }

    private function makeSqlDataset(DataSource $dataSource, array $definition = []): Dataset
    {
        return Dataset::create([
            'data_source_id' => $dataSource->id,
            'name' => 'Paid orders (SQL)',
            'slug' => 'paid-orders-'.fake()->unique()->lexify('????'),
            'definition' => $definition ?: $this->paidOrdersDefinition(),
        ]);
    }

    private function revenueByCountrySpec(array $overrides = []): array
    {
        return array_merge([
            'query' => [
                'dimensions' => [['field' => 'country']],
                'metrics' => ['revenue'],
                'orderBy' => [['ref' => 'revenue', 'dir' => 'desc']],
            ],
            'params' => [],
            'map' => ['labelCol' => 'country', 'valueCol' => 'revenue'],
            'display' => ['type' => 'bar', 'style' => ['title' => 'Revenue by country']],
        ], $overrides);
    }

    // ── model widget ────────────────────────────────────────────────────────

    public function test_model_widget_over_a_sql_dataset_saves_and_renders(): void
    {
        $this->seedSales();
        $dataset = $this->makeSqlDataset($this->dataSource());

        // Save runs the headless dry-run over the SQL base — must pass.
        $create = $this->postJson('/api/v1/widgets', [
            'name' => 'Revenue by country (sql dataset)',
            'kind' => 'model',
            'datasetUlid' => $dataset->ulid,
            'spec' => $this->revenueByCountrySpec(),
        ]);
        $create->assertStatus(201);
        $ulid = $create->json('data.ulid');

        // The dataset's base params surface as accepted widget params.
        $this->assertSame([
            ['name' => 'country', 'label' => 'country', 'kind' => 'search', 'type' => 'string'],
        ], $create->json('data.params'));

        // Paid-only base, no param: JP 300.75, BR 200.5.
        $all = $this->getJson("/api/v1/widgets/{$ulid}/render");
        $all->assertOk()
            ->assertJsonPath('data.block.type', 'bar')
            ->assertJsonPath('meta.truncated', false);
        $this->assertSame(2, $all->json('meta.rowCount'));
        $this->assertSame([
            ['label' => 'JP', 'value' => 300.75],
            ['label' => 'BR', 'value' => 200.5],
        ], $all->json('data.block.data'));
        // No join graph in a SQL base → no fanout advisory.
        $this->assertSame([], $all->json('meta.warnings'));

        // The dataset param narrows the BASE relation at render time.
        $filtered = $this->getJson(
            "/api/v1/widgets/{$ulid}/render?params=".urlencode('{"country":"BR"}'),
        );
        $filtered->assertOk();
        $this->assertSame(1, $filtered->json('meta.rowCount'));
        $this->assertSame([
            ['label' => 'BR', 'value' => 200.5],
        ], $filtered->json('data.block.data'));

        $this->assertNoSqlKeyAnywhere($all->json());
        $this->assertNoSqlKeyAnywhere($filtered->json());
    }

    public function test_widget_filter_param_may_target_a_dataset_param(): void
    {
        $this->seedSales();
        $dataset = $this->makeSqlDataset($this->dataSource());

        // {param: country} with NO spec.params declaration: the name resolves
        // against the dataset's base params (save would 422 otherwise).
        $create = $this->postJson('/api/v1/widgets', [
            'name' => 'Filter targets dataset param',
            'kind' => 'model',
            'datasetUlid' => $dataset->ulid,
            'spec' => $this->revenueByCountrySpec([
                'query' => [
                    'dimensions' => [['field' => 'country']],
                    'metrics' => ['revenue'],
                    'filters' => [['field' => 'country', 'op' => '=', 'param' => 'country']],
                    'orderBy' => [['ref' => 'revenue', 'dir' => 'desc']],
                ],
            ]),
        ]);
        $create->assertStatus(201);
        $ulid = $create->json('data.ulid');

        // Absent optional param: base passes all, the clause drops → 2 groups.
        $all = $this->getJson("/api/v1/widgets/{$ulid}/render");
        $all->assertOk();
        $this->assertSame(2, $all->json('meta.rowCount'));

        // Bound: filters both the base AND the outer WHERE → BR only.
        $filtered = $this->getJson(
            "/api/v1/widgets/{$ulid}/render?params=".urlencode('{"country":"BR"}'),
        );
        $filtered->assertOk();
        $this->assertSame(1, $filtered->json('meta.rowCount'));
    }

    public function test_required_base_param_is_stubbed_at_save_but_enforced_at_render(): void
    {
        $this->seedSales();
        $dataset = $this->makeSqlDataset($this->dataSource(), $this->paidOrdersDefinition([
            'params' => [['name' => 'country', 'type' => 'string', 'required' => true]],
        ]));

        // Save-time dry-run substitutes a representative value — never 422.
        $create = $this->postJson('/api/v1/widgets', [
            'name' => 'Requires country',
            'kind' => 'model',
            'datasetUlid' => $dataset->ulid,
            'spec' => $this->revenueByCountrySpec(),
        ]);
        $create->assertStatus(201);
        $ulid = $create->json('data.ulid');

        $this->getJson("/api/v1/widgets/{$ulid}/render")
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'params.invalid')
            ->assertJsonPath('error.details.param', 'country');

        $bound = $this->getJson(
            "/api/v1/widgets/{$ulid}/render?params=".urlencode('{"country":"JP"}'),
        );
        $bound->assertOk();
        $this->assertSame(1, $bound->json('meta.rowCount'));
    }

    // ── pivot widget ────────────────────────────────────────────────────────

    public function test_pivot_widget_over_a_sql_dataset_renders(): void
    {
        $this->seedSales();
        $dataset = $this->makeSqlDataset($this->dataSource());

        $create = $this->postJson('/api/v1/widgets', [
            'name' => 'Paid revenue pivot',
            'kind' => 'pivot',
            'datasetUlid' => $dataset->ulid,
            'spec' => [
                'pivot' => [
                    'rows' => [['field' => 'country']],
                    'cols' => [],
                    'values' => [['metric' => 'revenue']],
                    'options' => ['grandTotal' => true],
                ],
                'params' => [],
                'display' => ['style' => ['title' => 'Paid revenue by country']],
            ],
        ]);
        $create->assertStatus(201);
        $ulid = $create->json('data.ulid');

        $all = $this->getJson("/api/v1/widgets/{$ulid}/render");
        $all->assertOk()->assertJsonPath('data.block.type', 'pivot');
        $this->assertSame([['BR'], ['JP']], $all->json('data.block.rowHeaders'));
        $this->assertEqualsWithDelta(501.25, $all->json('data.block.grandTotal.0'), 0.001);

        // Dataset param narrows the base before pivoting.
        $filtered = $this->getJson(
            "/api/v1/widgets/{$ulid}/render?params=".urlencode('{"country":"BR"}'),
        );
        $filtered->assertOk();
        $this->assertSame([['BR']], $filtered->json('data.block.rowHeaders'));
        $this->assertEqualsWithDelta(200.5, $filtered->json('data.block.grandTotal.0'), 0.001);

        $this->assertNoSqlKeyAnywhere($all->json());
    }

    // ── result cache ────────────────────────────────────────────────────────

    public function test_result_cache_keys_dataset_param_values_distinctly(): void
    {
        $this->seedSales();
        $dataset = $this->makeSqlDataset($this->dataSource());

        $create = $this->postJson('/api/v1/widgets', [
            'name' => 'Cached per country',
            'kind' => 'model',
            'datasetUlid' => $dataset->ulid,
            'spec' => $this->revenueByCountrySpec(),
        ]);
        $create->assertStatus(201);
        $ulid = $create->json('data.ulid');

        $br = $this->getJson("/api/v1/widgets/{$ulid}/render?params=".urlencode('{"country":"BR"}'));
        $br->assertOk()->assertJsonPath('meta.cache', 'miss');
        $this->assertSame(200.5, $br->json('data.block.data.0.value'));

        // Same param value → same key → a hit with the same payload.
        $brAgain = $this->getJson("/api/v1/widgets/{$ulid}/render?params=".urlencode('{"country":"BR"}'));
        $brAgain->assertOk()->assertJsonPath('meta.cache', 'hit');
        $this->assertSame($br->json('data.block.data'), $brAgain->json('data.block.data'));

        // Different value → different key → a fresh execution, fresh numbers.
        $jp = $this->getJson("/api/v1/widgets/{$ulid}/render?params=".urlencode('{"country":"JP"}'));
        $jp->assertOk()->assertJsonPath('meta.cache', 'miss');
        $this->assertSame(300.75, $jp->json('data.block.data.0.value'));

        // And the no-param render keys separately from both.
        $all = $this->getJson("/api/v1/widgets/{$ulid}/render");
        $all->assertOk()->assertJsonPath('meta.cache', 'miss');
        $this->assertSame(2, $all->json('meta.rowCount'));
    }

    /** No render-path response may carry a `sql` key at any depth. */
    private function assertNoSqlKeyAnywhere(mixed $payload, string $path = 'response'): void
    {
        if (! is_array($payload)) {
            return;
        }

        foreach ($payload as $key => $value) {
            if (is_string($key)) {
                $this->assertNotSame('sql', strtolower($key), "Key `sql` leaked into the response at {$path}.{$key}");
            }
            $this->assertNoSqlKeyAnywhere($value, $path.'.'.$key);
        }
    }
}
