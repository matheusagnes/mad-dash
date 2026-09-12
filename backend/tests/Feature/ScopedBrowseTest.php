<?php

namespace Tests\Feature;

use App\Exceptions\ApiException;
use App\Models\BrowseTable;
use App\Models\DataSource;
use App\Models\DataSourceRowGrant;
use App\Models\DataSourceRowRule;
use App\Models\DataSourceSchema;
use App\Models\QueryRun;
use App\Models\User;
use App\Services\Access\RowConnectionPolicy;
use App\Services\DatabaseManager\QueryRunner;
use App\Services\DatabaseManager\SchemaCache;
use App\Services\Semantic\ScopedTableCompiler;
use App\Services\Semantic\TableRowScope;
use Laravel\Sanctum\Sanctum;
use PHPUnit\Framework\Attributes\DataProvider;
use Tests\ClientDatabaseTestCase;

class ScopedBrowseTest extends ClientDatabaseTestCase
{
    private User $owner;

    private User $first;

    private User $second;

    private DataSource $source;

    private DataSourceRowRule $orders;

    private DataSourceRowRule $customers;

    protected function setUp(): void
    {
        parent::setUp();
        $this->seedSales();
        $this->owner = $this->actingAsOrgUser();
        $this->first = $this->member();
        $this->second = $this->member();
        $this->source = $this->dataSource();
        app(SchemaCache::class)->sync($this->source);
        $this->orders = DataSourceRowRule::create(['data_source_id' => $this->source->id,
            'table_name' => 'orders', 'mode' => 'filter', 'column_name' => 'customer_id']);
        $this->customers = DataSourceRowRule::create(['data_source_id' => $this->source->id,
            'table_name' => 'customers', 'mode' => 'filter', 'column_name' => 'country']);
        $this->grant($this->orders, $this->first, [1]);
        $this->grant($this->orders, $this->second, [2]);
        $this->grant($this->customers, $this->first, ['BR']);
        $this->grant($this->customers, $this->second, ['DE']);
    }

    private function member(): User
    {
        $user = User::factory()->create(['current_organization_id' => $this->organization->id]);
        $this->organization->users()->attach($user->id, ['role' => 'editor']);

        return $user;
    }

    private function grant(DataSourceRowRule $rule, User $user, array $values): void
    {
        DataSourceRowGrant::updateOrCreate(['row_rule_id' => $rule->id, 'user_id' => $user->id], ['allowed_values' => $values]);
    }

    private function activate(): void
    {
        $this->source->forceFill(['row_security_enabled' => true,
            'row_security_connection_hash' => app(RowConnectionPolicy::class)->fingerprint($this->source)])->save();
    }

    private function url(string $operation, string $table = 'orders'): string
    {
        return '/api/v1/browse/tables/'.$operation.'?'.http_build_query(['datasource' => $this->source->ulid, 'table' => $table]);
    }

    public function test_preview_and_profile_cache_are_scoped_for_two_people_and_current_assignments(): void
    {
        $this->getJson($this->url('profile'))->assertOk()->assertJsonPath('data.columns.0.sampledRows', 6);
        $this->activate();
        Sanctum::actingAs($this->first);
        $preview = $this->getJson($this->url('preview'))->assertOk()->assertJsonCount(2, 'data.rows');
        $this->assertSame([1, 2], array_column($preview->json('data.rows'), 0));
        $this->assertNull($preview->json('meta.rowEstimate'));
        $first = $this->getJson($this->url('profile'))->assertOk()->assertJsonPath('meta.cache', 'miss');
        $total = collect($first->json('data.columns'))->firstWhere('name', 'total');
        $this->assertSame(2, $total['sampledRows']);
        $this->assertEquals(120.5, $total['max']);
        $this->getJson($this->url('profile'))->assertOk()->assertJsonPath('meta.cache', 'hit');
        Sanctum::actingAs($this->second);
        $second = $this->getJson($this->url('profile'))->assertOk()->assertJsonPath('meta.cache', 'miss');
        $total = collect($second->json('data.columns'))->firstWhere('name', 'total');
        $this->assertSame(2, $total['sampledRows']);
        $this->assertSame(1, $total['nonNull']);
        $this->assertEquals(50, $total['nullPercent']);
        $this->assertEquals(99.9, $total['max']);
        $this->grant($this->orders, $this->second, []);
        $this->getJson($this->url('preview'))->assertOk()->assertJsonPath('data.rows', []);
        $empty = $this->getJson($this->url('profile'))->assertOk()->assertJsonPath('meta.cache', 'miss');
        foreach ($empty->json('data.columns') as $column) {
            $this->assertSame(0, $column['sampledRows']);
            $this->assertNull($column['nullPercent']);
        }
    }

    public function test_sampling_is_applied_after_the_scope_even_when_the_first_global_rows_are_forbidden(): void
    {
        config(['mad-dash.browse.profile.sample_rows' => 1]);
        $this->grant($this->orders, $this->first, [3]);
        $this->activate();
        Sanctum::actingAs($this->first);
        $profile = $this->getJson($this->url('profile'))->assertOk();
        $total = collect($profile->json('data.columns'))->firstWhere('name', 'total');
        $this->assertSame(1, $total['sampledRows']);
        $this->assertEquals(300.75, $total['min']);
        $this->assertEquals(300.75, $total['max']);
        $this->getJson($this->url('preview'))->assertOk()->assertJsonPath('data.rows.0.0', 4);
    }

    public function test_missing_table_rules_refuse_warm_profiles_and_previews(): void
    {
        $this->getJson($this->url('profile', 'order_items'))->assertOk();
        $this->activate();
        Sanctum::actingAs($this->first);
        $this->getJson($this->url('profile', 'order_items'))->assertForbidden();
        $this->getJson($this->url('preview', 'order_items'))->assertForbidden();
    }

    public function test_fk_labels_use_their_own_table_scope_and_keep_raw_ids_when_a_label_is_not_allowed(): void
    {
        $this->putJson('/api/v1/metadata/datasources/'.$this->source->ulid, [
            'table' => 'orders', 'columns' => [['column' => 'customer_id',
                'fk' => ['table' => 'customers', 'keyColumn' => 'id', 'labelColumn' => 'name']]],
        ])->assertOk();
        $this->activate();
        Sanctum::actingAs($this->first);
        $before = QueryRun::query()->where('source', 'fk_remap')->count();
        $response = $this->getJson($this->url('preview'))->assertOk();
        $index = collect($response->json('data.columns'))->search(fn ($column) => $column['name'] === 'customer_id');
        $this->assertSame(['José Álvarez', 'José Álvarez'], array_column($response->json('data.rows'), $index));
        $this->assertSame($before + 1, QueryRun::query()->where('source', 'fk_remap')->count());
        $this->grant($this->customers, $this->first, []);
        $response = $this->getJson($this->url('preview'))->assertOk();
        $this->assertSame([1, 1], array_column($response->json('data.rows'), $index));
        $this->customers->delete();
        $response = $this->getJson($this->url('preview'))->assertOk();
        $this->assertSame([1, 1], array_column($response->json('data.rows'), $index));
    }

    public function test_warm_schema_uses_metadata_allowlists_without_mutating_the_global_cached_snapshot(): void
    {
        $row = DataSourceSchema::where('data_source_id', $this->source->id)->firstOrFail();
        $schema = json_decode($row->schema_json, true);
        $schema['tables'][0]['sampleValues'] = ['secret-row'];
        $schema['tables'][0]['columns'][0]['histogram'] = ['secret-row'];
        $schema['tables'][0]['indexes'][] = ['name' => 'test_index', 'columns' => ['id'], 'unique' => true, 'cardinality' => 999];
        $row->update(['schema_json' => json_encode($schema)]);
        $original = $row->fresh()->schema_json;
        $this->activate();
        Sanctum::actingAs($this->first);
        $result = $this->getJson('/api/v1/datasources/'.$this->source->ulid.'/schema')->assertOk()->assertJsonPath('meta.cached', true);
        $this->assertStringNotContainsString('secret-row', $result->getContent());
        $this->assertStringNotContainsString('cardinality', $result->getContent());
        foreach ($result->json('data.tables') as $table) {
            $this->assertNull($table['rowCount']);
            $this->assertNotEmpty($table['columns']);
        }
        $this->assertSame($original, $row->fresh()->schema_json);
    }

    public function test_cold_or_refreshed_schema_reads_no_counts_and_populates_the_complete_shared_structure(): void
    {
        DataSourceSchema::where('data_source_id', $this->source->id)->firstOrFail()->delete();
        $this->assertSame(0, BrowseTable::where('data_source_id', $this->source->id)->count());
        $this->activate();
        Sanctum::actingAs($this->first);
        $url = '/api/v1/datasources/'.$this->source->ulid.'/schema';
        $this->getJson($url)->assertOk()->assertJsonPath('meta.cached', false)->assertJsonPath('meta.tablesCount', 3);
        $this->assertSame(3, BrowseTable::where('data_source_id', $this->source->id)->count());
        $row = DataSourceSchema::where('data_source_id', $this->source->id)->firstOrFail();
        foreach (json_decode($row->schema_json, true)['tables'] as $table) {
            $this->assertNull($table['rowCount']);
        }
        $this->getJson($url)->assertOk()->assertJsonPath('meta.cached', true);
        $this->clientPdo->exec('ALTER TABLE orders ADD COLUMN note TEXT');
        $refreshed = $this->getJson($url.'?refresh=1')->assertOk()->assertJsonPath('meta.cached', false);
        $orders = collect($refreshed->json('data.tables'))->firstWhere('name', 'orders');
        $this->assertContains('note', array_column($orders['columns'], 'name'));
        Sanctum::actingAs($this->owner);
        $full = $this->getJson($url.'?refresh=1')->assertOk();
        $orders = collect($full->json('data.tables'))->firstWhere('name', 'orders');
        $this->assertSame(6, $orders['rowCount']);
    }

    public function test_runner_refuses_global_count_requests_but_allows_metadata_introspection(): void
    {
        $this->activate();
        Sanctum::actingAs($this->first);
        try {
            app(QueryRunner::class)->introspect($this->source, true);
            $this->fail('Expected global counts to be refused.');
        } catch (ApiException $exception) {
            $this->assertSame(403, $exception->status);
        }
        foreach (app(QueryRunner::class)->introspect($this->source, false)['tables'] as $table) {
            $this->assertNull($table['rowCount']);
        }
    }

    public static function engines(): array
    {
        return array_map(fn ($engine) => [$engine], ['sqlite', 'mysql', 'pgsql', 'sqlsrv', 'clickhouse', 'bigquery', 'snowflake']);
    }

    #[DataProvider('engines')]
    public function test_table_compiler_binds_scopes_before_sample_and_lookup_filters_for_each_dialect(string $engine): void
    {
        $scope = new TableRowScope([
            ['name' => 'orders', 'mode' => 'filter', 'column' => 'customer_id', 'values' => [7]],
            ['name' => 'customers', 'mode' => 'filter', 'column' => 'country', 'values' => ['BR']],
        ]);
        $compiler = new ScopedTableCompiler($engine);
        $queries = [
            $compiler->preview($scope, 'orders', 5),
            $compiler->profile($scope, 'orders', [['name' => 'total', 'type' => 'number']], 20),
            $compiler->labels($scope, 'customers', 'id', 'name', [2, 3]),
        ];
        $this->assertSame([7], $queries[0]->bindings);
        $this->assertSame([7], $queries[1]->bindings);
        $this->assertSame(['BR', 2, 3], $queries[2]->bindings);
        foreach ($queries as $query) {
            $this->assertSame($scope->fingerprint, $query->rowScopeFingerprint);
            $this->assertSame(count($query->bindings), substr_count($query->sql, '?'));
            $this->assertStringNotContainsString("'BR'", $query->sql);
        }
    }
}
