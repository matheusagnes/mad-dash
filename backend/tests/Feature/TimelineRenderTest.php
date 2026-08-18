<?php

namespace Tests\Feature;

use App\Models\Dashboard;
use App\Models\PublicLink;
use App\Models\Timeline;
use App\Models\TimelineEvent;
use App\Models\Widget;
use App\Services\Dashboards\DashboardPublisher;
use App\Services\Timelines\TimelineEventResolver;
use App\Services\Timelines\TimelineService;
use App\Support\TenantContext;
use Carbon\CarbonImmutable;
use Illuminate\Support\Facades\DB;
use Laravel\Sanctum\Sanctum;
use Tests\ClientDatabaseTestCase;

/**
 * Event markers on the wire, through the whole render pipeline and all three
 * channels (studio, embed, public link).
 *
 * The two invariants that would be easy to break and expensive to notice:
 *  - the DATA payload of a widget is byte-identical with and without events
 *    (they are commentary, never series);
 *  - annotations are resolved OUTSIDE the render result cache, so a published
 *    dashboard shows the events that exist now while its numbers stay frozen.
 */
class TimelineRenderTest extends ClientDatabaseTestCase
{
    private Dashboard $dashboard;

    private Widget $widget;

    /** A daily revenue line over the sales fixture, on a published dashboard. */
    private function setupPublished(): void
    {
        $this->seedSales();
        $dataSource = $this->dataSource();

        $this->widget = Widget::create([
            'data_source_id' => $dataSource->id,
            'kind' => 'sql',
            'name' => 'Receita por dia',
            'spec' => [
                'sql' => 'SELECT order_date AS dia, total AS receita FROM orders ORDER BY order_date',
                'params' => [],
                'map' => ['xCol' => 'dia', 'series' => [['name' => 'Receita', 'col' => 'receita']]],
                'display' => ['type' => 'line'],
            ],
        ]);

        $this->dashboard = Dashboard::create([
            'name' => 'Receita',
            'slug' => 'receita',
            'layout_json' => [['widget' => $this->widget->ulid, 'x' => 0, 'y' => 0, 'w' => 12, 'h' => 4]],
        ]);

        app(DashboardPublisher::class)->publish($this->dashboard, null, $this->user);
        $this->dashboard->refresh();
    }

    private function timelineWithEvent(string $title = 'v4.2', string $at = '2025-04-10 12:00:00'): Timeline
    {
        $timeline = Timeline::create(['name' => 'Releases', 'icon' => 'rocket', 'color' => 'var(--c-2)']);

        TimelineEvent::create([
            'timeline_id' => $timeline->id,
            'title' => $title,
            'description' => 'Checkout novo',
            'occurred_at' => CarbonImmutable::parse($at, 'UTC'),
            'all_day' => false,
        ]);

        app(TimelineService::class)->bumpEpoch();
        app(TimelineEventResolver::class)->flush();

        return $timeline;
    }

    private function embedGet(string $uri, string $token)
    {
        return $this->getJson($uri, ['Authorization' => 'Bearer '.$token]);
    }

    private function publicGet(string $uri)
    {
        $this->app['auth']->forgetGuards();
        app(TenantContext::class)->clear();

        try {
            return $this->getJson($uri);
        } finally {
            Sanctum::actingAs($this->user);
            app(TenantContext::class)->set($this->organization);
        }
    }

    // ------------------------------------------------------- block payload

    public function test_a_studio_render_carries_the_events_inside_the_block(): void
    {
        $this->setupPublished();
        $this->timelineWithEvent();

        $response = $this->getJson("/api/v1/widgets/{$this->widget->ulid}/render?dash={$this->dashboard->ulid}");

        $response->assertOk()
            ->assertJsonPath('data.block.type', 'line')
            ->assertJsonCount(1, 'data.block.events')
            ->assertJsonPath('data.block.events.0.title', 'v4.2')
            ->assertJsonPath('data.block.events.0.description', 'Checkout novo')
            ->assertJsonPath('data.block.events.0.timeline', 'Releases')
            ->assertJsonPath('data.block.events.0.icon', 'rocket')
            ->assertJsonPath('data.block.events.0.color', 'var(--c-2)')
            ->assertJsonPath('data.block.events.0.allDay', false);

        // Positioned on the bucket whose label is '2025-04-10' — the third row
        // of the fixture, in the order the query returned.
        $labels = $response->json('data.block.xLabels');
        $index = $response->json('data.block.events.0.x');
        $this->assertSame('2025-04-10', $labels[$index]);
    }

    public function test_the_data_payload_is_unchanged_by_events(): void
    {
        $this->setupPublished();

        $before = $this->getJson("/api/v1/widgets/{$this->widget->ulid}/render?dash={$this->dashboard->ulid}&refresh=1")
            ->assertOk()->json('data');

        $this->timelineWithEvent();

        $after = $this->getJson("/api/v1/widgets/{$this->widget->ulid}/render?dash={$this->dashboard->ulid}&refresh=1")
            ->assertOk()->json('data');

        $this->assertArrayHasKey('events', $after['block']);

        // Every OTHER key of the block, and the columns, are identical: events
        // are commentary, never a series and never a data point.
        unset($after['block']['events']);
        $this->assertSame($before['block'], $after['block']);
        $this->assertSame($before['columns'], $after['columns']);
    }

    public function test_events_are_not_frozen_into_the_render_cache(): void
    {
        $this->setupPublished();

        // Warm the result cache with no events at all.
        $this->getJson("/api/v1/widgets/{$this->widget->ulid}/render?dash={$this->dashboard->ulid}")
            ->assertOk()
            ->assertJsonPath('meta.cache', 'miss')
            ->assertJsonMissingPath('data.block.events');

        $this->timelineWithEvent();

        // The SAME cached numbers now come back with the new marker beside
        // them: the annotation is applied after the cache, on every read.
        $this->getJson("/api/v1/widgets/{$this->widget->ulid}/render?dash={$this->dashboard->ulid}")
            ->assertOk()
            ->assertJsonPath('meta.cache', 'hit')
            ->assertJsonCount(1, 'data.block.events');
    }

    public function test_a_widget_rendered_standalone_still_gets_organization_wide_events(): void
    {
        $this->setupPublished();
        $this->timelineWithEvent();

        $this->getJson("/api/v1/widgets/{$this->widget->ulid}/render")
            ->assertOk()
            ->assertJsonCount(1, 'data.block.events');
    }

    public function test_a_preview_is_never_annotated(): void
    {
        $this->setupPublished();
        $this->timelineWithEvent();

        $this->postJson('/api/v1/widgets/preview', [
            'dataSourceUlid' => $this->widget->dataSource->ulid,
            'kind' => 'sql',
            'spec' => $this->widget->spec,
        ])
            ->assertOk()
            ->assertJsonMissingPath('data.block.events');
    }

    // ------------------------------------------------------------- channels

    public function test_the_embed_channel_renders_the_events_that_exist_now(): void
    {
        $this->setupPublished();
        $token = $this->makeEmbedToken($this->dashboard)['token'];

        // The published snapshot froze BEFORE this event existed.
        $this->timelineWithEvent();

        $this->embedGet("/api/embed/v1/widgets/{$this->widget->ulid}/render", $token)
            ->assertOk()
            ->assertJsonCount(1, 'data.block.events')
            ->assertJsonPath('data.block.events.0.title', 'v4.2');
    }

    public function test_the_public_link_channel_renders_the_events_too(): void
    {
        $this->setupPublished();
        $this->timelineWithEvent();

        $token = $this->postJson("/api/v1/dashboards/{$this->dashboard->ulid}/public-link")
            ->assertCreated()->json('data.token');

        $this->assertSame(1, PublicLink::query()->count());

        $this->publicGet("/api/public/v1/dashboards/{$token}/widgets/{$this->widget->ulid}/render")
            ->assertOk()
            ->assertJsonCount(1, 'data.block.events')
            ->assertJsonPath('data.block.events.0.title', 'v4.2');
    }

    public function test_publishing_does_not_freeze_the_dashboard_timeline_selection(): void
    {
        $this->setupPublished();
        $timeline = $this->timelineWithEvent();

        $before = $this->getJson("/api/v1/dashboards/{$this->dashboard->ulid}/versions")
            ->assertOk()->json('data');

        // Toggling which timelines a dashboard shows is a LIVE setting: it must
        // not churn the version diff.
        $this->patchJson("/api/v1/dashboards/{$this->dashboard->ulid}", ['timelines' => [$timeline->ulid]])
            ->assertOk();

        // Publishing again is content-identical, so the publisher DEDUPES:
        // no new version, same content hash, same history.
        $this->postJson("/api/v1/dashboards/{$this->dashboard->ulid}/publish")
            ->assertOk()
            ->assertJsonPath('meta.deduped', true);

        $after = $this->getJson("/api/v1/dashboards/{$this->dashboard->ulid}/versions")
            ->assertOk()->json('data');

        $this->assertCount(count($before), $after);
        $this->assertSame($before[0]['contentHash'], $after[0]['contentHash']);

        // And the snapshot itself never carries the selection.
        $snapshot = $this->getJson("/api/v1/dashboards/{$this->dashboard->ulid}/versions/{$after[0]['version']}")
            ->assertOk()->json('data.snapshot');
        $this->assertArrayNotHasKey('timelines', $snapshot);
    }

    // ------------------------------------------------------------ zero cost

    public function test_a_render_in_an_organization_with_no_timelines_touches_no_timeline_table(): void
    {
        $this->setupPublished();

        DB::enableQueryLog();
        $this->getJson("/api/v1/widgets/{$this->widget->ulid}/render?dash={$this->dashboard->ulid}")
            ->assertOk()
            ->assertJsonMissingPath('data.block.events');
        $queries = DB::getQueryLog();
        DB::disableQueryLog();

        $touched = array_filter(
            $queries,
            fn (array $entry) => str_contains($entry['query'], 'timeline'),
        );

        $this->assertSame([], $touched, 'A render must not read the timeline tables when the organization has none.');
    }
}
