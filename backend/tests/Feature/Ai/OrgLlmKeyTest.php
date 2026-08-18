<?php

namespace Tests\Feature\Ai;

use App\Models\AiUsageCounter;
use App\Models\Organization;
use App\Models\OrganizationLlmKey;
use App\Services\Ai\ByokKeyService;
use App\Services\Ai\OrgLlmKeyService;
use App\Support\TenantContext;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Tests\TestCase;

/**
 * The ORGANIZATION's LLM key: who may set it, what it funds, and the fact that
 * it never mixes with anybody's personal one.
 *
 * The distinction is a money boundary, so the tests are about money: a studio
 * chat spends the key of the person typing, and the embedded assistant and the
 * scheduled digests spend the organization's. Neither ever falls back to the
 * other, in either direction.
 */
class OrgLlmKeyTest extends TestCase
{
    use RefreshDatabase;

    public function test_only_an_admin_may_read_or_write_the_organization_key(): void
    {
        $this->actingAsOrgUser('editor');

        $this->getJson('/api/v1/ai/org-keys')->assertStatus(403)->assertJsonPath('error.code', 'auth.forbidden');
        $this->putJson('/api/v1/ai/org-keys/openrouter', ['key' => 'sk-or-v1-abc'])->assertStatus(403);
        $this->deleteJson('/api/v1/ai/org-keys/openrouter')->assertStatus(403);
    }

    public function test_an_admin_sees_one_entry_per_provider_and_the_months_usage(): void
    {
        $this->actingAsOrgUser('admin');

        $this->getJson('/api/v1/ai/org-keys')
            ->assertOk()
            ->assertJsonCount(count(OrgLlmKeyService::PROVIDERS), 'data')
            ->assertJsonPath('data.0.hasKey', false)
            ->assertJsonPath('meta.usage.period', AiUsageCounter::period())
            ->assertJsonPath('meta.usage.embedAssistant.used', 0)
            ->assertJsonPath('meta.embedAssistantEnabled', true);
    }

    public function test_the_key_is_stored_encrypted_and_only_its_suffix_comes_back(): void
    {
        $this->actingAsOrgUser('admin');

        $response = $this->putJson('/api/v1/ai/org-keys/openrouter', [
            'key' => 'sk-or-v1-super-secret-9zzz',
            'defaultModel' => 'minimax/minimax-m2',
        ])->assertOk();

        $this->assertStringNotContainsString('super-secret', $response->getContent());
        $this->assertSame('9zzz', $response->json('data.0.keySuffix'));
        $this->assertTrue($response->json('data.0.hasKey'));

        $row = OrganizationLlmKey::query()->firstOrFail();
        $this->assertNotSame('sk-or-v1-super-secret-9zzz', $row->encrypted_key);
        $this->assertSame($this->user->id, $row->updated_by);
        $this->assertSame(
            'sk-or-v1-super-secret-9zzz',
            app(OrgLlmKeyService::class)->get($this->organization->id, 'openrouter'),
        );
    }

    public function test_an_unknown_provider_is_refused_with_the_supported_list(): void
    {
        $this->actingAsOrgUser('admin');

        $this->putJson('/api/v1/ai/org-keys/anthropic', ['key' => 'sk-ant-123456789'])
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'ai.provider_invalid')
            ->assertJsonPath('error.details.supported', OrgLlmKeyService::PROVIDERS);
    }

    public function test_deleting_the_key_removes_the_row(): void
    {
        $this->actingAsOrgUser('admin');
        app(OrgLlmKeyService::class)->set($this->organization, 'openrouter', 'sk-or-v1-abcdefgh');

        $this->deleteJson('/api/v1/ai/org-keys/openrouter')->assertNoContent();

        $this->assertDatabaseCount('organization_llm_keys', 0);
    }

    public function test_a_personal_key_and_an_organization_key_never_see_each_other(): void
    {
        $this->actingAsOrgUser('admin');

        app(ByokKeyService::class)->set($this->user, 'openrouter', 'sk-personal-1111');
        app(OrgLlmKeyService::class)->set($this->organization, 'openrouter', 'sk-org-2222');

        $this->assertSame('sk-personal-1111', app(ByokKeyService::class)->get($this->user, 'openrouter'));
        $this->assertSame('sk-org-2222', app(OrgLlmKeyService::class)->get($this->organization->id, 'openrouter'));

        // Removing the organization key leaves the personal one alone.
        app(OrgLlmKeyService::class)->forget($this->organization, 'openrouter');
        $this->assertSame('sk-personal-1111', app(ByokKeyService::class)->get($this->user, 'openrouter'));
        $this->assertNull(app(OrgLlmKeyService::class)->get($this->organization->id, 'openrouter'));
    }

    public function test_one_organizations_key_is_invisible_to_another(): void
    {
        $this->actingAsOrgUser('admin');
        app(OrgLlmKeyService::class)->set($this->organization, 'openrouter', 'sk-org-alpha-1111');

        $other = Organization::create(['name' => 'Rival', 'slug' => 'rival-'.fake()->unique()->lexify('????')]);
        app(TenantContext::class)->set($other);

        $this->assertNull(app(OrgLlmKeyService::class)->get($other->id, 'openrouter'));
        $this->assertNull(app(OrgLlmKeyService::class)->resolveProvider($other->id));
    }

    public function test_a_model_only_row_does_not_count_as_a_configured_key(): void
    {
        $this->actingAsOrgUser('admin');

        $this->putJson('/api/v1/ai/org-keys/openrouter', ['defaultModel' => 'minimax/minimax-m2'])->assertOk();

        $service = app(OrgLlmKeyService::class);
        $this->assertFalse($service->has($this->organization->id, 'openrouter'));
        $this->assertNull($service->resolveProvider($this->organization->id));
        $this->assertSame('minimax/minimax-m2', $service->model($this->organization->id, 'openrouter'));
    }
}
