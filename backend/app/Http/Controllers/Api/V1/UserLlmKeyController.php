<?php

namespace App\Http\Controllers\Api\V1;

use App\Exceptions\ApiException;
use App\Http\Controllers\ApiController;
use App\Services\Ai\ByokKeyService;
use App\Services\Ai\ProviderModelCatalog;
use App\Support\ErrorCodes;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

/**
 * BYOK settings for the Studio AI assistant. These endpoints hang off `/me`
 * because the key belongs to the USER, not to the current organization — no
 * `org` middleware, no tenant scope.
 *
 * The stored key is write-only: nothing here ever echoes it back, only the
 * four-character suffix. The models endpoint is a server-side proxy for the
 * same reason — the browser gets the catalog without ever holding the key.
 */
class UserLlmKeyController extends ApiController
{
    public function __construct(
        private readonly ByokKeyService $keys,
        private readonly ProviderModelCatalog $catalog,
    ) {}

    /** One entry per supported provider, configured or not. */
    public function index(Request $request): JsonResponse
    {
        return $this->ok($this->keys->summaries($request->user()));
    }

    public function update(Request $request, string $provider): JsonResponse
    {
        $this->assertProvider($provider);

        // Either field alone is a valid update; sending neither is not (it
        // would only create an empty row).
        $data = $request->validate([
            'key' => ['required_without:defaultModel', 'nullable', 'string', 'min:8', 'max:400'],
            'defaultModel' => ['required_without:key', 'nullable', 'string', 'max:120'],
        ]);

        $user = $request->user();

        $this->keys->set(
            $user,
            $provider,
            $data['key'] ?? null,
            // Absent means "keep"; an explicit null or "" clears the model —
            // hence array_key_exists rather than ??.
            array_key_exists('defaultModel', $data) ? (string) $data['defaultModel'] : null,
        );

        return $this->ok($this->keys->summary($user, $provider));
    }

    public function destroy(Request $request, string $provider): JsonResponse
    {
        $this->assertProvider($provider);

        $this->keys->forget($request->user(), $provider);

        return $this->noContent();
    }

    /** Provider model catalog fetched with the user's key, never exposing it. */
    public function models(Request $request, string $provider): JsonResponse
    {
        $this->assertProvider($provider);

        $key = $this->keys->get($request->user(), $provider);

        if ($key === null) {
            throw new ApiException(
                ErrorCodes::AI_KEY_REQUIRED,
                'No api key stored for provider '.$provider.'.',
                422,
                ['provider' => $provider],
            );
        }

        return $this->ok($this->catalog->list($provider, $key));
    }

    private function assertProvider(string $provider): void
    {
        if (! ByokKeyService::supports($provider)) {
            throw new ApiException(
                ErrorCodes::AI_PROVIDER_INVALID,
                'Unknown AI provider.',
                422,
                ['provider' => $provider, 'supported' => ByokKeyService::PROVIDERS],
            );
        }
    }
}
