<?php

namespace Tests\Feature;

use App\Models\DataSource;
use App\Models\Widget;
use Tests\ClientDatabaseTestCase;

/**
 * End-to-end render pipeline for sql-kind widgets against the seeded SQLite
 * fixture: params flow (asserted by ROW COUNTS, not SQL inspection), caps,
 * and the "no `sql` key anywhere in the response" invariant.
 */
class WidgetRenderTest extends ClientDatabaseTestCase
{
    private function revenueSpec(array $overrides = []): array
    {
        return array_merge([
            'sql' => 'SELECT c.country AS country, SUM(o.total) AS revenue '
                .'FROM orders o JOIN customers c ON c.id = o.customer_id '
                .'WHERE (:country IS NULL OR c.country = :country) '
                .'GROUP BY c.country',
            'params' => [[
                'name' => 'country',
                'label' => 'Country',
                'kind' => 'select',
                'type' => 'string',
                'options' => ['BR', 'DE', 'JP'],
                'default' => '',
            ]],
            'map' => ['labelCol' => 'country', 'valueCol' => 'revenue'],
            'display' => ['type' => 'bar', 'style' => ['title' => 'Revenue by country']],
        ], $overrides);
    }

    private function makeWidget(DataSource $dataSource, array $spec, string $name = 'Widget'): Widget
    {
        return Widget::create([
            'data_source_id' => $dataSource->id,
            'kind' => 'sql',
            'name' => $name,
            'spec' => $spec,
        ]);
    }

    public function test_renders_a_valid_bar_block_from_the_sales_fixture(): void
    {
        $this->seedSales();
        $widget = $this->makeWidget($this->dataSource(), $this->revenueSpec());

        $response = $this->getJson("/api/v1/widgets/{$widget->ulid}/render");

        $response->assertOk()
            ->assertJsonPath('data.block.type', 'bar')
            ->assertJsonPath('data.block.title', 'Revenue by country')
            ->assertJsonPath('meta.truncated', false)
            ->assertJsonPath('meta.cache', 'miss');

        // 4 groups come back (BR, DE, JP + the NULL-country group); the NULL
        // label is dropped by the block validator → 3 bar items.
        $this->assertSame(4, $response->json('meta.rowCount'));
        $this->assertIsInt($response->json('meta.execMs'));
        $this->assertSame([], $response->json('meta.warnings'));

        $byLabel = collect($response->json('data.block.data'))->keyBy('label');
        $this->assertCount(3, $byLabel);
        $this->assertSame(200.5, $byLabel['BR']['value']);   // 120.5 + 80.0
        $this->assertSame(300.75, $byLabel['JP']['value']);
        $this->assertEqualsWithDelta(99.9, $byLabel['DE']['value'], 0.0001); // NULL total ignored by SUM

        // Normalized columns ride along for the builder's column mapper.
        $this->assertSame(
            ['country', 'revenue'],
            collect($response->json('data.columns'))->pluck('name')->all(),
        );

        $this->assertNoSqlKeyAnywhere($response->json());
    }

    public function test_select_param_filters_rows(): void
    {
        $this->seedSales();
        $widget = $this->makeWidget($this->dataSource(), $this->revenueSpec());

        $response = $this->getJson(
            "/api/v1/widgets/{$widget->ulid}/render?params=".urlencode('{"country":"BR"}'),
        );

        $response->assertOk()->assertJsonPath('data.block.type', 'bar');
        $this->assertSame(1, $response->json('meta.rowCount'));
        $this->assertSame([['label' => 'BR', 'value' => 200.5]], $response->json('data.block.data'));
    }

    public function test_unknown_request_params_are_silently_dropped(): void
    {
        $this->seedSales();
        $widget = $this->makeWidget($this->dataSource(), $this->revenueSpec());

        $response = $this->getJson(
            "/api/v1/widgets/{$widget->ulid}/render?params=".urlencode('{"country":"BR","evil":"1); DROP TABLE x"}'),
        );

        $response->assertOk();
        $this->assertSame(1, $response->json('meta.rowCount'));
    }

    public function test_select_param_outside_options_is_rejected(): void
    {
        $this->seedSales();
        $widget = $this->makeWidget($this->dataSource(), $this->revenueSpec());

        $this->getJson("/api/v1/widgets/{$widget->ulid}/render?params=".urlencode('{"country":"XX"}'))
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'params.invalid')
            ->assertJsonPath('error.details.param', 'country');
    }

    public function test_missing_required_param_is_rejected(): void
    {
        $this->seedSales();
        $widget = $this->makeWidget($this->dataSource(), $this->revenueSpec([
            'params' => [[
                'name' => 'country',
                'kind' => 'search',
                'type' => 'string',
                'required' => true,
            ]],
        ]));

        $this->getJson("/api/v1/widgets/{$widget->ulid}/render")
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'params.invalid')
            ->assertJsonPath('error.details.param', 'country');
    }

    public function test_render_row_cap_marks_truncation(): void
    {
        config(['mad-dash.limits.render_rows' => 3]);

        $this->seedSales(); // order_items has 7 rows
        $widget = $this->makeWidget($this->dataSource(), [
            'sql' => 'SELECT id, product, qty FROM order_items ORDER BY id',
            'params' => [],
            'map' => [],
            'display' => ['type' => 'table'],
        ]);

        $response = $this->getJson("/api/v1/widgets/{$widget->ulid}/render");

        $response->assertOk()
            ->assertJsonPath('data.block.type', 'table')
            ->assertJsonPath('meta.truncated', true)
            ->assertJsonPath('meta.rowCount', 3);
        $this->assertCount(3, $response->json('data.block.rows'));
        $this->assertNoSqlKeyAnywhere($response->json());
    }

    public function test_dml_sql_is_rejected_at_save_time(): void
    {
        $this->actingAsOrgUser('owner');

        $this->postJson('/api/v1/widgets', [
            'name' => 'Evil',
            'dataSourceUlid' => $this->dataSource()->ulid,
            'kind' => 'sql',
            'spec' => [
                'sql' => 'DELETE FROM orders',
                'params' => [],
                'display' => ['type' => 'table'],
            ],
        ])->assertStatus(422)
            ->assertJsonPath('error.code', 'sql.forbidden');
    }

    public function test_preview_renders_an_unsaved_spec(): void
    {
        $this->seedSales();
        $dataSource = $this->dataSource();

        $response = $this->postJson('/api/v1/widgets/preview', [
            'dataSourceUlid' => $dataSource->ulid,
            'kind' => 'sql',
            'spec' => [
                // MAX instead of SUM: 300.75 is exactly representable, so the
                // canonical stringification is deterministic.
                'sql' => 'SELECT COUNT(*) AS orders_count, MAX(total) AS top_order FROM orders',
                'params' => [],
                'display' => ['type' => 'kpis'], // no map → auto-map from numeric columns
            ],
        ]);

        $response->assertOk()
            ->assertJsonPath('data.block.type', 'kpis')
            ->assertJsonPath('meta.cache', 'miss');

        $items = collect($response->json('data.block.items'))->keyBy('label');
        $this->assertSame('6', $items['orders_count']['value']);
        $this->assertSame('300.75', $items['top_order']['value']);

        // Nothing was persisted; the audit row carries source=preview.
        $this->assertSame(0, Widget::query()->count());
        $this->assertDatabaseHas('query_runs', ['source' => 'preview', 'status' => 'ok']);

        $this->assertNoSqlKeyAnywhere($response->json());
    }

    public function test_preview_respects_the_preview_row_cap(): void
    {
        config(['mad-dash.limits.preview_rows' => 2]);

        $this->seedSales();
        $dataSource = $this->dataSource();

        $response = $this->postJson('/api/v1/widgets/preview', [
            'dataSourceUlid' => $dataSource->ulid,
            'kind' => 'sql',
            'spec' => [
                'sql' => 'SELECT id, product FROM order_items ORDER BY id',
                'params' => [],
                'display' => ['type' => 'table'],
            ],
        ]);

        $response->assertOk()
            ->assertJsonPath('meta.truncated', true)
            ->assertJsonPath('meta.rowCount', 2);
    }

    public function test_render_of_empty_filtered_result_returns_a_callout(): void
    {
        $this->seedSales();
        $widget = $this->makeWidget($this->dataSource(), $this->revenueSpec([
            'params' => [[
                'name' => 'country',
                'kind' => 'search',
                'type' => 'string',
                'default' => '',
            ]],
        ]));

        // 'ZZ' matches nothing → legitimate empty result → informative callout.
        $response = $this->getJson("/api/v1/widgets/{$widget->ulid}/render?params=".urlencode('{"country":"ZZ"}'));

        $response->assertOk()
            ->assertJsonPath('data.block.type', 'callout')
            ->assertJsonPath('meta.rowCount', 0);
    }

    public function test_render_writes_an_audit_row_with_the_widget_id(): void
    {
        $this->seedSales();
        $widget = $this->makeWidget($this->dataSource(), $this->revenueSpec());

        $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertOk();

        $this->assertDatabaseHas('query_runs', [
            'source' => 'render',
            'widget_id' => $widget->id,
            'status' => 'ok',
            'user_id' => $this->user->id,
        ]);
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
