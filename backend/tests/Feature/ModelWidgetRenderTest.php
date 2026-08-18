<?php

namespace Tests\Feature;

use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\Widget;
use Tests\ClientDatabaseTestCase;

/**
 * End-to-end render pipeline for MODEL-kind widgets against the seeded SQLite
 * fixture: aggregated values asserted against the data (not SQL inspection),
 * param filters merged into the compiled query, date bucketing through the
 * full pipeline, save-time validation with dataset error codes, and the
 * "no `sql` key anywhere in the response" invariant.
 */
class ModelWidgetRenderTest extends ClientDatabaseTestCase
{
    private function salesDefinition(): array
    {
        return [
            'primary' => 'o',
            'tables' => [
                ['alias' => 'o', 'name' => 'orders'],
                ['alias' => 'c', 'name' => 'customers'],
            ],
            'joins' => [
                ['left' => 'o', 'right' => 'c', 'type' => 'left', 'on' => [['left' => 'customer_id', 'right' => 'id']]],
            ],
            'fields' => [
                ['name' => 'order_date', 'label' => 'Order date', 'type' => 'date', 'table' => 'o', 'column' => 'order_date'],
                ['name' => 'status', 'label' => 'Status', 'type' => 'string', 'table' => 'o', 'column' => 'status'],
                ['name' => 'total', 'label' => 'Total', 'type' => 'number', 'table' => 'o', 'column' => 'total'],
                ['name' => 'country', 'label' => 'Country', 'type' => 'string', 'table' => 'c', 'column' => 'country'],
            ],
            'metrics' => [
                ['name' => 'revenue', 'label' => 'Revenue', 'agg' => 'sum', 'field' => 'total'],
                ['name' => 'orders_count', 'label' => 'Orders', 'agg' => 'count', 'field' => '*'],
            ],
        ];
    }

    private function makeDataset(DataSource $dataSource): Dataset
    {
        return Dataset::create([
            'data_source_id' => $dataSource->id,
            'name' => 'Sales',
            'slug' => 'sales-'.fake()->unique()->lexify('????'),
            'definition' => $this->salesDefinition(),
        ]);
    }

    private function makeModelWidget(Dataset $dataset, array $spec, string $name = 'Model widget'): Widget
    {
        return Widget::create([
            'dataset_id' => $dataset->id,
            'data_source_id' => $dataset->data_source_id,
            'kind' => 'model',
            'name' => $name,
            'spec' => $spec,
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

    public function test_model_widget_renders_a_bar_block_with_correct_aggregated_values(): void
    {
        $this->seedSales();
        $widget = $this->makeModelWidget($this->makeDataset($this->dataSource()), $this->revenueByCountrySpec());

        $response = $this->getJson("/api/v1/widgets/{$widget->ulid}/render");

        $response->assertOk()
            ->assertJsonPath('data.block.type', 'bar')
            ->assertJsonPath('data.block.title', 'Revenue by country')
            ->assertJsonPath('meta.truncated', false)
            ->assertJsonPath('meta.cache', 'miss');

        // 4 groups (BR, DE, JP + the NULL-country group); the NULL label is
        // dropped by the block validator → 3 bar items.
        $this->assertSame(4, $response->json('meta.rowCount'));
        $this->assertIsInt($response->json('meta.execMs'));
        // Additive metric over a kept join → the planner's fanout advisory.
        $this->assertSame(['fanout'], $response->json('meta.warnings'));

        $this->assertSame([
            ['label' => 'JP', 'value' => 300.75],
            ['label' => 'BR', 'value' => 200.5],
            ['label' => 'DE', 'value' => 99.9],
        ], $response->json('data.block.data'));

        // Wire columns keep the CompiledQuery shape: d0/m0 keys + ref + label.
        $response->assertJsonPath('data.columns.0.key', 'd0')
            ->assertJsonPath('data.columns.0.ref', 'country')
            ->assertJsonPath('data.columns.0.label', 'Country')
            ->assertJsonPath('data.columns.0.type', 'string')
            ->assertJsonPath('data.columns.1.key', 'm0')
            ->assertJsonPath('data.columns.1.ref', 'revenue')
            ->assertJsonPath('data.columns.1.label', 'Revenue')
            ->assertJsonPath('data.columns.1.type', 'number');

        $this->assertNoSqlKeyAnywhere($response->json());

        $this->assertDatabaseHas('query_runs', [
            'source' => 'render',
            'widget_id' => $widget->id,
            'dataset_id' => $widget->dataset_id,
            'status' => 'ok',
        ]);
    }

    public function test_param_filter_narrows_rows(): void
    {
        $this->seedSales();
        $widget = $this->makeModelWidget($this->makeDataset($this->dataSource()), $this->revenueByCountrySpec([
            'params' => [[
                'name' => 'country',
                'label' => 'Country',
                'kind' => 'select',
                'type' => 'string',
                'options' => ['BR', 'DE', 'JP'],
            ]],
            'query' => [
                'dimensions' => [['field' => 'country']],
                'metrics' => ['revenue'],
                'filters' => [['field' => 'country', 'op' => '=', 'param' => 'country']],
                'orderBy' => [['ref' => 'revenue', 'dir' => 'desc']],
            ],
        ]));

        // Absent optional param → the clause is dropped → all 4 groups.
        $all = $this->getJson("/api/v1/widgets/{$widget->ulid}/render");
        $all->assertOk();
        $this->assertSame(4, $all->json('meta.rowCount'));

        // Bound param → compiled into the WHERE → exactly BR's aggregate.
        $filtered = $this->getJson(
            "/api/v1/widgets/{$widget->ulid}/render?params=".urlencode('{"country":"BR"}'),
        );
        $filtered->assertOk()->assertJsonPath('data.block.type', 'bar');
        $this->assertSame(1, $filtered->json('meta.rowCount'));
        $this->assertSame([['label' => 'BR', 'value' => 200.5]], $filtered->json('data.block.data'));

        // Out-of-options values are still rejected by the declaration.
        $this->getJson("/api/v1/widgets/{$widget->ulid}/render?params=".urlencode('{"country":"XX"}'))
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'params.invalid');

        $this->assertNoSqlKeyAnywhere($filtered->json());
    }

    public function test_month_bucket_dimension_renders_end_to_end(): void
    {
        $this->seedSales();
        $widget = $this->makeModelWidget($this->makeDataset($this->dataSource()), [
            'query' => [
                'dimensions' => [['field' => 'order_date', 'bucket' => 'month']],
                'metrics' => ['revenue'],
                'orderBy' => [['ref' => 'order_date', 'dir' => 'asc']],
            ],
            'params' => [],
            'map' => ['xCol' => 'order_date', 'series' => [['name' => 'Revenue', 'col' => 'revenue']]],
            'display' => ['type' => 'line', 'style' => ['title' => 'Revenue by month']],
        ]);

        $response = $this->getJson("/api/v1/widgets/{$widget->ulid}/render");

        $response->assertOk()->assertJsonPath('data.block.type', 'line');

        // Buckets normalize to the FIRST DAY of the month (chronological sort
        // stays correct; the client applies locale formatting).
        $this->assertSame(
            ['2025-01-01', '2025-02-01', '2025-04-01', '2025-05-01', '2025-07-01', '2025-08-01'],
            $response->json('data.block.xLabels'),
        );
        // April's only order has a NULL total → SUM is NULL → plotted as 0.
        // (Integral floats like 80.0 serialize as JSON 80 — one number type.)
        $this->assertSame(
            [120.5, 80, 0, 300.75, 42, 99.9],
            $response->json('data.block.series.0.points'),
        );

        $response->assertJsonPath('data.columns.0.key', 'd0')
            ->assertJsonPath('data.columns.0.ref', 'order_date')
            ->assertJsonPath('data.columns.0.type', 'date')
            ->assertJsonPath('data.columns.0.bucket', 'month');

        $this->assertNoSqlKeyAnywhere($response->json());
    }

    // ── save-time validation ────────────────────────────────────────────────

    public function test_store_validates_refs_against_the_dataset(): void
    {
        $this->actingAsOrgUser('owner');
        $dataset = $this->makeDataset($this->dataSource());

        // Unknown metric → dataset error code + Levenshtein suggestion.
        $this->postJson('/api/v1/widgets', [
            'name' => 'Typo',
            'datasetUlid' => $dataset->ulid,
            'kind' => 'model',
            'spec' => [
                'query' => ['dimensions' => [], 'metrics' => ['revenu']],
                'display' => ['type' => 'table'],
            ],
        ])->assertStatus(422)
            ->assertJsonPath('error.code', 'dataset.unknown_field')
            ->assertJsonPath('error.details.suggestion', 'revenue');

        // Valid spec saves; the data source is derived from the dataset.
        $created = $this->postJson('/api/v1/widgets', [
            'name' => 'Revenue by country (model)',
            'datasetUlid' => $dataset->ulid,
            'kind' => 'model',
            'spec' => $this->revenueByCountrySpec(),
        ]);
        $created->assertStatus(201)
            ->assertJsonPath('data.kind', 'model')
            ->assertJsonPath('data.dataset.ulid', $dataset->ulid)
            ->assertJsonPath('data.dataSource.engine', 'sqlite');
    }

    public function test_params_must_exactly_match_filter_references(): void
    {
        $this->actingAsOrgUser('owner');
        $dataset = $this->makeDataset($this->dataSource());

        $declaration = ['name' => 'country', 'kind' => 'search', 'type' => 'string'];

        // Declared but never referenced by a filter → details.missing.
        $this->postJson('/api/v1/widgets', [
            'name' => 'Dead param',
            'datasetUlid' => $dataset->ulid,
            'kind' => 'model',
            'spec' => $this->revenueByCountrySpec(['params' => [$declaration]]),
        ])->assertStatus(422)
            ->assertJsonPath('error.code', 'widget.invalid_spec')
            ->assertJsonPath('error.details.missing.0', 'country');

        // Referenced by a filter but not declared → details.undeclared.
        $this->postJson('/api/v1/widgets', [
            'name' => 'Ghost param',
            'datasetUlid' => $dataset->ulid,
            'kind' => 'model',
            'spec' => $this->revenueByCountrySpec([
                'query' => [
                    'dimensions' => [['field' => 'country']],
                    'metrics' => ['revenue'],
                    'filters' => [['field' => 'country', 'op' => '=', 'param' => 'country']],
                ],
            ]),
        ])->assertStatus(422)
            ->assertJsonPath('error.code', 'widget.invalid_spec')
            ->assertJsonPath('error.details.undeclared.0', 'country');
    }

    public function test_render_of_a_widget_whose_dataset_was_deleted_fails_cleanly(): void
    {
        $this->seedSales();
        $dataset = $this->makeDataset($this->dataSource());
        $widget = $this->makeModelWidget($dataset, $this->revenueByCountrySpec());

        $dataset->delete(); // soft delete

        $this->getJson("/api/v1/widgets/{$widget->ulid}/render")
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'widget.invalid_spec')
            ->assertJsonPath('error.details.reason', 'dataset_missing');
    }

    /**
     * THE contract test: a render/preview response must not contain a key
     * named `sql` anywhere, at any depth.
     */
    private function assertNoSqlKeyAnywhere(mixed $payload, string $path = 'response'): void
    {
        if (! is_array($payload)) {
            return;
        }

        foreach ($payload as $key => $value) {
            if (is_string($key)) {
                $this->assertNotSame(
                    'sql',
                    strtolower($key),
                    "Key `sql` leaked into the response at {$path}.{$key}",
                );
            }
            $this->assertNoSqlKeyAnywhere($value, $path.'.'.$key);
        }
    }
}
