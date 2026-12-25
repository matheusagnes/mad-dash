<?php

namespace Tests\Feature;

use App\Models\Dashboard;
use App\Models\Organization;
use App\Models\User;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Tests\TestCase;

/** Everyday endpoints the rest of the suite only reaches through their errors. */
class SessionAndSharingTest extends TestCase
{
    use RefreshDatabase;

    public function test_logout_revokes_only_the_token_that_was_used(): void
    {
        $user = User::factory()->create();
        $used = $user->createToken('studio')->plainTextToken;
        $other = $user->createToken('phone')->plainTextToken;

        $this->withToken($used)->postJson('/api/v1/auth/logout')->assertNoContent();

        $this->app['auth']->forgetGuards();
        $this->withToken($used)->getJson('/api/v1/auth/me')->assertUnauthorized();
        $this->app['auth']->forgetGuards();
        $this->withToken($other)->getJson('/api/v1/auth/me')->assertOk();
    }

    public function test_switching_organization_persists_and_requires_an_active_membership(): void
    {
        $user = $this->actingAsOrgUser('viewer');
        $second = Organization::create(['name' => 'Second', 'slug' => 'second']);
        $second->users()->attach($user->id, ['role' => 'editor', 'joined_at' => now()]);
        $foreign = Organization::create(['name' => 'Foreign', 'slug' => 'foreign']);

        $this->postJson('/api/v1/organizations/switch', ['organization' => $second->ulid])
            ->assertOk()->assertJsonPath('data.ulid', $second->ulid);
        $this->assertSame($second->id, $user->refresh()->current_organization_id);

        $this->postJson('/api/v1/organizations/switch', ['organization' => $foreign->ulid])->assertNotFound();

        $second->users()->updateExistingPivot($user->id, ['deactivated_at' => now()]);
        $this->postJson('/api/v1/organizations/switch', ['organization' => $second->ulid])->assertNotFound();
        // Leaving the chosen organization is not leaving the others.
        $this->getJson('/api/v1/organizations/current')->assertOk()
            ->assertJsonPath('data.ulid', $this->organization->ulid);
    }

    public function test_members_are_listed_with_their_role_and_without_deactivated_ones(): void
    {
        $owner = $this->actingAsOrgUser();
        $gone = User::factory()->create();
        $this->organization->users()->attach($gone->id, ['role' => 'editor', 'joined_at' => now(), 'deactivated_at' => now()]);

        $this->getJson('/api/v1/organizations/members')
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.ulid', $owner->ulid)
            ->assertJsonPath('data.0.role', 'owner')
            ->assertJsonMissingPath('data.0.password');
    }

    public function test_dashboard_sharing_can_be_opened_restricted_to_origins_and_closed(): void
    {
        $this->actingAsOrgUser('editor');
        $url = '/api/v1/dashboards/'.Dashboard::create(['name' => 'Sales', 'slug' => 'sales'])->ulid.'/share';

        $this->getJson($url)->assertOk()
            ->assertJsonPath('data.orgShare', false)->assertJsonPath('data.embedOrigins', []);

        $this->putJson($url, ['orgShare' => true, 'embedOrigins' => ['https://APP.example.test/', 'https://app.example.test']])
            ->assertStatus(422); // a path, even a bare slash, is not an origin

        $this->putJson($url, ['orgShare' => true, 'embedOrigins' => ['https://APP.example.test', 'https://app.example.test']])
            ->assertOk()
            ->assertJsonPath('data.orgShare', true)
            ->assertJsonPath('data.embedOrigins', ['https://app.example.test']);

        $this->putJson($url, ['orgShare' => false, 'embedOrigins' => []])->assertOk();
        $this->getJson($url)->assertOk()
            ->assertJsonPath('data.orgShare', false)->assertJsonPath('data.embedOrigins', []);
    }

    public function test_another_organizations_dashboard_cannot_be_shared(): void
    {
        $this->actingAsOrgUser('editor');
        $theirs = Dashboard::create(['name' => 'Theirs', 'slug' => 'theirs']);
        $this->actingAsOrgUser('editor');

        $this->putJson("/api/v1/dashboards/{$theirs->ulid}/share", ['orgShare' => true])->assertNotFound();
    }
}
