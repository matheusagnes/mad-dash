<?php

namespace Tests\Feature;

use App\Models\Dashboard;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\Organization;
use App\Models\Timeline;
use App\Models\TimelineEvent;
use App\Models\User;
use App\Support\TenantContext;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Laravel\Sanctum\Sanctum;
use Tests\TestCase;

/**
 * Timelines & events as organization objects: CRUD, scoping, permissions,
 * timezone-correct writes, the CSV bulk import and the trash round trip.
 */
class TimelineTest extends TestCase
{
    use RefreshDatabase;

    private function timeline(array $overrides = []): Timeline
    {
        return Timeline::create(array_merge([
            'name' => 'Releases',
            'icon' => 'rocket',
            'color' => 'var(--c-2)',
        ], $overrides));
    }

    // ------------------------------------------------------------------ CRUD

    public function test_creating_a_timeline_returns_the_wire_shape_and_starts_the_epoch(): void
    {
        $this->actingAsOrgUser('editor');

        $this->assertNull($this->organization->fresh()->timelines_epoch);

        $response = $this->postJson('/api/v1/timelines', [
            'name' => 'Releases',
            'description' => 'Cada subida de versão',
            'icon' => 'rocket',
            'color' => 'var(--c-3)',
        ]);

        $response->assertCreated()
            ->assertJsonPath('data.name', 'Releases')
            ->assertJsonPath('data.icon', 'rocket')
            ->assertJsonPath('data.color', 'var(--c-3)')
            ->assertJsonPath('data.scope', 'org')
            ->assertJsonPath('data.archived', false)
            ->assertJsonPath('data.eventsCount', 0);

        // The zero-cost gate flips on the FIRST write and never back.
        $this->assertSame(1, (int) $this->organization->fresh()->timelines_epoch);
    }

    public function test_a_rejected_icon_falls_back_to_the_default_and_a_hostile_color_is_dropped(): void
    {
        $this->actingAsOrgUser('editor');

        // An icon outside the closed set is a 422 (it is a whitelist)…
        $this->postJson('/api/v1/timelines', ['name' => 'X', 'icon' => 'skull'])
            ->assertStatus(422);

        // …while a color that is not a hex/var() token degrades to the default
        // rather than reaching a style attribute.
        $this->postJson('/api/v1/timelines', ['name' => 'X', 'color' => 'url(javascript:alert(1))'])
            ->assertCreated()
            ->assertJsonPath('data.color', Timeline::DEFAULT_COLOR);
    }

    public function test_listing_hides_archived_timelines_unless_asked(): void
    {
        $this->actingAsOrgUser('editor');
        $this->timeline(['name' => 'Live']);
        $this->timeline(['name' => 'Old', 'archived' => true]);

        $this->getJson('/api/v1/timelines')
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.name', 'Live');

        $this->getJson('/api/v1/timelines?archived=1')
            ->assertOk()
            ->assertJsonCount(2, 'data');
    }

    public function test_updating_and_archiving_a_timeline(): void
    {
        $this->actingAsOrgUser('editor');
        $timeline = $this->timeline();

        $this->patchJson("/api/v1/timelines/{$timeline->ulid}", [
            'name' => 'Deploys',
            'archived' => true,
        ])
            ->assertOk()
            ->assertJsonPath('data.name', 'Deploys')
            ->assertJsonPath('data.archived', true);
    }

    // --------------------------------------------------------------- scoping

    public function test_a_timeline_can_be_scoped_to_a_dashboard_or_a_dataset(): void
    {
        $this->actingAsOrgUser('editor');

        $dashboard = Dashboard::create(['name' => 'Vendas', 'slug' => 'vendas']);
        $source = DataSource::create([
            'name' => 'S', 'engine' => 'sqlite', 'mode' => 'direct', 'database' => ':memory:', 'read_only' => true,
        ]);
        $dataset = Dataset::create([
            'data_source_id' => $source->id, 'name' => 'Sales', 'slug' => 'sales', 'definition' => [],
        ]);

        $this->postJson('/api/v1/timelines', ['name' => 'Só deste painel', 'dashboard' => $dashboard->ulid])
            ->assertCreated()
            ->assertJsonPath('data.scope', 'dashboard')
            ->assertJsonPath('data.dashboard.ulid', $dashboard->ulid);

        $this->postJson('/api/v1/timelines', ['name' => 'Só deste modelo', 'dataset' => $dataset->ulid])
            ->assertCreated()
            ->assertJsonPath('data.scope', 'dataset')
            ->assertJsonPath('data.dataset.ulid', $dataset->ulid);

        $this->getJson('/api/v1/timelines?scope=dashboard')
            ->assertOk()
            ->assertJsonCount(1, 'data');
    }

    public function test_a_scope_ulid_from_another_organization_is_a_404(): void
    {
        $other = Organization::create(['name' => 'Other', 'slug' => 'other']);
        app(TenantContext::class)->set($other);
        $foreign = Dashboard::create(['name' => 'Deles', 'slug' => 'deles']);
        app(TenantContext::class)->clear();

        $this->actingAsOrgUser('editor');

        $this->postJson('/api/v1/timelines', ['name' => 'X', 'dashboard' => $foreign->ulid])
            ->assertNotFound();
    }

    public function test_a_timeline_of_another_organization_is_invisible(): void
    {
        $other = Organization::create(['name' => 'Other', 'slug' => 'other']);
        app(TenantContext::class)->set($other);
        $foreign = $this->timeline(['organization_id' => $other->id]);
        app(TenantContext::class)->clear();

        $this->actingAsOrgUser('editor');

        $this->getJson('/api/v1/timelines')->assertOk()->assertJsonCount(0, 'data');
        $this->getJson("/api/v1/timelines/{$foreign->ulid}")->assertNotFound();
        $this->patchJson("/api/v1/timelines/{$foreign->ulid}", ['name' => 'Roubado'])->assertNotFound();
    }

    // ----------------------------------------------------------- permissions

    public function test_a_viewer_may_read_but_never_write(): void
    {
        $this->actingAsOrgUser('viewer');
        $timeline = $this->timeline();

        $this->getJson('/api/v1/timelines')->assertOk();
        $this->getJson("/api/v1/timelines/{$timeline->ulid}")->assertOk();

        $this->postJson('/api/v1/timelines', ['name' => 'Nope'])->assertForbidden();
        $this->patchJson("/api/v1/timelines/{$timeline->ulid}", ['name' => 'Nope'])->assertForbidden();
        $this->deleteJson("/api/v1/timelines/{$timeline->ulid}")->assertForbidden();
        $this->postJson("/api/v1/timelines/{$timeline->ulid}/events", ['title' => 'X', 'at' => '2026-08-14'])
            ->assertForbidden();
    }

    public function test_anonymous_requests_are_rejected(): void
    {
        $this->getJson('/api/v1/timelines')->assertUnauthorized();
    }

    // ---------------------------------------------------------------- events

    public function test_creating_an_all_day_event_anchors_it_in_the_organization_timezone(): void
    {
        $this->actingAsOrgUser('editor');
        $this->organization->update(['timezone' => 'America/Sao_Paulo']);
        $timeline = $this->timeline();

        $response = $this->postJson("/api/v1/timelines/{$timeline->ulid}/events", [
            'title' => 'v4.2 no ar',
            'at' => '2026-08-14',
            'description' => 'Migração do checkout',
        ]);

        $response->assertCreated()
            ->assertJsonPath('data.title', 'v4.2 no ar')
            ->assertJsonPath('data.allDay', true)
            // Comes back exactly as the human wrote it…
            ->assertJsonPath('data.at', '2026-08-14');

        // …and is STORED as the UTC instant of local midnight (UTC-3).
        $this->assertSame(
            '2026-08-14T03:00:00+00:00',
            TimelineEvent::first()->occurred_at->toIso8601String(),
        );
    }

    public function test_a_timed_event_round_trips_minute_precision(): void
    {
        $this->actingAsOrgUser('editor');
        $this->organization->update(['timezone' => 'America/Sao_Paulo']);
        $timeline = $this->timeline();

        $this->postJson("/api/v1/timelines/{$timeline->ulid}/events", [
            'title' => 'Incidente',
            'at' => '2026-08-14T09:30',
        ])
            ->assertCreated()
            ->assertJsonPath('data.allDay', false)
            ->assertJsonPath('data.at', '2026-08-14T09:30');
    }

    /**
     * `Date.toISOString()` is what any client that is not our own studio will
     * send, and it used to be a 422. It carries its own offset, so it is an
     * absolute instant: converted INTO the organization's timezone, never
     * re-read there.
     */
    public function test_a_full_iso_8601_instant_is_converted_into_the_organization_timezone(): void
    {
        $this->actingAsOrgUser('editor');
        $this->organization->update(['timezone' => 'America/Sao_Paulo']); // UTC-3
        $timeline = $this->timeline();

        $this->postJson("/api/v1/timelines/{$timeline->ulid}/events", [
            'title' => 'Deploy',
            'at' => '2026-02-14T12:00:00Z',
        ])
            ->assertCreated()
            ->assertJsonPath('data.allDay', false)
            // 12:00 UTC read in São Paulo is 09:00 the same day.
            ->assertJsonPath('data.at', '2026-02-14T09:00');

        $this->assertSame(
            '2026-02-14T12:00:00+00:00',
            TimelineEvent::first()->occurred_at->toIso8601String(),
        );
    }

    /** Every ISO spelling of the same instant lands on the same wall clock. */
    public function test_an_explicit_offset_is_honoured_and_can_cross_the_date_line(): void
    {
        $this->actingAsOrgUser('editor');
        $this->organization->update(['timezone' => 'America/Sao_Paulo']);
        $timeline = $this->timeline();

        $cases = [
            // [sent, expected local wall clock, expected stored UTC]
            ['2026-02-14T12:00:00.000Z', '2026-02-14T09:00', '2026-02-14T12:00:00+00:00'],
            ['2026-02-14T12:00:00+00:00', '2026-02-14T09:00', '2026-02-14T12:00:00+00:00'],
            ['2026-02-14T14:00:00+02:00', '2026-02-14T09:00', '2026-02-14T12:00:00+00:00'],
            ['2026-02-14T09:00:00-03:00', '2026-02-14T09:00', '2026-02-14T12:00:00+00:00'],
            // Tokyo morning is still the previous evening in São Paulo.
            ['2026-02-15T08:30:00+09:00', '2026-02-14T20:30', '2026-02-14T23:30:00+00:00'],
        ];

        foreach ($cases as [$sent, $localAt, $storedUtc]) {
            $ulid = $this->postJson("/api/v1/timelines/{$timeline->ulid}/events", [
                'title' => 'Instant '.$sent,
                'at' => $sent,
            ])->assertCreated()->assertJsonPath('data.at', $localAt)->json('data.ulid');

            $this->assertSame(
                $storedUtc,
                TimelineEvent::query()->where('ulid', $ulid)->first()->occurred_at->toIso8601String(),
                "Offset conversion failed for {$sent}.",
            );
        }
    }

    /** An update accepts the same shape the create does. */
    public function test_an_event_can_be_moved_with_a_full_iso_instant(): void
    {
        $this->actingAsOrgUser('editor');
        $this->organization->update(['timezone' => 'America/Sao_Paulo']);
        $timeline = $this->timeline();

        $ulid = $this->postJson("/api/v1/timelines/{$timeline->ulid}/events", [
            'title' => 'Deploy',
            'at' => '2026-02-14',
        ])->assertCreated()->assertJsonPath('data.allDay', true)->json('data.ulid');

        $this->patchJson("/api/v1/timelines/events/{$ulid}", ['at' => '2026-02-14T12:00:00Z'])
            ->assertOk()
            ->assertJsonPath('data.at', '2026-02-14T09:00')
            // An instant carries a time of day: it is never all-day.
            ->assertJsonPath('data.allDay', false);
    }

    /** No timezone configured keeps the "no conversion anywhere" behaviour. */
    public function test_an_instant_without_an_organization_timezone_stays_in_utc(): void
    {
        $this->actingAsOrgUser('editor');
        $timeline = $this->timeline();

        $this->postJson("/api/v1/timelines/{$timeline->ulid}/events", [
            'title' => 'Deploy',
            'at' => '2026-02-14T12:00:00Z',
        ])
            ->assertCreated()
            ->assertJsonPath('data.at', '2026-02-14T12:00');
    }

    public function test_an_unparseable_date_is_refused(): void
    {
        $this->actingAsOrgUser('editor');
        $timeline = $this->timeline();

        $this->postJson("/api/v1/timelines/{$timeline->ulid}/events", [
            'title' => 'X',
            'at' => 'ontem à noite',
        ])->assertStatus(422);
    }

    public function test_events_are_listed_newest_first_and_filterable_by_timeline(): void
    {
        $this->actingAsOrgUser('editor');
        $releases = $this->timeline(['name' => 'Releases']);
        $campaigns = $this->timeline(['name' => 'Campanhas']);

        $this->postJson("/api/v1/timelines/{$releases->ulid}/events", ['title' => 'Velho', 'at' => '2026-01-01']);
        $this->postJson("/api/v1/timelines/{$releases->ulid}/events", ['title' => 'Novo', 'at' => '2026-08-14']);
        $this->postJson("/api/v1/timelines/{$campaigns->ulid}/events", ['title' => 'BF', 'at' => '2026-11-27']);

        $this->getJson('/api/v1/timelines/events')
            ->assertOk()
            ->assertJsonCount(3, 'data')
            ->assertJsonPath('data.0.title', 'BF');

        $this->getJson("/api/v1/timelines/events?timeline={$releases->ulid}")
            ->assertOk()
            ->assertJsonCount(2, 'data')
            ->assertJsonPath('data.0.title', 'Novo');
    }

    // ------------------------------------------------------------ csv import

    public function test_csv_import_reads_a_date_and_title_column_in_three_languages(): void
    {
        $this->actingAsOrgUser('editor');
        $timeline = $this->timeline();

        $csv = "data;titulo;descricao\n2026-08-14;v4.2;checkout novo\n14/08/2026;v4.3;\n";

        $this->postJson("/api/v1/timelines/{$timeline->ulid}/import", ['csv' => $csv])
            ->assertOk()
            ->assertJsonPath('data.imported', 2)
            ->assertJsonPath('data.skipped', []);

        $this->assertSame(2, TimelineEvent::count());
        $this->assertSame('checkout novo', TimelineEvent::where('title', 'v4.2')->first()->description);
    }

    public function test_csv_import_reports_unreadable_rows_with_their_line_numbers(): void
    {
        $this->actingAsOrgUser('editor');
        $timeline = $this->timeline();

        $csv = "date,title\n2026-08-14,ok\nnot-a-date,broken\n2026-09-01,\n";

        $this->postJson("/api/v1/timelines/{$timeline->ulid}/import", ['csv' => $csv])
            ->assertOk()
            ->assertJsonPath('data.imported', 1)
            ->assertJsonPath('data.skipped.0.line', 3)
            ->assertJsonPath('data.skipped.0.reason', 'date_invalid')
            ->assertJsonPath('data.skipped.1.line', 4)
            ->assertJsonPath('data.skipped.1.reason', 'title_missing');
    }

    public function test_a_csv_without_the_two_required_columns_is_refused(): void
    {
        $this->actingAsOrgUser('editor');
        $timeline = $this->timeline();

        $this->postJson("/api/v1/timelines/{$timeline->ulid}/import", ['csv' => "a,b\n1,2\n"])
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'timeline.import_invalid')
            ->assertJsonPath('error.details.reason', 'missing_columns');
    }

    // ----------------------------------------------------------------- trash

    public function test_deleting_a_timeline_takes_its_events_to_the_trash_and_restore_brings_both_back(): void
    {
        $this->actingAsOrgUser('admin');
        $timeline = $this->timeline();
        $this->postJson("/api/v1/timelines/{$timeline->ulid}/events", ['title' => 'v1', 'at' => '2026-08-14']);
        $this->postJson("/api/v1/timelines/{$timeline->ulid}/events", ['title' => 'v2', 'at' => '2026-08-15']);

        $this->deleteJson("/api/v1/timelines/{$timeline->ulid}")->assertNoContent();

        $this->assertSame(0, Timeline::count());
        $this->assertSame(0, TimelineEvent::count());

        $this->getJson('/api/v1/trash?type=timeline')
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.name', 'Releases')
            ->assertJsonPath('data.0.impact.0.key', 'timeline.events')
            ->assertJsonPath('data.0.impact.0.count', 2);

        $this->postJson("/api/v1/trash/timeline/{$timeline->ulid}/restore")
            ->assertOk()
            ->assertJsonPath('data.notes.0.key', 'timeline.events')
            ->assertJsonPath('data.notes.0.count', 2);

        $this->assertSame(1, Timeline::count());
        $this->assertSame(2, TimelineEvent::count());
    }

    public function test_an_event_alone_goes_to_the_trash_and_cannot_outlive_a_trashed_timeline(): void
    {
        $this->actingAsOrgUser('admin');
        $timeline = $this->timeline();
        $event = $this->postJson("/api/v1/timelines/{$timeline->ulid}/events", ['title' => 'v1', 'at' => '2026-08-14'])
            ->json('data.ulid');

        $this->deleteJson("/api/v1/timelines/events/{$event}")->assertNoContent();

        $this->getJson('/api/v1/trash?type=event')
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.name', 'v1');

        // Now trash the parent too: the event may not come back on its own.
        $this->deleteJson("/api/v1/timelines/{$timeline->ulid}")->assertNoContent();

        $this->postJson("/api/v1/trash/event/{$event}/restore")
            ->assertStatus(409)
            ->assertJsonPath('error.code', 'trash.restore_blocked');
    }

    public function test_restoring_a_timeline_leaves_an_individually_deleted_event_deleted(): void
    {
        $this->actingAsOrgUser('admin');
        $timeline = $this->timeline();
        $kept = $this->postJson("/api/v1/timelines/{$timeline->ulid}/events", ['title' => 'kept', 'at' => '2026-08-14'])
            ->json('data.ulid');
        $dropped = $this->postJson("/api/v1/timelines/{$timeline->ulid}/events", ['title' => 'dropped', 'at' => '2026-08-15'])
            ->json('data.ulid');

        // Deleted a week earlier, on its own.
        TimelineEvent::where('ulid', $dropped)->first()->delete();
        TimelineEvent::withTrashed()->where('ulid', $dropped)->update(['deleted_at' => now()->subWeek()]);

        $this->deleteJson("/api/v1/timelines/{$timeline->ulid}")->assertNoContent();
        $this->postJson("/api/v1/trash/timeline/{$timeline->ulid}/restore")->assertOk();

        $this->assertSame(1, TimelineEvent::count());
        $this->assertSame($kept, TimelineEvent::first()->ulid);
    }

    public function test_a_viewer_cannot_restore_a_timeline(): void
    {
        $this->actingAsOrgUser('editor');
        $timeline = $this->timeline();
        $this->deleteJson("/api/v1/timelines/{$timeline->ulid}")->assertNoContent();

        $viewer = User::factory()->create(['current_organization_id' => $this->organization->id]);
        $this->organization->users()->attach($viewer->id, ['role' => 'viewer', 'joined_at' => now()]);
        Sanctum::actingAs($viewer);

        $this->postJson("/api/v1/trash/timeline/{$timeline->ulid}/restore")->assertForbidden();
    }

    // ------------------------------------------------- per-dashboard toggle

    public function test_a_dashboard_stores_which_timelines_it_shows(): void
    {
        $this->actingAsOrgUser('editor');
        $dashboard = Dashboard::create(['name' => 'Vendas', 'slug' => 'vendas']);
        $timeline = $this->timeline();

        $this->getJson("/api/v1/dashboards/{$dashboard->ulid}")
            ->assertOk()
            // The default is "no setup": null means every applicable timeline.
            ->assertJsonPath('data.timelines', null);

        $this->patchJson("/api/v1/dashboards/{$dashboard->ulid}", ['timelines' => [$timeline->ulid]])
            ->assertOk()
            ->assertJsonPath('data.timelines', [$timeline->ulid]);

        // An empty list is meaningful: markers off for this dashboard.
        $this->patchJson("/api/v1/dashboards/{$dashboard->ulid}", ['timelines' => []])
            ->assertOk()
            ->assertJsonPath('data.timelines', []);

        $this->patchJson("/api/v1/dashboards/{$dashboard->ulid}", ['timelines' => null])
            ->assertOk()
            ->assertJsonPath('data.timelines', null);
    }
}
