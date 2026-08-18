<?php

namespace Tests\Feature;

use App\Models\AccessGrant;
use App\Models\BrowseTable;
use App\Models\DataSource;
use App\Models\Organization;
use App\Models\User;
use App\Services\DatabaseManager\SchemaCache;
use App\Support\TenantContext;
use Tests\ClientDatabaseTestCase;

/**
 * "Explorar dados": the connection list and its cold state, the indexed table
 * list + org-wide search, the preview through the normal read transport, and
 * the profiling budget/skip rules.
 */
class BrowseDataTest extends ClientDatabaseTestCase
{
    protected function setUp(): void
    {
        parent::setUp();
        $this->seedSales();
    }

    /** Introspects the client database so `browse_tables` is populated. */
    private function sync(DataSource $dataSource): void
    {
        app(SchemaCache::class)->sync($dataSource);
    }

    // --- connection list --------------------------------------------------

    public function test_a_connection_with_no_index_yet_reports_cold(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();

        $this->getJson('/api/v1/browse/datasources')
            ->assertOk()
            ->assertJsonPath('data.0.ulid', $dataSource->ulid)
            ->assertJsonPath('data.0.cold', true)
            ->assertJsonPath('data.0.tablesCount', 0)
            ->assertJsonPath('meta.cold', 1);
    }

    public function test_syncing_fills_the_index_and_clears_the_cold_state(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();

        $this->postJson("/api/v1/browse/datasources/{$dataSource->ulid}/sync")
            ->assertOk()
            ->assertJsonPath('data.cold', false)
            ->assertJsonPath('data.tablesCount', 3);

        $this->assertDatabaseHas('browse_tables', [
            'data_source_id' => $dataSource->id,
            'table_name' => 'orders',
        ]);
    }

    public function test_the_index_is_refreshed_by_the_ordinary_schema_sync(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();

        $this->sync($dataSource);
        $this->assertSame(3, BrowseTable::query()->where('data_source_id', $dataSource->id)->count());

        // A dropped table must disappear from the browser on the next sync.
        $this->clientPdo->exec('DROP TABLE order_items');
        $this->sync($dataSource);

        $this->assertSame(2, BrowseTable::query()->where('data_source_id', $dataSource->id)->count());
        $this->assertDatabaseMissing('browse_tables', [
            'data_source_id' => $dataSource->id,
            'table_name' => 'order_items',
        ]);
    }

    public function test_the_index_stores_row_estimates_and_column_metadata(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();
        $this->sync($dataSource);

        $orders = BrowseTable::query()->where('table_name', 'orders')->firstOrFail();

        $this->assertSame(6, $orders->row_estimate);
        $this->assertSame(5, $orders->columns_count);
        $this->assertSame(
            ['id', 'customer_id', 'order_date', 'status', 'total'],
            array_column($orders->columns(), 'name'),
        );
    }

    // --- permissions ------------------------------------------------------

    public function test_a_restricted_connection_is_invisible_to_a_member_without_a_grant(): void
    {
        $owner = $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();
        $this->sync($dataSource);
        $dataSource->forceFill(['restricted' => true])->save();

        $member = User::factory()->create(['current_organization_id' => $this->organization->id]);
        $this->organization->users()->attach($member->id, ['role' => 'editor', 'joined_at' => now()]);

        $this->actingAs($member);

        $this->getJson('/api/v1/browse/datasources')->assertOk()->assertJsonCount(0, 'data');
        $this->getJson('/api/v1/browse/tables')->assertOk()->assertJsonCount(0, 'data');
        $this->getJson('/api/v1/browse/tables/preview?datasource='.$dataSource->ulid.'&table=orders')
            ->assertNotFound();

        // The grant makes the same rows appear, with no other change.
        AccessGrant::create([
            'organization_id' => $this->organization->id,
            'subject_type' => AccessGrant::SUBJECT_DATASOURCE,
            'subject_id' => $dataSource->id,
            'user_id' => $member->id,
            'granted_by' => $owner->id,
        ]);

        $this->getJson('/api/v1/browse/tables')->assertOk()->assertJsonCount(3, 'data');
    }

    public function test_a_trashed_connection_takes_its_tables_out_of_the_browser(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();
        $this->sync($dataSource);

        $this->getJson('/api/v1/browse/tables')->assertOk()->assertJsonPath('meta.total', 3);

        $dataSource->delete();

        $this->getJson('/api/v1/browse/tables')->assertOk()->assertJsonPath('meta.total', 0);
        $this->getJson('/api/v1/browse/tables/preview?datasource='.$dataSource->ulid.'&table=orders')
            ->assertNotFound();
    }

    public function test_another_organizations_tables_are_never_listed(): void
    {
        $this->actingAsOrgUser('owner');
        $mine = $this->dataSource();
        $this->sync($mine);

        // A second organization with its own indexed table.
        $other = Organization::create(['name' => 'Other', 'slug' => 'other-org']);
        app(TenantContext::class)->set($other);
        $theirs = DataSource::create([
            'name' => 'Theirs', 'engine' => 'sqlite', 'mode' => 'direct',
            'database' => $this->clientDbPath, 'read_only' => true,
        ]);
        $this->sync($theirs);
        app(TenantContext::class)->set($this->organization);

        $response = $this->getJson('/api/v1/browse/tables')->assertOk();

        $this->assertSame(3, $response->json('meta.total'));
        foreach ($response->json('data') as $row) {
            $this->assertSame($mine->ulid, $row['dataSource']['ulid']);
        }
    }

    // --- listing + search -------------------------------------------------

    public function test_tables_are_listed_and_paginated(): void
    {
        $this->actingAsOrgUser('owner');
        $this->sync($this->dataSource());

        $response = $this->getJson('/api/v1/browse/tables?perPage=2')->assertOk();

        $this->assertSame(3, $response->json('meta.total'));
        $this->assertSame(2, $response->json('meta.perPage'));
        $this->assertCount(2, $response->json('data'));
        // Name order on an untyped listing.
        $this->assertSame(['customers', 'order_items'], array_column($response->json('data'), 'name'));
    }

    public function test_search_matches_table_names_prefix_first(): void
    {
        $this->actingAsOrgUser('owner');
        $this->sync($this->dataSource());

        $response = $this->getJson('/api/v1/browse/tables?q=order')->assertOk();

        $names = array_column($response->json('data'), 'name');

        // `orders` is a prefix hit, `order_items` too; `customers` has no
        // `order` anywhere and must not appear.
        $this->assertContains('orders', $names);
        $this->assertContains('order_items', $names);
        $this->assertNotContains('customers', $names);
    }

    public function test_search_also_matches_column_names_and_reports_them(): void
    {
        $this->actingAsOrgUser('owner');
        $this->sync($this->dataSource());

        $response = $this->getJson('/api/v1/browse/tables?q=country')->assertOk();

        $this->assertSame(['customers'], array_column($response->json('data'), 'name'));
        $this->assertSame(['country'], $response->json('data.0.matchedColumns'));
    }

    public function test_a_search_can_be_narrowed_to_one_connection(): void
    {
        $this->actingAsOrgUser('owner');
        $first = $this->dataSource();
        $second = $this->dataSource(['name' => 'Second']);
        $this->sync($first);
        $this->sync($second);

        $this->getJson('/api/v1/browse/tables')->assertOk()->assertJsonPath('meta.total', 6);

        $this->getJson('/api/v1/browse/tables?datasource='.$second->ulid)
            ->assertOk()
            ->assertJsonPath('meta.total', 3);
    }

    // --- preview ----------------------------------------------------------

    public function test_the_preview_returns_rows_columns_and_the_row_estimate(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();
        $this->sync($dataSource);

        $response = $this->getJson(
            '/api/v1/browse/tables/preview?datasource='.$dataSource->ulid.'&table=orders'
        )->assertOk();

        $this->assertSame(
            ['id', 'customer_id', 'order_date', 'status', 'total'],
            array_column($response->json('data.columns'), 'name'),
        );
        $this->assertCount(6, $response->json('data.rows'));
        $this->assertSame(6, $response->json('meta.rowEstimate'));
        $this->assertTrue($response->json('meta.estimated'));
        $this->assertFalse($response->json('meta.truncated'));
    }

    public function test_the_preview_is_capped_and_reports_truncation(): void
    {
        config(['mad-dash.browse.preview_rows' => 2]);

        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();
        $this->sync($dataSource);

        $response = $this->getJson(
            '/api/v1/browse/tables/preview?datasource='.$dataSource->ulid.'&table=orders'
        )->assertOk();

        $this->assertCount(2, $response->json('data.rows'));
        $this->assertSame(2, $response->json('meta.limit'));
        $this->assertTrue($response->json('meta.truncated'));
    }

    public function test_the_preview_never_returns_sql(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();
        $this->sync($dataSource);

        $response = $this->getJson(
            '/api/v1/browse/tables/preview?datasource='.$dataSource->ulid.'&table=orders'
        )->assertOk();

        $this->assertStringNotContainsString('select', strtolower($response->getContent()));
    }

    public function test_an_unknown_table_is_a_404(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();
        $this->sync($dataSource);

        $this->getJson('/api/v1/browse/tables/preview?datasource='.$dataSource->ulid.'&table=ghosts')
            ->assertNotFound();
    }

    // --- profiling --------------------------------------------------------

    public function test_the_profile_reports_nulls_distincts_and_ranges(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();
        $this->sync($dataSource);

        $response = $this->getJson(
            '/api/v1/browse/tables/profile?datasource='.$dataSource->ulid.'&table=orders'
        )->assertOk();

        $this->assertSame('ok', $response->json('data.status'));
        $this->assertTrue($response->json('meta.sampled'));

        $columns = collect($response->json('data.columns'))->keyBy('name');

        // order_date is fully populated across Q1–Q3.
        $this->assertEqualsWithDelta(0.0, (float) $columns['order_date']['nullPercent'], 0.001);
        $this->assertSame('2025-01-15', $columns['order_date']['min']);
        $this->assertSame('2025-08-11', $columns['order_date']['max']);

        // status has one NULL out of six rows and three distinct values.
        $this->assertEqualsWithDelta(16.7, $columns['status']['nullPercent'], 0.1);
        $this->assertSame(3, $columns['status']['distinctCount']);

        // total is numeric: a range comes back.
        $this->assertSame(6, $columns['id']['distinctCount']);
        $this->assertEqualsWithDelta(42.0, (float) $columns['total']['min'], 0.001);
    }

    public function test_the_profile_is_cached(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();
        $this->sync($dataSource);

        $url = '/api/v1/browse/tables/profile?datasource='.$dataSource->ulid.'&table=orders';

        $this->getJson($url)->assertOk()->assertJsonPath('meta.cache', 'miss');
        $this->getJson($url)->assertOk()->assertJsonPath('meta.cache', 'hit');
        $this->getJson($url.'&refresh=1')->assertOk()->assertJsonPath('meta.cache', 'miss');
    }

    public function test_a_wide_table_is_never_profiled(): void
    {
        config(['mad-dash.browse.profile.skip_over_columns' => 3]);

        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();
        $this->sync($dataSource);

        $response = $this->getJson(
            '/api/v1/browse/tables/profile?datasource='.$dataSource->ulid.'&table=orders'
        )->assertOk();

        $this->assertSame('skipped_wide', $response->json('data.status'));
        $this->assertSame([], $response->json('data.columns'));
        $this->assertSame(3, $response->json('meta.skipOverColumns'));
    }

    public function test_the_profile_column_budget_is_enforced(): void
    {
        config(['mad-dash.browse.profile.max_columns' => 2]);

        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();
        $this->sync($dataSource);

        $response = $this->getJson(
            '/api/v1/browse/tables/profile?datasource='.$dataSource->ulid.'&table=orders'
        )->assertOk();

        $this->assertCount(2, $response->json('data.columns'));
        $this->assertSame(2, $response->json('meta.profiledColumns'));
        // Dates rank first, then numbers — the columns the heuristics need.
        $this->assertSame('order_date', $response->json('data.columns.0.name'));
    }

    public function test_a_broken_table_degrades_to_an_unavailable_profile(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();
        $this->sync($dataSource);

        // The index still lists it; the table itself is gone.
        $this->clientPdo->exec('DROP TABLE order_items');

        $response = $this->getJson(
            '/api/v1/browse/tables/profile?datasource='.$dataSource->ulid.'&table=order_items'
        )->assertOk();

        $this->assertSame('unavailable', $response->json('data.status'));
        $this->assertSame('probe_failed', $response->json('meta.reason'));
    }

    public function test_browsing_requires_authentication(): void
    {
        $this->getJson('/api/v1/browse/datasources')->assertUnauthorized();
        $this->getJson('/api/v1/browse/tables')->assertUnauthorized();
    }
}
