<?php

namespace Tests\Feature;

use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Http\Client\ConnectionException;
use Illuminate\Http\Client\Request;
use Illuminate\Support\Facades\Http;
use Tests\TestCase;

/**
 * `/me/llm-keys/{provider}/models` is the server-side catalog proxy: the model
 * combo in the settings UI is populated without the key ever leaving the
 * server. These tests pin the mapping, the cache, and both failure modes.
 */
class ProviderModelCatalogTest extends TestCase
{
    use RefreshDatabase;

    private const KEY = 'sk-or-v1-secret-value-a1b2';

    private function storeKey(string $provider = 'openrouter'): void
    {
        $this->putJson('/api/v1/me/llm-keys/'.$provider, ['key' => self::KEY])->assertOk();
    }

    private function fakeCatalog(): void
    {
        Http::fake([
            'openrouter.ai/api/v1/models' => Http::response([
                'data' => [
                    ['id' => 'minimax/minimax-m2', 'name' => 'MiniMax M2', 'context_length' => 204800],
                    // No `name` and only a nested context length.
                    ['id' => 'anthropic/claude-sonnet-4', 'top_provider' => ['context_length' => 200000]],
                    // Junk rows the mapper must drop.
                    ['name' => 'No id here'],
                ],
            ]),
        ]);
    }

    public function test_openrouter_catalog_is_mapped_and_cached(): void
    {
        $this->actingAsOrgUser();
        $this->storeKey();
        $this->fakeCatalog();

        $response = $this->getJson('/api/v1/me/llm-keys/openrouter/models')->assertOk();

        $this->assertSame([
            ['id' => 'minimax/minimax-m2', 'label' => 'MiniMax M2', 'context' => 204800],
            ['id' => 'anthropic/claude-sonnet-4', 'label' => 'anthropic/claude-sonnet-4', 'context' => 200000],
        ], $response->json('data'));

        $this->assertStringNotContainsString(self::KEY, $response->getContent());

        // Second call is served from the 1h cache — still one upstream request.
        $this->getJson('/api/v1/me/llm-keys/openrouter/models')->assertOk();
        Http::assertSentCount(1);
    }

    public function test_openrouter_request_carries_the_key_and_attribution_headers(): void
    {
        $this->actingAsOrgUser();
        $this->storeKey();
        $this->fakeCatalog();

        $this->getJson('/api/v1/me/llm-keys/openrouter/models')->assertOk();

        Http::assertSent(fn (Request $request): bool => $request->url() === 'https://openrouter.ai/api/v1/models'
            && $request->hasHeader('Authorization', 'Bearer '.self::KEY)
            && $request->hasHeader('HTTP-Referer', (string) config('app.url'))
            && $request->hasHeader('X-Title', 'mad-dash'));
    }

    public function test_models_requires_a_stored_key(): void
    {
        $this->actingAsOrgUser();
        Http::fake();

        // A model-only row must not pass the key gate either.
        $this->putJson('/api/v1/me/llm-keys/openrouter', ['defaultModel' => 'minimax/minimax-m2'])->assertOk();

        $this->getJson('/api/v1/me/llm-keys/openrouter/models')
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'ai.key_required');

        Http::assertNothingSent();
    }

    public function test_upstream_failure_becomes_a_catalog_unavailable_gateway_error(): void
    {
        $this->actingAsOrgUser();
        $this->storeKey();

        Http::fake(['openrouter.ai/*' => Http::response(['error' => 'boom'], 500)]);

        $this->getJson('/api/v1/me/llm-keys/openrouter/models')
            ->assertStatus(502)
            ->assertJsonPath('error.code', 'ai.catalog_unavailable')
            ->assertJsonPath('error.details.reason', 'HTTP 500');
    }

    /**
     * A transport failure quotes the URI it called, and that URI is an
     * operator setting — an internal proxy can carry a token in its query
     * string. Any member managing their own key reaches this endpoint, so the
     * reason is scrubbed before it goes on the wire.
     */
    public function test_a_transport_failure_does_not_publish_the_upstream_url(): void
    {
        $this->actingAsOrgUser();
        $this->storeKey();

        config(['ai.providers.openrouter.url' => 'https://llm-proxy.internal/v1?apikey=super-secret-proxy-token']);
        Http::fake(fn () => throw new ConnectionException(
            'cURL error 6: Could not resolve host: llm-proxy.internal '
            .'for https://llm-proxy.internal/v1/models?apikey=super-secret-proxy-token'
        ));

        $response = $this->getJson('/api/v1/me/llm-keys/openrouter/models')
            ->assertStatus(502)
            ->assertJsonPath('error.code', 'ai.catalog_unavailable');

        $this->assertStringNotContainsString('super-secret-proxy-token', $response->getContent());
        // …and it still says what went wrong.
        $this->assertStringContainsString('ConnectionException', $response->json('error.details.reason'));
        $this->assertStringContainsString('Could not resolve host', $response->json('error.details.reason'));
    }

    public function test_minimax_serves_the_curated_config_list_without_http(): void
    {
        $this->actingAsOrgUser();
        $this->storeKey('minimax');
        Http::fake();

        $response = $this->getJson('/api/v1/me/llm-keys/minimax/models')->assertOk();

        $expected = array_map(
            fn (array $model): array => ['id' => $model['id'], 'label' => $model['label'], 'context' => $model['context']],
            config('mad-dash.ai.minimax_models'),
        );

        $this->assertSame($expected, $response->json('data'));
        $this->assertNotEmpty($expected);
        Http::assertNothingSent();
    }
}
