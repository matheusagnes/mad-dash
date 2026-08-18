<?php

namespace Tests\Feature;

use App\Models\Dataset;
use App\Models\DataSource;
use Tests\ClientDatabaseTestCase;

/**
 * SQL-based datasets (definition base 'sql') end-to-end over the API:
 * save-time validation (SqlGuard fail-closed, exact placeholder/param set,
 * field rules, forbidden table-mode keys), preview with dataset params
 * (values asserted against the fixture, required-param 422), field-values,
 * and the POST /datasets/probe scaffolding endpoint (columns + sample rows,
 * guard, editor-only).
 */
class SqlDatasetTest extends ClientDatabaseTestCase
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
                ['name' => 'total_with_tax', 'label' => 'Total with tax', 'type' => 'number', 'expression' => 'total * 1.1'],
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

    // ── save-time validation ────────────────────────────────────────────────

    public function test_create_normalizes_the_sql_definition(): void
    {
        $dataSource = $this->dataSource();

        $create = $this->postJson('/api/v1/datasets', [
            'name' => 'Paid orders (SQL)',
            'dataSourceUlid' => $dataSource->ulid,
            'definition' => $this->paidOrdersDefinition(),
        ]);

        $create->assertStatus(201)
            ->assertJsonPath('data.definition.base', 'sql')
            ->assertJsonPath('data.definition.params.0.name', 'country')
            ->assertJsonPath('data.definition.params.0.type', 'string')
            ->assertJsonPath('data.definition.params.0.required', false)
            ->assertJsonPath('data.definition.fields.0.column', 'order_date')
            ->assertJsonPath('data.definition.metrics.0.name', 'revenue')
            ->assertJsonPath('data.version', 1);

        // SQL mode carries no table-mode keys in the normalized form.
        $definition = $create->json('data.definition');
        $this->assertArrayNotHasKey('primary', $definition);
        $this->assertArrayNotHasKey('tables', $definition);
        $this->assertArrayNotHasKey('joins', $definition);
    }

    public function test_dml_in_the_base_sql_is_422_sql_forbidden(): void
    {
        $dataSource = $this->dataSource();

        $this->postJson('/api/v1/datasets', [
            'name' => 'Nope',
            'dataSourceUlid' => $dataSource->ulid,
            'definition' => $this->paidOrdersDefinition([
                'sql' => 'DELETE FROM orders',
                'params' => [],
            ]),
        ])->assertStatus(422)->assertJsonPath('error.code', 'sql.forbidden');

        // Multi-statement smuggling is refused too; nothing ever persists.
        $this->postJson('/api/v1/datasets', [
            'name' => 'Nope',
            'dataSourceUlid' => $dataSource->ulid,
            'definition' => $this->paidOrdersDefinition([
                'sql' => 'SELECT 1; DROP TABLE orders',
                'params' => [],
            ]),
        ])->assertStatus(422)->assertJsonPath('error.code', 'sql.forbidden');

        $this->assertSame(0, Dataset::withTrashed()->count());
    }

    public function test_placeholder_param_set_mismatch_is_422_in_both_directions(): void
    {
        $dataSource = $this->dataSource();

        // Placeholder in the SQL without a declaration → details.undeclared.
        $this->postJson('/api/v1/datasets', [
            'name' => 'Mismatch',
            'dataSourceUlid' => $dataSource->ulid,
            'definition' => $this->paidOrdersDefinition(['params' => []]),
        ])->assertStatus(422)
            ->assertJsonPath('error.code', 'validation.failed')
            ->assertJsonPath('error.details.undeclared', ['country'])
            ->assertJsonPath('error.details.missing', []);

        // Declaration without a placeholder → details.missing.
        $this->postJson('/api/v1/datasets', [
            'name' => 'Mismatch',
            'dataSourceUlid' => $dataSource->ulid,
            'definition' => $this->paidOrdersDefinition([
                'sql' => 'SELECT o.total AS total FROM orders o',
            ]),
        ])->assertStatus(422)
            ->assertJsonPath('error.code', 'validation.failed')
            ->assertJsonPath('error.details.undeclared', [])
            ->assertJsonPath('error.details.missing', ['country']);
    }

    public function test_sql_mode_requires_fields_and_rejects_table_mode_keys(): void
    {
        $dataSource = $this->dataSource();

        $this->postJson('/api/v1/datasets', [
            'name' => 'No fields',
            'dataSourceUlid' => $dataSource->ulid,
            'definition' => $this->paidOrdersDefinition(['fields' => []]),
        ])->assertStatus(422)->assertJsonPath('error.code', 'validation.failed');

        $this->postJson('/api/v1/datasets', [
            'name' => 'Tables leak',
            'dataSourceUlid' => $dataSource->ulid,
            'definition' => $this->paidOrdersDefinition([
                'tables' => [['alias' => 'o', 'name' => 'orders']],
            ]),
        ])->assertStatus(422)->assertJsonPath('error.code', 'validation.failed');

        // A field with a `table` key is a table-mode leftover — rejected.
        $definition = $this->paidOrdersDefinition();
        $definition['fields'][0] = ['name' => 'order_date', 'type' => 'date', 'table' => 'o', 'column' => 'order_date'];
        $this->postJson('/api/v1/datasets', [
            'name' => 'Field table leak',
            'dataSourceUlid' => $dataSource->ulid,
            'definition' => $definition,
        ])->assertStatus(422)->assertJsonPath('error.code', 'validation.failed');
    }

    // ── preview ─────────────────────────────────────────────────────────────

    public function test_preview_aggregates_and_dataset_param_filters_rows(): void
    {
        $this->seedSales();
        $dataset = $this->makeSqlDataset($this->dataSource());

        $query = [
            'dimensions' => ['country'],
            'metrics' => ['revenue'],
            'orderBy' => [['ref' => 'revenue', 'dir' => 'desc']],
        ];

        // The base WHERE keeps paid orders only: JP 300.75, BR 120.5+80.
        $all = $this->postJson("/api/v1/datasets/{$dataset->ulid}/preview", ['query' => $query]);
        $all->assertOk()->assertJsonPath('meta.rowCount', 2);
        $this->assertSame(['Country', 'Revenue'], $all->json('data.columns'));
        $this->assertSame([['JP', 300.75], ['BR', 200.5]], $all->json('data.rows'));

        // The dataset param narrows the BASE relation.
        $filtered = $this->postJson("/api/v1/datasets/{$dataset->ulid}/preview", [
            'query' => $query,
            'params' => ['country' => 'BR'],
        ]);
        $filtered->assertOk()->assertJsonPath('meta.rowCount', 1);
        $this->assertSame([['BR', 200.5]], $filtered->json('data.rows'));

        $this->assertNoSqlKeyAnywhere($all->json());
    }

    public function test_preview_metric_over_a_calculated_field(): void
    {
        $this->seedSales();
        $definition = $this->paidOrdersDefinition();
        $definition['metrics'][] = ['name' => 'taxed_revenue', 'agg' => 'sum', 'field' => 'total_with_tax'];
        $dataset = $this->makeSqlDataset($this->dataSource(), $definition);

        $response = $this->postJson("/api/v1/datasets/{$dataset->ulid}/preview", [
            'query' => ['dimensions' => [], 'metrics' => ['taxed_revenue']],
        ]);

        $response->assertOk()->assertJsonPath('meta.rowCount', 1);
        // (120.5 + 80 + 300.75) * 1.1
        $this->assertEqualsWithDelta(551.375, $response->json('data.rows.0.0'), 0.001);
    }

    public function test_preview_missing_required_param_is_422_params_invalid(): void
    {
        $this->seedSales();
        $dataset = $this->makeSqlDataset($this->dataSource(), $this->paidOrdersDefinition([
            'params' => [['name' => 'country', 'type' => 'string', 'required' => true]],
        ]));

        $query = ['dimensions' => ['country'], 'metrics' => ['revenue']];

        $this->postJson("/api/v1/datasets/{$dataset->ulid}/preview", ['query' => $query])
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'params.invalid')
            ->assertJsonPath('error.details.param', 'country');

        $this->postJson("/api/v1/datasets/{$dataset->ulid}/preview", [
            'query' => $query,
            'params' => ['country' => 'JP'],
        ])->assertOk()->assertJsonPath('meta.rowCount', 1);
    }

    // ── field values ────────────────────────────────────────────────────────

    public function test_field_values_on_a_sql_dataset(): void
    {
        $this->seedSales();
        $dataset = $this->makeSqlDataset($this->dataSource());

        $response = $this->getJson("/api/v1/datasets/{$dataset->ulid}/field-values?field=country");

        $response->assertOk()->assertJsonPath('data.field', 'country');
        // Distinct, ascending, over the paid-only base (defaults bound).
        $this->assertSame(['BR', 'JP'], $response->json('data.values'));
    }

    // ── probe ───────────────────────────────────────────────────────────────

    public function test_probe_returns_result_columns_and_sample_rows(): void
    {
        $this->seedSales();
        $dataSource = $this->dataSource();

        $sql = 'SELECT o.id AS id, o.total AS total, c.country AS country '
            .'FROM orders o JOIN customers c ON c.id = o.customer_id '
            ."WHERE o.status = 'paid' AND (:country IS NULL OR c.country = :country)";

        // Without declarations every placeholder binds null → all paid rows.
        $all = $this->postJson('/api/v1/datasets/probe', [
            'dataSourceUlid' => $dataSource->ulid,
            'sql' => $sql,
        ]);
        $all->assertOk()->assertJsonPath('meta.rowCount', 3);
        $this->assertSame(['id', 'total', 'country'], array_column($all->json('data.columns'), 'name'));
        $this->assertSame('number', $all->json('data.columns.1.type'));
        $this->assertSame('string', $all->json('data.columns.2.type'));
        $this->assertCount(3, $all->json('data.rows'));

        // Declared defaults bind: country BR → the two BR paid orders.
        $withDefault = $this->postJson('/api/v1/datasets/probe', [
            'dataSourceUlid' => $dataSource->ulid,
            'sql' => $sql,
            'params' => [['name' => 'country', 'type' => 'string', 'default' => 'BR']],
        ]);
        $withDefault->assertOk()->assertJsonPath('meta.rowCount', 2);

        $this->assertNoSqlKeyAnywhere($all->json());
    }

    public function test_probe_rejects_forbidden_sql(): void
    {
        $dataSource = $this->dataSource();

        $this->postJson('/api/v1/datasets/probe', [
            'dataSourceUlid' => $dataSource->ulid,
            'sql' => 'DELETE FROM orders',
        ])->assertStatus(422)->assertJsonPath('error.code', 'sql.forbidden');
    }

    public function test_probe_is_editor_plus(): void
    {
        $dataSource = $this->dataSource();

        $this->actingAsOrgUser('viewer', $this->organization);

        $this->postJson('/api/v1/datasets/probe', [
            'dataSourceUlid' => $dataSource->ulid,
            'sql' => 'SELECT 1 AS one',
        ])->assertStatus(403)->assertJsonPath('error.code', 'auth.forbidden');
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
