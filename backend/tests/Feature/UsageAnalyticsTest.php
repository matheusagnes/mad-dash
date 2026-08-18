<?php

namespace Tests\Feature;

use App\Models\Dashboard;
use App\Models\Organization;
use App\Models\PublicLink;
use App\Models\UsageEvent;
use App\Models\User;
use App\Models\Widget;
use App\Services\Dashboards\DashboardPublisher;
use App\Services\Usage\UsageRecorder;
use App\Support\TenantContext;
use Carbon\CarbonImmutable;
use Illuminate\Database\Eloquent\Builder;
use Illuminate\Support\Facades\Schema;
use Laravel\Sanctum\Sanctum;
use Tests\ClientDatabaseTestCase;

/**
 * Internal usage analytics end to end.
 *
 * Two halves, and they are tested very differently on purpose:
 *
 *  - CAPTURE is asserted through the real endpoints, because the property
 *    that matters ("a render on this channel produces a row with this
 *    channel and this user") lives in the wiring, not in the recorder. Each
 *    instrumented path gets its own assertion.
 *  - The RECORDER's own guarantees — nothing is written before the response,
 *    a broken table never reaches the caller, the flag turns it all off — are
 *    driven directly against the service, since an HTTP test terminates the
 *    request for you and would hide exactly the ordering being asserted.
 *
 * The rollup half seeds `usage_events` rows straight into the table: building
 * a hundred views through the HTTP layer would test the recorder again rather
 * than the grouping, and the dedupe window would fight the fixture.
 */
class UsageAnalyticsTest extends ClientDatabaseTestCase
{
    private Dashboard $dashboard;

    private Widget $widget;

    /** Publishes a one-widget dashboard over the sales fixture. */
    private function setupPublished(): void
    {
        $this->seedSales();
        $dataSource = $this->dataSource();

        $this->widget = Widget::create([
            'data_source_id' => $dataSource->id,
            'kind' => 'sql',
            'name' => 'Revenue by country',
            'spec' => [
                'sql' => 'SELECT c.country AS country, SUM(o.total) AS revenue '
                    .'FROM orders o JOIN customers c ON c.id = o.customer_id '
                    .'GROUP BY c.country',
                'map' => ['labelCol' => 'country', 'valueCol' => 'revenue'],
                'display' => ['type' => 'bar'],
            ],
        ]);

        $this->dashboard = Dashboard::create([
            'name' => 'Sales',
            'slug' => 'sales',
            'layout_json' => [['widget' => $this->widget->ulid, 'x' => 0, 'y' => 0, 'w' => 12, 'h' => 4]],
        ]);

        app(DashboardPublisher::class)->publish($this->dashboard, null, $this->user);
        $this->dashboard->refresh();
    }

    /** Anonymous request: no Sanctum user and no tenant context leaking in. */
    private function anonymousGet(string $uri, array $headers = [])
    {
        $this->app['auth']->forgetGuards();
        app(TenantContext::class)->clear();

        try {
            return $this->getJson($uri, $headers);
        } finally {
            Sanctum::actingAs($this->user);
            app(TenantContext::class)->set($this->organization);
        }
    }

    /** One `usage_events` row, unscoped (the channel tests run tenant-less). */
    private function events(): Builder
    {
        return UsageEvent::query()->withoutGlobalScope('organization')->orderBy('id');
    }

    // ---------------------------------------------------------------- recorder

    public function test_nothing_is_written_until_the_response_has_been_sent(): void
    {
        $this->setupPublished();

        /** @var UsageRecorder $recorder */
        $recorder = app(UsageRecorder::class);
        $recorder->record(UsageEvent::KIND_WIDGET_RENDER, $this->widget, UsageEvent::CHANNEL_STUDIO, $this->user);

        // The whole point of the buffer: record() is pure bookkeeping.
        $this->assertSame(0, $this->events()->count());

        $recorder->flush();

        $this->assertSame(1, $this->events()->count());
    }

    public function test_a_broken_events_table_never_reaches_the_caller(): void
    {
        $this->setupPublished();

        Schema::drop('usage_events');

        // The render still succeeds, and terminating the request (which the
        // test kernel does for us) swallows the write failure.
        $this->getJson("/api/v1/widgets/{$this->widget->ulid}/render")->assertOk();

        // And driving the recorder directly must not throw either.
        $recorder = app(UsageRecorder::class);
        $recorder->record(UsageEvent::KIND_WIDGET_RENDER, $this->widget, UsageEvent::CHANNEL_STUDIO, $this->user);
        $recorder->flush();

        $this->assertTrue(true, 'A failing usage write is swallowed.');
    }

    public function test_the_disabled_flag_stops_capture_entirely(): void
    {
        $this->setupPublished();
        config(['mad-dash.usage.enabled' => false]);

        $this->getJson("/api/v1/dashboards/{$this->dashboard->ulid}")->assertOk();
        $this->getJson("/api/v1/widgets/{$this->widget->ulid}/render")->assertOk();

        $this->assertSame(0, $this->events()->count());

        // The summary keeps answering — it simply has nothing to report.
        $this->getJson('/api/v1/usage/summary')
            ->assertOk()
            ->assertJsonPath('data.totals.dashboardViews', 0);
    }

    public function test_render_sampling_can_drop_everything(): void
    {
        $this->setupPublished();
        config(['mad-dash.usage.sample_renders' => 0.0]);

        $this->getJson("/api/v1/widgets/{$this->widget->ulid}/render")->assertOk();
        $this->getJson("/api/v1/dashboards/{$this->dashboard->ulid}")->assertOk();

        // Renders are sampled out; VIEWS are never sampled.
        $this->assertSame(0, $this->events()->where('kind', UsageEvent::KIND_WIDGET_RENDER)->count());
        $this->assertSame(1, $this->events()->where('kind', UsageEvent::KIND_DASHBOARD_VIEW)->count());
    }

    // ------------------------------------------------------------------ dedupe

    public function test_repeated_views_inside_the_window_count_once_but_renders_do_not(): void
    {
        $this->setupPublished();

        $this->getJson("/api/v1/dashboards/{$this->dashboard->ulid}")->assertOk();
        $this->getJson("/api/v1/dashboards/{$this->dashboard->ulid}")->assertOk();
        $this->getJson("/api/v1/dashboards/{$this->dashboard->ulid}")->assertOk();

        $this->assertSame(1, $this->events()->where('kind', UsageEvent::KIND_DASHBOARD_VIEW)->count());

        // Renders measure work actually done, so every one of them counts.
        $this->getJson("/api/v1/widgets/{$this->widget->ulid}/render")->assertOk();
        $this->getJson("/api/v1/widgets/{$this->widget->ulid}/render")->assertOk();

        $this->assertSame(2, $this->events()->where('kind', UsageEvent::KIND_WIDGET_RENDER)->count());
    }

    public function test_the_dedupe_window_is_per_viewer_not_per_dashboard(): void
    {
        $this->setupPublished();

        $this->getJson("/api/v1/dashboards/{$this->dashboard->ulid}")->assertOk();

        // A second member of the same organization opening the same dashboard
        // is a second view — suppressing it would make the number useless.
        $other = User::factory()->create(['current_organization_id' => $this->organization->id]);
        $this->organization->users()->attach($other->id, ['role' => 'viewer', 'joined_at' => now()]);
        Sanctum::actingAs($other);

        $this->getJson("/api/v1/dashboards/{$this->dashboard->ulid}")->assertOk();

        $this->assertSame(2, $this->events()->where('kind', UsageEvent::KIND_DASHBOARD_VIEW)->count());
    }

    public function test_a_zero_window_disables_the_dedupe(): void
    {
        $this->setupPublished();
        config(['mad-dash.usage.view_dedupe_seconds' => 0]);

        $this->getJson("/api/v1/dashboards/{$this->dashboard->ulid}")->assertOk();
        $this->getJson("/api/v1/dashboards/{$this->dashboard->ulid}")->assertOk();

        $this->assertSame(2, $this->events()->where('kind', UsageEvent::KIND_DASHBOARD_VIEW)->count());
    }

    // ----------------------------------------------------------------- channels

    public function test_studio_reads_are_captured_with_the_acting_user(): void
    {
        $this->setupPublished();

        $this->getJson("/api/v1/dashboards/{$this->dashboard->ulid}")->assertOk();
        $this->getJson("/api/v1/widgets/{$this->widget->ulid}/render?dash={$this->dashboard->ulid}")->assertOk();

        $view = $this->events()->where('kind', UsageEvent::KIND_DASHBOARD_VIEW)->firstOrFail();
        $this->assertSame(UsageEvent::CHANNEL_STUDIO, $view->channel);
        $this->assertSame(UsageEvent::SUBJECT_DASHBOARD, $view->subject_type);
        $this->assertSame($this->dashboard->id, $view->subject_id);
        $this->assertSame($this->user->id, $view->user_id);
        $this->assertSame($this->organization->id, $view->organization_id);

        $render = $this->events()->where('kind', UsageEvent::KIND_WIDGET_RENDER)->firstOrFail();
        $this->assertSame(UsageEvent::CHANNEL_STUDIO, $render->channel);
        $this->assertSame(UsageEvent::SUBJECT_WIDGET, $render->subject_type);
        $this->assertSame($this->widget->id, $render->subject_id);
        $this->assertSame($this->user->id, $render->user_id);
        // The dashboard a render belonged to rides along as a breadcrumb.
        $this->assertSame($this->dashboard->ulid, $render->meta['dashboardId'] ?? null);
    }

    public function test_embed_reads_are_captured_anonymously_with_the_token_jti(): void
    {
        $this->setupPublished();

        $issued = $this->makeEmbedToken($this->dashboard);
        $headers = ['Authorization' => 'Bearer '.$issued['token']];

        $this->anonymousGet("/api/embed/v1/dashboards/{$this->dashboard->ulid}", $headers)->assertOk();
        $this->anonymousGet("/api/embed/v1/widgets/{$this->widget->ulid}/render", $headers)->assertOk();

        $rows = $this->events()->where('channel', UsageEvent::CHANNEL_EMBED)->get();
        $this->assertCount(2, $rows);

        foreach ($rows as $row) {
            // No studio account exists on this channel.
            $this->assertNull($row->user_id);
            $this->assertSame($this->organization->id, $row->organization_id);
            $this->assertSame($issued['jti'], $row->meta['jti'] ?? null);
        }

        $this->assertSame(
            [UsageEvent::KIND_DASHBOARD_VIEW, UsageEvent::KIND_WIDGET_RENDER],
            $rows->pluck('kind')->all(),
        );
    }

    public function test_public_link_reads_are_captured_anonymously_with_the_link_id(): void
    {
        $this->setupPublished();

        $token = $this->postJson("/api/v1/dashboards/{$this->dashboard->ulid}/public-link")
            ->assertCreated()->json('data.token');
        $link = PublicLink::query()->firstOrFail();

        $this->anonymousGet("/api/public/v1/dashboards/{$token}")->assertOk();
        $this->anonymousGet("/api/public/v1/dashboards/{$token}/widgets/{$this->widget->ulid}/render")->assertOk();

        $rows = $this->events()->where('channel', UsageEvent::CHANNEL_PUBLIC)->get();
        $this->assertCount(2, $rows);

        foreach ($rows as $row) {
            $this->assertNull($row->user_id);
            $this->assertSame($this->organization->id, $row->organization_id);
            // The link ROW ID, never the token — the token is the credential.
            $this->assertSame($link->id, $row->meta['linkId'] ?? null);
        }
    }

    // ------------------------------------------------------------------ rollup

    /** Seeds one event directly, bypassing capture (and therefore dedupe). */
    private function seedEvent(array $attributes = []): UsageEvent
    {
        return UsageEvent::query()->create(array_merge([
            'organization_id' => $this->organization->id,
            'user_id' => $this->user->id,
            'channel' => UsageEvent::CHANNEL_STUDIO,
            'kind' => UsageEvent::KIND_DASHBOARD_VIEW,
            'subject_type' => UsageEvent::SUBJECT_DASHBOARD,
            'subject_id' => $this->dashboard->id,
            'occurred_at' => now(),
        ], $attributes));
    }

    public function test_summary_groups_by_day_and_zero_fills_the_window(): void
    {
        $this->setupPublished();

        $today = CarbonImmutable::now()->startOfDay();
        $this->seedEvent(['occurred_at' => $today->addHours(9)]);
        $this->seedEvent(['occurred_at' => $today->addHours(11)]);
        $this->seedEvent(['occurred_at' => $today->subDays(2)->addHours(10)]);
        $this->seedEvent([
            'occurred_at' => $today->subDays(2)->addHours(10),
            'kind' => UsageEvent::KIND_WIDGET_RENDER,
            'subject_type' => UsageEvent::SUBJECT_WIDGET,
            'subject_id' => $this->widget->id,
        ]);
        // Outside a 7-day window — present in the table, absent from the report.
        $this->seedEvent(['occurred_at' => $today->subDays(30)]);

        $response = $this->getJson('/api/v1/usage/summary?days=7')->assertOk();

        $this->assertSame(3, $response->json('data.totals.dashboardViews'));
        $this->assertSame(1, $response->json('data.totals.widgetRenders'));

        $byDay = collect($response->json('data.byDay'));
        // Exactly one column per day, oldest first, gaps filled with zeros.
        $this->assertCount(7, $byDay);
        $this->assertSame($today->subDays(6)->toDateString(), $byDay->first()['date']);
        $this->assertSame($today->toDateString(), $byDay->last()['date']);
        $this->assertSame(2, $byDay->last()['views']);

        $twoDaysAgo = $byDay->firstWhere('date', $today->subDays(2)->toDateString());
        $this->assertSame(1, $twoDaysAgo['views']);
        $this->assertSame(1, $twoDaysAgo['renders']);

        $this->assertSame(0, $byDay->firstWhere('date', $today->subDay()->toDateString())['views']);
    }

    public function test_summary_counts_distinct_active_users_and_ignores_anonymous_channels(): void
    {
        $this->setupPublished();

        $second = User::factory()->create(['current_organization_id' => $this->organization->id]);
        $this->organization->users()->attach($second->id, ['role' => 'viewer', 'joined_at' => now()]);

        $this->seedEvent();
        $this->seedEvent();                              // same user again
        $this->seedEvent(['user_id' => $second->id]);
        $this->seedEvent(['user_id' => null, 'channel' => UsageEvent::CHANNEL_PUBLIC]);

        $this->getJson('/api/v1/usage/summary?days=30')
            ->assertOk()
            ->assertJsonPath('data.totals.activeUsers', 2)
            ->assertJsonPath('data.totals.dashboardViews', 4);
    }

    public function test_summary_top_lists_are_ordered_capped_and_name_deleted_dashboards(): void
    {
        $this->setupPublished();

        $quiet = Dashboard::create(['name' => 'Quiet', 'slug' => 'quiet']);
        $gone = Dashboard::create(['name' => 'Retired', 'slug' => 'retired']);

        foreach (range(1, 5) as $ignored) {
            $this->seedEvent();
        }
        foreach (range(1, 3) as $ignored) {
            $this->seedEvent(['subject_id' => $gone->id]);
        }
        $this->seedEvent(['subject_id' => $quiet->id]);

        $gone->delete();

        $top = $this->getJson('/api/v1/usage/summary')->assertOk()->json('data.topDashboards');

        $this->assertCount(3, $top);
        $this->assertSame([5, 3, 1], array_column($top, 'views'));
        $this->assertSame($this->dashboard->ulid, $top[0]['ulid']);
        $this->assertFalse($top[0]['deleted']);

        // A soft-deleted dashboard keeps its history AND its name; the UI
        // appends the localized "(excluído)" marker off this flag.
        $this->assertSame('Retired', $top[1]['name']);
        $this->assertTrue($top[1]['deleted']);
        $this->assertNotNull($top[0]['lastViewedAt']);
    }

    public function test_summary_top_users_rank_viewers_and_skip_anonymous_reads(): void
    {
        $this->setupPublished();

        $second = User::factory()->create(['current_organization_id' => $this->organization->id]);
        $this->organization->users()->attach($second->id, ['role' => 'viewer', 'joined_at' => now()]);

        $this->seedEvent(['user_id' => $second->id]);
        $this->seedEvent(['user_id' => $second->id]);
        $this->seedEvent();
        $this->seedEvent(['user_id' => null, 'channel' => UsageEvent::CHANNEL_EMBED]);

        $top = $this->getJson('/api/v1/usage/summary')->assertOk()->json('data.topUsers');

        $this->assertCount(2, $top);
        $this->assertSame($second->ulid, $top[0]['ulid']);
        $this->assertSame(2, $top[0]['views']);
        $this->assertSame($this->user->ulid, $top[1]['ulid']);
    }

    public function test_summary_channel_breakdown_always_reports_all_three(): void
    {
        $this->setupPublished();

        $this->seedEvent();
        $this->seedEvent(['channel' => UsageEvent::CHANNEL_EMBED, 'user_id' => null]);
        $this->seedEvent([
            'channel' => UsageEvent::CHANNEL_EMBED,
            'user_id' => null,
            'kind' => UsageEvent::KIND_WIDGET_RENDER,
            'subject_type' => UsageEvent::SUBJECT_WIDGET,
            'subject_id' => $this->widget->id,
        ]);

        $this->getJson('/api/v1/usage/summary')
            ->assertOk()
            // Views AND renders — the question is "how much traffic is
            // embedded", not "how many pages were opened".
            ->assertJsonPath('data.channels.studio', 1)
            ->assertJsonPath('data.channels.embed', 2)
            ->assertJsonPath('data.channels.public', 0);
    }

    public function test_summary_never_crosses_tenants(): void
    {
        $this->setupPublished();
        $this->seedEvent();

        $other = Organization::create(['name' => 'Other', 'slug' => 'other-usage']);
        UsageEvent::query()->create([
            'organization_id' => $other->id,
            'user_id' => null,
            'channel' => UsageEvent::CHANNEL_STUDIO,
            'kind' => UsageEvent::KIND_DASHBOARD_VIEW,
            'subject_type' => UsageEvent::SUBJECT_DASHBOARD,
            'subject_id' => 999,
            'occurred_at' => now(),
        ]);

        $this->getJson('/api/v1/usage/summary')
            ->assertOk()
            ->assertJsonPath('data.totals.dashboardViews', 1);
    }

    public function test_summary_rejects_an_out_of_range_window(): void
    {
        $this->actingAsOrgUser();

        $this->getJson('/api/v1/usage/summary?days=0')
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'validation.failed');

        $this->getJson('/api/v1/usage/summary?days=4000')->assertStatus(422);
    }

    public function test_summary_is_admin_only(): void
    {
        $this->actingAsOrgUser('editor');

        $this->getJson('/api/v1/usage/summary')
            ->assertStatus(403)
            ->assertJsonPath('error.code', 'auth.forbidden')
            ->assertJsonPath('error.details.requiredRole', 'admin');

        $this->actingAsOrgUser('viewer');
        $this->getJson('/api/v1/usage/summary')->assertStatus(403);

        $this->actingAsOrgUser('admin');
        $this->getJson('/api/v1/usage/summary')->assertOk();
    }

    // --------------------------------------------------------------- retention

    public function test_prune_deletes_expired_rows_in_chunks_and_keeps_the_rest(): void
    {
        $this->setupPublished();

        foreach (range(1, 7) as $day) {
            $this->seedEvent(['occurred_at' => now()->subDays(90 + $day)]);
        }
        $this->seedEvent(['occurred_at' => now()->subDays(10)]);

        // A chunk far smaller than the backlog forces several passes; the
        // sweep must still finish, and must not touch anything in-window.
        config(['mad-dash.usage.prune_chunk' => 2]);

        $this->artisan('mad-dash:prune-usage')
            ->expectsOutputToContain('Pruned 7 usage event(s)')
            ->assertExitCode(0);

        $this->assertSame(1, $this->events()->count());
    }

    public function test_prune_dry_run_and_override_leave_the_table_alone(): void
    {
        $this->setupPublished();

        $this->seedEvent(['occurred_at' => now()->subDays(100)]);
        $this->seedEvent(['occurred_at' => now()->subDays(5)]);

        $this->artisan('mad-dash:prune-usage --dry-run')->assertExitCode(0);
        $this->assertSame(2, $this->events()->count());

        // `--days` overrides the configured window: three days keeps only the
        // rows younger than that.
        $this->artisan('mad-dash:prune-usage --days=3')->assertExitCode(0);
        $this->assertSame(0, $this->events()->count());
    }

    public function test_prune_refuses_a_nonsense_window(): void
    {
        $this->actingAsOrgUser();

        $this->artisan('mad-dash:prune-usage --days=0')->assertExitCode(1);
    }
}
