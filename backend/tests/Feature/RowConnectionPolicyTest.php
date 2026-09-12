<?php

namespace Tests\Feature;

use App\Exceptions\ApiException;
use App\Models\DataSource;
use App\Models\DataSourceRowGrant;
use App\Models\DataSourceRowRule;
use App\Models\User;
use App\Models\Widget;
use App\Services\Access\RowAccessResolver;
use App\Services\Access\RowConnectionPolicy;
use App\Services\Access\RowQueryPermit;
use App\Services\DatabaseManager\QueryRunner;
use App\Services\DatabaseManager\SchemaCache;
use App\Services\DataSources\DataSourceWriter;
use App\Services\Semantic\DatasetCompiler;
use App\Services\Semantic\SqlBuilder;
use App\Support\TenantContext;
use Illuminate\Support\Facades\Auth;
use Laravel\Sanctum\Sanctum;
use Tests\ClientDatabaseTestCase;

class RowConnectionPolicyTest extends ClientDatabaseTestCase
{
    private User $owner;

    private User $editor;

    private DataSource $source;

    protected function setUp(): void
    {
        parent::setUp();
        $this->seedSales();
        $this->owner = $this->actingAsOrgUser();
        $this->editor = User::factory()->create(['current_organization_id' => $this->organization->id]);
        $this->organization->users()->attach($this->editor->id, ['role' => 'editor']);
        $this->source = $this->dataSource();
    }

    private function activate(): void
    {
        $rule = DataSourceRowRule::create(['data_source_id' => $this->source->id, 'table_name' => 'orders',
            'mode' => 'filter', 'column_name' => 'customer_id']);
        DataSourceRowGrant::create(['row_rule_id' => $rule->id, 'user_id' => $this->editor->id, 'allowed_values' => [1]]);
        $this->source->forceFill(['row_security_enabled' => true,
            'row_security_connection_hash' => app(RowConnectionPolicy::class)->fingerprint($this->source)])->save();
    }

    private function review(DataSource $source): void
    {
        // Until policy administration is shipped, tests use the internal
        // persistence seam. Ordinary CRUD does not accept this attribute.
        $source->forceFill(['row_security_connection_hash' => app(RowConnectionPolicy::class)->fingerprint($source)])->save();
    }

    private function denied(callable $operation): void
    {
        try {
            $operation();
            $this->fail('Expected connection policy denial.');
        } catch (ApiException $exception) {
            $this->assertSame(403, $exception->status);
        }
    }

    private function sqlWidget(DataSource $source): Widget
    {
        return Widget::create(['name' => 'All orders', 'kind' => 'sql', 'data_source_id' => $source->id,
            'spec' => ['sql' => 'select count(*) as n from orders', 'params' => [], 'display' => ['type' => 'kpis']]]);
    }

    public function test_an_editor_cannot_create_or_modify_connections_in_an_enforced_organization(): void
    {
        $alias = $this->dataSource(['name' => 'Existing alias']);
        $this->activate();
        Sanctum::actingAs($this->editor);
        $this->postJson('/api/v1/datasources', ['name' => 'New alias', 'engine' => 'sqlite', 'database' => $this->clientDbPath])
            ->assertForbidden();
        foreach ([$this->source, $alias] as $source) {
            $this->patchJson('/api/v1/datasources/'.$source->ulid, ['name' => 'Changed', 'database' => '/tmp/other.sqlite'])
                ->assertForbidden();
            $this->assertNotSame('Changed', $source->fresh()->name);
            $this->assertSame($this->clientDbPath, $source->fresh()->database);
        }
        // Forged review fields and attribution are not authority.
        $this->denied(fn () => app(DataSourceWriter::class)->create([
            'name' => 'Forged', 'engine' => 'sqlite', 'database' => $this->clientDbPath,
            'row_security_connection_hash' => app(RowConnectionPolicy::class)->fingerprint($alias),
        ], $this->owner->id));
        $this->assertDatabaseMissing('data_sources', ['name' => 'Forged']);
    }

    public function test_existing_alias_caches_queries_and_browse_estimates_require_review(): void
    {
        $alias = $this->dataSource(['name' => 'Existing alias']);
        $widget = $this->sqlWidget($alias);
        app(SchemaCache::class)->get($alias);
        $this->getJson('/api/v1/widgets/'.$widget->ulid.'/render')->assertOk();
        $this->activate();
        Sanctum::actingAs($this->editor);
        $this->getJson('/api/v1/widgets/'.$widget->ulid.'/render')->assertForbidden();
        $this->postJson('/api/v1/datasources/'.$alias->ulid.'/query', ['sql' => 'select * from orders'])->assertForbidden();
        $this->getJson('/api/v1/datasources/'.$alias->ulid.'/schema')->assertForbidden();
        $response = $this->getJson('/api/v1/browse/tables?datasource='.$alias->ulid)->assertOk();
        $this->assertNotEmpty($response->json('data'));
        foreach ($response->json('data') as $table) {
            $this->assertNull($table['rowEstimate']);
        }
    }

    public function test_explicit_unrestricted_review_is_tied_to_the_exact_settings(): void
    {
        $open = $this->dataSource(['name' => 'Explicitly unrestricted']);
        $this->activate();
        $this->review($open);
        Sanctum::actingAs($this->editor);
        $this->postJson('/api/v1/datasources/'.$open->ulid.'/query', ['sql' => 'select count(*) as n from orders'])
            ->assertOk();
        Sanctum::actingAs($this->owner);
        $this->patchJson('/api/v1/datasources/'.$open->ulid, ['name' => 'Renamed'])->assertOk();
        $this->assertTrue(app(RowConnectionPolicy::class)->reviewed($open->fresh()));
        $this->patchJson('/api/v1/datasources/'.$open->ulid, ['options' => ['queryTimeout' => 9]])->assertOk();
        $this->assertFalse(app(RowConnectionPolicy::class)->reviewed($open->fresh()));
        Sanctum::actingAs($this->editor);
        $this->postJson('/api/v1/datasources/'.$open->ulid.'/query', ['sql' => 'select count(*) as n from orders'])
            ->assertForbidden();
    }

    public function test_permits_cannot_be_reused_after_settings_change_even_when_the_new_connection_is_reviewed(): void
    {
        $this->activate();
        Sanctum::actingAs($this->editor);
        $access = app(RowAccessResolver::class)->resolve($this->source);
        $definition = ['primary' => 'o', 'tables' => [['alias' => 'o', 'name' => 'orders']],
            'fields' => [['name' => 'total', 'table' => 'o', 'column' => 'total', 'type' => 'number']],
            'metrics' => [['name' => 'revenue', 'agg' => 'sum', 'field' => 'total']]];
        $compiled = (new SqlBuilder)->build((new DatasetCompiler)->compile($definition),
            ['metrics' => ['revenue']], 'sqlite', rowScope: $access->scope);
        $permit = RowQueryPermit::issue($access, $compiled);
        $stale = $this->source->fresh();
        $changed = $this->source->fresh();
        $changed->username = 'changed-connection';
        $changed->save();
        $this->review($changed);
        $this->denied(fn () => app(QueryRunner::class)->run($stale, $compiled->sql, $compiled->bindings, ['row_permit' => $permit]));
        $this->denied(fn () => app(QueryRunner::class)->run($changed, $compiled->sql, $compiled->bindings, ['row_permit' => $permit]));
        $current = app(RowAccessResolver::class)->resolve($changed);
        $this->assertNotSame($access->fingerprint, $current->fingerprint);
        $result = app(QueryRunner::class)->run($changed, $compiled->sql, $compiled->bindings,
            ['row_permit' => RowQueryPermit::issue($current, $compiled)]);
        $this->assertSame(200.5, $result['rows'][0][0]);
    }

    public function test_an_in_memory_connection_change_is_rejected_before_the_transport_opens(): void
    {
        $this->activate();
        Sanctum::actingAs($this->editor);
        $modified = $this->source->fresh();
        $modified->database = '/tmp/this-file-must-not-be-opened.sqlite';
        $this->denied(fn () => app(RowAccessResolver::class)->resolve($modified));
    }

    public function test_secret_rotation_invalidates_review_without_exposing_or_decrypting_the_secret(): void
    {
        $this->source->password = 'first-private-password';
        $this->source->save();
        $this->review($this->source);
        $policy = app(RowConnectionPolicy::class);
        $first = $policy->fingerprint($this->source);
        $this->assertSame($first, $policy->fingerprint($this->source->fresh()));
        $this->source->password = 'rotated-private-password';
        $this->source->save();
        $this->assertFalse($policy->reviewed($this->source));
        $this->assertNotSame($first, $policy->fingerprint($this->source));
        $this->assertStringNotContainsString('private-password', $policy->fingerprint($this->source));
        $this->assertArrayNotHasKey('row_security_connection_hash', $this->source->toSafeArray());
    }

    public function test_purging_the_last_protected_source_does_not_reopen_existing_aliases(): void
    {
        $alias = $this->dataSource(['name' => 'Surviving alias']);
        $this->activate();
        $this->source->delete();
        $this->source->forceDelete();
        Sanctum::actingAs($this->editor);
        $this->assertTrue(app(RowConnectionPolicy::class)->governed($this->organization->id));
        $this->denied(fn () => app(QueryRunner::class)->run($alias, 'select * from orders'));
        $this->postJson('/api/v1/datasources', ['name' => 'After purge', 'engine' => 'sqlite', 'database' => $this->clientDbPath])
            ->assertForbidden();
    }

    public function test_service_principals_are_checked_without_relying_on_an_http_session(): void
    {
        $this->activate();
        Auth::forgetGuards();
        $payload = ['name' => 'Service connection', 'engine' => 'sqlite', 'database' => $this->clientDbPath];
        $writer = app(DataSourceWriter::class);
        $this->denied(fn () => $writer->create($payload, $this->owner->id, $this->editor));
        $this->denied(fn () => $writer->create($payload, $this->owner->id));
        $allowed = $writer->create($payload, $this->owner->id, $this->owner);
        $this->assertSame('Service connection', $allowed->name);
        $this->assertNull($allowed->row_security_connection_hash);
        $this->organization->users()->updateExistingPivot($this->owner->id, ['role' => 'editor']);
        $this->denied(fn () => $writer->update($allowed, ['name' => 'Demoted'], $this->owner));
        app(TenantContext::class)->clear();
        $this->denied(fn () => $writer->create($payload + ['organization_id' => $this->organization->id], $this->owner->id));
    }

    public function test_ordinary_editor_connection_creation_is_preserved_without_row_security(): void
    {
        Sanctum::actingAs($this->editor);
        $this->postJson('/api/v1/datasources', ['name' => 'Ordinary', 'engine' => 'sqlite', 'database' => $this->clientDbPath])
            ->assertCreated();
        $this->patchJson('/api/v1/datasources/'.$this->source->ulid, ['name' => 'Ordinary edit'])->assertOk();
    }
}
