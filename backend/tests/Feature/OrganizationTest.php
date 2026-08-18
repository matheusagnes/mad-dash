<?php

namespace Tests\Feature;

use App\Models\Organization;
use App\Models\User;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Tests\TestCase;

class OrganizationTest extends TestCase
{
    use RefreshDatabase;

    public function test_current_returns_active_organization(): void
    {
        $this->actingAsOrgUser('owner');

        $this->getJson('/api/v1/organizations/current')
            ->assertOk()
            ->assertJsonPath('data.name', 'Acme');
    }

    public function test_viewer_cannot_update_organization(): void
    {
        $this->actingAsOrgUser('viewer');

        $this->patchJson('/api/v1/organizations/current', ['name' => 'New'])
            ->assertStatus(403)
            ->assertJsonPath('error.code', 'auth.forbidden');
    }

    public function test_admin_can_manage_members(): void
    {
        $this->actingAsOrgUser('admin');
        $other = User::factory()->create(['email' => 'member@example.com']);

        $this->postJson('/api/v1/organizations/members', [
            'email' => 'member@example.com', 'role' => 'editor',
        ])->assertStatus(201);

        $this->patchJson("/api/v1/organizations/members/{$other->ulid}", ['role' => 'viewer'])
            ->assertOk()
            ->assertJsonPath('data.role', 'viewer');

        $this->deleteJson("/api/v1/organizations/members/{$other->ulid}")
            ->assertStatus(204);
    }

    public function test_x_organization_header_scopes_to_membership_only(): void
    {
        $this->actingAsOrgUser('owner');
        $foreign = Organization::create(['name' => 'Other', 'slug' => 'other-org']);

        $this->getJson('/api/v1/organizations/current', ['X-Organization' => $foreign->ulid])
            ->assertStatus(404)
            ->assertJsonPath('error.code', 'resource.not_found');
    }

    public function test_owner_cannot_be_removed(): void
    {
        $this->actingAsOrgUser('admin');
        $owner = User::factory()->create();
        $this->organization->users()->attach($owner->id, ['role' => 'owner', 'joined_at' => now()]);

        $this->deleteJson("/api/v1/organizations/members/{$owner->ulid}")
            ->assertStatus(403);
    }
}
