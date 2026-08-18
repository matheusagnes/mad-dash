<?php

namespace Tests\Feature;

use App\Models\Dashboard;
use App\Models\DashboardCacheStat;
use App\Models\DataSource;
use App\Models\Widget;
use App\Services\Query\CacheStatsRecorder;
use Carbon\CarbonImmutable;
use Tests\ClientDatabaseTestCase;

/**
 * Cache health counters: what the render path records, how the usage panel
 * reads it back, and the two rules that keep it off the hot path — no I/O in
 * `record()`, one row per dashboard per day however many cells were rendered.
 */
class CacheStatsTest extends ClientDatabaseTestCase
{
    private function widget(DataSource $dataSource): Widget
    {
        return Widget::create([
            'data_source_id' => $dataSource->id,
            'kind' => 'sql',
            'name' => 'Revenue '.fake()->unique()->lexify('????'),
            'spec' => [
                'sql' => 'SELECT c.country AS country, SUM(o.total) AS revenue '
                    .'FROM orders o JOIN customers c ON c.id = o.customer_id GROUP BY c.country',
                'params' => [],
                'map' => ['columns' => [['key' => 'country', 'label' => 'Country'], ['key' => 'revenue', 'label' => 'Revenue']]],
                'display' => ['type' => 'table'],
            ],
        ]);
    }

    private function dashboardWith(Widget $widget): Dashboard
    {
        return Dashboard::create([
            'name' => 'Sales',
            'slug' => 'sales-'.fake()->unique()->lexify('????'),
            'layout_json' => [['widget' => $widget->ulid, 'x' => 0, 'y' => 0, 'w' => 6, 'h' => 4]],
        ]);
    }

    public function test_a_miss_then_a_hit_are_counted_on_one_row(): void
    {
        $this->seedSales();
        $widget = $this->widget($this->dataSource());
        $dashboard = $this->dashboardWith($widget);

        $this->getJson("/api/v1/widgets/{$widget->ulid}/render?dash={$dashboard->ulid}&mode=draft")
            ->assertOk()
            ->assertJsonPath('meta.cache', 'miss');
        $this->getJson("/api/v1/widgets/{$widget->ulid}/render?dash={$dashboard->ulid}&mode=draft")
            ->assertOk()
            ->assertJsonPath('meta.cache', 'hit');

        // ONE row per (dashboard, day), whatever the traffic.
        $this->assertSame(1, DashboardCacheStat::query()->count());

        $row = DashboardCacheStat::query()->firstOrFail();
        $this->assertSame(1, $row->hits);
        $this->assertSame(1, $row->misses);
        $this->assertSame($dashboard->id, (int) $row->dashboard_id);
    }

    public function test_recording_does_no_io_until_the_buffer_is_drained(): void
    {
        $this->actingAsOrgUser();

        $recorder = app(CacheStatsRecorder::class);
        $recorder->record($this->organization->id, 42, 'hit', 12);
        $recorder->record($this->organization->id, 42, 'miss', 30);

        // Nothing written yet — the render path only buffers.
        $this->assertSame(0, DashboardCacheStat::query()->count());

        $recorder->flush();

        $row = DashboardCacheStat::query()->firstOrFail();
        $this->assertSame(1, $row->hits);
        $this->assertSame(1, $row->misses);
        $this->assertSame(42, $row->render_ms);
    }

    public function test_flushing_twice_never_double_counts(): void
    {
        $this->actingAsOrgUser();

        $recorder = app(CacheStatsRecorder::class);
        $recorder->record($this->organization->id, 7, 'miss', 10);
        $recorder->flush();
        // The container never clears terminating callbacks; a re-run must find
        // an empty buffer rather than replay it.
        $recorder->flush();

        $this->assertSame(1, DashboardCacheStat::query()->firstOrFail()->misses);
    }

    public function test_a_standalone_render_is_not_attributed_to_any_dashboard(): void
    {
        $this->seedSales();
        $widget = $this->widget($this->dataSource());

        $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertOk();

        // No dashboard, nothing to attribute the work to.
        $this->assertSame(0, DashboardCacheStat::query()->count());
    }

    public function test_a_preview_is_never_counted(): void
    {
        $this->seedSales();
        $widget = $this->widget($this->dataSource());
        $dashboard = $this->dashboardWith($widget);

        $this->postJson('/api/v1/widgets/preview', [
            'dataSource' => $this->dataSource()->ulid,
            'kind' => 'sql',
            'spec' => $widget->spec,
        ]);

        // Previews bypass the cache by design; counting them would drag the
        // hit rate to zero and make the number meaningless.
        $this->assertSame(0, DashboardCacheStat::query()->where('dashboard_id', $dashboard->id)->count());
    }

    public function test_the_usage_summary_reports_hit_rate_and_average_render_time(): void
    {
        $this->actingAsOrgUser('admin');
        $dashboard = Dashboard::create(['name' => 'Sales', 'slug' => 'sales-usage']);

        DashboardCacheStat::query()->create([
            'organization_id' => $this->organization->id,
            'dashboard_id' => $dashboard->id,
            'day' => CarbonImmutable::now()->toDateString(),
            'hits' => 30,
            'misses' => 10,
            'render_ms' => 800,
        ]);

        $response = $this->getJson('/api/v1/usage/summary?days=7')->assertOk();

        $this->assertSame(0.75, $response->json('data.cacheHealth.0.hitRate'));
        $this->assertSame(20, $response->json('data.cacheHealth.0.avgRenderMs'));
        $this->assertSame($dashboard->name, $response->json('data.cacheHealth.0.name'));
        $this->assertFalse($response->json('data.cacheHealth.0.deleted'));
    }

    public function test_counters_outlive_a_deleted_dashboard(): void
    {
        $this->actingAsOrgUser('admin');
        $dashboard = Dashboard::create(['name' => 'Gone', 'slug' => 'gone']);

        DashboardCacheStat::query()->create([
            'organization_id' => $this->organization->id,
            'dashboard_id' => $dashboard->id,
            'day' => CarbonImmutable::now()->toDateString(),
            'hits' => 1,
            'misses' => 1,
            'render_ms' => 10,
        ]);

        $dashboard->delete();

        // The history is the point: the row keeps its name and is labelled.
        $this->getJson('/api/v1/usage/summary?days=7')
            ->assertOk()
            ->assertJsonPath('data.cacheHealth.0.name', 'Gone')
            ->assertJsonPath('data.cacheHealth.0.deleted', true);
    }

    public function test_the_retention_sweep_prunes_old_counters(): void
    {
        $this->actingAsOrgUser('admin');
        $dashboard = Dashboard::create(['name' => 'Sales', 'slug' => 'sales-prune']);

        foreach ([200, 1] as $daysAgo) {
            DashboardCacheStat::query()->create([
                'organization_id' => $this->organization->id,
                'dashboard_id' => $dashboard->id,
                'day' => CarbonImmutable::now()->subDays($daysAgo)->toDateString(),
                'hits' => 1,
                'misses' => 0,
                'render_ms' => 5,
            ]);
        }

        $this->artisan('mad-dash:prune-usage')->assertExitCode(0);

        // Same retention window as usage_events — one knob, not two.
        $this->assertSame(1, DashboardCacheStat::query()->count());
    }

    public function test_capture_follows_the_usage_master_switch(): void
    {
        $this->actingAsOrgUser();
        config()->set('mad-dash.usage.enabled', false);

        $recorder = app(CacheStatsRecorder::class);
        $recorder->record($this->organization->id, 5, 'hit', 3);
        $recorder->flush();

        $this->assertSame(0, DashboardCacheStat::query()->count());
    }
}
