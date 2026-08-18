<?php

namespace Tests\Feature;

use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\QueryRun;
use App\Models\Widget;
use Tests\ClientDatabaseTestCase;

/**
 * End-to-end render pipeline for PIVOT-kind widgets against the seeded SQLite
 * fixture. Every matrix number is computed from the fixture data (never from
 * SQL inspection):
 *
 *   orders (country, quarter, status, total):
 *     BR 2025-Q1 paid     120.5      BR 2025-Q1 paid      80.0
 *     DE 2025-Q2 pending  NULL       JP 2025-Q2 paid     300.75
 *     ∅  2025-Q3 NULL      42.0      DE 2025-Q3 refunded  99.9
 *
 * Covers: summed cells + totals, weighted avg totals via injected SUM/COUNT
 * companions (never average-of-averages), countDistinct null totals + warning,
 * quarter bucketing on the column axis, row subtotals, {param} filters,
 * config caps → 422 pivot.too_large, the no-`sql`-key invariant and the
 * render cache.
 */
class PivotWidgetRenderTest extends ClientDatabaseTestCase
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
                ['name' => 'customer_id', 'label' => 'Customer id', 'type' => 'number', 'table' => 'o', 'column' => 'customer_id'],
                ['name' => 'country', 'label' => 'Country', 'type' => 'string', 'table' => 'c', 'column' => 'country'],
            ],
            'metrics' => [
                ['name' => 'revenue', 'label' => 'Revenue', 'agg' => 'sum', 'field' => 'total'],
                ['name' => 'orders_count', 'label' => 'Orders', 'agg' => 'count', 'field' => '*'],
                ['name' => 'avg_ticket', 'label' => 'Avg ticket', 'agg' => 'avg', 'field' => 'total'],
                ['name' => 'buyers', 'label' => 'Buyers', 'agg' => 'countDistinct', 'field' => 'customer_id'],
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

    private function makePivotWidget(Dataset $dataset, array $spec, string $name = 'Pivot widget'): Widget
    {
        return Widget::create([
            'dataset_id' => $dataset->id,
            'data_source_id' => $dataset->data_source_id,
            'kind' => 'pivot',
            'name' => $name,
            'spec' => $spec,
        ]);
    }

    private function countryByQuarterSpec(array $overrides = []): array
    {
        return array_merge([
            'pivot' => [
                'rows' => [['field' => 'country']],
                'cols' => [['field' => 'order_date', 'bucket' => 'quarter']],
                'values' => [['metric' => 'revenue']],
            ],
            'params' => [],
            'display' => ['style' => ['title' => 'Revenue by country × quarter']],
        ], $overrides);
    }

    public function test_pivot_renders_summed_cells_and_totals_from_one_flat_query(): void
    {
        $this->seedSales();
        $widget = $this->makePivotWidget($this->makeDataset($this->dataSource()), $this->countryByQuarterSpec());

        $response = $this->getJson("/api/v1/widgets/{$widget->ulid}/render");

        $response->assertOk()
            ->assertJsonPath('data.block.type', 'pivot')
            ->assertJsonPath('data.block.title', 'Revenue by country × quarter')
            ->assertJsonPath('meta.truncated', false)
            ->assertJsonPath('meta.cache', 'miss');

        // 5 non-empty (country × quarter) groups in the fixture.
        $this->assertSame(5, $response->json('meta.rowCount'));
        // Additive metric over a kept join → the planner's fanout advisory.
        $this->assertSame(['fanout'], $response->json('meta.warnings'));

        $block = $response->json('data.block');
        $this->assertSame(['Country'], $block['rowFields']);
        $this->assertSame(['Order date'], $block['colFields']);
        $this->assertSame([['key' => 'revenue', 'label' => 'Revenue']], $block['measures']);

        // Rows ordered by the SQL (country asc, sqlite NULLs first → '∅');
        // columns in first-seen order along that row-major scan.
        $this->assertSame([['∅'], ['BR'], ['DE'], ['JP']], $block['rowHeaders']);
        $this->assertSame([['2025-07-01'], ['2025-01-01'], ['2025-04-01']], $block['colHeaders']);

        // Dense matrix: DE×Q2 exists but SUM(NULL) is NULL → empty cell;
        // absent intersections are null too. (Integral floats like 42.0
        // serialize as JSON 42 — one number type.)
        $this->assertSame([
            [42, null, null],
            [null, 120.5 + 80.0, null],
            [99.9, null, null],
            [null, null, 300.75],
        ], $block['cells']);

        $this->assertSame([[42], [120.5 + 80.0], [99.9], [300.75]], $block['rowTotals']);
        $this->assertSame([42.0 + 99.9, 120.5 + 80.0, 300.75], $block['colTotals']);
        $this->assertSame([42.0 + 200.5 + 99.9 + 300.75], $block['grandTotal']);

        // Wire columns: dimensions + value measures, bucket surfaced on d1.
        $this->assertCount(3, $response->json('data.columns'));
        $response->assertJsonPath('data.columns.0.key', 'd0')
            ->assertJsonPath('data.columns.0.ref', 'country')
            ->assertJsonPath('data.columns.1.key', 'd1')
            ->assertJsonPath('data.columns.1.ref', 'order_date')
            ->assertJsonPath('data.columns.1.type', 'date')
            ->assertJsonPath('data.columns.1.bucket', 'quarter')
            ->assertJsonPath('data.columns.2.ref', 'revenue');

        $this->assertNoSqlKeyAnywhere($response->json());

        $this->assertDatabaseHas('query_runs', [
            'source' => 'render',
            'widget_id' => $widget->id,
            'dataset_id' => $widget->dataset_id,
            'status' => 'ok',
        ]);
    }

    public function test_avg_value_totals_are_weighted_never_average_of_averages(): void
    {
        $this->seedSales();
        $widget = $this->makePivotWidget($this->makeDataset($this->dataSource()), [
            'pivot' => [
                'rows' => [['field' => 'country']],
                'cols' => [],
                'values' => [['metric' => 'avg_ticket']],
            ],
            'params' => [],
        ]);

        $response = $this->getJson("/api/v1/widgets/{$widget->ulid}/render");
        $response->assertOk()->assertJsonPath('data.block.type', 'pivot');

        $block = $response->json('data.block');

        // Per-country averages (avg ignores DE's NULL total; integral floats
        // serialize as JSON integers).
        $this->assertSame([['∅'], ['BR'], ['DE'], ['JP']], $block['rowHeaders']);
        $this->assertSame([[42], [(120.5 + 80.0) / 2], [99.9], [300.75]], $block['cells']);

        // Grand total is the OVERALL average, weighted by the injected
        // SUM/COUNT companions: (42 + 200.5 + 99.9 + 300.75) / 5 = 128.63 —
        // NOT the average of the four cell averages (135.725).
        $overallAvg = (42.0 + 200.5 + 99.9 + 300.75) / 5;
        $averageOfAverages = (42.0 + 100.25 + 99.9 + 300.75) / 4;
        $this->assertEqualsWithDelta($overallAvg, $block['grandTotal'][0], 1e-9);
        $this->assertNotEqualsWithDelta($averageOfAverages, $block['grandTotal'][0], 1e-3);

        // BR's row total re-weights its own group: 200.5 / 2 orders.
        $this->assertEqualsWithDelta((120.5 + 80.0) / 2, $block['rowTotals'][1][0], 1e-9);

        // Companions did their job silently: no degradation warning, no
        // companion column or measure on the wire.
        $this->assertNotContains('avg_totals_unavailable', $response->json('meta.warnings'));
        $this->assertCount(2, $response->json('data.columns'));
        $this->assertStringNotContainsString('__pivot_', json_encode($response->json()));
        $this->assertSame([['key' => 'avg_ticket', 'label' => 'Avg ticket']], $block['measures']);

        $this->assertNoSqlKeyAnywhere($response->json());
    }

    public function test_count_distinct_totals_are_null_with_a_warning(): void
    {
        $this->seedSales();
        $widget = $this->makePivotWidget($this->makeDataset($this->dataSource()), [
            'pivot' => [
                'rows' => [['field' => 'country']],
                'cols' => [],
                'values' => [['metric' => 'buyers']],
            ],
            'params' => [],
        ]);

        $response = $this->getJson("/api/v1/widgets/{$widget->ulid}/render");
        $response->assertOk();

        $block = $response->json('data.block');

        // One distinct buyer per country in the fixture; the cells hold.
        $this->assertSame([[1], [1], [1], [1]], $block['cells']);

        // Distinct counts do not compose across groups → null totals + warning.
        $this->assertSame([null], $block['grandTotal']);
        $this->assertSame([[null], [null], [null], [null]], $block['rowTotals']);
        $this->assertContains('countdistinct_totals_unavailable', $response->json('meta.warnings'));
    }

    public function test_row_subtotals_with_two_row_dimensions(): void
    {
        $this->seedSales();
        $widget = $this->makePivotWidget($this->makeDataset($this->dataSource()), [
            'pivot' => [
                'rows' => [['field' => 'country'], ['field' => 'status']],
                'cols' => [],
                'values' => [['metric' => 'revenue']],
                'options' => ['rowSubtotals' => true],
            ],
            'params' => [],
        ]);

        $response = $this->getJson("/api/v1/widgets/{$widget->ulid}/render");
        $response->assertOk();

        $block = $response->json('data.block');
        $this->assertSame(['Country', 'Status'], $block['rowFields']);
        $this->assertSame(
            [['∅', '∅'], ['BR', 'paid'], ['DE', 'pending'], ['DE', 'refunded'], ['JP', 'paid']],
            $block['rowHeaders'],
        );

        // One subtotal per country prefix; DE folds its two status rows
        // (pending's NULL total contributes nothing).
        $subtotals = $block['rowSubtotals'];
        $this->assertSame(
            [['∅'], ['BR'], ['DE'], ['JP']],
            array_column($subtotals, 'path'),
        );
        $de = $subtotals[2];
        $this->assertSame([99.9], $de['cells']);
        $this->assertSame([99.9], $de['total']);
    }

    public function test_param_filter_narrows_the_pivot(): void
    {
        $this->seedSales();
        $widget = $this->makePivotWidget($this->makeDataset($this->dataSource()), $this->countryByQuarterSpec([
            'params' => [[
                'name' => 'country',
                'label' => 'Country',
                'kind' => 'select',
                'type' => 'string',
                'options' => ['BR', 'DE', 'JP'],
            ]],
            'pivot' => [
                'rows' => [['field' => 'country']],
                'cols' => [['field' => 'order_date', 'bucket' => 'quarter']],
                'values' => [['metric' => 'revenue']],
                'filters' => [['field' => 'country', 'op' => '=', 'param' => 'country']],
            ],
        ]));

        // Absent optional param → clause dropped → all 4 row groups.
        $all = $this->getJson("/api/v1/widgets/{$widget->ulid}/render");
        $all->assertOk();
        $this->assertCount(4, $all->json('data.block.rowHeaders'));

        // Bound param → only BR's single Q1 group remains.
        $filtered = $this->getJson(
            "/api/v1/widgets/{$widget->ulid}/render?params=".urlencode('{"country":"BR"}'),
        );
        $filtered->assertOk();
        $this->assertSame([['BR']], $filtered->json('data.block.rowHeaders'));
        $this->assertSame([['2025-01-01']], $filtered->json('data.block.colHeaders'));
        $this->assertSame([[120.5 + 80.0]], $filtered->json('data.block.cells'));
        $this->assertSame([120.5 + 80.0], $filtered->json('data.block.grandTotal'));

        $this->assertNoSqlKeyAnywhere($filtered->json());
    }

    public function test_row_axis_cap_yields_pivot_too_large(): void
    {
        config(['mad-dash.limits.pivot_rows' => 2]);

        $this->seedSales();
        $widget = $this->makePivotWidget($this->makeDataset($this->dataSource()), $this->countryByQuarterSpec());

        $this->getJson("/api/v1/widgets/{$widget->ulid}/render")
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'pivot.too_large')
            ->assertJsonPath('error.details.axis', 'rows');
    }

    public function test_truncated_flat_query_yields_pivot_too_large(): void
    {
        // The flat-query row cap IS the cell budget; 5 source groups > 3.
        config(['mad-dash.limits.pivot_cells' => 3]);

        $this->seedSales();
        $widget = $this->makePivotWidget($this->makeDataset($this->dataSource()), $this->countryByQuarterSpec());

        $this->getJson("/api/v1/widgets/{$widget->ulid}/render")
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'pivot.too_large')
            ->assertJsonPath('error.details.hint', 'Add a filter or remove a row/column dimension.');
    }

    public function test_second_render_hits_the_cache(): void
    {
        $this->seedSales();
        $widget = $this->makePivotWidget($this->makeDataset($this->dataSource()), $this->countryByQuarterSpec());

        $first = $this->getJson("/api/v1/widgets/{$widget->ulid}/render");
        $first->assertOk()->assertJsonPath('meta.cache', 'miss');

        $second = $this->getJson("/api/v1/widgets/{$widget->ulid}/render");
        $second->assertOk()->assertJsonPath('meta.cache', 'hit');
        $this->assertSame($first->json('data.block'), $second->json('data.block'));

        // Exactly one execution reached the client database.
        $this->assertSame(1, QueryRun::query()->where('widget_id', $widget->id)->count());
    }

    // ── save-time validation ────────────────────────────────────────────────

    public function test_store_enforces_axis_caps_and_ref_resolution(): void
    {
        $this->actingAsOrgUser('owner');
        $dataset = $this->makeDataset($this->dataSource());

        // Design guard: at most 3 row dimensions.
        $this->postJson('/api/v1/widgets', [
            'name' => 'Too wide',
            'datasetUlid' => $dataset->ulid,
            'kind' => 'pivot',
            'spec' => [
                'pivot' => [
                    'rows' => ['country', 'status', 'order_date', 'customer_id'],
                    'values' => ['revenue'],
                ],
                'params' => [],
            ],
        ])->assertStatus(422)
            ->assertJsonPath('error.code', 'widget.invalid_spec')
            ->assertJsonPath('error.details.field', 'pivot.rows');

        // Unknown metric → dataset error code + Levenshtein suggestion.
        $this->postJson('/api/v1/widgets', [
            'name' => 'Typo',
            'datasetUlid' => $dataset->ulid,
            'kind' => 'pivot',
            'spec' => [
                'pivot' => ['rows' => ['country'], 'values' => ['revenu']],
                'params' => [],
            ],
        ])->assertStatus(422)
            ->assertJsonPath('error.code', 'dataset.unknown_field')
            ->assertJsonPath('error.details.suggestion', 'revenue');

        // Params must exactly match the {param} references in spec.pivot.filters.
        $this->postJson('/api/v1/widgets', [
            'name' => 'Ghost param',
            'datasetUlid' => $dataset->ulid,
            'kind' => 'pivot',
            'spec' => [
                'pivot' => [
                    'rows' => ['country'],
                    'values' => ['revenue'],
                    'filters' => [['field' => 'country', 'op' => '=', 'param' => 'country']],
                ],
                'params' => [],
            ],
        ])->assertStatus(422)
            ->assertJsonPath('error.code', 'widget.invalid_spec')
            ->assertJsonPath('error.details.undeclared.0', 'country');

        // A valid pivot spec saves.
        $this->postJson('/api/v1/widgets', [
            'name' => 'Revenue by country × quarter',
            'datasetUlid' => $dataset->ulid,
            'kind' => 'pivot',
            'spec' => $this->countryByQuarterSpec(),
        ])->assertStatus(201)
            ->assertJsonPath('data.kind', 'pivot');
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
