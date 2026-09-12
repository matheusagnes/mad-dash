<?php

namespace Tests\Feature;

use App\Models\DataSource;
use App\Models\Organization;
use App\Models\QueryRun;
use App\Models\User;
use App\Models\Widget;
use App\Services\Access\RowConnectionPolicy;
use App\Services\Uploads\UploadStore;
use Carbon\CarbonImmutable;
use Laravel\Sanctum\Sanctum;
use Tests\ClientDatabaseTestCase;

/**
 * Server-side query history: `GET /api/v1/query-runs`, its detail and the
 * admin performance rollup, plus the retention sweep.
 *
 * The class exists as much for the SQL-EXPOSURE RULE as for the feature. The
 * product's hardest invariant is "the API never returns SQL"; this endpoint is
 * its single, deliberate exception, so the boundary is pinned from both sides
 * here: the list and the stats payloads are walked recursively for any
 * statement-shaped key, and the detail is asserted to serve the statement to
 * the person who ran it and to an admin — and to nobody else.
 *
 * Most rows are seeded straight into `query_runs` (the writer has its own
 * coverage in QueryRunnerTest); one run goes through the real SQL endpoint so
 * the wiring from an execution to a history row stays asserted end to end.
 */
class QueryRunHistoryTest extends ClientDatabaseTestCase
{
    private DataSource $source;

    protected function setUp(): void
    {
        parent::setUp();

        $this->seedSales();
        $this->actingAsOrgUser('owner');
        $this->source = $this->dataSource();
    }

    /** @param array<string, mixed> $attributes */
    private function seedRun(array $attributes = []): QueryRun
    {
        return QueryRun::create(array_merge([
            'organization_id' => $this->organization->id,
            'data_source_id' => $this->source->id,
            'source' => 'query',
            'user_id' => $this->user->id,
            'sql' => 'SELECT secret_column FROM salaries',
            'bindings_count' => 0,
            'status' => 'ok',
            'row_count' => 10,
            'exec_ms' => 25,
            'created_at' => CarbonImmutable::now(),
        ], $attributes));
    }

    private function member(string $role): User
    {
        $user = User::factory()->create(['current_organization_id' => $this->organization->id]);
        $this->organization->users()->attach($user->id, ['role' => $role, 'joined_at' => now()]);

        return $user;
    }

    public function test_current_row_access_masks_historical_details_and_sql_search_but_keeps_activity(): void
    {
        $editor = $this->member('editor');
        $run = $this->seedRun(['user_id' => $editor->id, 'sql' => "SELECT 'customer-secret'", 'bindings_count' => 12,
            'error' => 'Driver echoed customer-secret', 'status' => 'error', 'dashboard_id' => 123, 'dataset_id' => 456]);
        $this->organization->forceFill(['row_security_enforced' => true])->save();
        $this->source->forceFill(['row_security_enabled' => true,
            'row_security_connection_hash' => app(RowConnectionPolicy::class)->fingerprint($this->source)])->save();
        Sanctum::actingAs($editor);
        $detail = $this->getJson('/api/v1/query-runs/'.$run->id)->assertOk()
            ->assertJsonPath('data.detailsRestricted', true)->assertJsonPath('data.statement', null)
            ->assertJsonPath('data.error', null)->assertJsonPath('data.rowCount', null)->assertJsonPath('data.bindingsCount', null)
            ->assertJsonPath('data.dashboardId', null)->assertJsonPath('data.datasetId', null);
        $this->assertStringNotContainsString('customer-secret', $detail->getContent());
        $this->getJson('/api/v1/query-runs')->assertOk()->assertJsonPath('meta.total', 1)
            ->assertJsonPath('data.0.rowCount', null)->assertJsonPath('data.0.execMs', 25);
        $this->getJson('/api/v1/query-runs?search=customer-secret')->assertOk()->assertJsonPath('meta.total', 0);
        $this->getJson('/api/v1/query-runs?search='.urlencode($this->source->name))->assertOk()->assertJsonPath('meta.total', 1);
        Sanctum::actingAs($this->user);
        $this->getJson('/api/v1/query-runs/'.$run->id)->assertOk()->assertJsonPath('data.detailsRestricted', false)
            ->assertJsonPath('data.statement', "SELECT 'customer-secret'")->assertJsonPath('data.rowCount', 10);
    }

    public function test_unrestricted_review_requires_the_original_connection_and_cannot_reopen_legacy_or_purged_history(): void
    {
        $editor = $this->member('editor');
        $policy = app(RowConnectionPolicy::class);
        $run = $this->seedRun(['user_id' => $editor->id, 'sql' => "SELECT 'find-only-me'", 'source_fingerprint' => $policy->fingerprint($this->source)]);
        $legacy = $this->seedRun(['user_id' => $editor->id]);
        $this->organization->forceFill(['row_security_enforced' => true])->save();
        Sanctum::actingAs($editor);
        $this->getJson('/api/v1/query-runs/'.$run->id)->assertOk()->assertJsonPath('data.detailsRestricted', true);
        $this->source->forceFill(['row_security_connection_hash' => $policy->fingerprint($this->source)])->save();
        $this->getJson('/api/v1/query-runs/'.$run->id)->assertOk()->assertJsonPath('data.detailsRestricted', false)->assertJsonPath('data.statement', "SELECT 'find-only-me'");
        $this->getJson('/api/v1/query-runs?search=find-only-me')->assertOk()->assertJsonPath('meta.total', 1);
        $this->getJson('/api/v1/query-runs/'.$legacy->id)->assertOk()->assertJsonPath('data.detailsRestricted', true);
        $this->source->forceFill(['database' => '/changed/client.sqlite'])->save();
        $this->getJson('/api/v1/query-runs/'.$run->id)->assertOk()->assertJsonPath('data.detailsRestricted', true);
        $this->source->forceFill(['row_security_connection_hash' => $policy->fingerprint($this->source)])->save();
        $this->getJson('/api/v1/query-runs?search=find-only-me')->assertOk()->assertJsonPath('meta.total', 0);
        $this->getJson('/api/v1/query-runs/'.$run->id)->assertOk()->assertJsonPath('data.detailsRestricted', true);
        $this->source->forceDelete();
        $this->getJson('/api/v1/query-runs/'.$run->id)->assertOk()->assertJsonPath('data.detailsRestricted', true);
    }

    public function test_real_execution_binds_history_to_settings_without_exposing_the_hash(): void
    {
        $this->postJson('/api/v1/datasources/'.$this->source->ulid.'/query', ['sql' => 'SELECT 1 AS one'])->assertOk();
        $run = QueryRun::latest('id')->firstOrFail();
        $this->assertSame(app(RowConnectionPolicy::class)->fingerprint($this->source), $run->source_fingerprint);
        $detail = $this->getJson('/api/v1/query-runs/'.$run->id)->assertOk();
        $this->assertStringNotContainsString($run->source_fingerprint, $detail->getContent());
        $this->assertStringNotContainsString($run->source_fingerprint, $this->getJson('/api/v1/query-runs')->getContent());
    }

    public function test_managed_storage_and_trashed_sources_do_not_expose_history_despite_a_matching_unrestricted_review(): void
    {
        $editor = $this->member('editor');
        $this->organization->forceFill(['row_security_enforced' => true])->save();
        $this->source->forceFill(['database' => (new UploadStore($this->organization))->path()])->save();
        $hash = app(RowConnectionPolicy::class)->fingerprint($this->source);
        $this->source->forceFill(['row_security_connection_hash' => $hash])->save();
        $run = $this->seedRun(['user_id' => $editor->id, 'source_fingerprint' => $hash]);
        Sanctum::actingAs($editor);
        $this->getJson('/api/v1/query-runs/'.$run->id)->assertOk()->assertJsonPath('data.detailsRestricted', true);
        $this->getJson('/api/v1/query-runs?search=secret_column')->assertOk()->assertJsonPath('meta.total', 0);
        $this->source->delete();
        $this->getJson('/api/v1/query-runs/'.$run->id)->assertOk()->assertJsonPath('data.detailsRestricted', true);
    }

    // -------------------------------------------------------------- the rule

    /**
     * THE rule. `sql` must not appear anywhere in a list payload — and neither
     * may `statement` or `error`, the two other places the statement text
     * could plausibly hide (a driver message routinely echoes the query back).
     */
    public function test_the_list_never_carries_a_statement_for_anybody(): void
    {
        $this->seedRun();
        $this->seedRun(['status' => 'error', 'error' => 'SQLSTATE[HY000]: no such table: salaries', 'exec_ms' => null]);

        $response = $this->getJson('/api/v1/query-runs')->assertOk();

        $this->assertSame(2, $response->json('meta.total'));
        $this->assertNoStatementAnywhere($response->json());

        // The failure is still explained — with a stable, derived code, never
        // with the driver's own text.
        $failed = collect($response->json('data'))->firstWhere('status', 'error');
        $this->assertSame('query.failed', $failed['errorCode']);
        $this->assertArrayNotHasKey('error', $failed);

        // Same guarantee on the admin rollup, which embeds the slowest runs.
        $this->assertNoStatementAnywhere($this->getJson('/api/v1/query-runs/stats')->assertOk()->json());
    }

    public function test_the_detail_serves_the_statement_only_to_its_author_and_to_admins(): void
    {
        $mine = $this->seedRun(['sql' => 'SELECT 1 AS mine']);

        $editor = $this->member('editor');
        $theirs = $this->seedRun(['user_id' => $editor->id, 'sql' => 'SELECT 2 AS theirs']);

        // The author reads their own statement back.
        Sanctum::actingAs($editor);
        $this->getJson("/api/v1/query-runs/{$theirs->id}")
            ->assertOk()
            ->assertJsonPath('data.statement', 'SELECT 2 AS theirs');

        // Somebody else's run is not merely redacted — it does not exist.
        $this->getJson("/api/v1/query-runs/{$mine->id}")->assertNotFound();
        $this->getJson('/api/v1/query-runs')
            ->assertOk()
            ->assertJsonPath('meta.total', 1)
            ->assertJsonPath('data.0.id', $theirs->id);

        // An owner/admin administers the connectors, so they see everything.
        Sanctum::actingAs($this->user);
        $this->getJson("/api/v1/query-runs/{$theirs->id}")
            ->assertOk()
            ->assertJsonPath('data.statement', 'SELECT 2 AS theirs')
            ->assertJsonPath('data.user.ulid', $editor->ulid);
    }

    /**
     * The stored driver error is the DRIVER's text, not the caller's own
     * query, so it answers to `security.expose_driver_errors` like every
     * other raw-driver egress in the product. With the switch off an admin
     * still gets the derived classification — the run stays diagnosable — and
     * the statement, which is a different axis, is unaffected.
     */
    public function test_the_stored_driver_error_honours_the_expose_switch(): void
    {
        $run = $this->seedRun([
            'status' => 'error',
            'error' => "SQLSTATE[HY000] [1045] Access denied for user 'bi'@'10.4.7.19'",
        ]);

        $this->getJson("/api/v1/query-runs/{$run->id}")
            ->assertOk()
            ->assertJsonPath('data.error', "SQLSTATE[HY000] [1045] Access denied for user 'bi'@'10.4.7.19'");

        config(['mad-dash.security.expose_driver_errors' => false]);

        $response = $this->getJson("/api/v1/query-runs/{$run->id}")->assertOk();

        $this->assertNull($response->json('data.error'));
        $this->assertStringNotContainsString('bi_reader', $response->getContent());
        $this->assertStringNotContainsString('10.4.7.19', $response->getContent());
        // Still useful: the classification survives, and so does the caller's
        // own statement.
        $this->assertSame('datasource.unreachable', $response->json('data.errorCode'));
        $this->assertSame('SELECT secret_column FROM salaries', $response->json('data.statement'));
    }

    public function test_the_render_channel_still_returns_no_sql_at_all(): void
    {
        $widget = Widget::create([
            'data_source_id' => $this->source->id,
            'kind' => 'sql',
            'name' => 'Items',
            'spec' => [
                'sql' => 'SELECT product, qty FROM order_items ORDER BY id',
                'params' => [],
                'map' => ['labelCol' => 'product', 'valueCol' => 'qty'],
                'display' => ['type' => 'bar'],
            ],
        ]);

        $render = $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertOk();

        $this->assertNoStatementAnywhere($render->json());

        // The render wrote its own audit row, and reading it back through the
        // history is STILL statement-free in the list.
        $this->assertNoStatementAnywhere($this->getJson('/api/v1/query-runs')->assertOk()->json());
    }

    public function test_a_real_execution_lands_in_the_history(): void
    {
        $this->postJson("/api/v1/datasources/{$this->source->ulid}/query", [
            'sql' => 'SELECT id, product FROM order_items ORDER BY id',
        ])->assertOk();

        $response = $this->getJson('/api/v1/query-runs')->assertOk();

        $this->assertSame(1, $response->json('meta.total'));
        $this->assertSame('preview', $response->json('data.0.source'));
        $this->assertSame('ok', $response->json('data.0.status'));
        $this->assertSame($this->source->ulid, $response->json('data.0.dataSource.ulid'));
        $this->assertSame($this->user->ulid, $response->json('data.0.user.ulid'));

        // …and the detail hands the author back the statement that actually
        // executed — the preview wrapper included, which is the point of an
        // audit: it shows what the database saw, not what the editor held.
        $id = $response->json('data.0.id');
        $detail = $this->getJson("/api/v1/query-runs/{$id}")->assertOk();

        $this->assertStringContainsString(
            'SELECT id, product FROM order_items ORDER BY id',
            $detail->json('data.statement'),
        );
    }

    // --------------------------------------------------------------- filters

    public function test_filters_narrow_the_history(): void
    {
        $other = DataSource::create([
            'name' => 'Other', 'engine' => 'sqlite', 'database' => $this->clientDbPath,
        ]);

        $this->seedRun(['exec_ms' => 10]);
        $this->seedRun(['exec_ms' => 900, 'status' => 'error', 'error' => 'boom']);
        $this->seedRun(['data_source_id' => $other->id, 'exec_ms' => 50, 'source' => 'render']);

        $this->getJson('/api/v1/query-runs?status=error')
            ->assertOk()->assertJsonPath('meta.total', 1);

        $this->getJson('/api/v1/query-runs?source=render')
            ->assertOk()->assertJsonPath('meta.total', 1);

        $this->getJson("/api/v1/query-runs?dataSource={$other->ulid}")
            ->assertOk()->assertJsonPath('meta.total', 1);

        $this->getJson('/api/v1/query-runs?minMs=100')
            ->assertOk()->assertJsonPath('meta.total', 1);

        $this->getJson('/api/v1/query-runs?minMs=20&maxMs=100')
            ->assertOk()->assertJsonPath('meta.total', 1);

        // Search matches the connector name…
        $this->getJson('/api/v1/query-runs?search=Other')
            ->assertOk()->assertJsonPath('meta.total', 1);

        // …and the statement itself, evaluated server-side: the term matches
        // text the response never carries.
        $this->seedRun(['sql' => 'SELECT * FROM payroll_secrets']);
        $this->getJson('/api/v1/query-runs?search=payroll_secrets')
            ->assertOk()
            ->assertJsonPath('meta.total', 1);
        $this->assertNoStatementAnywhere(
            $this->getJson('/api/v1/query-runs?search=payroll_secrets')->json(),
        );

        // An unknown connector ulid is a 404, exactly like everywhere else.
        $this->getJson('/api/v1/query-runs?dataSource=nope')->assertNotFound();
    }

    public function test_date_range_filters_by_day(): void
    {
        $this->seedRun(['created_at' => CarbonImmutable::parse('2026-08-01 10:00:00')]);
        $this->seedRun(['created_at' => CarbonImmutable::parse('2026-08-10 10:00:00')]);

        $this->getJson('/api/v1/query-runs?from=2026-08-05')
            ->assertOk()->assertJsonPath('meta.total', 1);

        $this->getJson('/api/v1/query-runs?to=2026-08-01')
            ->assertOk()->assertJsonPath('meta.total', 1);
    }

    public function test_slowest_ordering_is_the_slow_query_view(): void
    {
        $fast = $this->seedRun(['exec_ms' => 5]);
        $slow = $this->seedRun(['exec_ms' => 5000]);
        $middle = $this->seedRun(['exec_ms' => 500]);

        $ordered = $this->getJson('/api/v1/query-runs?sort=slowest')->assertOk()->json('data.*.id');
        $this->assertSame([$slow->id, $middle->id, $fast->id], $ordered);

        $reverse = $this->getJson('/api/v1/query-runs?sort=fastest')->assertOk()->json('data.*.id');
        $this->assertSame([$fast->id, $middle->id, $slow->id], $reverse);

        // Default is recency, newest first.
        $recent = $this->getJson('/api/v1/query-runs')->assertOk()->json('data.*.id');
        $this->assertSame([$middle->id, $slow->id, $fast->id], $recent);

        $this->getJson('/api/v1/query-runs?sort=nonsense')->assertStatus(422);
    }

    public function test_pagination(): void
    {
        foreach (range(1, 5) as $index) {
            $this->seedRun(['exec_ms' => $index]);
        }

        $page = $this->getJson('/api/v1/query-runs?perPage=2')->assertOk();

        $this->assertCount(2, $page->json('data'));
        $this->assertSame(5, $page->json('meta.total'));
        $this->assertSame(2, $page->json('meta.perPage'));

        $second = $this->getJson('/api/v1/query-runs?perPage=2&page=2')->assertOk();
        $this->assertNotEquals($page->json('data.*.id'), $second->json('data.*.id'));
    }

    public function test_history_never_crosses_tenants(): void
    {
        $mine = $this->seedRun();

        $other = Organization::create(['name' => 'Other', 'slug' => 'other-'.fake()->unique()->lexify('????')]);
        $this->actingAsOrgUser('owner', $other);

        $this->getJson('/api/v1/query-runs')->assertOk()->assertJsonPath('meta.total', 0);
        $this->getJson("/api/v1/query-runs/{$mine->id}")->assertNotFound();
    }

    // ----------------------------------------------------------------- stats

    public function test_stats_are_admin_only_and_summarize_the_window(): void
    {
        $this->seedRun(['exec_ms' => 100]);
        $this->seedRun(['exec_ms' => 300]);
        $this->seedRun(['exec_ms' => null, 'status' => 'error', 'error' => 'boom']);

        $editor = $this->member('editor');
        Sanctum::actingAs($editor);
        $this->getJson('/api/v1/query-runs/stats')
            ->assertStatus(403)
            ->assertJsonPath('error.code', 'auth.forbidden');

        Sanctum::actingAs($this->user);
        $stats = $this->getJson('/api/v1/query-runs/stats?days=7')->assertOk();

        $this->assertSame(3, $stats->json('data.totals.runs'));
        $this->assertSame(1, $stats->json('data.totals.failed'));
        $this->assertSame(0.3333, $stats->json('data.totals.failureRate'));
        $this->assertSame(200, $stats->json('data.totals.avgMs'));
        $this->assertCount(7, $stats->json('data.byDay'));

        $this->assertSame($this->source->ulid, $stats->json('data.byDataSource.0.ulid'));
        $this->assertSame(3, $stats->json('data.byDataSource.0.runs'));

        // Slowest first, and never with a statement attached.
        $this->assertSame(300, $stats->json('data.slowest.0.execMs'));

        $this->getJson('/api/v1/query-runs/stats?days=9999')->assertStatus(422);
    }

    // ------------------------------------------------------------- retention

    public function test_prune_command_respects_the_retention_window(): void
    {
        $recent = $this->seedRun();
        $old = $this->seedRun(['created_at' => CarbonImmutable::now()->subDays(120)]);

        $this->artisan('mad-dash:prune-query-runs', ['--dry-run' => true])
            ->expectsOutputToContain('1 query run(s) older than')
            ->assertExitCode(0);

        $this->assertNotNull(QueryRun::find($old->id));

        $this->artisan('mad-dash:prune-query-runs')->assertExitCode(0);

        $this->assertNull(QueryRun::find($old->id));
        $this->assertNotNull(QueryRun::find($recent->id));

        $this->artisan('mad-dash:prune-query-runs', ['--days' => 0])->assertExitCode(1);
    }

    /**
     * Walks a decoded response and fails on any key that could carry the
     * executed statement, at any depth — the same shape of assertion the
     * render, embed and public tests use for `sql`.
     */
    private function assertNoStatementAnywhere(mixed $payload, string $path = 'response'): void
    {
        if (is_array($payload)) {
            foreach ($payload as $key => $value) {
                if (is_string($key)) {
                    $this->assertNotContains(
                        $key,
                        ['sql', 'statement', 'error', 'spec', 'definition'],
                        "Key `{$key}` leaked into the response at {$path}.{$key}",
                    );
                }
                $this->assertNoStatementAnywhere($value, $path.'.'.$key);
            }
        }
    }
}
