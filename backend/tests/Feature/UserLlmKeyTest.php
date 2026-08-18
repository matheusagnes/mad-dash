<?php

namespace Tests\Feature;

use App\Models\User;
use App\Models\UserLlmKey;
use App\Services\Ai\ByokKeyService;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Support\Facades\Crypt;
use Tests\TestCase;

/**
 * BYOK settings endpoints. The contract these tests defend: the raw api key
 * goes in and never comes back out — only a four-character suffix does.
 */
class UserLlmKeyTest extends TestCase
{
    use RefreshDatabase;

    private const KEY = 'sk-or-v1-secret-value-a1b2';

    public function test_index_lists_every_supported_provider_even_when_unconfigured(): void
    {
        $this->actingAsOrgUser();

        $response = $this->getJson('/api/v1/me/llm-keys')->assertOk();

        $this->assertSame(
            ByokKeyService::PROVIDERS,
            array_column($response->json('data'), 'provider'),
        );
        $this->assertSame([false, false], array_column($response->json('data'), 'hasKey'));
        $this->assertSame(['', ''], array_column($response->json('data'), 'keySuffix'));
    }

    public function test_index_requires_authentication(): void
    {
        $this->getJson('/api/v1/me/llm-keys')
            ->assertStatus(401)
            ->assertJsonPath('error.code', 'auth.unauthenticated');
    }

    public function test_storing_a_key_returns_only_its_suffix_and_never_the_key(): void
    {
        $this->actingAsOrgUser();

        $response = $this->putJson('/api/v1/me/llm-keys/openrouter', ['key' => self::KEY])
            ->assertOk()
            ->assertJsonPath('data.provider', 'openrouter')
            ->assertJsonPath('data.hasKey', true)
            ->assertJsonPath('data.keySuffix', 'a1b2');

        $this->assertStringNotContainsString(self::KEY, $response->getContent());
        // The stored value is ciphertext, not the key.
        $this->assertStringNotContainsString(
            self::KEY,
            (string) UserLlmKey::query()->value('encrypted_key'),
        );
        $this->assertSame(self::KEY, Crypt::decryptString((string) UserLlmKey::query()->value('encrypted_key')));

        // …and it is still absent from every later read.
        $list = $this->getJson('/api/v1/me/llm-keys')->assertOk();
        $this->assertStringNotContainsString(self::KEY, $list->getContent());
        $this->assertSame('a1b2', $list->json('data.0.keySuffix'));
    }

    public function test_updating_only_the_model_keeps_the_stored_key(): void
    {
        $this->actingAsOrgUser();

        $this->putJson('/api/v1/me/llm-keys/openrouter', ['key' => self::KEY])->assertOk();

        $this->putJson('/api/v1/me/llm-keys/openrouter', ['defaultModel' => 'minimax/minimax-m2'])
            ->assertOk()
            ->assertJsonPath('data.hasKey', true)
            ->assertJsonPath('data.keySuffix', 'a1b2')
            ->assertJsonPath('data.defaultModel', 'minimax/minimax-m2');
    }

    public function test_a_model_can_be_chosen_before_a_key_exists(): void
    {
        $this->actingAsOrgUser();

        $this->putJson('/api/v1/me/llm-keys/minimax', ['defaultModel' => 'MiniMax-M2'])
            ->assertOk()
            ->assertJsonPath('data.hasKey', false)
            ->assertJsonPath('data.defaultModel', 'MiniMax-M2');
    }

    public function test_update_rejects_an_empty_body(): void
    {
        $this->actingAsOrgUser();

        $this->putJson('/api/v1/me/llm-keys/openrouter', [])
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'validation.failed');

        $this->assertDatabaseCount('user_llm_keys', 0);
    }

    public function test_delete_removes_the_stored_key(): void
    {
        $this->actingAsOrgUser();

        $this->putJson('/api/v1/me/llm-keys/openrouter', ['key' => self::KEY])->assertOk();

        $this->deleteJson('/api/v1/me/llm-keys/openrouter')->assertStatus(204);

        $this->assertDatabaseCount('user_llm_keys', 0);
        $this->getJson('/api/v1/me/llm-keys')->assertOk()->assertJsonPath('data.0.hasKey', false);
    }

    public function test_unknown_provider_is_rejected_on_every_verb(): void
    {
        $this->actingAsOrgUser();

        foreach ([
            fn () => $this->putJson('/api/v1/me/llm-keys/anthropic', ['key' => self::KEY]),
            fn () => $this->deleteJson('/api/v1/me/llm-keys/anthropic'),
            fn () => $this->getJson('/api/v1/me/llm-keys/anthropic/models'),
        ] as $call) {
            $call()
                ->assertStatus(422)
                ->assertJsonPath('error.code', 'ai.provider_invalid')
                ->assertJsonPath('error.details.supported', ByokKeyService::PROVIDERS);
        }
    }

    public function test_keys_are_scoped_to_the_user_not_the_organization(): void
    {
        $this->actingAsOrgUser();
        $this->putJson('/api/v1/me/llm-keys/openrouter', ['key' => self::KEY])->assertOk();

        // A second member of the same organization sees nothing.
        $other = User::factory()->create(['current_organization_id' => $this->organization->id]);
        $this->organization->users()->attach($other->id, ['role' => 'owner', 'joined_at' => now()]);

        $this->actingAs($other)
            ->getJson('/api/v1/me/llm-keys')
            ->assertOk()
            ->assertJsonPath('data.0.hasKey', false);
    }
}
