<?php

namespace Tests\Feature;

use App\Jobs\SyncDataSourceSchema;
use App\Models\DataSource;
use App\Models\DataSourceSchema;
use App\Models\Organization;
use App\Services\DatabaseManager\SchemaCache;
use App\Support\TenantContext;
use Illuminate\Support\Facades\Queue;
use Tests\ClientDatabaseTestCase;

/**
 * Scheduled schema sync: the freshness window on the cached introspection, the
 * `?refresh=1` bypass, the dispatcher command and the queued job — including
 * the tenancy discipline that keeps an org-A job away from org-B rows.
 */
class SchemaSyncTest extends ClientDatabaseTestCase
{
    protected function setUp(): void
    {
        parent::setUp();
        $this->seedSales();
    }

    // --- read path: serve fresh, re-introspect stale ----------------------

    public function test_the_first_read_introspects_and_reports_synced_at(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();

        $response = $this->getJson("/api/v1/datasources/{$dataSource->ulid}/schema")->assertOk();

        $response->assertJsonPath('meta.cached', false)
            ->assertJsonPath('meta.tablesCount', 3);

        $syncedAt = $response->json('meta.syncedAt');
        $this->assertNotNull($syncedAt);
        // The legacy spelling stays on the wire for existing clients.
        $this->assertSame($syncedAt, $response->json('meta.introspectedAt'));

        $this->assertDatabaseHas('data_source_schemas', [
            'data_source_id' => $dataSource->id,
            'tables_count' => 3,
        ]);
    }

    public function test_a_fresh_row_is_served_from_cache(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();

        $this->getJson("/api/v1/datasources/{$dataSource->ulid}/schema")->assertOk();

        // Drop a table behind the cache's back: a cached read must not see it.
        $this->clientPdo->exec('DROP TABLE order_items');

        $this->getJson("/api/v1/datasources/{$dataSource->ulid}/schema")
            ->assertOk()
            ->assertJsonPath('meta.cached', true)
            ->assertJsonPath('meta.tablesCount', 3);
    }

    public function test_a_row_older_than_the_ttl_is_re_introspected(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();

        $this->getJson("/api/v1/datasources/{$dataSource->ulid}/schema")->assertOk();
        $this->clientPdo->exec('DROP TABLE order_items');

        // Age the row past the 24h window.
        DataSourceSchema::query()
            ->where('data_source_id', $dataSource->id)
            ->update(['introspected_at' => now()->subHours(25)]);

        $this->getJson("/api/v1/datasources/{$dataSource->ulid}/schema")
            ->assertOk()
            ->assertJsonPath('meta.cached', false)
            ->assertJsonPath('meta.tablesCount', 2);
    }

    public function test_refresh_forces_a_live_read_of_a_still_fresh_row(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();

        $this->getJson("/api/v1/datasources/{$dataSource->ulid}/schema")->assertOk();
        $this->clientPdo->exec('DROP TABLE order_items');

        $this->getJson("/api/v1/datasources/{$dataSource->ulid}/schema?refresh=1")
            ->assertOk()
            ->assertJsonPath('meta.cached', false)
            ->assertJsonPath('meta.tablesCount', 2);

        // …and the refreshed result replaces the cached row.
        $this->getJson("/api/v1/datasources/{$dataSource->ulid}/schema")
            ->assertOk()
            ->assertJsonPath('meta.cached', true)
            ->assertJsonPath('meta.tablesCount', 2);
    }

    public function test_a_row_without_a_timestamp_is_treated_as_stale(): void
    {
        // Rows written before the sync feature carry no introspected_at.
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();

        DataSourceSchema::create([
            'data_source_id' => $dataSource->id,
            'schema_json' => json_encode(['tables' => []]),
            'tables_count' => 0,
            'introspected_at' => null,
        ]);

        $this->getJson("/api/v1/datasources/{$dataSource->ulid}/schema")
            ->assertOk()
            ->assertJsonPath('meta.cached', false)
            ->assertJsonPath('meta.tablesCount', 3);
    }

    // --- command: dispatcher ----------------------------------------------

    public function test_the_command_queues_one_job_per_data_source(): void
    {
        Queue::fake();

        $this->actingAsOrgUser('owner');
        $first = $this->dataSource();
        $second = $this->dataSource(['name' => 'Second']);

        $this->artisan('mad-dash:sync-schemas')
            ->expectsOutputToContain('Queued 2 schema sync(s).')
            ->assertSuccessful();

        Queue::assertPushed(SyncDataSourceSchema::class, 2);
        Queue::assertPushed(
            SyncDataSourceSchema::class,
            fn (SyncDataSourceSchema $job) => $job->dataSourceId === $first->id,
        );
        Queue::assertPushed(
            SyncDataSourceSchema::class,
            fn (SyncDataSourceSchema $job) => $job->dataSourceId === $second->id,
        );
    }

    public function test_the_command_sweeps_every_organization(): void
    {
        Queue::fake();

        // The sweep runs unscoped — each job primes its own TenantContext.
        $this->actingAsOrgUser('owner');
        $this->dataSource();

        $other = Organization::create(['name' => 'Other', 'slug' => 'other-org']);
        app(TenantContext::class)->set($other);
        $this->dataSource(['name' => 'Other DB']);
        app(TenantContext::class)->set($this->organization);

        $this->artisan('mad-dash:sync-schemas')->assertSuccessful();

        Queue::assertPushed(SyncDataSourceSchema::class, 2);
    }

    public function test_dry_run_queues_nothing(): void
    {
        Queue::fake();

        $this->actingAsOrgUser('owner');
        $this->dataSource();

        $this->artisan('mad-dash:sync-schemas', ['--dry-run' => true])
            ->expectsOutputToContain('1 data source(s) would sync.')
            ->assertSuccessful();

        Queue::assertNothingPushed();
    }

    public function test_only_targets_a_single_data_source(): void
    {
        Queue::fake();

        $this->actingAsOrgUser('owner');
        $this->dataSource();
        $target = $this->dataSource(['name' => 'Target']);

        $this->artisan('mad-dash:sync-schemas', ['--only' => $target->ulid])->assertSuccessful();

        Queue::assertPushed(SyncDataSourceSchema::class, 1);
        Queue::assertPushed(
            SyncDataSourceSchema::class,
            fn (SyncDataSourceSchema $job) => $job->dataSourceId === $target->id,
        );
    }

    // --- job: sync, status stamping, tenancy ------------------------------

    public function test_the_job_refreshes_the_cached_schema_and_marks_the_source_online(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource(['status' => 'offline']);

        (new SyncDataSourceSchema($dataSource->id))->handle(app(SchemaCache::class), app(TenantContext::class));

        $this->assertDatabaseHas('data_source_schemas', [
            'data_source_id' => $dataSource->id,
            'tables_count' => 3,
        ]);
        $dataSource->refresh();
        $this->assertSame('online', $dataSource->status);
        $this->assertNotNull($dataSource->last_checked_at);
    }

    public function test_a_failing_sync_marks_the_source_offline_without_throwing(): void
    {
        $this->actingAsOrgUser('owner');
        // A DIRECTORY, not a missing file: sqlite would happily CREATE a
        // missing file and report an empty (but successful) schema.
        $dataSource = $this->dataSource([
            'database' => sys_get_temp_dir(),
            'status' => 'online',
        ]);

        // A broken connection must degrade like the test-connection path, not
        // blow up a sweep of hundreds of sources.
        (new SyncDataSourceSchema($dataSource->id))->handle(app(SchemaCache::class), app(TenantContext::class));

        $dataSource->refresh();
        $this->assertSame('offline', $dataSource->status);
        $this->assertNotNull($dataSource->last_checked_at);
        $this->assertDatabaseMissing('data_source_schemas', ['data_source_id' => $dataSource->id]);
    }

    public function test_the_job_primes_tenancy_from_the_row_not_from_ambient_state(): void
    {
        $this->actingAsOrgUser('owner');
        $mine = $this->dataSource();

        $other = Organization::create(['name' => 'Other', 'slug' => 'other-tenancy']);

        // Simulate a worker that just ran ANOTHER tenant's job: the context is
        // primed to org B while we sync org A's source.
        app(TenantContext::class)->set($other);

        (new SyncDataSourceSchema($mine->id))->handle(app(SchemaCache::class), app(TenantContext::class));

        // The job must have re-primed to the row's own organization…
        $this->assertSame($this->organization->id, app(TenantContext::class)->organizationId());
        // …and written the schema for the right source.
        $this->assertDatabaseHas('data_source_schemas', [
            'data_source_id' => $mine->id,
            'tables_count' => 3,
        ]);
    }

    public function test_another_tenants_schema_is_never_served(): void
    {
        $this->actingAsOrgUser('owner');
        $mine = $this->dataSource();

        $other = Organization::create(['name' => 'Other', 'slug' => 'other-serve']);
        app(TenantContext::class)->set($other);
        $theirs = DataSource::create([
            'name' => 'Theirs',
            'engine' => 'sqlite',
            'mode' => 'direct',
            'database' => $this->clientDbPath,
            'read_only' => true,
        ]);
        app(TenantContext::class)->set($this->organization);

        // Cross-tenant ulid is a 404, never a 403 — existence must not leak.
        $this->getJson("/api/v1/datasources/{$theirs->ulid}/schema")->assertStatus(404);
        $this->getJson("/api/v1/datasources/{$mine->ulid}/schema")->assertOk();
    }
}
