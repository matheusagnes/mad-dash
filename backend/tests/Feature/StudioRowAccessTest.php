<?php

namespace Tests\Feature;

use App\Exceptions\ApiException;
use App\Models\AccessGroup;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\DataSourceRowGrant;
use App\Models\DataSourceRowRule;
use App\Models\User;
use App\Models\Widget;
use App\Services\Access\RowAccessResolver;
use App\Services\Access\RowConnectionPolicy;
use App\Services\Access\RowQueryPermit;
use App\Services\Auth\Deprovisioner;
use App\Services\DatabaseManager\QueryRunner;
use App\Services\DatabaseManager\SchemaCache;
use App\Services\Materialization\MaterializationRouter;
use App\Services\Materialization\RollupRouter;
use App\Services\Semantic\DatasetCompiler;
use App\Services\Semantic\SqlBuilder;
use App\Services\Uploads\UploadStore;
use App\Services\Widgets\WidgetRenderer;
use App\Support\TenantContext;
use Illuminate\Support\Facades\Auth;
use Laravel\Sanctum\Sanctum;
use Mockery;
use Tests\ClientDatabaseTestCase;

class StudioRowAccessTest extends ClientDatabaseTestCase
{
    private User $owner;

    private User $seller;

    private User $otherSeller;

    private DataSource $source;

    private Dataset $dataset;

    private Widget $widget;

    private DataSourceRowRule $rule;

    protected function setUp(): void
    {
        parent::setUp();
        $this->seedSales();
        $this->owner = $this->actingAsOrgUser();
        $this->seller = $this->member('editor');
        $this->otherSeller = $this->member('viewer');
        $this->source = $this->dataSource();
        $this->dataset = Dataset::create([
            'name' => 'Orders', 'slug' => 'orders', 'data_source_id' => $this->source->id,
            'definition' => [
                'primary' => 'o', 'tables' => [['alias' => 'o', 'name' => 'orders']], 'joins' => [],
                'fields' => [
                    ['name' => 'total', 'table' => 'o', 'column' => 'total', 'type' => 'number'],
                    ['name' => 'status', 'table' => 'o', 'column' => 'status', 'type' => 'string'],
                ],
                'metrics' => [['name' => 'revenue', 'agg' => 'sum', 'field' => 'total']],
            ],
        ]);
        $this->widget = Widget::create([
            'name' => 'Revenue', 'kind' => 'model', 'data_source_id' => $this->source->id,
            'dataset_id' => $this->dataset->id,
            'spec' => ['query' => ['metrics' => ['revenue']], 'params' => [],
                'map' => ['items' => [['label' => 'Revenue', 'col' => 'revenue']]],
                'display' => ['type' => 'kpis']],
        ]);
        $this->rule = DataSourceRowRule::create([
            'data_source_id' => $this->source->id, 'table_name' => 'orders',
            'mode' => 'filter', 'column_name' => 'customer_id',
        ]);
        $this->grant($this->seller, [1]);
        $this->grant($this->otherSeller, [2]);
    }

    private function member(string $role): User
    {
        $user = User::factory()->create(['current_organization_id' => $this->organization->id]);
        $this->organization->users()->attach($user->id, ['role' => $role]);

        return $user;
    }

    private function enable(): void
    {
        $this->source->forceFill(['row_security_enabled' => true,
            'row_security_connection_hash' => app(RowConnectionPolicy::class)->fingerprint($this->source)])->save();
    }

    private function grant(User $user, array $values): DataSourceRowGrant
    {
        return DataSourceRowGrant::updateOrCreate(['row_rule_id' => $this->rule->id, 'user_id' => $user->id],
            ['allowed_values' => $values]);
    }

    private function render(User $user, string $value, string $cache = 'miss'): void
    {
        Sanctum::actingAs($user);
        $this->getJson('/api/v1/widgets/'.$this->widget->ulid.'/render')
            ->assertOk()->assertJsonPath('data.block.items.0.value', $value)->assertJsonPath('meta.cache', $cache);
    }

    private function denied(callable $operation): void
    {
        try {
            $operation();
            $this->fail('Expected row access denial.');
        } catch (ApiException $error) {
            $this->assertSame(403, $error->status);
            $this->assertSame('auth.forbidden', $error->errorCode);
        }
    }

    public function test_real_render_separates_people_and_cached_results_and_rechecks_grants(): void
    {
        $this->render($this->owner, '643.15');
        $this->enable();
        $this->render($this->seller, '200.5');
        $this->render($this->seller, '200.5', 'hit');
        $this->render($this->otherSeller, '99.9');
        $this->render($this->otherSeller, '99.9', 'hit');
        $this->grant($this->seller, [3]);
        $this->render($this->seller, '300.75');
        $this->render($this->seller, '300.75', 'hit');
        DataSourceRowGrant::where('user_id', $this->seller->id)->delete();
        Sanctum::actingAs($this->seller);
        $response = $this->getJson('/api/v1/widgets/'.$this->widget->ulid.'/render')->assertOk();
        $this->assertNotContains($response->json('data.block.items.0.value'), ['643.15', '300.75', '200.5']);
        $this->render($this->owner, '643.15');
    }

    public function test_alert_preview_uses_current_editor_row_access_and_rechecks_changed_grants(): void
    {
        $url = "/api/v1/widgets/{$this->widget->ulid}/alerts/preview";
        $condition = ['metricPath' => 'Revenue', 'aggregation' => 'sum', 'operator' => 'gt', 'threshold' => 250];
        $this->postJson($url, $condition)->assertOk()->assertJsonPath('data.conditionMet', true);
        $this->enable();
        Sanctum::actingAs($this->seller);
        $this->postJson($url, [])->assertOk()->assertJsonPath('data.metrics', ['Revenue']);
        $first = $this->postJson($url, $condition + ['run_as_user_id' => $this->owner->id])->assertOk()
            ->assertJsonPath('data.status', 'ready')->assertJsonPath('data.conditionMet', false);
        $this->assertEquals(200.5, $first->json('data.value'));
        $this->grant($this->seller, [3]);
        $second = $this->postJson($url, $condition)->assertOk()->assertJsonPath('data.conditionMet', true);
        $this->assertEquals(300.75, $second->json('data.value'));
        $this->organization->users()->updateExistingPivot($this->seller->id, ['role' => 'viewer']);
        $this->postJson($url, $condition)->assertForbidden();
    }

    public function test_data_age_preview_reads_only_the_current_person_dates_after_row_grants_change(): void
    {
        $this->travelTo(now()->setDateTime(2025, 9, 1, 0, 0, 0));
        $definition = $this->dataset->definition;
        $definition['fields'][] = ['name' => 'order_date', 'table' => 'o', 'column' => 'order_date', 'type' => 'date'];
        $this->dataset->update(['definition' => $definition]);
        $this->widget->update(['spec' => [
            'query' => ['dimensions' => [['field' => 'order_date']], 'metrics' => ['revenue']], 'params' => [],
            'map' => ['columns' => [['key' => 'order_date', 'label' => 'Order date'], ['key' => 'revenue', 'label' => 'Revenue']]], 'display' => ['type' => 'table'],
        ]]);
        $this->enable();
        Sanctum::actingAs($this->seller);
        $url = "/api/v1/widgets/{$this->widget->ulid}/alerts/preview";
        $condition = ['metricPath' => 'order_date', 'aggregation' => 'age_hours', 'operator' => 'gt', 'threshold' => 720];
        $this->postJson($url, [])->assertOk()->assertJsonPath('data.dateMetrics', ['order_date']);
        $this->postJson($url, $condition + ['run_as_user_id' => $this->owner->id])->assertOk()
            ->assertJsonPath('data.freshness.latestAt', '2025-02-20T00:00:00.000000Z')->assertJsonPath('data.conditionMet', true);
        $this->grant($this->seller, [2]);
        $this->postJson($url, $condition)->assertOk()->assertJsonPath('data.freshness.latestAt', '2025-08-11T00:00:00.000000Z')
            ->assertJsonPath('data.conditionMet', false);
    }

    public function test_period_goals_bound_the_current_person_rows_and_recheck_changed_grants(): void
    {
        $definition = $this->dataset->definition;
        $definition['fields'][] = ['name' => 'order_date', 'table' => 'o', 'column' => 'order_date', 'type' => 'date'];
        $this->dataset->update(['definition' => $definition]);
        $this->widget->update(['spec' => [
            'query' => ['dimensions' => [], 'metrics' => ['revenue']], 'params' => [],
            'display' => ['type' => 'gauge'],
            'goal' => ['field' => 'order_date', 'from' => '2025-02-01', 'to' => '2025-08-31', 'target' => 500],
        ]]);
        $this->enable();
        $url = "/api/v1/widgets/{$this->widget->ulid}/render";
        Sanctum::actingAs($this->seller);
        $this->assertEquals(80, $this->getJson($url)->assertOk()->json('data.block.value'));
        $this->getJson($url)->assertOk()->assertJsonPath('meta.cache', 'hit');
        Sanctum::actingAs($this->otherSeller);
        $this->assertEquals(99.9, $this->getJson($url)->assertOk()->json('data.block.value'));
        $this->grant($this->seller, [3]);
        Sanctum::actingAs($this->seller);
        $this->assertEquals(300.75, $this->getJson($url)->assertOk()->assertJsonPath('meta.cache', 'miss')->json('data.block.value'));
    }

    public function test_group_and_direct_values_union_and_group_removal_take_effect_without_cache_flush(): void
    {
        $this->enable();
        $group = AccessGroup::create(['name' => 'Regional sales']);
        $group->members()->attach($this->seller->id, ['organization_id' => $this->organization->id]);
        DataSourceRowGrant::create(['row_rule_id' => $this->rule->id, 'access_group_id' => $group->id, 'allowed_values' => [1, 2]]);
        $this->render($this->seller, '300.4');
        $group->members()->detach($this->seller->id);
        $this->render($this->seller, '200.5');
        $group->members()->attach($this->seller->id, ['organization_id' => $this->organization->id]);
        $group->delete();
        $this->render($this->seller, '200.5', 'hit');
        $this->assertDatabaseMissing('data_source_row_grants', ['access_group_id' => $group->id]);
    }

    public function test_pivot_and_unsaved_model_preview_keep_the_same_scope(): void
    {
        $this->enable();
        $pivot = Widget::create(['name' => 'By status', 'kind' => 'pivot', 'dataset_id' => $this->dataset->id,
            'data_source_id' => $this->source->id, 'spec' => [
                'pivot' => ['rows' => [['field' => 'status']], 'cols' => [], 'values' => [['metric' => 'revenue']]],
                'params' => [], 'display' => [],
            ]]);
        Sanctum::actingAs($this->seller);
        $this->getJson('/api/v1/widgets/'.$pivot->ulid.'/render')->assertOk()->assertJsonPath('data.block.cells', [[200.5]]);
        $this->postJson('/api/v1/widgets/preview', [
            'kind' => 'model', 'datasetUlid' => $this->dataset->ulid, 'spec' => $this->widget->spec,
        ])->assertOk()->assertJsonPath('data.block.items.0.value', '200.5');
    }

    public function test_raw_sql_and_sql_models_cannot_use_a_warm_unscoped_result(): void
    {
        $sqlWidget = Widget::create(['name' => 'SQL total', 'kind' => 'sql', 'data_source_id' => $this->source->id,
            'spec' => ['sql' => 'select sum(total) as revenue from orders', 'params' => [],
                'map' => ['items' => [['label' => 'Revenue', 'col' => 'revenue']]], 'display' => ['type' => 'kpis']]]);
        $this->getJson('/api/v1/widgets/'.$sqlWidget->ulid.'/render')->assertOk();
        $this->enable();
        Sanctum::actingAs($this->seller);
        $this->getJson('/api/v1/widgets/'.$sqlWidget->ulid.'/render')->assertForbidden();
        $this->postJson('/api/v1/datasources/'.$this->source->ulid.'/query', ['sql' => 'select * from orders'])->assertForbidden();
        $this->dataset->update(['definition' => ['base' => 'sql', 'sql' => 'select total from orders',
            'fields' => [['name' => 'total', 'column' => 'total', 'type' => 'number']],
            'metrics' => [['name' => 'revenue', 'agg' => 'sum', 'field' => 'total']]]]);
        $this->getJson('/api/v1/widgets/'.$this->widget->ulid.'/render')->assertForbidden();
    }

    public function test_execution_permit_binds_the_statement_values_source_person_and_current_scope(): void
    {
        $this->enable();
        Sanctum::actingAs($this->seller);
        $access = app(RowAccessResolver::class)->resolve($this->source);
        $compiled = (new SqlBuilder)->build((new DatasetCompiler)->compile($this->dataset->definition),
            ['metrics' => ['revenue']], 'sqlite', rowScope: $access->scope);
        $permit = RowQueryPermit::issue($access, $compiled);
        $runner = app(QueryRunner::class);
        $result = $runner->run($this->source, $compiled->sql, $compiled->bindings, ['row_permit' => $permit]);
        $this->assertSame(200.5, $result['rows'][0][0]);
        $this->denied(fn () => $runner->run($this->source, $compiled->sql, $compiled->bindings));
        $this->denied(fn () => $runner->run($this->source, 'select * from orders', [], ['row_permit' => $permit]));
        $this->denied(fn () => $runner->run($this->source, $compiled->sql, [2], ['row_permit' => $permit]));
        $this->denied(fn () => $runner->run($this->source, $compiled->sql, $compiled->bindings,
            ['row_permit' => ['access' => $access->fingerprint], 'user_id' => $this->owner->id]));
        $secondSource = $this->dataSource(['name' => 'Another connection']);
        $secondSource->forceFill(['row_security_enabled' => true,
            'row_security_connection_hash' => app(RowConnectionPolicy::class)->fingerprint($secondSource)])->save();
        $secondRule = DataSourceRowRule::create(['data_source_id' => $secondSource->id,
            'table_name' => 'orders', 'mode' => 'filter', 'column_name' => 'customer_id']);
        DataSourceRowGrant::create(['row_rule_id' => $secondRule->id, 'user_id' => $this->seller->id, 'allowed_values' => [1]]);
        $this->denied(fn () => $runner->run($secondSource, $compiled->sql, $compiled->bindings, ['row_permit' => $permit]));
        Sanctum::actingAs($this->otherSeller);
        $this->denied(fn () => $runner->run($this->source, $compiled->sql, $compiled->bindings, ['row_permit' => $permit]));
        Sanctum::actingAs($this->seller);
        $this->grant($this->seller, [2]);
        $this->denied(fn () => $runner->run($this->source, $compiled->sql, $compiled->bindings, ['row_permit' => $permit]));
        $unscoped = (new SqlBuilder)->build((new DatasetCompiler)->compile($this->dataset->definition), ['metrics' => ['revenue']], 'sqlite');
        $this->denied(fn () => RowQueryPermit::issue($access, $unscoped));
    }

    public function test_stale_source_and_user_models_cannot_hide_activation_or_deactivation(): void
    {
        $oldSource = $this->source->fresh();
        $this->enable();
        Sanctum::actingAs($this->seller);
        $this->denied(fn () => app(QueryRunner::class)->run($oldSource, 'select * from orders'));
        User::whereKey($this->seller->id)->update(['deactivated_at' => now()]);
        $this->denied(fn () => app(RowAccessResolver::class)->resolve($this->source, ['user' => $this->seller]));
    }

    public function test_offboarding_drops_assignments_before_reactivation_or_rejoining(): void
    {
        $this->enable();
        app(Deprovisioner::class)->deactivate($this->organization, $this->seller);
        $this->assertDatabaseMissing('data_source_row_grants', ['user_id' => $this->seller->id]);
        app(Deprovisioner::class)->reactivate($this->organization, $this->seller);
        $this->grant($this->seller, [1]);
        $this->organization->users()->detach($this->seller->id);
        $this->assertDatabaseMissing('data_source_row_grants', ['user_id' => $this->seller->id]);
        $this->organization->users()->attach($this->seller->id, ['role' => 'editor']);
        Sanctum::actingAs($this->seller);
        $access = app(RowAccessResolver::class)->resolve($this->source);
        $compiled = (new SqlBuilder)->build((new DatasetCompiler)->compile($this->dataset->definition), ['metrics' => ['revenue']], 'sqlite', rowScope: $access->scope);
        $this->assertSame([], $compiled->bindings);
        $this->assertStringContainsString('0 = 1', $compiled->sql);
    }

    public function test_prepared_scope_is_not_accepted_for_another_organization_or_as_another_authenticated_user(): void
    {
        $this->enable();
        Sanctum::actingAs($this->seller);
        $this->denied(fn () => app(RowAccessResolver::class)->resolve($this->source, ['user' => $this->owner]));
        $this->actingAsOrgUser();
        $this->denied(fn () => app(RowAccessResolver::class)->resolve($this->source));
        app(TenantContext::class)->clear();
        $this->denied(fn () => app(RowAccessResolver::class)->resolve($this->source));
    }

    public function test_protected_render_does_not_enter_global_acceleration_routers(): void
    {
        $this->enable();
        Sanctum::actingAs($this->seller);
        $materialization = Mockery::mock(MaterializationRouter::class);
        $materialization->shouldNotReceive('route');
        $rollups = Mockery::mock(RollupRouter::class);
        $rollups->shouldNotReceive('route');
        $renderer = new WidgetRenderer(materialization: $materialization, rollups: $rollups);
        $result = $renderer->render($this->widget, [], ['source' => 'preview', 'user' => $this->seller]);
        $this->assertSame('200.5', $result['block']['items'][0]['value']);
    }

    public function test_external_channels_and_userless_jobs_cannot_reuse_an_administrator_cache(): void
    {
        $this->enable();
        $this->render($this->owner, '643.15');
        foreach (['embed', 'public'] as $source) {
            $this->denied(fn () => app(WidgetRenderer::class)->render($this->widget, [], ['source' => $source]));
        }
        Auth::forgetGuards();
        $this->denied(fn () => app(WidgetRenderer::class)->render($this->widget, [], ['source' => 'render', 'user_id' => $this->owner->id]));
    }

    public function test_warm_schema_profiles_and_browse_estimates_do_not_leak_global_counts(): void
    {
        app(SchemaCache::class)->get($this->source);
        $query = http_build_query(['datasource' => $this->source->ulid, 'table' => 'orders']);
        $this->getJson('/api/v1/browse/tables/profile?'.$query)->assertOk();
        $this->enable();
        Sanctum::actingAs($this->seller);
        $this->getJson('/api/v1/browse/tables/profile?'.$query)->assertOk()->assertJsonPath('data.columns.0.sampledRows', 2);
        $this->getJson('/api/v1/browse/tables/preview?'.$query)->assertOk()->assertJsonCount(2, 'data.rows');
        $schema = $this->getJson('/api/v1/datasources/'.$this->source->ulid.'/schema')->assertOk();
        foreach ($schema->json('data.tables') as $table) {
            $this->assertNull($table['rowCount']);
        }
        $response = $this->getJson('/api/v1/browse/tables?'.http_build_query(['datasource' => $this->source->ulid]))->assertOk();
        foreach ($response->json('data') as $table) {
            $this->assertNull($table['rowEstimate']);
        }
    }

    public function test_filter_value_cache_and_model_preview_resolve_current_access_before_reading(): void
    {
        $url = '/api/v1/datasets/'.$this->dataset->ulid.'/field-values?field=status';
        $this->getJson($url)->assertOk()->assertJsonPath('data.values', ['paid', 'pending', 'refunded']);
        $this->enable();
        Sanctum::actingAs($this->seller);
        $this->getJson($url)->assertOk()->assertJsonPath('data.values', ['paid'])->assertJsonPath('meta.cache', 'miss');
        $this->getJson($url)->assertOk()->assertJsonPath('data.values', ['paid'])->assertJsonPath('meta.cache', 'hit');
        $this->postJson('/api/v1/datasets/'.$this->dataset->ulid.'/preview', ['query' => ['metrics' => ['revenue']]])
            ->assertOk()->assertJsonPath('data.rows', [[200.5]]);
        Sanctum::actingAs($this->otherSeller);
        $this->getJson($url)->assertOk()->assertJsonPath('data.values', ['pending', 'refunded']);
        $this->grant($this->otherSeller, []);
        $this->getJson($url)->assertOk()->assertJsonPath('data.values', []);
    }

    public function test_global_copies_in_the_shared_managed_file_cannot_be_read_through_another_connection(): void
    {
        $store = new UploadStore($this->organization);
        $pdo = $store->connect();
        $pdo->exec('CREATE TABLE old_materialized_rows (total REAL)');
        $pdo->exec('INSERT INTO old_materialized_rows VALUES (643.15)');
        $pdo = null;
        try {
            $managed = $store->dataSource($this->owner->id);
            $widget = Widget::create(['name' => 'Old global rows', 'kind' => 'sql', 'data_source_id' => $managed->id,
                'spec' => ['sql' => 'select total from old_materialized_rows', 'params' => [], 'display' => ['type' => 'kpis']]]);
            $this->getJson('/api/v1/widgets/'.$widget->ulid.'/render')->assertOk();
            $this->enable();
            Sanctum::actingAs($this->seller);
            $this->getJson('/api/v1/widgets/'.$widget->ulid.'/render')->assertForbidden();
            $this->denied(fn () => app(QueryRunner::class)->run($managed, 'select total from old_materialized_rows'));
            $alias = $this->dataSource(['name' => 'Managed alias', 'database' => $store->path()]);
            $this->denied(fn () => app(QueryRunner::class)->run($alias, 'select total from old_materialized_rows'));
        } finally {
            @unlink($store->path());
        }
    }
}
