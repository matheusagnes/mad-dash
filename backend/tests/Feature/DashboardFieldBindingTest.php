<?php

namespace Tests\Feature;

use App\Models\Dashboard;
use App\Models\Dataset;
use App\Models\Widget;
use App\Services\Dashboards\DashboardPublisher;
use App\Services\Dashboards\SpecSourceResolver;
use App\Services\Widgets\WidgetRenderer;
use App\Support\TenantContext;
use Laravel\Sanctum\Sanctum;
use PHPUnit\Framework\Attributes\DataProvider;
use Tests\ClientDatabaseTestCase;

class DashboardFieldBindingTest extends ClientDatabaseTestCase
{
    private Dashboard $dashboard;

    private Widget $widget;

    private function fixture(string $kind = 'model', array $def = [], array $binding = [], string $dateType = 'date'): void
    {
        $this->seedSales();
        $source = $this->dataSource();
        $dataset = Dataset::create([
            'data_source_id' => $source->id, 'name' => 'Orders', 'slug' => 'orders',
            'definition' => [
                'primary' => 'o',
                'tables' => [['alias' => 'o', 'name' => 'orders'], ['alias' => 'c', 'name' => 'customers']],
                'joins' => [['left' => 'o', 'right' => 'c', 'type' => 'left', 'on' => [['left' => 'customer_id', 'right' => 'id']]]],
                'fields' => [
                    ['name' => 'country', 'type' => 'string', 'table' => 'c', 'column' => 'country'],
                    ['name' => 'status', 'type' => 'string', 'table' => 'o', 'column' => 'status'],
                    ['name' => 'total', 'type' => 'number', 'table' => 'o', 'column' => 'total'],
                    ['name' => 'order_date', 'type' => $dateType, 'table' => 'o', 'column' => 'order_date'],
                ],
                'metrics' => [['name' => 'revenue', 'agg' => 'sum', 'field' => 'total']],
            ],
        ]);
        $spec = $kind === 'model' ? [
            'query' => ['dimensions' => [['field' => 'country']], 'metrics' => ['revenue']],
            'map' => ['labelCol' => 'country', 'valueCol' => 'revenue'], 'display' => ['type' => 'bar'],
        ] : [
            'pivot' => ['rows' => [['field' => 'country']], 'cols' => [], 'values' => [['metric' => 'revenue']]],
        ];
        $this->widget = Widget::create([
            'data_source_id' => $source->id, 'dataset_id' => $dataset->id,
            'kind' => $kind, 'name' => 'Revenue', 'spec' => $spec,
        ]);
        $this->dashboard = Dashboard::create([
            'name' => 'Sales', 'slug' => 'sales',
            'layout_json' => [['widget' => $this->widget->ulid, 'x' => 0, 'y' => 0, 'w' => 12, 'h' => 4,
                'bindings' => ['selection' => $binding + ['target' => 'field', 'field' => 'country']]]],
            'filters_json' => [$def + ['key' => 'selection', 'label' => 'Selection', 'type' => 'text']],
        ]);
        app(DashboardPublisher::class)->publish($this->dashboard, null, $this->user);
        $this->dashboard->refresh();
    }

    private function url(array $filters = [], string $suffix = ''): string
    {
        return "/api/v1/widgets/{$this->widget->ulid}/render?dash={$this->dashboard->ulid}&filters="
            .urlencode(json_encode((object) $filters)).$suffix;
    }

    public function test_field_values_filter_real_rows_and_separate_cache_entries_without_mutating_saved_spec(): void
    {
        $this->fixture(binding: ['op' => 'eq']);
        $spec = $this->widget->spec;
        $this->getJson($this->url())->assertOk()->assertJsonPath('meta.rowCount', 4);
        $this->getJson($this->url(['selection' => 'BR']))->assertOk()
            ->assertJsonPath('data.block.data', [['label' => 'BR', 'value' => 200.5]])
            ->assertJsonPath('meta.cache', 'miss');
        $this->getJson($this->url(['selection' => 'JP']))->assertOk()
            ->assertJsonPath('data.block.data', [['label' => 'JP', 'value' => 300.75]])
            ->assertJsonPath('meta.cache', 'miss');
        $this->getJson($this->url(['selection' => 'BR']))->assertOk()->assertJsonPath('meta.cache', 'hit')
            ->assertJsonPath('meta.rowCount', 1);
        $this->getJson($this->url(['selection' => "BR' OR 1=1 --"]))->assertOk()->assertJsonPath('meta.rowCount', 0);
        $this->assertSame($spec, $this->widget->refresh()->spec);
        $this->assertArrayNotHasKey('dashboardRenderDocument', $this->widget->toArray());
        $this->getJson("/api/v1/widgets/{$this->widget->ulid}/render?filters=%7B%22selection%22:%22BR%22%7D")
            ->assertOk()->assertJsonPath('meta.rowCount', 4);
    }

    public function test_published_bindings_and_defaults_stay_frozen_while_editors_can_render_the_new_draft(): void
    {
        $this->fixture(def: ['default' => 'BR']);
        $this->dashboard->update(['filters_json' => [['key' => 'selection', 'label' => 'Selection', 'type' => 'text', 'default' => 'JP']]]);
        $this->getJson($this->url())->assertOk()->assertJsonPath('data.block.data.0.label', 'BR');
        $this->getJson($this->url([], '&mode=draft'))->assertOk()->assertJsonPath('data.block.data.0.label', 'JP');
        $this->getJson($this->url(['selection' => '']))->assertOk()->assertJsonPath('meta.rowCount', 4);
        $layout = $this->dashboard->layout_json;
        $layout[0]['bindings']['selection']['field'] = 'status';
        $this->dashboard->update(['layout_json' => $layout]);
        $this->getJson($this->url(['selection' => 'BR']))->assertOk()->assertJsonPath('meta.rowCount', 1);
        $this->getJson($this->url(['selection' => 'BR'], '&mode=draft'))->assertOk()->assertJsonPath('meta.rowCount', 0);
        $this->actingAsOrgUser('viewer', $this->organization);
        $this->getJson($this->url(['selection' => 'BR'], '&mode=draft'))->assertOk()->assertJsonPath('meta.rowCount', 1);
    }

    public function test_pivot_filters_change_the_matrix_and_defaults_also_apply_to_non_http_frozen_renders(): void
    {
        $this->fixture('pivot', ['default' => 'BR']);
        $this->getJson($this->url(['selection' => 'JP']))->assertOk()->assertJsonPath('meta.rowCount', 1);
        $frozen = app(SpecSourceResolver::class)->freeze($this->widget, $this->dashboard->publishedVersion);
        $result = app(WidgetRenderer::class)->render($frozen);
        $this->assertSame(1, $result['meta']['rowCount']);
        $this->assertStringContainsString('BR', json_encode($result['block']));
        $this->assertStringNotContainsString('JP', json_encode($result['block']));
        $this->assertStringContainsString('200.5', json_encode($result['block']));
    }

    public function test_embed_locks_override_both_input_channels_and_disallowed_field_values_are_ignored(): void
    {
        $this->fixture();
        $url = "/api/embed/v1/widgets/{$this->widget->ulid}/render?filters=".urlencode('{"selection":"JP","field":"status"}')
            .'&params='.urlencode('{"selection":"DE"}');
        foreach (['BR' => 200.5, 'JP' => 300.75] as $country => $revenue) {
            $token = $this->makeEmbedToken($this->dashboard, ['selection' => $country], ['selection'])['token'];
            $this->getJson("/api/embed/v1/dashboards/{$this->dashboard->ulid}", ['Authorization' => 'Bearer '.$token])->assertOk()
                ->assertJsonPath('data.filters.0.locked', true)->assertJsonPath('data.filters.0.default', $country);
            $this->getJson($url, ['Authorization' => 'Bearer '.$token])->assertOk()
                ->assertJsonPath('data.block.data', [['label' => $country, 'value' => $revenue]]);
        }
        $token = $this->makeEmbedToken($this->dashboard)['token'];
        $this->getJson($url, ['Authorization' => 'Bearer '.$token])->assertOk()->assertJsonPath('meta.rowCount', 4);
        $token = $this->makeEmbedToken($this->dashboard, [], ['selection'])['token'];
        $this->getJson($url, ['Authorization' => 'Bearer '.$token])->assertOk()->assertJsonPath('data.block.data.0.label', 'JP');
    }

    public function test_public_link_uses_published_field_filters_and_rejects_values_that_are_not_objects(): void
    {
        $this->fixture();
        $token = $this->postJson("/api/v1/dashboards/{$this->dashboard->ulid}/public-link")->assertCreated()->json('data.token');
        $this->app['auth']->forgetGuards();
        app(TenantContext::class)->clear();
        $url = "/api/public/v1/dashboards/$token/widgets/{$this->widget->ulid}/render?filters=";
        try {
            $this->getJson($url.urlencode('{"selection":"DE","field":"status","op":"is_not_null"}'))
                ->assertOk()->assertJsonPath('data.block.data', [['label' => 'DE', 'value' => 99.9]]);
            $this->getJson($url.urlencode('["BR"]'))->assertStatus(422)->assertJsonPath('error.code', 'params.invalid');
        } finally {
            Sanctum::actingAs($this->user);
            app(TenantContext::class)->set($this->organization);
        }
    }

    public function test_multiple_values_are_bound_as_a_list_and_unknown_refs_fail_instead_of_returning_unfiltered_data(): void
    {
        $this->fixture(def: ['multiple' => true]);
        $this->getJson($this->url(['selection' => 'BR,JP']))->assertOk()->assertJsonPath('meta.rowCount', 2);
        $this->getJson($this->url(['selection' => ['BR', 'JP']]))->assertOk()->assertJsonPath('meta.rowCount', 2);
        $layout = $this->dashboard->layout_json;
        $layout[0]['bindings']['selection']['field'] = 'not_a_field';
        $this->dashboard->update(['layout_json' => $layout]);
        $this->getJson($this->url(['selection' => 'BR'], '&mode=draft'))->assertStatus(422);
    }

    public function test_date_ranges_support_both_open_ends_and_invalid_dates_fail(): void
    {
        $this->fixture(def: ['type' => 'date_range'], binding: ['field' => 'order_date']);
        $this->getJson($this->url(['selection' => '2025-01-01..2025-02-28']))->assertOk()
            ->assertJsonPath('data.block.data', [['label' => 'BR', 'value' => 200.5]]);
        $this->getJson($this->url(['selection' => '..2025-01-31']))->assertOk()
            ->assertJsonPath('data.block.data.0.value', 120.5);
        $this->getJson($this->url(['selection' => '2025-08-01..']))->assertOk()
            ->assertJsonPath('data.block.data', [['label' => 'DE', 'value' => 99.9]]);
        $this->getJson($this->url(['selection' => '2025-02-31..']))->assertStatus(422);
        $this->getJson($this->url(['selection' => '2025-01-01']))->assertStatus(422);
    }

    public function test_symbolic_operators_survive_saving_and_required_filters_cannot_silently_disappear(): void
    {
        $this->fixture(def: ['type' => 'number', 'required' => true], binding: ['field' => 'total', 'op' => '>']);
        $this->patchJson("/api/v1/dashboards/{$this->dashboard->ulid}", ['layout' => $this->dashboard->layout_json])
            ->assertOk()->assertJsonPath('data.layout.items.0.bindings.selection.op', '>');
        $this->getJson($this->url())->assertStatus(422)->assertJsonPath('error.code', 'params.invalid');
        $this->getJson($this->url(['selection' => 200]))->assertOk()
            ->assertJsonPath('data.block.data', [['label' => 'JP', 'value' => 300.75]]);
        $this->getJson($this->url(['selection' => 'not a number']))->assertStatus(422);
    }

    public function test_field_values_do_not_collide_with_declared_sql_parameters_of_the_same_name(): void
    {
        $this->fixture();
        $spec = $this->widget->spec;
        $spec['params'] = [['name' => 'selection', 'type' => 'string', 'kind' => 'search']];
        $spec['query']['filters'] = [['field' => 'status', 'op' => '=', 'param' => 'selection']];
        $this->widget->update(['spec' => $spec]);
        $this->getJson($this->url(['selection' => 'BR'], '&mode=draft&params='.urlencode('{"selection":"paid"}')))
            ->assertOk()->assertJsonPath('data.block.data', [['label' => 'BR', 'value' => 200.5]]);
        $this->getJson($this->url(['selection' => 'BR'], '&mode=draft&params='.urlencode('{"selection":"refunded"}')))
            ->assertOk()->assertJsonPath('meta.rowCount', 0);
    }

    public function test_calendar_range_includes_the_entire_end_day_on_datetime_fields(): void
    {
        $this->fixture(def: ['type' => 'date_range'], binding: ['field' => 'order_date'], dateType: 'datetime');
        $this->clientPdo->exec("UPDATE orders SET order_date = '2025-01-15 20:30:01' WHERE id = 1");
        $this->getJson($this->url(['selection' => '2025-01-15..2025-01-15']))->assertOk()
            ->assertJsonPath('data.block.data', [['label' => 'BR', 'value' => 120.5]]);
        $this->getJson($this->url(['selection' => '2025-01-14..2025-01-14']))->assertOk()
            ->assertJsonPath('meta.rowCount', 0);
    }

    public function test_embed_controls_match_allow_list_and_pinned_values(): void
    {
        $this->fixture(def: ['default' => 'DE']);
        foreach ([
            [[], [], true, 'DE', 'DE'],
            [[], ['selection'], false, 'DE', 'JP'],
            [['selection' => 'BR'], ['selection'], true, 'BR', 'BR'],
        ] as [$params, $allow, $locked, $default, $country]) {
            $token = $this->makeEmbedToken($this->dashboard, $params, $allow)['token'];
            $headers = ['Authorization' => 'Bearer '.$token];
            $this->getJson("/api/embed/v1/dashboards/{$this->dashboard->ulid}", $headers)->assertOk()
                ->assertJsonPath('data.filters.0.locked', $locked)
                ->assertJsonPath('data.filters.0.default', $default);
            $this->getJson("/api/embed/v1/widgets/{$this->widget->ulid}/render?filters=".urlencode('{"selection":"JP"}'), $headers)
                ->assertOk()->assertJsonPath('data.block.data.0.label', $country);
        }
    }

    public function test_mapped_parameter_allow_list_keeps_its_filter_adjustable(): void
    {
        $this->fixture();
        $spec = $this->widget->spec;
        $spec['params'] = [['name' => 'region', 'kind' => 'search', 'type' => 'string']];
        $spec['query']['filters'] = [['field' => 'country', 'op' => '=', 'param' => 'region']];
        $this->widget->update(['spec' => $spec]);
        $layout = $this->dashboard->layout_json;
        $layout[0]['bindings']['selection'] = ['target' => 'param', 'param' => 'region'];
        $this->dashboard->update(['layout_json' => $layout]);
        app(DashboardPublisher::class)->publish($this->dashboard, null, $this->user);
        $this->dashboard->refresh();
        $token = $this->makeEmbedToken($this->dashboard, [], ['region'])['token'];
        $headers = ['Authorization' => 'Bearer '.$token];
        $this->getJson("/api/embed/v1/dashboards/{$this->dashboard->ulid}", $headers)->assertOk()
            ->assertJsonPath('data.filters.0.locked', false);
        $this->getJson("/api/embed/v1/widgets/{$this->widget->ulid}/render?params=".urlencode('{"region":"BR"}'), $headers)
            ->assertOk()->assertJsonPath('data.block.data', [['label' => 'BR', 'value' => 200.5]]);
    }

    public static function parameterKinds(): array
    {
        return [['sql'], ['model'], ['pivot']];
    }

    private function parameterFixture(string $kind, ?string $default = null): void
    {
        $this->fixture($kind === 'pivot' ? 'pivot' : 'model', $default === null ? [] : ['default' => $default]);
        $params = [['name' => 'region', 'kind' => 'search', 'type' => 'string']];
        $spec = $this->widget->spec;
        if ($kind === 'sql') {
            $spec = [
                'sql' => 'SELECT c.country, SUM(o.total) AS revenue FROM orders o LEFT JOIN customers c ON c.id=o.customer_id WHERE (:region IS NULL OR c.country=:region) GROUP BY c.country',
                'map' => ['labelCol' => 'country', 'valueCol' => 'revenue'], 'display' => ['type' => 'bar'],
            ];
        } else {
            $spec[$kind === 'pivot' ? 'pivot' : 'query']['filters'] = [['field' => 'country', 'op' => '=', 'param' => 'region']];
        }
        $spec['params'] = $params;
        $this->widget->update(['kind' => $kind, 'spec' => $spec, 'dataset_id' => $kind === 'sql' ? null : $this->widget->dataset_id]);
        $layout = $this->dashboard->layout_json;
        $layout[0]['bindings']['selection'] = ['target' => 'param', 'param' => 'region'];
        $this->dashboard->update(['layout_json' => $layout]);
        app(DashboardPublisher::class)->publish($this->dashboard, null, $this->user);
        $this->dashboard->refresh();
    }

    #[DataProvider('parameterKinds')]
    public function test_public_parameter_aliases_defaults_and_canonical_values_filter_real_results(string $kind): void
    {
        $this->parameterFixture($kind, 'BR');
        $token = $this->postJson("/api/v1/dashboards/{$this->dashboard->ulid}/public-link")->assertCreated()->json('data.token');
        $url = "/api/public/v1/dashboards/$token/widgets/{$this->widget->ulid}/render";
        $this->app['auth']->forgetGuards();
        app(TenantContext::class)->clear();
        try {
            $default = $this->getJson($url)->assertOk()->assertJsonPath('meta.rowCount', 1);
            $this->assertStringContainsString('200.5', json_encode($default->json('data.block')));
            foreach (['filters' => ['selection' => 'JP'], 'params' => ['region' => 'JP']] as $input => $values) {
                $japan = $this->getJson($url.'?'.$input.'='.urlencode(json_encode($values)))
                    ->assertOk()->assertJsonPath('meta.rowCount', 1);
                $this->assertStringContainsString('300.75', json_encode($japan->json('data.block')));
            }
            $this->getJson($url.'?filters='.urlencode('{"selection":""}'))->assertOk()->assertJsonPath('meta.rowCount', 4);
            $this->getJson($url.'?params='.urlencode('{"unpublished":"JP"}'))->assertOk()
                ->assertJsonPath('data.block', $default->json('data.block'));
        } finally {
            Sanctum::actingAs($this->user);
            app(TenantContext::class)->set($this->organization);
        }
    }

    #[DataProvider('parameterKinds')]
    public function test_embed_parameter_locks_win_by_filter_or_destination_name_and_conflicts_fail(string $kind): void
    {
        $this->parameterFixture($kind, 'DE');
        $url = "/api/embed/v1/widgets/{$this->widget->ulid}/render?filters=".urlencode('{"selection":"JP"}').'&params='.urlencode('{"region":"JP","selection":"JP"}');
        foreach ([['selection' => 'BR'], ['region' => 'BR']] as $locks) {
            $token = $this->makeEmbedToken($this->dashboard, $locks, ['selection', 'region'])['token'];
            $headers = ['Authorization' => 'Bearer '.$token];
            $this->getJson("/api/embed/v1/dashboards/{$this->dashboard->ulid}", $headers)->assertOk()
                ->assertJsonPath('data.filters.0.locked', true)->assertJsonPath('data.filters.0.default', 'BR');
            $result = $this->getJson($url, $headers)->assertOk()->assertJsonPath('meta.rowCount', 1);
            $this->assertStringContainsString('200.5', json_encode($result->json('data.block')));
        }
        foreach ([['selection'], ['region']] as $allow) {
            $token = $this->makeEmbedToken($this->dashboard, [], $allow)['token'];
            $result = $this->getJson($url, ['Authorization' => 'Bearer '.$token])->assertOk()->assertJsonPath('meta.rowCount', 1);
            $this->assertStringContainsString('300.75', json_encode($result->json('data.block')));
        }
        $token = $this->makeEmbedToken($this->dashboard, ['selection' => 'BR', 'region' => 'JP'], ['selection', 'region'])['token'];
        $this->getJson($url, ['Authorization' => 'Bearer '.$token])->assertStatus(422)
            ->assertJsonPath('error.details.reason', 'conflicting_locks');
    }

    public function test_parameter_defaults_apply_to_frozen_delivery_renders_and_canonical_values_win_over_legacy_params(): void
    {
        $this->parameterFixture('sql', 'BR');
        $frozen = app(SpecSourceResolver::class)->freeze($this->widget, $this->dashboard->publishedVersion);
        $result = app(WidgetRenderer::class)->render($frozen);
        $this->assertSame([['label' => 'BR', 'value' => 200.5]], $result['block']['data']);
        $this->getJson($this->url(['selection' => 'DE'], '&params='.urlencode('{"region":"JP"}')))->assertOk()
            ->assertJsonPath('data.block.data', [['label' => 'DE', 'value' => 99.9]]);
        $this->getJson($this->url(['selection' => 'DE'], '&params='.urlencode('{"region":"JP"}')))->assertOk()
            ->assertJsonPath('meta.cache', 'hit');
        $this->getJson($this->url(['selection' => '']))->assertOk()->assertJsonPath('meta.rowCount', 4);
    }

    public function test_public_alias_cannot_change_an_unpublished_sql_parameter_even_when_its_name_is_a_filter_key(): void
    {
        $this->parameterFixture('sql');
        $spec = $this->widget->spec;
        $spec['params'][] = ['name' => 'selection', 'kind' => 'search', 'type' => 'string'];
        $spec['sql'] = str_replace(' GROUP BY', ' AND (:selection IS NULL OR o.status=:selection) GROUP BY', $spec['sql']);
        $this->widget->update(['spec' => $spec]);
        app(DashboardPublisher::class)->publish($this->dashboard, null, $this->user);
        $this->dashboard->refresh();
        $this->getJson($this->url([], '&params='.urlencode('{"region":"DE","selection":"paid"}')))->assertOk()->assertJsonPath('meta.rowCount', 0);
        $token = $this->postJson("/api/v1/dashboards/{$this->dashboard->ulid}/public-link")->assertCreated()->json('data.token');
        $this->getJson("/api/public/v1/dashboards/$token/widgets/{$this->widget->ulid}/render?params=".urlencode('{"region":"DE","selection":"paid"}'))
            ->assertOk()->assertJsonPath('data.block.data', [['label' => 'DE', 'value' => 99.9]]);
    }
}
