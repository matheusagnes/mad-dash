<?php

namespace App\Http\Controllers\Api\V1;

use App\Exceptions\ApiException;
use App\Http\Controllers\ApiController;
use App\Models\AiUsageCounter;
use App\Services\Ai\AiBudget;
use App\Services\Ai\OrgLlmKeyService;
use App\Support\ErrorCodes;
use App\Support\TenantContext;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

/**
 * The ORGANIZATION's LLM key — admin only.
 *
 * The twin of {@see UserLlmKeyController}, and separate from it on purpose:
 * that one configures what the person typing pays with, this one configures
 * what the organization pays for its customers. The endpoints therefore live
 * under `/ai/org-keys` behind `org` + `org.role:admin`, not under `/me`.
 *
 * `index` also reports the month's spend, because "which key funds this" and
 * "how much of the cap is gone" are the same question for whoever is looking:
 * an admin enabling the embedded assistant needs both numbers on one screen.
 *
 * The key itself is write-only here as everywhere — only the suffix is echoed.
 */
class OrgLlmKeyController extends ApiController
{
    public function __construct(
        private readonly OrgLlmKeyService $keys,
        private readonly AiBudget $budget,
        private readonly TenantContext $tenant,
    ) {}

    public function index(Request $request): JsonResponse
    {
        $organization = $this->tenant->organization();

        $limit = (int) config('mad-dash.ai.embed.monthly_questions', 1000);
        $embed = $this->budget->monthly(
            $this->tenant->organizationId(),
            AiUsageCounter::SURFACE_EMBED_ASSISTANT,
            $limit,
        );
        $digest = $this->budget->monthly(
            $this->tenant->organizationId(),
            AiUsageCounter::SURFACE_DIGEST,
            0,
        );

        return $this->ok(
            $this->keys->summaries($organization),
            [
                'usage' => [
                    'period' => $embed['period'],
                    'embedAssistant' => [
                        'used' => $embed['used'],
                        'limit' => $limit,
                        'remaining' => $limit <= 0 ? -1 : $embed['remaining'],
                    ],
                    'digest' => ['used' => $digest['used']],
                ],
                'embedAssistantEnabled' => (bool) config('mad-dash.ai.embed.enabled', true),
            ],
        );
    }

    public function update(Request $request, string $provider): JsonResponse
    {
        $this->assertProvider($provider);

        $data = $request->validate([
            'key' => ['required_without:defaultModel', 'nullable', 'string', 'min:8', 'max:400'],
            'defaultModel' => ['required_without:key', 'nullable', 'string', 'max:120'],
        ]);

        $organization = $this->tenant->organization();

        $this->keys->set(
            $organization,
            $provider,
            $data['key'] ?? null,
            // Absent means "keep"; an explicit null or "" clears the model.
            array_key_exists('defaultModel', $data) ? (string) $data['defaultModel'] : null,
            $request->user(),
        );

        return $this->ok($this->keys->summaries($organization));
    }

    public function destroy(Request $request, string $provider): JsonResponse
    {
        $this->assertProvider($provider);

        $this->keys->forget($this->tenant->organization(), $provider);

        return $this->noContent();
    }

    private function assertProvider(string $provider): void
    {
        if (! OrgLlmKeyService::supports($provider)) {
            throw new ApiException(
                ErrorCodes::AI_PROVIDER_INVALID,
                'Unknown AI provider.',
                422,
                ['provider' => $provider, 'supported' => OrgLlmKeyService::PROVIDERS],
            );
        }
    }
}
