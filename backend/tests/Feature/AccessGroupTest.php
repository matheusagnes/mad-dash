<?php

namespace Tests\Feature;

use App\Models\AccessGroup;
use App\Models\Collection;
use App\Models\Organization;
use App\Models\User;
use App\Models\Widget;
use App\Services\Access\AccessPolicy;
use App\Services\Auth\Deprovisioner;
use App\Support\TenantContext;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\DB;
use Laravel\Sanctum\Sanctum;
use Tests\ClientDatabaseTestCase;

class AccessGroupTest extends ClientDatabaseTestCase
{
    private User $owner;

    private const URL = '/api/v1/organizations/current/groups';

    protected function setUp(): void
    {
        parent::setUp();
        $this->owner = $this->actingAsOrgUser();
        $this->seedSales();
    }

    private function member(string $role = 'viewer'): User
    {
        $user = User::factory()->create(['current_organization_id' => $this->organization->id]);
        $this->organization->users()->attach($user->id, ['role' => $role]);

        return $user;
    }

    private function group(array $members = [], string $name = 'Finance'): string
    {
        return $this->postJson(self::URL, ['name' => $name, 'userIds' => $members])
            ->assertCreated()->json('data.ulid');
    }

    public function test_admin_manages_groups_and_empty_membership_without_changing_roles(): void
    {
        $viewer = $this->member();
        $id = $this->group([$viewer->ulid]);
        $this->getJson(self::URL)->assertOk()->assertJsonPath('data.0.members.0.ulid', $viewer->ulid);
        $this->assertSame('viewer', $viewer->roleIn($this->organization));
        $this->putJson(self::URL."/$id", ['name' => 'Billing', 'description' => 'Monthly close', 'userIds' => []])
            ->assertOk()->assertJsonPath('data.members', [])->assertJsonPath('data.name', 'Billing');
        $this->deleteJson(self::URL."/$id")->assertNoContent();
        $this->getJson(self::URL)->assertJsonPath('data', []);
    }

    public function test_foreign_or_inactive_members_and_foreign_group_ids_fail_atomically(): void
    {
        $viewer = $this->member();
        $foreign = User::factory()->create();
        $id = $this->group([$viewer->ulid]);
        $this->putJson(self::URL."/$id", ['name' => 'Changed', 'userIds' => [$viewer->ulid, $foreign->ulid]])->assertUnprocessable();
        $this->getJson(self::URL)->assertJsonPath('data.0.name', 'Finance')->assertJsonCount(1, 'data.0.members');
        $this->organization->users()->updateExistingPivot($viewer->id, ['deactivated_at' => now()]);
        $this->postJson(self::URL, ['name' => 'Inactive', 'userIds' => [$viewer->ulid]])->assertUnprocessable();
        $other = Organization::create(['name' => 'Other', 'slug' => 'other']);
        app(TenantContext::class)->set($other);
        $foreignGroup = AccessGroup::create(['name' => 'Other']);
        app(TenantContext::class)->set($this->organization);
        $this->putJson(self::URL."/{$foreignGroup->ulid}", ['name' => 'Changed', 'userIds' => []])->assertNotFound();
        $this->deleteJson(self::URL."/{$foreignGroup->ulid}")->assertNotFound();
        $source = $this->dataSource();
        $this->putJson("/api/v1/datasources/{$source->ulid}/access", [
            'restricted' => true, 'userIds' => [], 'groupIds' => [$foreignGroup->ulid],
        ])->assertUnprocessable();
        $this->assertFalse($source->fresh()->restricted);
    }

    public function test_editor_and_viewer_cannot_manage_or_enumerate_groups(): void
    {
        $id = $this->group();
        foreach (['editor', 'viewer'] as $role) {
            Sanctum::actingAs($this->member($role));
            $this->getJson(self::URL)->assertForbidden();
            $this->postJson(self::URL, ['name' => 'No', 'userIds' => []])->assertForbidden();
            $this->putJson(self::URL."/$id", ['name' => 'No', 'userIds' => []])->assertForbidden();
            $this->deleteJson(self::URL."/$id")->assertForbidden();
        }
    }

    public function test_group_access_flows_downstream_and_both_restrictions_must_be_satisfied(): void
    {
        $viewer = $this->member();
        $id = $this->group([$viewer->ulid]);
        $source = $this->dataSource();
        $collection = Collection::create(['name' => 'Finance', 'slug' => 'finance']);
        $widget = Widget::create(['name' => 'Orders', 'kind' => 'sql', 'data_source_id' => $source->id,
            'collection_id' => $collection->id,
            'spec' => ['sql' => 'SELECT COUNT(*) AS n FROM orders', 'params' => [],
                'map' => ['valueCol' => 'n'], 'display' => ['type' => 'kpi']]]);
        foreach (["datasources/{$source->ulid}", "collections/{$collection->ulid}"] as $subject) {
            $this->putJson("/api/v1/$subject/access", ['restricted' => true, 'userIds' => [], 'groupIds' => []])->assertOk();
        }
        Sanctum::actingAs($viewer);
        $this->getJson("/api/v1/widgets/{$widget->ulid}")->assertNotFound();
        Sanctum::actingAs($this->owner);
        $this->putJson("/api/v1/datasources/{$source->ulid}/access", ['restricted' => true, 'userIds' => [], 'groupIds' => [$id]])->assertOk();
        Sanctum::actingAs($viewer);
        $this->getJson("/api/v1/datasources/{$source->ulid}")->assertOk();
        $this->getJson("/api/v1/widgets/{$widget->ulid}")->assertNotFound();
        Sanctum::actingAs($this->owner);
        $this->putJson("/api/v1/collections/{$collection->ulid}/access", ['restricted' => true, 'userIds' => [], 'groupIds' => [$id]])->assertOk();
        Sanctum::actingAs($viewer);
        $this->getJson("/api/v1/widgets/{$widget->ulid}")->assertOk();
        $this->patchJson("/api/v1/widgets/{$widget->ulid}", ['name' => 'No'])->assertForbidden();
        Sanctum::actingAs($this->owner);
        $this->putJson(self::URL."/$id", ['name' => 'Finance', 'userIds' => []])->assertOk();
        Sanctum::actingAs($viewer);
        $this->getJson("/api/v1/widgets/{$widget->ulid}")->assertNotFound();
    }

    public function test_legacy_updates_preserve_groups_and_direct_grants_are_additive(): void
    {
        $viewer = $this->member();
        $direct = $this->member();
        $id = $this->group([$viewer->ulid]);
        $source = $this->dataSource();
        $url = "/api/v1/datasources/{$source->ulid}/access";
        $this->putJson($url, ['restricted' => true, 'userIds' => [], 'groupIds' => [$id]])->assertOk();
        $this->putJson($url, ['restricted' => true, 'userIds' => [$direct->ulid]])
            ->assertOk()->assertJsonPath('data.groups.0.ulid', $id);
        $policy = app(AccessPolicy::class);
        $this->assertTrue($policy->canSeeDataSource($viewer, $source));
        $this->assertTrue($policy->canSeeDataSource($direct, $source));
        $this->deleteJson(self::URL."/$id")->assertNoContent();
        $this->assertFalse($policy->canSeeDataSource($viewer, $source));
        $this->assertTrue($policy->canSeeDataSource($direct, $source));
        $this->assertTrue($policy->canSeeDataSource($this->owner, $source));
        $this->assertDatabaseCount('group_access_grants', 0);
    }

    public function test_removal_and_sso_deactivation_do_not_restore_group_access_on_rehire(): void
    {
        $viewer = $this->member();
        $id = $this->group([$viewer->ulid]);
        $this->deleteJson("/api/v1/organizations/members/{$viewer->ulid}")->assertNoContent();
        $this->assertDatabaseCount('access_group_members', 0);
        $this->postJson('/api/v1/organizations/members', ['email' => $viewer->email, 'role' => 'viewer'])->assertCreated();
        $this->assertDatabaseCount('access_group_members', 0);
        $this->putJson(self::URL."/$id", ['name' => 'Finance', 'userIds' => [$viewer->ulid]])->assertOk();
        app(Deprovisioner::class)->deactivate($this->organization, $viewer);
        app(Deprovisioner::class)->reactivate($this->organization, $viewer);
        $this->assertDatabaseCount('access_group_members', 0);
    }

    public function test_soft_deletion_purges_resource_group_grants(): void
    {
        $id = $this->group();
        $source = $this->dataSource();
        $this->putJson("/api/v1/datasources/{$source->ulid}/access", ['restricted' => true, 'groupIds' => [$id]])->assertOk();
        $source->delete();
        $this->assertDatabaseCount('group_access_grants', 0);
    }

    public function test_database_rejects_cross_organization_group_membership(): void
    {
        $id = $this->group();
        $group = AccessGroup::where('ulid', $id)->firstOrFail();
        $foreign = User::factory()->create();
        $this->expectException(QueryException::class);
        DB::table('access_group_members')->insert(['organization_id' => $this->organization->id,
            'access_group_id' => $group->id, 'user_id' => $foreign->id]);
    }
}
