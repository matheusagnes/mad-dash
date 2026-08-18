<?php

namespace Tests\Feature;

use App\Models\Dashboard;
use App\Models\DashboardVersion;
use App\Models\Dataset;
use App\Models\Organization;
use App\Models\Widget;
use App\Services\Dashboards\DashboardPublisher;
use Tests\ClientDatabaseTestCase;

/**
 * Drill-down end to end: raw `k` keys on block data points, request-scoped
 * meta.drill (autoBind against the surrounding dashboard's filter keys,
 * NEVER cached with the payload), dashboard-target validation (same org +
 * published, else omitted + warning), the embed scope rule (filter mode
 * only) and the save-time spec rules for display.drill.
 */
class DrillDownTest extends ClientDatabaseTestCase
{
    private function makeSqlWidget(?array $drill, string $name = 'Revenue by country'): Widget
    {
        $display = ['type' => 'bar'];
        if ($drill !== null) {
            $display['drill'] = $drill;
        }

        return Widget::create([
            'data_source_id' => $this->dataSource()->id,
            'kind' => 'sql',
            'name' => $name,
            'spec' => [
                'sql' => 'SELECT c.country AS country, SUM(o.total) AS revenue '
                    .'FROM orders o JOIN customers c ON c.id = o.customer_id '
                    .'WHERE (:country IS NULL OR c.country = :country) '
                    .'GROUP BY c.country ORDER BY c.country',
                'params' => [[
                    'name' => 'country', 'label' => 'Country',
                    'kind' => 'search', 'type' => 'string', 'default' => '',
                ]],
                'map' => ['labelCol' => 'country', 'valueCol' => 'revenue'],
                'display' => $display,
            ],
        ]);
    }

    private function makeBoard(Widget $widget, array $filters, string $name = 'Sales board'): Dashboard
    {
        return Dashboard::create([
            'name' => $name,
            'slug' => str($name)->slug().'-'.fake()->unique()->lexify('????'),
            'layout_json' => [['widget' => $widget->ulid, 'x' => 0, 'y' => 0, 'w' => 12, 'h' => 4]],
            'filters_json' => $filters,
        ]);
    }

    private const FILTER_DRILL = [
        'enabled' => true,
        'mode' => 'filter',
        'emit' => [['from' => 'country']],
    ];

    public function test_filter_mode_render_under_dashboard_reports_autobind_and_raw_k(): void
    {
        $this->seedSales();
        $widget = $this->makeSqlWidget(self::FILTER_DRILL);
        $board = $this->makeBoard($widget, [['key' => 'country', 'label' => 'Country', 'type' => 'text']]);

        $response = $this->getJson("/api/v1/widgets/{$widget->ulid}/render?dash={$board->ulid}");

        $response->assertOk();
        $this->assertSame([
            'mode' => 'filter',
            'emit' => [['as' => 'country']],
            'autoBind' => true,
        ], $response->json('meta.drill'));

        // ORDER BY country: the NULL group's item is dropped by the block
        // validator, per-item k stays aligned with the surviving items.
        $this->assertSame(
            [['country' => 'BR'], ['country' => 'DE'], ['country' => 'JP']],
            array_column($response->json('data.block.data'), 'k'),
        );

        $this->assertNoSqlKeyAnywhere($response->json());
    }

    public function test_meta_drill_is_request_scoped_and_survives_the_render_cache(): void
    {
        $this->seedSales();
        $widget = $this->makeSqlWidget(self::FILTER_DRILL);
        $bound = $this->makeBoard($widget, [['key' => 'country', 'label' => 'Country', 'type' => 'text']]);
        $unbound = $this->makeBoard($widget, [['key' => 'status', 'label' => 'Status', 'type' => 'text']], 'Other board');

        $first = $this->getJson("/api/v1/widgets/{$widget->ulid}/render?dash={$bound->ulid}");
        $first->assertOk()->assertJsonPath('meta.cache', 'miss')->assertJsonPath('meta.drill.autoBind', true);

        // Same widget + params under ANOTHER dashboard: the payload comes from
        // the cache, but meta.drill is recomputed for THIS dashboard.
        $second = $this->getJson("/api/v1/widgets/{$widget->ulid}/render?dash={$unbound->ulid}");
        $second->assertOk()->assertJsonPath('meta.cache', 'hit')->assertJsonPath('meta.drill.autoBind', false);
    }

    public function test_standalone_render_reports_drill_without_autobind(): void
    {
        $this->seedSales();
        $widget = $this->makeSqlWidget(self::FILTER_DRILL);

        $this->getJson("/api/v1/widgets/{$widget->ulid}/render")
            ->assertOk()
            ->assertJsonPath('meta.drill.mode', 'filter')
            ->assertJsonPath('meta.drill.autoBind', false);
    }

    public function test_without_drill_config_no_k_and_no_meta_drill_appear(): void
    {
        $this->seedSales();
        $widget = $this->makeSqlWidget(null);

        $response = $this->getJson("/api/v1/widgets/{$widget->ulid}/render");

        $response->assertOk();
        $this->assertNull($response->json('meta.drill'));
        $this->assertArrayNotHasKey('k', $response->json('data.block.data.0'));
        $this->assertArrayNotHasKey('k', $response->json('data.block'));
    }

    public function test_model_widget_defaults_emit_to_its_dimensions(): void
    {
        $this->seedSales();
        $dataset = Dataset::create([
            'data_source_id' => $this->dataSource()->id,
            'name' => 'Sales',
            'slug' => 'sales-'.fake()->unique()->lexify('????'),
            'definition' => [
                'primary' => 'o',
                'tables' => [['alias' => 'o', 'name' => 'orders'], ['alias' => 'c', 'name' => 'customers']],
                'joins' => [['left' => 'o', 'right' => 'c', 'type' => 'left', 'on' => [['left' => 'customer_id', 'right' => 'id']]]],
                'fields' => [
                    ['name' => 'country', 'label' => 'Country', 'type' => 'string', 'table' => 'c', 'column' => 'country'],
                    ['name' => 'total', 'label' => 'Total', 'type' => 'number', 'table' => 'o', 'column' => 'total'],
                ],
                'metrics' => [['name' => 'revenue', 'label' => 'Revenue', 'agg' => 'sum', 'field' => 'total']],
            ],
        ]);

        $widget = Widget::create([
            'dataset_id' => $dataset->id,
            'data_source_id' => $dataset->data_source_id,
            'kind' => 'model',
            'name' => 'Revenue by country (model)',
            'spec' => [
                'query' => [
                    'dimensions' => [['field' => 'country']],
                    'metrics' => ['revenue'],
                    'orderBy' => [['ref' => 'revenue', 'dir' => 'desc']],
                ],
                'params' => [],
                'map' => ['labelCol' => 'country', 'valueCol' => 'revenue'],
                'display' => ['type' => 'bar', 'drill' => ['enabled' => true]], // no emit → all dimensions
            ],
        ]);

        $response = $this->getJson("/api/v1/widgets/{$widget->ulid}/render");

        $response->assertOk()
            ->assertJsonPath('meta.drill.emit.0.as', 'country')
            ->assertJsonPath('data.block.data.0.k.country', 'JP'); // top revenue group, raw value
    }

    public function test_pivot_block_carries_per_depth_axis_key_names(): void
    {
        $this->seedSales();
        $dataset = Dataset::create([
            'data_source_id' => $this->dataSource()->id,
            'name' => 'Sales pivot',
            'slug' => 'sales-'.fake()->unique()->lexify('????'),
            'definition' => [
                'primary' => 'o',
                'tables' => [['alias' => 'o', 'name' => 'orders'], ['alias' => 'c', 'name' => 'customers']],
                'joins' => [['left' => 'o', 'right' => 'c', 'type' => 'left', 'on' => [['left' => 'customer_id', 'right' => 'id']]]],
                'fields' => [
                    ['name' => 'country', 'label' => 'Country', 'type' => 'string', 'table' => 'c', 'column' => 'country'],
                    ['name' => 'order_date', 'label' => 'Order date', 'type' => 'date', 'table' => 'o', 'column' => 'order_date'],
                    ['name' => 'total', 'label' => 'Total', 'type' => 'number', 'table' => 'o', 'column' => 'total'],
                ],
                'metrics' => [['name' => 'revenue', 'label' => 'Revenue', 'agg' => 'sum', 'field' => 'total']],
            ],
        ]);

        $widget = Widget::create([
            'dataset_id' => $dataset->id,
            'data_source_id' => $dataset->data_source_id,
            'kind' => 'pivot',
            'name' => 'Country × quarter',
            'spec' => [
                'pivot' => [
                    'rows' => [['field' => 'country']],
                    'cols' => [['field' => 'order_date', 'bucket' => 'quarter']],
                    'values' => [['metric' => 'revenue']],
                ],
                'params' => [],
                // Only the row dimension is emitted → the col depth is null.
                'display' => ['drill' => ['enabled' => true, 'emit' => [['from' => 'country']]]],
            ],
        ]);

        $response = $this->getJson("/api/v1/widgets/{$widget->ulid}/render");

        $response->assertOk()
            ->assertJsonPath('data.block.type', 'pivot')
            ->assertJsonPath('data.block.kRowKeys', ['country'])
            ->assertJsonPath('meta.drill.emit.0.as', 'country');
        $this->assertArrayNotHasKey('kColKeys', $response->json('data.block'));
    }

    public function test_dashboard_mode_builds_href_and_params_for_a_published_target(): void
    {
        $this->actingAsOrgUser();
        $this->seedSales();
        $target = Dashboard::create(['name' => 'Country detail', 'slug' => 'country-detail']);
        app(DashboardPublisher::class)->publish($target, null, $this->user);
        $target->refresh();

        $widget = $this->makeSqlWidget([
            'enabled' => true,
            'mode' => 'dashboard',
            'emit' => [['from' => 'country']],
            'target' => ['dashboard' => $target->ulid, 'params' => ['country' => '{{country}}']],
        ]);

        $response = $this->getJson("/api/v1/widgets/{$widget->ulid}/render");

        $response->assertOk();
        $this->assertSame([
            'mode' => 'dashboard',
            'emit' => [['as' => 'country']],
            'autoBind' => false,
            'href' => "/dashboards/{$target->ulid}",
            'params' => ['country' => '{{country}}'],
        ], $response->json('meta.drill'));
    }

    public function test_unpublished_dashboard_target_omits_drill_with_a_warning(): void
    {
        $this->actingAsOrgUser();
        $this->seedSales();
        $target = Dashboard::create(['name' => 'Draft only', 'slug' => 'draft-only']);

        $widget = $this->makeSqlWidget([
            'enabled' => true,
            'mode' => 'dashboard',
            'emit' => [['from' => 'country']],
            'target' => ['dashboard' => $target->ulid],
        ]);

        $response = $this->getJson("/api/v1/widgets/{$widget->ulid}/render");

        $response->assertOk();
        $this->assertNull($response->json('meta.drill'));
        $this->assertContains('drill_target_unavailable', $response->json('meta.warnings'));
    }

    public function test_cross_org_dashboard_target_omits_drill_even_when_published(): void
    {
        $this->actingAsOrgUser();
        $this->seedSales();

        // A PUBLISHED dashboard in another organization — the tenant-scoped
        // lookup must not see it (existence never leaks, drill degrades).
        $otherOrg = Organization::create(['name' => 'Rival', 'slug' => 'rival-'.fake()->unique()->lexify('????')]);
        $foreign = Dashboard::create([
            'organization_id' => $otherOrg->id,
            'name' => 'Foreign board',
            'slug' => 'foreign-board',
        ]);
        $version = DashboardVersion::create([
            'dashboard_id' => $foreign->id,
            'version' => 1,
            'snapshot' => ['schema' => 1, 'layout' => [], 'filters' => [], 'widgets' => [], 'datasets' => [], 'dataSources' => []],
            'content_hash' => str_repeat('a', 40),
            'source' => 'publish',
            'created_by' => $this->user->id,
        ]);
        $foreign->forceFill(['published_version_id' => $version->id, 'published_at' => now()])->save();

        $widget = $this->makeSqlWidget([
            'enabled' => true,
            'mode' => 'dashboard',
            'emit' => [['from' => 'country']],
            'target' => ['dashboard' => $foreign->ulid],
        ]);

        $response = $this->getJson("/api/v1/widgets/{$widget->ulid}/render");

        $response->assertOk();
        $this->assertNull($response->json('meta.drill'));
        $this->assertContains('drill_target_unavailable', $response->json('meta.warnings'));
    }

    public function test_embed_keeps_filter_mode_but_strips_navigation_modes(): void
    {
        $this->seedSales();

        $filterWidget = $this->makeSqlWidget(self::FILTER_DRILL, 'Filter drill');
        $navWidget = $this->makeSqlWidget([
            'enabled' => true,
            'mode' => 'url',
            'emit' => [['from' => 'country']],
            'target' => ['urlTemplate' => 'https://example.com/?c={{country}}', 'newTab' => true],
        ], 'Nav drill');

        $board = Dashboard::create([
            'name' => 'Embedded sales',
            'slug' => 'embedded-sales',
            'layout_json' => [
                ['widget' => $filterWidget->ulid, 'x' => 0, 'y' => 0, 'w' => 6, 'h' => 4],
                ['widget' => $navWidget->ulid, 'x' => 6, 'y' => 0, 'w' => 6, 'h' => 4],
            ],
            'filters_json' => [['key' => 'country', 'label' => 'Country', 'type' => 'text']],
        ]);
        app(DashboardPublisher::class)->publish($board, null, $this->user);

        $token = $this->makeEmbedToken($board)['token'];
        $headers = ['Authorization' => 'Bearer '.$token];

        // mode=filter survives; autoBind reads the SNAPSHOT's filter keys.
        $this->getJson("/api/embed/v1/widgets/{$filterWidget->ulid}/render", $headers)
            ->assertOk()
            ->assertJsonPath('meta.drill.mode', 'filter')
            ->assertJsonPath('meta.drill.autoBind', true);

        // Navigation out of the embedded dashboard is outside the token scope.
        $nav = $this->getJson("/api/embed/v1/widgets/{$navWidget->ulid}/render", $headers);
        $nav->assertOk();
        $this->assertNull($nav->json('meta.drill'));
    }

    // ---------------------------------------------------------- save-time 422s

    private function storeSqlWidget(array $drill)
    {
        return $this->postJson('/api/v1/widgets', [
            'name' => 'Drill spec probe',
            'dataSourceUlid' => $this->dataSource()->ulid,
            'kind' => 'sql',
            'spec' => [
                'sql' => 'SELECT country, total FROM customers c JOIN orders o ON o.customer_id = c.id',
                'params' => [],
                'map' => ['labelCol' => 'country', 'valueCol' => 'total'],
                'display' => ['type' => 'bar', 'drill' => $drill],
            ],
        ]);
    }

    public function test_sql_drill_without_emit_is_rejected_at_save(): void
    {
        $this->seedSales();

        $this->storeSqlWidget(['enabled' => true, 'mode' => 'filter'])
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'widget.invalid_spec')
            ->assertJsonPath('error.details.field', 'display.drill.emit');
    }

    public function test_non_http_url_template_is_rejected_at_save(): void
    {
        $this->seedSales();

        $this->storeSqlWidget([
            'enabled' => true,
            'mode' => 'url',
            'emit' => [['from' => 'country']],
            'target' => ['urlTemplate' => 'javascript:alert(1)'],
        ])
            ->assertStatus(422)
            ->assertJsonPath('error.details.field', 'display.drill.target.urlTemplate');
    }

    public function test_unknown_mode_and_bad_as_are_rejected_at_save(): void
    {
        $this->seedSales();

        $this->storeSqlWidget(['enabled' => true, 'mode' => 'teleport', 'emit' => [['from' => 'country']]])
            ->assertStatus(422)
            ->assertJsonPath('error.details.field', 'display.drill.mode');

        $this->storeSqlWidget(['enabled' => true, 'emit' => [['from' => 'country', 'as' => 'not a key']]])
            ->assertStatus(422)
            ->assertJsonPath('error.details.field', 'display.drill.emit.0.as');
    }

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

    public function test_model_emit_must_reference_a_widget_dimension(): void
    {
        $this->seedSales();
        $dataset = Dataset::create([
            'data_source_id' => $this->dataSource()->id,
            'name' => 'Sales',
            'slug' => 'sales-'.fake()->unique()->lexify('????'),
            'definition' => [
                'primary' => 'c',
                'tables' => [['alias' => 'c', 'name' => 'customers']],
                'fields' => [['name' => 'country', 'label' => 'Country', 'type' => 'string', 'table' => 'c', 'column' => 'country']],
                'metrics' => [['name' => 'customers_count', 'label' => 'Customers', 'agg' => 'count', 'field' => '*']],
            ],
        ]);

        $this->postJson('/api/v1/widgets', [
            'name' => 'Model drill probe',
            'datasetUlid' => $dataset->ulid,
            'kind' => 'model',
            'spec' => [
                'query' => ['dimensions' => [['field' => 'country']], 'metrics' => ['customers_count']],
                'params' => [],
                'display' => [
                    'type' => 'bar',
                    'drill' => ['enabled' => true, 'emit' => [['from' => 'status']]], // not a dimension
                ],
            ],
        ])
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'widget.invalid_spec')
            ->assertJsonPath('error.details.field', 'display.drill.emit.0.from');
    }
}
