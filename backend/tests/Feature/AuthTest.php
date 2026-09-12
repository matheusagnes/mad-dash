<?php

namespace Tests\Feature;

use App\Models\User;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Tests\TestCase;

class AuthTest extends TestCase
{
    use RefreshDatabase;

    public function test_register_creates_user_organization_and_token(): void
    {
        $response = $this->postJson('/api/v1/auth/register', [
            'name' => 'Ana',
            'email' => 'ana@example.com',
            'password' => 'secret-password',
            'organizationName' => 'Ana Corp',
        ]);

        $response->assertStatus(201)
            ->assertJsonStructure(['data' => ['token', 'tokenType', 'user' => ['ulid', 'name', 'email']]]);

        $this->assertDatabaseHas('organizations', ['name' => 'Ana Corp']);
        $this->assertDatabaseHas('organization_user', ['role' => 'owner']);
    }

    public function test_login_rejects_bad_credentials_with_envelope(): void
    {
        User::factory()->create(['email' => 'x@example.com']);

        $this->postJson('/api/v1/auth/login', ['email' => 'x@example.com', 'password' => 'wrong'])
            ->assertStatus(401)
            ->assertJsonPath('error.code', 'auth.unauthenticated');
    }

    public function test_login_returns_token(): void
    {
        config()->set('mad-dash.auth.registration_enabled', false);
        User::factory()->create(['email' => 'y@example.com', 'password' => 'secret-password']);

        $this->postJson('/api/v1/auth/login', ['email' => 'y@example.com', 'password' => 'secret-password'])
            ->assertOk()
            ->assertJsonStructure(['data' => ['token', 'user']]);
    }

    public function test_registration_can_be_disabled_without_creating_users_workspaces_or_tokens(): void
    {
        config()->set('mad-dash.auth.registration_enabled', false);
        $this->getJson('/api/v1/auth/sso-config')->assertOk()->assertJsonPath('data.registrationEnabled', false);
        $this->postJson('/api/v1/auth/register', [
            'name' => 'Ana', 'email' => 'ana@example.test', 'password' => 'secret-password', 'organizationName' => 'Ana Corp',
        ])->assertForbidden()->assertJsonPath('error.code', 'auth.registration_closed');
        $this->assertDatabaseCount('users', 0);
        $this->assertDatabaseCount('organizations', 0);
        $this->assertDatabaseCount('personal_access_tokens', 0);
    }

    public function test_validation_errors_use_rule_keys(): void
    {
        $this->postJson('/api/v1/auth/register', ['email' => 'nope'])
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'validation.failed')
            ->assertJsonPath('error.details.name.0', 'required');
    }

    public function test_me_requires_auth(): void
    {
        $this->getJson('/api/v1/auth/me')
            ->assertStatus(401)
            ->assertJsonPath('error.code', 'auth.unauthenticated');
    }
}
