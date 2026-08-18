<?php

namespace Tests\Unit\Ai;

use App\Models\User;
use App\Models\UserLlmKey;
use App\Services\Ai\ByokKeyService;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Tests\TestCase;

class ByokKeyServiceTest extends TestCase
{
    use RefreshDatabase;

    private ByokKeyService $service;

    private User $owner;

    protected function setUp(): void
    {
        parent::setUp();

        $this->service = new ByokKeyService;
        $this->owner = User::factory()->create();
    }

    public function test_key_survives_an_encrypt_decrypt_roundtrip(): void
    {
        $this->service->set($this->owner, 'openrouter', 'sk-or-v1-round-trip-9zx8');

        $this->assertSame('sk-or-v1-round-trip-9zx8', $this->service->get($this->owner, 'openrouter'));
        $this->assertTrue($this->service->has($this->owner, 'openrouter'));
        $this->assertSame('9zx8', UserLlmKey::query()->value('key_suffix'));
    }

    public function test_corrupted_ciphertext_is_treated_as_no_key(): void
    {
        $this->service->set($this->owner, 'openrouter', 'sk-or-v1-round-trip-9zx8');

        // What a rotated APP_KEY looks like from here: unreadable payload.
        UserLlmKey::query()->update(['encrypted_key' => 'not-a-valid-payload']);

        $this->assertNull($this->service->get($this->owner, 'openrouter'));
        // The row still exists, so `has()` stays true — only the read fails.
        $this->assertTrue($this->service->has($this->owner, 'openrouter'));
        $this->assertTrue($this->service->summary($this->owner, 'openrouter')['hasKey']);
    }

    public function test_a_model_only_row_does_not_count_as_having_a_key(): void
    {
        $this->service->set($this->owner, 'minimax', null, 'MiniMax-M2');

        $this->assertFalse($this->service->has($this->owner, 'minimax'));
        $this->assertNull($this->service->get($this->owner, 'minimax'));
        $this->assertSame('MiniMax-M2', $this->service->defaultModel($this->owner, 'minimax'));
        $this->assertFalse($this->service->summary($this->owner, 'minimax')['hasKey']);
    }

    public function test_set_updates_key_and_model_independently(): void
    {
        $this->service->set($this->owner, 'openrouter', 'sk-first-value-1111');
        $this->service->set($this->owner, 'openrouter', null, 'minimax/minimax-m2');

        $this->assertSame('sk-first-value-1111', $this->service->get($this->owner, 'openrouter'));
        $this->assertSame('minimax/minimax-m2', $this->service->defaultModel($this->owner, 'openrouter'));

        $this->service->set($this->owner, 'openrouter', 'sk-second-value-2222');

        $this->assertSame('sk-second-value-2222', $this->service->get($this->owner, 'openrouter'));
        $this->assertSame('minimax/minimax-m2', $this->service->defaultModel($this->owner, 'openrouter'));
        $this->assertSame('2222', UserLlmKey::query()->value('key_suffix'));
        $this->assertDatabaseCount('user_llm_keys', 1);
    }

    public function test_an_empty_model_clears_the_stored_one(): void
    {
        $this->service->set($this->owner, 'openrouter', null, 'minimax/minimax-m2');
        $this->service->set($this->owner, 'openrouter', null, '');

        $this->assertNull($this->service->defaultModel($this->owner, 'openrouter'));
    }

    public function test_forget_removes_the_row_and_keys_are_per_user(): void
    {
        $other = User::factory()->create();

        $this->service->set($this->owner, 'openrouter', 'sk-mine-0001');
        $this->service->set($other, 'openrouter', 'sk-theirs-0002');

        $this->service->forget($this->owner, 'openrouter');

        $this->assertFalse($this->service->has($this->owner, 'openrouter'));
        $this->assertSame('sk-theirs-0002', $this->service->get($other, 'openrouter'));
    }

    public function test_summaries_cover_every_supported_provider(): void
    {
        $this->service->set($this->owner, 'openrouter', 'sk-or-v1-summary-4321');

        $summaries = $this->service->summaries($this->owner);

        $this->assertSame(ByokKeyService::PROVIDERS, array_column($summaries, 'provider'));
        $this->assertSame([true, false], array_column($summaries, 'hasKey'));
        $this->assertSame(['4321', ''], array_column($summaries, 'keySuffix'));
        // Nothing in the summary resembles the key itself.
        $this->assertStringNotContainsString('sk-or-v1-summary-4321', json_encode($summaries));
    }
}
