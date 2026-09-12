<?php

namespace Tests\Feature;

use App\Exceptions\ApiException;
use App\Models\Dashboard;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\EmbedToken;
use App\Models\PublicLink;
use App\Models\User;
use App\Models\Widget;
use App\Services\Access\RowConnectionPolicy;
use App\Services\Access\RowSecurityInventory;
use App\Services\Dashboards\DashboardPublisher;
use App\Services\DatabaseManager\QueryRunner;
use App\Support\TenantContext;
use Illuminate\Support\Facades\DB;
use Laravel\Sanctum\Sanctum;
use Tests\ClientDatabaseTestCase;

class RowSecurityInventoryTest extends ClientDatabaseTestCase
{
    private User $owner;

    private DataSource $source;

    private Widget $widget;

    private Dashboard $dashboard;

    protected function setUp(): void
    {
        parent::setUp();
        $this->owner = $this->actingAsOrgUser();
        $this->source = $this->dataSource();
        $this->widget = Widget::create(['name' => 'Revenue', 'kind' => 'sql', 'data_source_id' => $this->source->id,
            'spec' => ['sql' => 'SELECT private_column FROM secret_table', 'params' => [], 'display' => ['type' => 'table']]]);
        $this->dashboard = Dashboard::create(['name' => 'Sales', 'slug' => 'sales',
            'layout_json' => [['widget' => $this->widget->ulid, 'x' => 0, 'y' => 0, 'w' => 12, 'h' => 4]], 'filters_json' => []]);
        app(DashboardPublisher::class)->publish($this->dashboard, null, $this->owner);
        $this->dashboard->refresh();
    }

    private function inventory(): array
    {
        return $this->getJson('/api/v1/organizations/current/data-access-inventory')->assertOk()->json('data');
    }

    private function token(?int $version): EmbedToken
    {
        return EmbedToken::create(['jti' => (string) str()->ulid(), 'organization_id' => $this->organization->id,
            'dashboard_id' => $this->dashboard->id, 'dashboard_version_id' => $version,
            'subject' => 'private-subject', 'params_json' => ['secret' => 'private-parameter'],
            'allow_json' => [], 'ai_enabled' => false, 'issued_by' => $this->owner->id, 'expires_at' => now()->addHour()]);
    }

    public function test_inventory_is_read_only_and_does_not_open_client_databases_or_expose_credentials(): void
    {
        $this->mock(QueryRunner::class)->shouldNotReceive('run', 'introspect');
        $this->source->password = 'private-password';
        $this->source->save();
        $this->token(null);
        $link = PublicLink::create(['organization_id' => $this->organization->id, 'dashboard_id' => $this->dashboard->id,
            'token' => PublicLink::mintToken(), 'created_by' => $this->owner->id]);
        $before = $this->source->fresh()->getAttributes();
        $result = $this->inventory();
        $this->assertFalse($result['activationAvailable']);
        $this->assertFalse($result['enforced']);
        $this->assertSame('unreviewed', $result['connections'][0]['review']);
        $this->assertSame(1, $result['connections'][0]['publications'][0]['publicLinks']);
        $this->assertSame($before, $this->source->fresh()->getAttributes());
        foreach (['private-password', 'private-subject', 'private-parameter', 'private_column', 'secret_table', $link->token, $this->clientDbPath] as $secret) {
            $this->assertStringNotContainsString($secret, json_encode($result));
        }
        $this->assertFalse(app(RowConnectionPolicy::class)->governed($this->organization->id));
    }

    public function test_current_and_pinned_publications_follow_their_frozen_source_not_the_draft(): void
    {
        $oldVersion = $this->dashboard->published_version_id;
        $this->token($oldVersion);
        $this->token(null);
        $this->token($oldVersion)->update(['revoked_at' => now()]);
        $this->token($oldVersion)->update(['expires_at' => now()->subSecond()]);
        $other = $this->dataSource(['name' => 'Second source']);
        $this->widget->update(['data_source_id' => $other->id]);
        app(DashboardPublisher::class)->publish($this->dashboard, null, $this->owner);
        $this->dashboard->refresh();
        $this->widget->update(['data_source_id' => $this->source->id]);
        $connections = collect($this->inventory()['connections'])->keyBy('ulid');
        $old = $connections[$this->source->ulid];
        $current = $connections[$other->ulid];
        $this->assertCount(1, $old['analyses']);
        $this->assertCount(0, $current['analyses']);
        $this->assertCount(1, $old['publications']);
        $this->assertFalse($old['publications'][0]['current']);
        $this->assertSame(1, $old['publications'][0]['embedTokens']);
        $this->assertTrue($current['publications'][0]['current']);
        $this->assertSame(1, $current['publications'][0]['embedTokens']);
        $this->assertSame(1, $current['publications'][0]['sqlAnalyses']);
    }

    public function test_model_analyses_use_the_model_source_and_report_sql_bases_and_exact_table_references(): void
    {
        $other = $this->dataSource(['name' => 'Model source']);
        $model = Dataset::create(['name' => 'Customer model', 'slug' => 'customer-model', 'data_source_id' => $other->id, 'definition' => [
            'tables' => [['name' => 'orders', 'schema' => 'sales'], ['name' => 'orders', 'schema' => 'sales'], ['name' => 'customers']],
        ]]);
        Widget::create(['name' => 'By customer', 'kind' => 'pivot', 'dataset_id' => $model->id,
            'data_source_id' => $this->source->id, 'spec' => []]);
        Dataset::create(['name' => 'SQL model', 'slug' => 'sql-model', 'data_source_id' => $other->id,
            'definition' => ['base' => 'sql', 'sql' => 'SELECT private_value FROM orders']]);
        $connections = collect($this->inventory()['connections'])->keyBy('ulid');
        $this->assertSame(['customers', 'sales.orders'], $connections[$other->ulid]['models'][0]['tables']);
        $this->assertTrue($connections[$other->ulid]['models'][1]['sqlBased']);
        $this->assertSame('By customer', $connections[$other->ulid]['analyses'][0]['name']);
        $this->assertCount(1, $connections[$this->source->ulid]['analyses']);
    }

    public function test_reviews_are_current_and_each_alias_requires_its_own_review(): void
    {
        $alias = $this->dataSource(['name' => 'Alias']);
        $this->source->forceFill(['row_security_enabled' => true,
            'row_security_connection_hash' => app(RowConnectionPolicy::class)->fingerprint($this->source)])->save();
        $connections = collect($this->inventory()['connections'])->keyBy('ulid');
        $this->assertSame('restricted', $connections[$this->source->ulid]['review']);
        $this->assertSame('unreviewed', $connections[$alias->ulid]['review']);
        $alias->forceFill(['row_security_connection_hash' => app(RowConnectionPolicy::class)->fingerprint($alias)])->save();
        $this->source->update(['username' => 'changed']);
        $result = $this->inventory();
        $connections = collect($result['connections'])->keyBy('ulid');
        $this->assertTrue($result['enforced']);
        $this->assertSame('stale', $connections[$this->source->ulid]['review']);
        $this->assertSame('unrestricted', $connections[$alias->ulid]['review']);
    }

    public function test_published_table_references_survive_a_model_draft_change(): void
    {
        $model = Dataset::create(['name' => 'Orders', 'slug' => 'orders', 'data_source_id' => $this->source->id,
            'definition' => ['tables' => [['name' => 'orders', 'schema' => 'history']]]]);
        $this->widget->update(['kind' => 'model', 'dataset_id' => $model->id, 'spec' => ['query' => []]]);
        app(DashboardPublisher::class)->publish($this->dashboard, null, $this->owner);
        $model->update(['definition' => ['tables' => [['name' => 'recent_orders']]]]);
        $connection = $this->inventory()['connections'][0];
        $this->assertSame(['recent_orders'], $connection['models'][0]['tables']);
        $this->assertSame(['history.orders'], $connection['publications'][0]['tables']);
    }

    public function test_deleted_dependencies_and_dashboards_remain_visible_as_issues_without_credential_values(): void
    {
        $this->token(null);
        $this->source->delete();
        $result = $this->inventory();
        $this->assertSame([], $result['connections']);
        $this->assertSame('missing_dependency', $result['publicationIssues'][0]['reason']);
        $this->assertSame(1, $result['publicationIssues'][0]['embedTokens']);
        $this->dashboard->delete();
        $result = $this->inventory();
        $this->assertSame([], $result['publicationIssues']);
        $this->assertSame(1, $result['unavailableDestinations']);
    }

    public function test_read_endpoint_and_service_require_a_current_admin_even_before_enforcement(): void
    {
        $editor = User::factory()->create(['current_organization_id' => $this->organization->id]);
        $this->organization->users()->attach($editor->id, ['role' => 'editor']);
        Sanctum::actingAs($editor);
        $this->getJson('/api/v1/organizations/current/data-access-inventory')->assertForbidden();
        try {
            app(RowSecurityInventory::class)->inspect($this->owner);
            $this->fail('An explicit actor must not replace the authenticated editor.');
        } catch (ApiException $exception) {
            $this->assertSame(403, $exception->status);
        }
        Sanctum::actingAs($this->owner);
        DB::table('organization_user')->where('organization_id', $this->organization->id)
            ->where('user_id', $this->owner->id)->update(['deactivated_at' => now()]);
        $this->expectException(ApiException::class);
        app(RowSecurityInventory::class)->inspect($this->owner);
    }

    public function test_a_trashed_analysis_is_reported_even_though_its_frozen_definition_and_source_exist(): void
    {
        $this->widget->delete();
        $result = $this->inventory();
        $this->assertSame([], $result['connections'][0]['analyses']);
        $this->assertTrue($result['connections'][0]['publications'][0]['incomplete']);
        $this->assertSame('missing_dependency', $result['publicationIssues'][0]['reason']);
    }

    public function test_missing_publication_and_wrong_dashboard_version_are_reported_without_dropping_destinations(): void
    {
        $other = Dashboard::create(['name' => 'Other', 'slug' => 'other', 'layout_json' => [], 'filters_json' => []]);
        app(DashboardPublisher::class)->publish($other, null, $this->owner);
        $this->token($other->fresh()->published_version_id);
        $this->token(null);
        $this->dashboard->forceFill(['published_version_id' => null])->save();
        $issues = collect($this->inventory()['publicationIssues'])->keyBy('reason');
        $this->assertCount(2, $issues);
        $this->assertSame(1, $issues['missing_version']['embedTokens']);
        $this->assertSame(1, $issues['missing_publication']['embedTokens']);
    }

    public function test_inventory_excludes_another_organizations_sources_and_credential_ledger(): void
    {
        $originalOrganization = $this->organization;
        $foreignOwner = $this->actingAsOrgUser();
        $foreignSource = $this->dataSource(['name' => 'Private foreign source']);
        $foreignDashboard = Dashboard::create(['name' => 'Private foreign dashboard', 'slug' => 'foreign', 'layout_json' => [], 'filters_json' => []]);
        EmbedToken::create(['jti' => (string) str()->ulid(), 'organization_id' => $this->organization->id,
            'dashboard_id' => $foreignDashboard->id, 'issued_by' => $foreignOwner->id, 'expires_at' => now()->addHour()]);
        app(TenantContext::class)->set($originalOrganization);
        Sanctum::actingAs($this->owner);
        $result = $this->inventory();
        $this->assertCount(1, $result['connections']);
        $this->assertSame(0, $result['unavailableDestinations']);
        $this->assertStringNotContainsString($foreignSource->ulid, json_encode($result));
        $this->assertStringNotContainsString('Private foreign', json_encode($result));
    }
}
