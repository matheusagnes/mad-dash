<?php

namespace Tests\Feature;

use App\Jobs\WarmDashboardCache;
use App\Models\Dashboard;
use App\Models\DataSource;
use App\Models\Organization;
use App\Models\QueryRun;
use App\Models\Widget;
use App\Services\Caching\DashboardWarmer;
use App\Support\TenantContext;
use Carbon\CarbonImmutable;
use Illuminate\Support\Facades\Queue;
use Tests\ClientDatabaseTestCase;

/**
 * Cache warm-up: the scheduler's dispatch decision (due / not due, and the
 * watermark that makes it catch up instead of double-firing), the job's tenant
 * safety, per-widget failure isolation, and the manual "warm now" endpoint.
 *
 * The end-to-end proof that warming WORKS is an audit-row count: a warmed
 * dashboard's next render must touch the client database ZERO times.
 */
class CacheWarmupTest extends ClientDatabaseTestCase
{
    private function widget(DataSource $dataSource, string $name = 'Revenue'): Widget
    {
        return Widget::create([
            'data_source_id' => $dataSource->id,
            'kind' => 'sql',
            'name' => $name.' '.fake()->unique()->lexify('????'),
            'spec' => [
                'sql' => 'SELECT c.country AS country, SUM(o.total) AS revenue '
                    .'FROM orders o JOIN customers c ON c.id = o.customer_id GROUP BY c.country',
                'params' => [],
                'map' => ['columns' => [['key' => 'country', 'label' => 'Country'], ['key' => 'revenue', 'label' => 'Revenue']]],
                'display' => ['type' => 'table'],
            ],
        ]);
    }

    private function dashboardWith(Widget ...$widgets): Dashboard
    {
        return Dashboard::create([
            'name' => 'Sales',
            'slug' => 'sales-'.fake()->unique()->lexify('????'),
            'layout_json' => array_map(fn (Widget $w, int $i) => [
                'widget' => $w->ulid, 'x' => 0, 'y' => $i * 4, 'w' => 6, 'h' => 4,
            ], $widgets, array_keys($widgets)),
        ]);
    }

    private function scheduled(Dashboard $dashboard, int $hour = 6, string $timezone = 'UTC'): void
    {
        $dashboard->cache_policy = [
            'mode' => 'scheduled',
            'ttl_s' => 60,
            'schedule' => ['kind' => 'daily', 'hour' => $hour, 'timezone' => $timezone],
        ];
        $dashboard->save();
    }

    // ---- the scheduler's dispatch decision --------------------------------

    public function test_the_command_queues_a_published_dashboard_whose_window_has_passed(): void
    {
        Queue::fake();
        $this->seedSales();

        $dashboard = $this->dashboardWith($this->widget($this->dataSource()));
        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/publish")->assertOk();
        $this->scheduled($dashboard, hour: 6);

        // Created yesterday, so today's 06:00 occurrence is owed at 09:00.
        $dashboard->forceFill(['created_at' => CarbonImmutable::parse('2026-08-17 00:00:00')])->saveQuietly();
        $this->travelTo(CarbonImmutable::parse('2026-08-18 09:00:00'));

        $this->artisan('mad-dash:warm-cache')->assertExitCode(0);

        Queue::assertPushed(WarmDashboardCache::class, fn ($job) => $job->dashboardId === $dashboard->id);
    }

    public function test_a_dashboard_warmed_after_the_occurrence_is_not_queued_again(): void
    {
        Queue::fake();
        $this->seedSales();

        $dashboard = $this->dashboardWith($this->widget($this->dataSource()));
        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/publish")->assertOk();
        $this->scheduled($dashboard, hour: 6);

        $this->travelTo(CarbonImmutable::parse('2026-08-18 09:00:00'));
        // The watermark is already past today's 06:00 — same shape as
        // `last_sent_at`, so a 15-minute tick can never double-fire.
        $dashboard->forceFill(['cache_warmed_at' => CarbonImmutable::parse('2026-08-18 06:05:00')])->saveQuietly();

        $this->artisan('mad-dash:warm-cache')->assertExitCode(0);

        Queue::assertNothingPushed();
    }

    public function test_a_missed_window_is_caught_up_rather_than_skipped(): void
    {
        Queue::fake();
        $this->seedSales();

        $dashboard = $this->dashboardWith($this->widget($this->dataSource()));
        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/publish")->assertOk();
        $this->scheduled($dashboard, hour: 6);

        // Last warmed the day before: the worker was down over 06:00 and the
        // occurrence must still be owed at 11:00.
        $dashboard->forceFill(['cache_warmed_at' => CarbonImmutable::parse('2026-08-17 06:05:00')])->saveQuietly();
        $this->travelTo(CarbonImmutable::parse('2026-08-18 11:00:00'));

        $this->artisan('mad-dash:warm-cache')->assertExitCode(0);

        Queue::assertPushed(WarmDashboardCache::class);
    }

    public function test_a_dashboard_without_a_scheduled_policy_is_never_queued(): void
    {
        Queue::fake();
        $this->seedSales();

        $dashboard = $this->dashboardWith($this->widget($this->dataSource()));
        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/publish")->assertOk();
        // Plain TTL caching — nothing to refresh on a schedule.
        $dashboard->cache_policy = ['mode' => 'ttl', 'ttl_s' => 300];
        $dashboard->save();

        $this->artisan('mad-dash:warm-cache')->assertExitCode(0);

        Queue::assertNothingPushed();
    }

    public function test_an_unpublished_dashboard_is_never_queued(): void
    {
        Queue::fake();
        $this->seedSales();

        $dashboard = $this->dashboardWith($this->widget($this->dataSource()));
        $this->scheduled($dashboard);

        $this->artisan('mad-dash:warm-cache')->assertExitCode(0);

        Queue::assertNothingPushed();
    }

    public function test_a_dashboard_inherits_a_scheduled_policy_from_the_organization(): void
    {
        Queue::fake();
        $this->seedSales();

        $dashboard = $this->dashboardWith($this->widget($this->dataSource()));
        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/publish")->assertOk();

        $this->organization->cache_policy = [
            'mode' => 'scheduled',
            'ttl_s' => 60,
            'schedule' => ['kind' => 'daily', 'hour' => 6, 'timezone' => 'UTC'],
        ];
        $this->organization->save();

        $dashboard->forceFill(['created_at' => CarbonImmutable::parse('2026-08-17 00:00:00')])->saveQuietly();
        $this->travelTo(CarbonImmutable::parse('2026-08-18 09:00:00'));

        $this->artisan('mad-dash:warm-cache')->assertExitCode(0);

        Queue::assertPushed(WarmDashboardCache::class);
    }

    // ---- the job ----------------------------------------------------------

    public function test_warming_makes_the_next_render_free(): void
    {
        $this->seedSales();

        $widget = $this->widget($this->dataSource());
        $dashboard = $this->dashboardWith($widget);
        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/publish")->assertOk();
        $this->scheduled($dashboard);

        (new WarmDashboardCache($dashboard->id))->handle(
            app(DashboardWarmer::class),
            app(TenantContext::class),
        );

        // Re-prime: the job clears the context when it is done.
        app(TenantContext::class)->set($this->organization);
        $executed = QueryRun::query()->count();

        $this->getJson("/api/v1/widgets/{$widget->ulid}/render?dash={$dashboard->ulid}")
            ->assertOk()
            ->assertJsonPath('meta.cache', 'hit');

        // The whole point: a warmed cell costs the client database nothing.
        $this->assertSame($executed, QueryRun::query()->count());
    }

    public function test_the_job_stamps_the_watermark(): void
    {
        $this->seedSales();

        $dashboard = $this->dashboardWith($this->widget($this->dataSource()));
        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/publish")->assertOk();
        $this->scheduled($dashboard);

        $this->assertNull($dashboard->fresh()->cache_warmed_at);

        (new WarmDashboardCache($dashboard->id))->handle(
            app(DashboardWarmer::class),
            app(TenantContext::class),
        );

        app(TenantContext::class)->set($this->organization);
        $this->assertNotNull($dashboard->fresh()->cache_warmed_at);
    }

    public function test_one_broken_widget_does_not_stop_the_others_or_fail_the_job(): void
    {
        $this->seedSales();

        $good = $this->widget($this->dataSource());
        $broken = Widget::create([
            'data_source_id' => $this->dataSource()->id,
            'kind' => 'sql',
            'name' => 'Broken '.fake()->unique()->lexify('????'),
            'spec' => [
                // Passes the guard at save time, explodes at execution.
                'sql' => 'SELECT * FROM table_that_does_not_exist',
                'params' => [],
                'map' => ['columns' => [['key' => 'x', 'label' => 'X']]],
                'display' => ['type' => 'table'],
            ],
        ]);

        $dashboard = $this->dashboardWith($broken, $good);
        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/publish")->assertOk();
        $this->scheduled($dashboard);

        // The in-memory model predates the publish — reload so the warmer
        // sees the snapshot it just created.
        $result = app(DashboardWarmer::class)->warm($dashboard->fresh());

        // Failure is isolated and COUNTED — the good cell still got warmed.
        $this->assertSame(2, $result['widgets']);
        $this->assertSame(1, $result['warmed']);
        $this->assertSame(1, $result['failed']);

        $this->getJson("/api/v1/widgets/{$good->ulid}/render?dash={$dashboard->ulid}")
            ->assertOk()
            ->assertJsonPath('meta.cache', 'hit');
    }

    public function test_the_job_never_reads_across_organizations(): void
    {
        $this->seedSales();

        $dashboard = $this->dashboardWith($this->widget($this->dataSource()));
        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/publish")->assertOk();
        $mine = $this->organization;

        // A second organization exists and must be untouched by the job.
        $other = Organization::create(['name' => 'Other', 'slug' => 'other-'.fake()->unique()->lexify('????')]);
        app(TenantContext::class)->set($other);
        $theirs = Dashboard::create(['name' => 'Theirs', 'slug' => 'theirs-'.fake()->unique()->lexify('????')]);

        app(TenantContext::class)->clear();
        (new WarmDashboardCache($dashboard->id))->handle(
            app(DashboardWarmer::class),
            app(TenantContext::class),
        );

        // The job stamped ONLY its own dashboard; the context it derived came
        // from the row, so the other tenant was never in scope.
        app(TenantContext::class)->set($mine);
        $this->assertNotNull($dashboard->fresh()->cache_warmed_at);
        app(TenantContext::class)->set($other);
        $this->assertNull($theirs->fresh()->cache_warmed_at);
    }

    // ---- the manual button ------------------------------------------------

    public function test_an_editor_can_warm_a_dashboard_on_demand(): void
    {
        $this->seedSales();

        $widget = $this->widget($this->dataSource());
        $dashboard = $this->dashboardWith($widget);
        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/publish")->assertOk();

        $this->postJson("/api/v1/cache/dashboards/{$dashboard->ulid}/warm")
            ->assertOk()
            ->assertJsonPath('data.widgets', 1)
            ->assertJsonPath('data.warmed', 1)
            ->assertJsonPath('data.failed', 0);

        $this->getJson("/api/v1/widgets/{$widget->ulid}/render?dash={$dashboard->ulid}")
            ->assertOk()
            ->assertJsonPath('meta.cache', 'hit');
    }

    public function test_a_viewer_cannot_warm_a_dashboard(): void
    {
        $this->seedSales();
        $dataSource = $this->dataSource();
        $dashboard = $this->dashboardWith($this->widget($dataSource));

        $this->actingAsOrgUser('viewer', $this->organization);

        $this->postJson("/api/v1/cache/dashboards/{$dashboard->ulid}/warm")->assertStatus(403);
    }

    public function test_warming_an_unpublished_dashboard_reports_nothing_to_do(): void
    {
        $this->seedSales();
        $dashboard = $this->dashboardWith($this->widget($this->dataSource()));

        // No published snapshot means no cells a viewer could ever read.
        $this->postJson("/api/v1/cache/dashboards/{$dashboard->ulid}/warm")
            ->assertOk()
            ->assertJsonPath('data.widgets', 0)
            ->assertJsonPath('data.warmed', 0);
    }
}
