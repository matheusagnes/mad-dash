<?php

namespace Tests\Feature;

use App\Ai\Tools\UpdateWidget;
use App\Exceptions\ApiException;
use App\Models\Collection;
use App\Models\Dashboard;
use App\Models\Dataset;
use App\Models\User;
use App\Models\Widget;
use App\Services\Access\AccessPolicy;
use App\Services\Auth\Deprovisioner;
use App\Services\Uploads\UploadStore;
use App\Services\Widgets\WidgetWriter;
use Illuminate\Http\UploadedFile;
use Laravel\Ai\Tools\Request as ToolRequest;
use Laravel\Sanctum\Sanctum;
use Tests\ClientDatabaseTestCase;

class ResourcePermissionTest extends ClientDatabaseTestCase
{
    private User $owner;

    private User $editor;

    private Collection $folder;

    private Widget $widget;

    private Dashboard $dashboard;

    private Dataset $dataset;

    protected function setUp(): void
    {
        parent::setUp();
        $this->seedSales();
        $this->owner = $this->actingAsOrgUser();
        $this->editor = User::factory()->create(['current_organization_id' => $this->organization->id]);
        $this->organization->users()->attach($this->editor->id, ['role' => 'editor']);
        $source = $this->dataSource();
        $this->folder = Collection::create(['name' => 'Finance', 'slug' => 'finance']);
        $this->widget = Widget::create(['name' => 'Orders', 'kind' => 'sql', 'data_source_id' => $source->id,
            'collection_id' => $this->folder->id, 'spec' => ['sql' => 'SELECT COUNT(*) AS n FROM orders',
                'params' => [], 'map' => ['items' => [['label' => 'Orders', 'col' => 'n']]], 'display' => ['type' => 'kpis']]]);
        $this->dashboard = Dashboard::create(['name' => 'Finance', 'slug' => 'finance', 'collection_id' => $this->folder->id]);
        $this->dataset = Dataset::create(['name' => 'Orders', 'slug' => 'orders', 'data_source_id' => $source->id,
            'collection_id' => $this->folder->id, 'definition' => ['tables' => [], 'fields' => [], 'metrics' => []]]);
        $this->grant('view');
        Sanctum::actingAs($this->editor);
    }

    private function grant(string $level): void
    {
        Sanctum::actingAs($this->owner);
        $this->putJson("/api/v1/collections/{$this->folder->ulid}/access", [
            'restricted' => true, 'userIds' => [$this->editor->ulid], 'userPermissions' => [$this->editor->ulid => $level],
        ])->assertOk()->assertJsonPath('data.members.0.permission', $level);
    }

    public function test_read_grant_allows_results_but_denies_content_and_delivery_mutations_before_validation(): void
    {
        $this->getJson("/api/v1/widgets/{$this->widget->ulid}")->assertOk()->assertJsonPath('data.permissions.canEdit', false);
        $this->getJson("/api/v1/widgets/{$this->widget->ulid}/render")->assertOk();
        foreach (["collections/{$this->folder->ulid}", "widgets/{$this->widget->ulid}",
            "datasets/{$this->dataset->ulid}", "dashboards/{$this->dashboard->ulid}"] as $resource) {
            $this->patchJson("/api/v1/$resource", ['name' => 'Forbidden', 'collectionUlid' => null])->assertForbidden();
        }
        foreach (["dashboards/{$this->dashboard->ulid}/publish", "dashboards/{$this->dashboard->ulid}/public-link",
            "dashboards/{$this->dashboard->ulid}/subscriptions", "dashboards/{$this->dashboard->ulid}/embed-token",
            "dashboards/{$this->dashboard->ulid}/integration-preview", "widgets/{$this->widget->ulid}/alerts", "widgets/{$this->widget->ulid}/alerts/preview",
            "datasets/{$this->dataset->ulid}/materialize", "datasets/{$this->dataset->ulid}/rollups"] as $resource) {
            $this->postJson("/api/v1/$resource", [])->assertForbidden();
        }
        $this->deleteJson("/api/v1/widgets/{$this->widget->ulid}")->assertForbidden();
        $this->putJson("/api/v1/dashboards/{$this->dashboard->ulid}/share", [])->assertForbidden();
        $this->putJson("/api/v1/cache/dashboards/{$this->dashboard->ulid}", [])->assertForbidden();
        $this->assertSame('Orders', $this->widget->fresh()->name);
        $this->assertSame($this->folder->id, $this->widget->fresh()->collection_id);
    }

    public function test_destination_check_precedes_any_partial_update_and_does_not_block_uncollected_content(): void
    {
        $outside = $this->widget->replicate();
        $outside->ulid = null;
        $outside->collection_id = null;
        $outside->save();
        $this->patchJson("/api/v1/widgets/{$outside->ulid}", ['name' => 'Partial change', 'collectionUlid' => $this->folder->ulid])->assertForbidden();
        $this->assertSame('Orders', $outside->fresh()->name);
        $this->patchJson("/api/v1/widgets/{$outside->ulid}", ['name' => 'Allowed'])->assertOk();
        $this->grant('edit');
        Sanctum::actingAs($this->editor);
        $this->patchJson("/api/v1/widgets/{$outside->ulid}", ['collectionUlid' => $this->folder->ulid])->assertOk();
        $this->patchJson("/api/v1/widgets/{$outside->ulid}", ['collectionUlid' => null])->assertOk();
    }

    public function test_manage_grant_delegates_access_but_does_not_raise_the_organization_role(): void
    {
        $this->getJson("/api/v1/collections/{$this->folder->ulid}/access")->assertForbidden();
        $this->grant('manage');
        Sanctum::actingAs($this->editor);
        $this->getJson("/api/v1/collections/{$this->folder->ulid}/access")->assertOk()->assertJsonStructure(['data' => ['availableGroups']]);
        $this->putJson("/api/v1/collections/{$this->folder->ulid}/access", [
            'restricted' => true, 'userIds' => [$this->editor->ulid], 'userPermissions' => [$this->editor->ulid => 'view'],
        ])->assertOk();
        $this->getJson("/api/v1/collections/{$this->folder->ulid}/access")->assertForbidden();
        $this->grant('manage');
        $this->organization->users()->updateExistingPivot($this->editor->id, ['role' => 'viewer']);
        Sanctum::actingAs($this->editor);
        $this->getJson("/api/v1/collections/{$this->folder->ulid}")->assertJsonPath('data.permissions.canManageAccess', false);
        $this->getJson("/api/v1/collections/{$this->folder->ulid}/access")->assertForbidden();
    }

    public function test_legacy_grant_updates_preserve_levels_and_group_union_uses_the_highest_level(): void
    {
        Sanctum::actingAs($this->owner);
        $group = $this->postJson('/api/v1/organizations/current/groups', ['name' => 'Finance', 'userIds' => [$this->editor->ulid]])->assertCreated()->json('data.ulid');
        $url = "/api/v1/collections/{$this->folder->ulid}/access";
        $this->putJson($url, ['restricted' => true, 'userIds' => [$this->editor->ulid],
            'groupIds' => [$group], 'groupPermissions' => [$group => 'edit']])->assertOk()->assertJsonPath('data.members.0.permission', 'view');
        $this->assertTrue(app(AccessPolicy::class)->canEditResource($this->editor, $this->widget));
        $this->putJson($url, ['restricted' => true, 'userIds' => [$this->editor->ulid]])->assertOk()->assertJsonPath('data.groups.0.permission', 'edit');
        $this->deleteJson("/api/v1/organizations/current/groups/$group")->assertNoContent();
        $this->assertFalse(app(AccessPolicy::class)->canEditResource($this->editor, $this->widget));
        $this->putJson($url, ['restricted' => true, 'userIds' => [$this->editor->ulid],
            'userPermissions' => [$this->owner->ulid => 'manage']])->assertUnprocessable();
    }

    public function test_read_only_source_can_be_queried_but_not_reconfigured(): void
    {
        Sanctum::actingAs($this->owner);
        $source = $this->widget->dataSource;
        $this->putJson("/api/v1/datasources/{$source->ulid}/access", ['restricted' => true,
            'userIds' => [$this->editor->ulid], 'userPermissions' => [$this->editor->ulid => 'view']])->assertOk();
        Sanctum::actingAs($this->editor);
        $this->getJson("/api/v1/datasources/{$source->ulid}")->assertOk()->assertJsonPath('data.permissions.canEdit', false);
        $this->postJson("/api/v1/datasources/{$source->ulid}/query", ['sql' => 'SELECT COUNT(*) AS n FROM orders'])->assertOk();
        $this->patchJson("/api/v1/datasources/{$source->ulid}", ['name' => 'No'])->assertForbidden();
        $this->putJson("/api/v1/cache/datasources/{$source->ulid}", [])->assertForbidden();
    }

    public function test_assistant_and_service_cannot_bypass_the_collection_permission(): void
    {
        $result = json_decode((new UpdateWidget($this->editor))->handle(new ToolRequest([
            'widgetUlid' => $this->widget->ulid, 'name' => 'No',
        ])), true);
        $this->assertSame('auth.forbidden', $result['error']['code']);
        $this->expectException(ApiException::class);
        app(WidgetWriter::class)->update($this->widget, ['name' => 'No']);
    }

    public function test_trash_restore_cannot_bypass_current_collection_permissions(): void
    {
        Sanctum::actingAs($this->owner);
        $this->widget->delete();
        Sanctum::actingAs($this->editor);
        $this->postJson("/api/v1/trash/widget/{$this->widget->ulid}/restore")->assertForbidden();
        $this->assertSoftDeleted($this->widget);
    }

    public function test_offboarding_removes_direct_grants_before_a_member_rejoins(): void
    {
        $this->grant('manage');
        $this->deleteJson("/api/v1/organizations/members/{$this->editor->ulid}")->assertNoContent();
        $this->postJson('/api/v1/organizations/members', ['email' => $this->editor->email, 'role' => 'editor'])->assertCreated();
        $this->assertFalse(app(AccessPolicy::class)->canSeeCollectionId($this->editor, $this->folder->id));
        $this->grant('manage');
        app(Deprovisioner::class)->deactivate($this->organization, $this->editor);
        app(Deprovisioner::class)->reactivate($this->organization, $this->editor);
        $this->assertFalse(app(AccessPolicy::class)->canSeeCollectionId($this->editor, $this->folder->id));
    }

    public function test_deleting_a_widget_does_not_rewrite_a_read_only_dashboard(): void
    {
        Sanctum::actingAs($this->owner);
        $outside = $this->widget->replicate();
        $outside->ulid = null;
        $outside->collection_id = null;
        $outside->save();
        $this->dashboard->layout_json = [['widget' => $outside->ulid, 'x' => 0, 'y' => 0, 'w' => 6, 'h' => 4]];
        $this->dashboard->save();
        Sanctum::actingAs($this->editor);
        $this->deleteJson("/api/v1/widgets/{$outside->ulid}")->assertForbidden();
        $this->assertNotSoftDeleted($outside);
        $this->assertSame($outside->ulid, $this->dashboard->fresh()->layout_json[0]['widget']);
    }

    public function test_read_only_upload_connection_keeps_history_readable_but_refuses_imports(): void
    {
        Sanctum::actingAs($this->owner);
        $store = new UploadStore($this->organization);
        $source = $this->dataSource(['database' => $store->path()]);
        $this->putJson("/api/v1/datasources/{$source->ulid}/access", ['restricted' => true,
            'userIds' => [$this->editor->ulid], 'userPermissions' => [$this->editor->ulid => 'view']])->assertOk();
        Sanctum::actingAs($this->editor);
        $this->getJson('/api/v1/uploads/history')->assertOk();
        $this->post('/api/v1/uploads/csv', ['file' => UploadedFile::fake()->createWithContent('new.csv', "n\n1\n"),
            'table' => 'permission_import', 'mode' => 'create'], ['Accept' => 'application/json'])->assertForbidden();
    }
}
