<?php

namespace Tests\Feature;

use App\Models\AccessGrant;
use App\Models\ColumnMetadata;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\Organization;
use App\Models\QueryRun;
use App\Models\TableMetadata;
use App\Models\User;
use App\Models\Widget;
use App\Services\DatabaseManager\SchemaCache;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\Schema;
use Tests\ClientDatabaseTestCase;

/**
 * Table metadata admin: CRUD + permissions, orphan marking across a sync,
 * application in browse/preview/model seeding, the batched FK remap (with a
 * query-count assertion), the raw-value fallback, and the guarantee the whole
 * feature rests on — a saved widget answers identically before and after any
 * metadata change.
 */
class TableMetadataTest extends ClientDatabaseTestCase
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

    private function endpoint(DataSource $dataSource, string $suffix = ''): string
    {
        return "/api/v1/metadata/datasources/{$dataSource->ulid}".$suffix;
    }

    /** An editor in the acting organization (never an admin). */
    private function editor(): User
    {
        $member = User::factory()->create(['current_organization_id' => $this->organization->id]);
        $this->organization->users()->attach($member->id, ['role' => 'editor', 'joined_at' => now()]);

        return $member;
    }

    // --- schema repair -----------------------------------------------------

    /**
     * `create_table_metadata_tables` was edited IN PLACE after it had already
     * run somewhere: the column it creates was renamed `hidden` → `is_hidden`.
     * Editing a migration that has run repairs nothing — the database it
     * already touched still carries the old column, the models read the new
     * one, and every metadata write 500s with "no such column". The forward
     * migration is the only thing that can reach that database.
     */
    public function test_the_forward_migration_renames_hidden_on_an_older_install(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();
        $this->sync($dataSource);

        // A row written by the current code…
        $this->putJson($this->endpoint($dataSource), [
            'table' => 'orders',
            'attributes' => ['displayName' => 'Pedidos', 'hidden' => true],
            'columns' => [['column' => 'status', 'hidden' => true]],
        ])->assertOk();

        // …then the database is put back into the shape the older install has.
        foreach (['table_metadata', 'column_metadata'] as $table) {
            Schema::table($table, fn (Blueprint $t) => $t->renameColumn('is_hidden', 'hidden'));
            $this->assertTrue(Schema::hasColumn($table, 'hidden'));
            $this->assertFalse(Schema::hasColumn($table, 'is_hidden'));
        }

        $this->runRenameMigration();

        foreach (['table_metadata', 'column_metadata'] as $table) {
            $this->assertTrue(Schema::hasColumn($table, 'is_hidden'));
            $this->assertFalse(Schema::hasColumn($table, 'hidden'));
        }

        // The value a human typed survived the repair…
        $this->assertTrue((bool) TableMetadata::query()->where('table_name', 'orders')->value('is_hidden'));
        $this->assertTrue((bool) ColumnMetadata::query()->where('column_name', 'status')->value('is_hidden'));

        // …and the endpoint that used to 500 works again.
        $this->putJson($this->endpoint($dataSource), [
            'table' => 'orders',
            'attributes' => ['hidden' => false],
        ])->assertOk()->assertJsonPath('data.table.hidden', false);
    }

    /** Safe to re-run, and a no-op on a database that never had `hidden`. */
    public function test_the_forward_migration_is_idempotent_on_a_current_database(): void
    {
        $this->actingAsOrgUser('owner');

        foreach (range(1, 2) as $ignored) {
            $this->runRenameMigration();

            foreach (['table_metadata', 'column_metadata'] as $table) {
                $this->assertTrue(Schema::hasColumn($table, 'is_hidden'));
                $this->assertFalse(Schema::hasColumn($table, 'hidden'));
            }
        }
    }

    private function runRenameMigration(): void
    {
        $migration = require database_path(
            'migrations/2026_08_20_100001_rename_hidden_to_is_hidden_on_metadata_tables.php',
        );

        $migration->up();
    }

    // --- CRUD -------------------------------------------------------------

    public function test_an_admin_names_hides_and_types_columns_in_one_request(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();
        $this->sync($dataSource);

        $this->putJson($this->endpoint($dataSource), [
            'table' => 'orders',
            'attributes' => ['displayName' => 'Pedidos', 'description' => 'Vendas', 'labelColumn' => 'status'],
            'columns' => [
                ['column' => 'total', 'displayName' => 'Valor total', 'semanticType' => 'currency', 'formatOptions' => ['currency' => 'BRL', 'decimals' => 2]],
                ['column' => 'status', 'displayName' => 'Situação'],
                ['column' => 'id', 'hidden' => true],
            ],
        ])->assertOk()
            ->assertJsonPath('data.table.displayName', 'Pedidos')
            ->assertJsonPath('data.columns.0.semanticType', 'currency')
            ->assertJsonPath('data.columns.0.formatOptions.currency', 'BRL');

        $this->assertDatabaseHas('table_metadata', [
            'data_source_id' => $dataSource->id,
            'table_name' => 'orders',
            'display_name' => 'Pedidos',
            'label_column' => 'status',
        ]);

        $this->assertDatabaseHas('column_metadata', [
            'data_source_id' => $dataSource->id,
            'table_name' => 'orders',
            'column_name' => 'id',
            'is_hidden' => true,
        ]);

        // The whole connection loads in ONE request, keyed by physical name.
        $this->getJson($this->endpoint($dataSource))
            ->assertOk()
            ->assertJsonPath('data.tables.orders.displayName', 'Pedidos')
            ->assertJsonPath('data.columns.orders.total.semanticType', 'currency')
            ->assertJsonPath('data.columns.orders.id.hidden', true);
    }

    public function test_the_editor_payloads_merge_physical_columns_with_their_overrides(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();
        $this->sync($dataSource);

        $this->putJson($this->endpoint($dataSource), [
            'table' => 'orders',
            'attributes' => ['hidden' => true],
            'columns' => [['column' => 'total', 'displayName' => 'Valor']],
        ])->assertOk();

        $this->getJson($this->endpoint($dataSource, '/tables?hidden=hidden'))
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.name', 'orders')
            ->assertJsonPath('data.0.hidden', true)
            ->assertJsonPath('data.0.customizedColumns', 1);

        $this->getJson($this->endpoint($dataSource, '/tables?hidden=visible'))
            ->assertOk()
            ->assertJsonMissing(['name' => 'orders']);

        $columns = $this->getJson($this->endpoint($dataSource, '/columns?table=orders'))->assertOk();

        $columns->assertJsonPath('data.table.hidden', true);
        $payload = collect($columns->json('data.columns'))->keyBy('name');
        $this->assertSame('Valor', $payload['total']['displayName']);
        $this->assertSame('number', $payload['total']['type']);
        $this->assertSame(['currency', 'percent', 'quantity'], $payload['total']['semanticTypeOptions']);
        $this->assertSame(['country', 'url', 'email', 'identifier'], $payload['status']['semanticTypeOptions']);
        $this->assertNull($payload['status']['displayName']);
    }

    public function test_clearing_every_attribute_removes_the_row_instead_of_storing_nulls(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();
        $this->sync($dataSource);

        $this->putJson($this->endpoint($dataSource), [
            'table' => 'orders',
            'columns' => [['column' => 'total', 'displayName' => 'Valor']],
        ])->assertOk();

        $this->assertSame(1, ColumnMetadata::query()->count());

        $this->putJson($this->endpoint($dataSource), [
            'table' => 'orders',
            'columns' => [['column' => 'total', 'displayName' => '']],
        ])->assertOk();

        $this->assertSame(0, ColumnMetadata::query()->count());
    }

    public function test_restaurar_padrao_deletes_one_field_or_the_whole_table(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();
        $this->sync($dataSource);

        $this->putJson($this->endpoint($dataSource), [
            'table' => 'orders',
            'attributes' => ['displayName' => 'Pedidos'],
            'columns' => [
                ['column' => 'total', 'displayName' => 'Valor'],
                ['column' => 'status', 'displayName' => 'Situação'],
            ],
        ])->assertOk();

        $this->deleteJson($this->endpoint($dataSource).'?table=orders&column=total')->assertNoContent();
        $this->assertSame(1, ColumnMetadata::query()->count());

        $this->deleteJson($this->endpoint($dataSource).'?table=orders')->assertNoContent();
        $this->assertSame(0, ColumnMetadata::query()->count());
        $this->assertSame(0, TableMetadata::query()->count());
    }

    // --- validation -------------------------------------------------------

    public function test_a_semantic_type_must_pair_with_the_column_storage_type(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();
        $this->sync($dataSource);

        $this->putJson($this->endpoint($dataSource), [
            'table' => 'orders',
            'columns' => [['column' => 'status', 'semanticType' => 'currency']],
        ])->assertStatus(422)
            ->assertJsonPath('error.code', 'validation.failed')
            ->assertJsonPath('error.details.reason', 'semantic_type_mismatch');

        $this->putJson($this->endpoint($dataSource), [
            'table' => 'orders',
            'columns' => [['column' => 'total', 'semanticType' => 'email']],
        ])->assertStatus(422)
            ->assertJsonPath('error.details.reason', 'semantic_type_mismatch');

        // The vocabulary itself is the dataset one — nothing outside it lands.
        $this->putJson($this->endpoint($dataSource), [
            'table' => 'orders',
            'columns' => [['column' => 'total', 'semanticType' => 'money']],
        ])->assertStatus(422)
            ->assertJsonPath('error.details.reason', 'invalid_semantic_type');
    }

    public function test_format_options_follow_the_same_rules_as_a_dataset_field(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();
        $this->sync($dataSource);

        $this->putJson($this->endpoint($dataSource), [
            'table' => 'orders',
            'columns' => [['column' => 'total', 'semanticType' => 'percent', 'formatOptions' => ['currency' => 'BRL']]],
        ])->assertStatus(422)
            ->assertJsonPath('error.details.reason', 'invalid_format_options');

        $this->putJson($this->endpoint($dataSource), [
            'table' => 'orders',
            'columns' => [['column' => 'total', 'semanticType' => 'currency', 'formatOptions' => ['decimals' => 99]]],
        ])->assertStatus(422)
            ->assertJsonPath('error.details.reason', 'invalid_format_options');

        // Dropping the intent drops its options with it.
        $this->putJson($this->endpoint($dataSource), [
            'table' => 'orders',
            'columns' => [['column' => 'total', 'semanticType' => 'currency', 'formatOptions' => ['currency' => 'USD']]],
        ])->assertOk();

        $this->putJson($this->endpoint($dataSource), [
            'table' => 'orders',
            'columns' => [['column' => 'total', 'semanticType' => null]],
        ])->assertOk();

        $this->assertSame(0, ColumnMetadata::query()->count());
    }

    public function test_an_unknown_table_or_column_is_refused(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();
        $this->sync($dataSource);

        $this->putJson($this->endpoint($dataSource), ['table' => 'ghosts', 'columns' => []])
            ->assertStatus(422)
            ->assertJsonPath('error.details.reason', 'unknown_table');

        $this->putJson($this->endpoint($dataSource), [
            'table' => 'orders',
            'columns' => [['column' => 'ghost_column', 'displayName' => 'x']],
        ])->assertStatus(422)
            ->assertJsonPath('error.details.reason', 'unknown_column');

        $this->putJson($this->endpoint($dataSource), [
            'table' => 'orders',
            'columns' => [['column' => 'customer_id', 'fk' => ['table' => 'customers', 'keyColumn' => 'nope']]],
        ])->assertStatus(422)
            ->assertJsonPath('error.details.reason', 'unknown_column');
    }

    // --- permissions ------------------------------------------------------

    public function test_a_non_admin_may_read_the_map_but_never_write_it(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();
        $this->sync($dataSource);

        $this->putJson($this->endpoint($dataSource), [
            'table' => 'orders',
            'attributes' => ['displayName' => 'Pedidos'],
        ])->assertOk();

        $this->actingAs($this->editor());

        // The map is what every screen renders names from — readable.
        $this->getJson($this->endpoint($dataSource))
            ->assertOk()
            ->assertJsonPath('data.tables.orders.displayName', 'Pedidos');

        // Everything administrative is not.
        $this->getJson($this->endpoint($dataSource, '/tables'))->assertForbidden();
        $this->getJson($this->endpoint($dataSource, '/columns?table=orders'))->assertForbidden();
        $this->getJson($this->endpoint($dataSource, '/orphans'))->assertForbidden();
        $this->putJson($this->endpoint($dataSource), ['table' => 'orders', 'attributes' => ['displayName' => 'x']])
            ->assertForbidden();
        $this->deleteJson($this->endpoint($dataSource).'?table=orders')->assertForbidden();
        $this->deleteJson($this->endpoint($dataSource, '/orphans'))->assertForbidden();

        $this->assertSame('Pedidos', TableMetadata::query()->value('display_name'));
    }

    public function test_a_connection_the_member_cannot_see_is_a_404(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();
        $this->sync($dataSource);
        $dataSource->forceFill(['restricted' => true])->save();

        $member = $this->editor();
        $this->actingAs($member);

        $this->getJson($this->endpoint($dataSource))->assertNotFound();

        AccessGrant::create([
            'organization_id' => $this->organization->id,
            'subject_type' => AccessGrant::SUBJECT_DATASOURCE,
            'subject_id' => $dataSource->id,
            'user_id' => $member->id,
        ]);

        $this->getJson($this->endpoint($dataSource))->assertOk();
    }

    public function test_metadata_of_another_organization_is_invisible(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();
        $this->sync($dataSource);

        $this->putJson($this->endpoint($dataSource), [
            'table' => 'orders',
            'attributes' => ['displayName' => 'Pedidos'],
        ])->assertOk();

        $other = Organization::create(['name' => 'Other', 'slug' => 'other-metadata']);
        $stranger = User::factory()->create(['current_organization_id' => $other->id]);
        $other->users()->attach($stranger->id, ['role' => 'owner', 'joined_at' => now()]);

        $this->actingAs($stranger);
        $this->getJson($this->endpoint($dataSource))->assertNotFound();
    }

    // --- orphan marking ---------------------------------------------------

    public function test_a_vanished_column_is_orphaned_and_keeps_its_label_when_it_returns(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();
        $this->sync($dataSource);

        $this->putJson($this->endpoint($dataSource), [
            'table' => 'order_items',
            'columns' => [['column' => 'product', 'displayName' => 'Produto']],
        ])->assertOk();

        // The column disappears: the row is MARKED, never deleted.
        $this->clientPdo->exec('ALTER TABLE order_items RENAME COLUMN product TO produto_novo');
        $this->sync($dataSource);

        $row = ColumnMetadata::query()->where('column_name', 'product')->firstOrFail();
        $this->assertNotNull($row->orphaned_at);
        $this->assertSame('Produto', $row->display_name);

        $this->getJson($this->endpoint($dataSource, '/orphans'))
            ->assertOk()
            ->assertJsonPath('data.columns.0.column', 'product')
            ->assertJsonCount(1, 'data.columns');

        $this->getJson($this->endpoint($dataSource))
            ->assertOk()
            ->assertJsonPath('meta.orphanedColumns', 1);

        // …and the label survives the round trip when the column comes back.
        $this->clientPdo->exec('ALTER TABLE order_items RENAME COLUMN produto_novo TO product');
        $this->sync($dataSource);

        $row->refresh();
        $this->assertNull($row->orphaned_at);
        $this->assertSame('Produto', $row->display_name);
    }

    public function test_a_dropped_table_orphans_its_metadata_and_orphans_can_be_pruned(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();
        $this->sync($dataSource);

        $this->putJson($this->endpoint($dataSource), [
            'table' => 'order_items',
            'attributes' => ['displayName' => 'Itens'],
            'columns' => [['column' => 'product', 'displayName' => 'Produto']],
        ])->assertOk();

        $this->clientPdo->exec('DROP TABLE order_items');
        $this->sync($dataSource);

        $this->assertNotNull(TableMetadata::query()->where('table_name', 'order_items')->value('orphaned_at'));
        $this->assertNotNull(ColumnMetadata::query()->where('table_name', 'order_items')->value('orphaned_at'));

        $this->deleteJson($this->endpoint($dataSource, '/orphans'))
            ->assertOk()
            ->assertJsonPath('data.tables', 1)
            ->assertJsonPath('data.columns', 1);

        $this->assertSame(0, TableMetadata::query()->count());
        $this->assertSame(0, ColumnMetadata::query()->count());
    }

    // --- application: browse ----------------------------------------------

    public function test_a_hidden_table_leaves_the_browse_list_and_the_connection_count(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();
        $this->sync($dataSource);

        $this->getJson('/api/v1/browse/tables')->assertOk()->assertJsonCount(3, 'data');

        $this->putJson($this->endpoint($dataSource), [
            'table' => 'order_items',
            'attributes' => ['hidden' => true, 'displayName' => 'Itens'],
        ])->assertOk();

        $response = $this->getJson('/api/v1/browse/tables')->assertOk();
        $this->assertSame(2, $response->json('meta.total'));
        $this->assertNotContains('order_items', array_column($response->json('data'), 'name'));

        $this->getJson('/api/v1/browse/datasources')
            ->assertOk()
            ->assertJsonPath('data.0.tablesCount', 2);
    }

    public function test_the_browse_list_carries_the_display_name(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();
        $this->sync($dataSource);

        $this->putJson($this->endpoint($dataSource), [
            'table' => 'orders',
            'attributes' => ['displayName' => 'Pedidos'],
        ])->assertOk();

        $row = collect($this->getJson('/api/v1/browse/tables')->json('data'))
            ->firstWhere('name', 'orders');

        // The PHYSICAL name stays addressable; the label rides beside it.
        $this->assertSame('orders', $row['name']);
        $this->assertSame('Pedidos', $row['displayName']);
    }

    public function test_the_preview_drops_hidden_columns_and_labels_the_rest(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();
        $this->sync($dataSource);

        $this->putJson($this->endpoint($dataSource), [
            'table' => 'orders',
            'columns' => [
                ['column' => 'id', 'hidden' => true],
                ['column' => 'total', 'displayName' => 'Valor total', 'semanticType' => 'currency', 'formatOptions' => ['currency' => 'BRL']],
            ],
        ])->assertOk();

        $response = $this->getJson('/api/v1/browse/tables/preview?datasource='.$dataSource->ulid.'&table=orders')
            ->assertOk();

        $columns = collect($response->json('data.columns'));
        $this->assertNotContains('id', $columns->pluck('name')->all());
        $this->assertSame(1, $response->json('meta.hiddenColumns'));

        $total = $columns->firstWhere('name', 'total');
        $this->assertSame('Valor total', $total['label']);
        $this->assertSame('currency', $total['semanticType']);
        $this->assertSame('BRL', $total['formatOptions']['currency']);

        // Every row lost exactly the hidden cell, in order.
        $this->assertCount($columns->count(), $response->json('data.rows.0'));
    }

    public function test_a_hidden_column_is_not_profiled(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();
        $this->sync($dataSource);

        $before = collect($this->getJson('/api/v1/browse/tables/profile?datasource='.$dataSource->ulid.'&table=orders')
            ->assertOk()->json('data.columns'))->pluck('name');
        $this->assertContains('status', $before->all());

        $this->putJson($this->endpoint($dataSource), [
            'table' => 'orders',
            'columns' => [['column' => 'status', 'hidden' => true]],
        ])->assertOk();

        $after = collect($this->getJson('/api/v1/browse/tables/profile?datasource='.$dataSource->ulid.'&table=orders')
            ->assertOk()->json('data.columns'))->pluck('name');

        // The cache key mixes the metadata fingerprint, so the stale profile
        // from before the change is not what comes back.
        $this->assertNotContains('status', $after->all());
    }

    // --- application: FK display remapping --------------------------------

    /** @return array<string, mixed> */
    private function remapOrders(DataSource $dataSource): array
    {
        return [
            'table' => 'orders',
            'columns' => [[
                'column' => 'customer_id',
                'displayName' => 'Cliente',
                'fk' => ['table' => 'customers', 'keyColumn' => 'id', 'labelColumn' => 'name'],
            ]],
        ];
    }

    public function test_an_fk_column_shows_the_target_label_using_one_batched_lookup(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();
        $this->sync($dataSource);

        $this->putJson($this->endpoint($dataSource), $this->remapOrders($dataSource))->assertOk();

        QueryRun::query()->delete();

        $response = $this->getJson('/api/v1/browse/tables/preview?datasource='.$dataSource->ulid.'&table=orders')
            ->assertOk();

        $columns = collect($response->json('data.columns'));
        $index = $columns->search(fn (array $column) => $column['name'] === 'customer_id');
        $this->assertIsInt($index);
        $this->assertSame('customers', $columns[$index]['fk']['table']);

        $labels = collect($response->json('data.rows'))->pluck($index)->all();
        $this->assertSame(
            ['José Álvarez', 'José Álvarez', 'Zoë Müller', '田中 太郎', 'No Country', 'Zoë Müller'],
            $labels,
        );

        // THE POINT: six rows, four distinct ids, ONE lookup.
        $this->assertSame(1, QueryRun::query()->where('source', 'fk_remap')->count());
    }

    public function test_the_lookup_count_does_not_grow_with_the_number_of_rows(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();

        // 40 more orders over the same four customers.
        for ($i = 7; $i <= 46; $i++) {
            $customer = ($i % 4) + 1;
            $this->clientPdo->exec(
                "INSERT INTO orders (id, customer_id, order_date, status, total) VALUES ($i, $customer, '2025-09-01', 'paid', 10.0)"
            );
        }

        $this->sync($dataSource);
        $this->putJson($this->endpoint($dataSource), $this->remapOrders($dataSource))->assertOk();

        QueryRun::query()->delete();

        $response = $this->getJson('/api/v1/browse/tables/preview?datasource='.$dataSource->ulid.'&table=orders')
            ->assertOk();

        $this->assertGreaterThanOrEqual(40, count($response->json('data.rows')));
        $this->assertSame(1, QueryRun::query()->where('source', 'fk_remap')->count());
    }

    public function test_two_fk_columns_pointing_at_one_table_still_cost_one_lookup(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();

        // A second reference to `customers` on the same row.
        $this->clientPdo->exec('ALTER TABLE orders ADD COLUMN billed_to INTEGER');
        $this->clientPdo->exec('UPDATE orders SET billed_to = customer_id');
        $this->sync($dataSource);

        $this->putJson($this->endpoint($dataSource), [
            'table' => 'orders',
            'columns' => [
                ['column' => 'customer_id', 'fk' => ['table' => 'customers', 'keyColumn' => 'id', 'labelColumn' => 'name']],
                ['column' => 'billed_to', 'fk' => ['table' => 'customers', 'keyColumn' => 'id', 'labelColumn' => 'name']],
            ],
        ])->assertOk();

        QueryRun::query()->delete();

        $response = $this->getJson('/api/v1/browse/tables/preview?datasource='.$dataSource->ulid.'&table=orders')
            ->assertOk();

        $columns = collect($response->json('data.columns'))->pluck('name');
        $billed = $columns->search('billed_to');
        $this->assertSame('José Álvarez', $response->json("data.rows.0.$billed"));

        // Same target → one group → one query, not one per column.
        $this->assertSame(1, QueryRun::query()->where('source', 'fk_remap')->count());
    }

    public function test_the_raw_value_is_kept_when_the_label_row_is_missing(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();

        // An order pointing at a customer that does not exist.
        $this->clientPdo->exec("INSERT INTO orders (id, customer_id, order_date, status, total) VALUES (99, 4242, '2025-09-09', 'paid', 1.0)");
        $this->sync($dataSource);

        $this->putJson($this->endpoint($dataSource), $this->remapOrders($dataSource))->assertOk();

        $response = $this->getJson('/api/v1/browse/tables/preview?datasource='.$dataSource->ulid.'&table=orders')
            ->assertOk();

        $index = collect($response->json('data.columns'))->pluck('name')->search('customer_id');
        $values = collect($response->json('data.rows'))->pluck($index);

        $this->assertContains('José Álvarez', $values->all());
        // Fallback: the id itself, never a blank cell.
        $this->assertContains(4242, $values->all());
    }

    public function test_the_target_tables_own_label_column_is_used_when_none_is_given(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();
        $this->sync($dataSource);

        $this->putJson($this->endpoint($dataSource), [
            'table' => 'customers',
            'attributes' => ['labelColumn' => 'name'],
        ])->assertOk();

        $this->putJson($this->endpoint($dataSource), [
            'table' => 'orders',
            'columns' => [['column' => 'customer_id', 'fk' => ['table' => 'customers', 'keyColumn' => 'id']]],
        ])->assertOk();

        $response = $this->getJson('/api/v1/browse/tables/preview?datasource='.$dataSource->ulid.'&table=orders')
            ->assertOk();

        $index = collect($response->json('data.columns'))->pluck('name')->search('customer_id');
        $this->assertSame('José Álvarez', $response->json("data.rows.0.$index"));
    }

    // --- application: dataset seeding -------------------------------------

    public function test_a_model_created_from_a_table_starts_from_the_metadata(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();
        $this->sync($dataSource);

        $this->putJson($this->endpoint($dataSource), [
            'table' => 'orders',
            'attributes' => ['displayName' => 'Pedidos'],
            'columns' => [
                ['column' => 'total', 'displayName' => 'Valor total', 'semanticType' => 'currency', 'formatOptions' => ['currency' => 'BRL']],
                ['column' => 'status', 'displayName' => 'Situação'],
                ['column' => 'id', 'hidden' => true],
            ],
        ])->assertOk();

        $response = $this->postJson('/api/v1/browse/models', [
            'datasource' => $dataSource->ulid,
            'table' => 'orders',
        ])->assertCreated();

        $dataset = Dataset::query()->where('ulid', $response->json('data.ulid'))->firstOrFail();
        $fields = collect($dataset->definition['fields'])->keyBy('name');

        $this->assertSame('Pedidos', $dataset->name);
        $this->assertSame('Valor total', $fields['total']['label']);
        $this->assertSame('currency', $fields['total']['semanticType']);
        $this->assertSame('BRL', $fields['total']['formatOptions']['currency']);
        $this->assertSame('Situação', $fields['status']['label']);
        // The hidden column did not make it into the generated model.
        $this->assertArrayNotHasKey('id', $fields->all());

        // …and the seeded label is what a generated metric is named after.
        $metric = collect($dataset->definition['metrics'])->firstWhere('field', 'total');
        $this->assertSame('Sum of valor total', $metric['label']);
    }

    // --- the guarantee ----------------------------------------------------

    public function test_a_saved_widget_answers_identically_before_and_after_metadata_changes(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();
        $this->sync($dataSource);

        $dataset = Dataset::create([
            'data_source_id' => $dataSource->id,
            'name' => 'Sales',
            'slug' => 'sales-advisory',
            'definition' => [
                'primary' => 'o',
                'tables' => [['alias' => 'o', 'name' => 'orders']],
                'joins' => [],
                'fields' => [
                    ['name' => 'status', 'label' => 'Status', 'type' => 'string', 'table' => 'o', 'column' => 'status'],
                    ['name' => 'customer_id', 'label' => 'Customer', 'type' => 'number', 'table' => 'o', 'column' => 'customer_id'],
                    ['name' => 'total', 'label' => 'Total', 'type' => 'number', 'table' => 'o', 'column' => 'total'],
                ],
                'metrics' => [['name' => 'revenue', 'label' => 'Revenue', 'agg' => 'sum', 'field' => 'total']],
            ],
        ]);

        $widget = Widget::create([
            'dataset_id' => $dataset->id,
            'data_source_id' => $dataSource->id,
            'kind' => 'model',
            'name' => 'Revenue by status',
            'spec' => [
                'query' => [
                    'dimensions' => [['field' => 'status'], ['field' => 'customer_id']],
                    'metrics' => ['revenue'],
                    'orderBy' => [['ref' => 'revenue', 'dir' => 'desc']],
                ],
                'params' => [],
                'map' => ['labelCol' => 'status', 'valueCol' => 'revenue'],
                'display' => ['type' => 'table', 'style' => ['title' => 'Revenue by status']],
            ],
        ]);

        $before = $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertOk()->json('data');

        // Everything the metadata layer can express, applied at once.
        $this->putJson($this->endpoint($dataSource), [
            'table' => 'orders',
            'attributes' => ['displayName' => 'Pedidos', 'hidden' => true],
            'columns' => [
                ['column' => 'status', 'displayName' => 'Situação', 'hidden' => true],
                ['column' => 'total', 'displayName' => 'Valor', 'semanticType' => 'currency', 'formatOptions' => ['currency' => 'BRL']],
                ['column' => 'customer_id', 'displayName' => 'Cliente', 'fk' => ['table' => 'customers', 'keyColumn' => 'id', 'labelColumn' => 'name']],
            ],
        ])->assertOk();

        // The render cache would make this trivially true; flush it so the
        // second render really recompiles and re-executes.
        Cache::flush();

        $after = $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertOk()->json('data');

        $this->assertSame(
            json_encode($before, JSON_UNESCAPED_UNICODE),
            json_encode($after, JSON_UNESCAPED_UNICODE),
            'Table metadata is advisory: it must never change a saved widget\'s result.',
        );
    }
}
