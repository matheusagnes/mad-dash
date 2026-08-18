<?php

namespace Tests\Feature;

use App\Models\Dashboard;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\Timeline;
use App\Models\TimelineEvent;
use App\Services\Timelines\TimelineAnnotator;
use App\Services\Timelines\TimelineEventResolver;
use App\Services\Timelines\TimelineService;
use Carbon\CarbonImmutable;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Tests\TestCase;

/**
 * The annotator: which events land on which bucket of which chart.
 *
 * These are the rules a marker one bucket to the left would quietly break —
 * half-open bucket ranges, an event exactly on a boundary, an event past the
 * right edge, and the organization timezone deciding which local day an
 * instant belongs to.
 */
class TimelineAnnotationTest extends TestCase
{
    use RefreshDatabase;

    private function annotator(): TimelineAnnotator
    {
        // Fresh resolver per call: the memo is per request in production.
        app(TimelineEventResolver::class)->flush();

        return app(TimelineAnnotator::class);
    }

    private function timeline(array $overrides = []): Timeline
    {
        $timeline = Timeline::create(array_merge([
            'name' => 'Releases',
            'icon' => 'rocket',
            'color' => 'var(--c-2)',
        ], $overrides));

        app(TimelineService::class)->bumpEpoch();

        return $timeline;
    }

    /** @param string $atUtc a UTC 'Y-m-d H:i:s' instant */
    private function event(Timeline $timeline, string $atUtc, array $overrides = []): TimelineEvent
    {
        $event = TimelineEvent::create(array_merge([
            'timeline_id' => $timeline->id,
            'title' => 'v4.2',
            'occurred_at' => CarbonImmutable::parse($atUtc, 'UTC'),
            'all_day' => true,
        ], $overrides));

        app(TimelineService::class)->bumpEpoch();

        return $event;
    }

    private function lineBlock(array $xLabels): array
    {
        return [
            'type' => 'line',
            'xLabels' => $xLabels,
            'series' => [['name' => 'Receita', 'color' => 'var(--c-1)', 'points' => array_fill(0, count($xLabels), 1)]],
        ];
    }

    // ------------------------------------------------------ range selection

    public function test_an_event_inside_the_range_lands_on_its_bucket(): void
    {
        $this->actingAsOrgUser();
        $timeline = $this->timeline();
        $this->event($timeline, '2026-08-14 10:00:00', ['title' => 'v4.2', 'description' => 'checkout']);

        $block = $this->annotator()->annotate(
            $this->lineBlock(['2026-08-12', '2026-08-13', '2026-08-14', '2026-08-15']),
            null,
            null,
        );

        $this->assertSame(1, count($block['events']));
        $this->assertSame(2, $block['events'][0]['x']);
        $this->assertSame('v4.2', $block['events'][0]['title']);
        $this->assertSame('checkout', $block['events'][0]['description']);
        // Icon/color fall back to the timeline's.
        $this->assertSame('rocket', $block['events'][0]['icon']);
        $this->assertSame('var(--c-2)', $block['events'][0]['color']);
        $this->assertSame('Releases', $block['events'][0]['timeline']);
    }

    public function test_an_event_exactly_on_a_bucket_boundary_belongs_to_the_bucket_it_starts(): void
    {
        $this->actingAsOrgUser();
        $timeline = $this->timeline();
        // Exactly midnight of the third label.
        $this->event($timeline, '2026-08-14 00:00:00');

        $block = $this->annotator()->annotate(
            $this->lineBlock(['2026-08-12', '2026-08-13', '2026-08-14', '2026-08-15']),
            null,
            null,
        );

        $this->assertSame(2, $block['events'][0]['x']);
    }

    public function test_an_event_one_second_before_a_boundary_stays_in_the_previous_bucket(): void
    {
        $this->actingAsOrgUser();
        $timeline = $this->timeline();
        $this->event($timeline, '2026-08-13 23:59:59');

        $block = $this->annotator()->annotate(
            $this->lineBlock(['2026-08-12', '2026-08-13', '2026-08-14', '2026-08-15']),
            null,
            null,
        );

        $this->assertSame(1, $block['events'][0]['x']);
    }

    public function test_events_outside_the_rendered_range_are_dropped_at_both_ends(): void
    {
        $this->actingAsOrgUser();
        $timeline = $this->timeline();
        $this->event($timeline, '2026-08-11 23:00:00', ['title' => 'antes']);
        // The last bucket is as wide as the step before it: [15th, 16th).
        $this->event($timeline, '2026-08-16 00:00:00', ['title' => 'depois']);

        $block = $this->annotator()->annotate(
            $this->lineBlock(['2026-08-12', '2026-08-13', '2026-08-14', '2026-08-15']),
            null,
            null,
        );

        $this->assertArrayNotHasKey('events', $block);
    }

    public function test_the_last_bucket_is_as_wide_as_the_step_before_it(): void
    {
        $this->actingAsOrgUser();
        $timeline = $this->timeline();
        $this->event($timeline, '2026-08-15 23:59:00', ['title' => 'dentro por um minuto']);

        $block = $this->annotator()->annotate(
            $this->lineBlock(['2026-08-12', '2026-08-13', '2026-08-14', '2026-08-15']),
            null,
            null,
        );

        $this->assertSame(3, $block['events'][0]['x']);
    }

    public function test_monthly_buckets_use_the_month_as_the_bucket_width(): void
    {
        $this->actingAsOrgUser();
        $timeline = $this->timeline();
        $this->event($timeline, '2026-02-17 12:00:00');

        $block = $this->annotator()->annotate(
            $this->lineBlock(['2026-01-01', '2026-02-01', '2026-03-01']),
            null,
            null,
        );

        $this->assertSame(1, $block['events'][0]['x']);
    }

    // -------------------------------------------------------------- timezone

    public function test_the_organization_timezone_decides_which_local_day_an_event_lands_on(): void
    {
        $this->actingAsOrgUser();
        $this->organization->update(['timezone' => 'America/Sao_Paulo']);
        $timeline = $this->timeline();

        // 02:00 UTC on the 14th is 23:00 on the 13th in São Paulo (UTC-3).
        $this->event($timeline, '2026-08-14 02:00:00');

        $block = $this->annotator()->annotate(
            $this->lineBlock(['2026-08-12', '2026-08-13', '2026-08-14', '2026-08-15']),
            null,
            null,
        );

        $this->assertSame(1, $block['events'][0]['x']);
        // The card shows the LOCAL reading, never the UTC one.
        $this->assertSame('2026-08-13T23:00:00', $block['events'][0]['date']);
    }

    public function test_without_an_organization_timezone_the_stored_instant_is_used_verbatim(): void
    {
        $this->actingAsOrgUser();
        $timeline = $this->timeline();
        $this->event($timeline, '2026-08-14 02:00:00');

        $block = $this->annotator()->annotate(
            $this->lineBlock(['2026-08-12', '2026-08-13', '2026-08-14', '2026-08-15']),
            null,
            null,
        );

        // No conversion anywhere — the same rule date bucketing follows.
        $this->assertSame(2, $block['events'][0]['x']);
    }

    // ----------------------------------------------------------------- axes

    public function test_a_non_temporal_axis_is_never_annotated(): void
    {
        $this->actingAsOrgUser();
        $timeline = $this->timeline();
        $this->event($timeline, '2026-08-14 10:00:00');

        $block = $this->annotator()->annotate($this->lineBlock(['BR', 'DE', 'JP']), null, null);

        $this->assertArrayNotHasKey('events', $block);
    }

    public function test_a_date_axis_that_is_not_ascending_is_never_annotated(): void
    {
        $this->actingAsOrgUser();
        $timeline = $this->timeline();
        $this->event($timeline, '2026-08-14 10:00:00');

        // A chart ordered by value happens to hold dates too.
        $block = $this->annotator()->annotate(
            $this->lineBlock(['2026-08-15', '2026-08-12', '2026-08-14']),
            null,
            null,
        );

        $this->assertArrayNotHasKey('events', $block);
    }

    public function test_bars_and_combo_read_their_categories_and_a_donut_is_never_annotated(): void
    {
        $this->actingAsOrgUser();
        $timeline = $this->timeline();
        $this->event($timeline, '2026-08-13 10:00:00');

        $bars = $this->annotator()->annotate([
            'type' => 'bars',
            'categories' => ['2026-08-12', '2026-08-13', '2026-08-14'],
            'series' => [['name' => 'a', 'color' => 'var(--c-1)', 'values' => [1, 2, 3]]],
        ], null, null);
        $this->assertSame(1, $bars['events'][0]['x']);

        $donut = $this->annotator()->annotate([
            'type' => 'donut',
            'data' => [['label' => '2026-08-12', 'value' => 1], ['label' => '2026-08-13', 'value' => 2]],
        ], null, null);
        $this->assertArrayNotHasKey('events', $donut);
    }

    public function test_a_horizontal_bar_chart_is_never_annotated(): void
    {
        $this->actingAsOrgUser();
        $timeline = $this->timeline();
        $this->event($timeline, '2026-08-13 10:00:00');

        $block = $this->annotator()->annotate([
            'type' => 'bar',
            'horizontal' => true,
            'data' => [['label' => '2026-08-12', 'value' => 1], ['label' => '2026-08-13', 'value' => 2]],
        ], null, null);

        $this->assertArrayNotHasKey('events', $block);
    }

    // --------------------------------------------------------------- scoping

    public function test_a_dashboard_scoped_timeline_only_annotates_its_own_dashboard(): void
    {
        $this->actingAsOrgUser();
        $mine = Dashboard::create(['name' => 'Meu', 'slug' => 'meu']);
        $other = Dashboard::create(['name' => 'Outro', 'slug' => 'outro']);
        $timeline = $this->timeline(['dashboard_id' => $mine->id]);
        $this->event($timeline, '2026-08-13 10:00:00');

        $labels = ['2026-08-12', '2026-08-13', '2026-08-14'];

        $this->assertArrayHasKey(
            'events',
            $this->annotator()->annotate($this->lineBlock($labels), $mine->id, null),
        );
        $this->assertArrayNotHasKey(
            'events',
            $this->annotator()->annotate($this->lineBlock($labels), $other->id, null),
        );
        // Standalone render (no dashboard) sees dashboard-scoped events never.
        $this->assertArrayNotHasKey(
            'events',
            $this->annotator()->annotate($this->lineBlock($labels), null, null),
        );
    }

    public function test_a_dataset_scoped_timeline_only_annotates_widgets_over_that_dataset(): void
    {
        $this->actingAsOrgUser();
        $source = DataSource::create([
            'name' => 'S', 'engine' => 'sqlite', 'mode' => 'direct', 'database' => ':memory:', 'read_only' => true,
        ]);
        $mine = Dataset::create(['data_source_id' => $source->id, 'name' => 'A', 'slug' => 'a', 'definition' => []]);
        $other = Dataset::create(['data_source_id' => $source->id, 'name' => 'B', 'slug' => 'b', 'definition' => []]);

        $timeline = $this->timeline(['dataset_id' => $mine->id]);
        $this->event($timeline, '2026-08-13 10:00:00');

        $labels = ['2026-08-12', '2026-08-13', '2026-08-14'];

        $this->assertArrayHasKey(
            'events',
            $this->annotator()->annotate($this->lineBlock($labels), null, $mine->id),
        );
        $this->assertArrayNotHasKey(
            'events',
            $this->annotator()->annotate($this->lineBlock($labels), null, $other->id),
        );
    }

    public function test_an_archived_timeline_stops_being_drawn(): void
    {
        $this->actingAsOrgUser();
        $timeline = $this->timeline();
        $this->event($timeline, '2026-08-13 10:00:00');

        app(TimelineService::class)->update($timeline, ['archived' => true]);

        $this->assertArrayNotHasKey(
            'events',
            $this->annotator()->annotate($this->lineBlock(['2026-08-12', '2026-08-13', '2026-08-14']), null, null),
        );
    }

    public function test_a_dashboard_selection_restricts_which_timelines_are_drawn(): void
    {
        $this->actingAsOrgUser();
        $dashboard = Dashboard::create(['name' => 'D', 'slug' => 'd']);
        $releases = $this->timeline(['name' => 'Releases']);
        $campaigns = $this->timeline(['name' => 'Campanhas']);
        $this->event($releases, '2026-08-13 10:00:00', ['title' => 'v4.2']);
        $this->event($campaigns, '2026-08-13 11:00:00', ['title' => 'BF']);

        $labels = ['2026-08-12', '2026-08-13', '2026-08-14'];

        // Default (null) shows both.
        $both = $this->annotator()->annotate($this->lineBlock($labels), $dashboard->id, null);
        $this->assertCount(2, $both['events']);

        $dashboard->update(['timelines_json' => [$releases->ulid]]);
        $one = $this->annotator()->annotate($this->lineBlock($labels), $dashboard->id, null);
        $this->assertCount(1, $one['events']);
        $this->assertSame('v4.2', $one['events'][0]['title']);

        // An EMPTY list means "no markers on this dashboard".
        $dashboard->update(['timelines_json' => []]);
        $none = $this->annotator()->annotate($this->lineBlock($labels), $dashboard->id, null);
        $this->assertArrayNotHasKey('events', $none);
    }

    // --------------------------------------------------------------- density

    public function test_the_block_payload_is_capped_and_reports_what_it_dropped(): void
    {
        $this->actingAsOrgUser();
        config()->set('mad-dash.timelines.max_events_per_block', 3);
        $timeline = $this->timeline();
        for ($i = 0; $i < 5; $i++) {
            $this->event($timeline, '2026-08-13 0'.$i.':00:00', ['title' => "e{$i}"]);
        }

        $block = $this->annotator()->annotate(
            $this->lineBlock(['2026-08-12', '2026-08-13', '2026-08-14']),
            null,
            null,
        );

        $this->assertCount(3, $block['events']);
        $this->assertSame(2, $block['eventsDropped']);
    }

    public function test_events_are_emitted_in_axis_order(): void
    {
        $this->actingAsOrgUser();
        $timeline = $this->timeline();
        $this->event($timeline, '2026-08-14 10:00:00', ['title' => 'segundo']);
        $this->event($timeline, '2026-08-12 10:00:00', ['title' => 'primeiro']);

        $block = $this->annotator()->annotate(
            $this->lineBlock(['2026-08-12', '2026-08-13', '2026-08-14']),
            null,
            null,
        );

        $this->assertSame(
            ['primeiro', 'segundo'],
            array_column($block['events'], 'title'),
        );
    }

    // ------------------------------------------------------------ zero cost

    public function test_an_organization_with_no_timelines_costs_zero_queries(): void
    {
        $this->actingAsOrgUser();

        $this->assertTrue(app(TimelineEventResolver::class)->isEmpty());

        \DB::enableQueryLog();
        $block = $this->annotator()->annotate(
            $this->lineBlock(['2026-08-12', '2026-08-13', '2026-08-14']),
            null,
            null,
        );
        $queries = \DB::getQueryLog();
        \DB::disableQueryLog();

        $this->assertArrayNotHasKey('events', $block);
        $this->assertSame([], $queries, 'The annotator must not touch the database at all when no timeline exists.');
    }

    public function test_one_batched_query_serves_every_widget_of_a_render(): void
    {
        $this->actingAsOrgUser();
        $dashboard = Dashboard::create(['name' => 'D', 'slug' => 'd']);
        $timeline = $this->timeline();
        $this->event($timeline, '2026-08-13 10:00:00');

        $annotator = $this->annotator();
        $labels = ['2026-08-12', '2026-08-13', '2026-08-14'];

        \DB::enableQueryLog();
        for ($i = 0; $i < 6; $i++) {
            $annotator->annotate($this->lineBlock($labels), $dashboard->id, null);
        }
        $queries = \DB::getQueryLog();
        \DB::disableQueryLog();

        // One event index + one dashboard selection, for SIX widgets.
        $this->assertLessThanOrEqual(2, count($queries), 'Events must be resolved once per render, never per widget.');
    }
}
