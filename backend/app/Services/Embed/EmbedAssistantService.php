<?php

namespace App\Services\Embed;

use App\Ai\Embed\EmbedAssistant;
use App\Ai\Embed\ScopedWidgetReader;
use App\Exceptions\ApiException;
use App\Models\AiUsageCounter;
use App\Services\Ai\AiBudget;
use App\Services\Ai\OrgLlmKeyService;
use App\Services\Observability\ExceptionSummary;
use App\Services\Widgets\WidgetRenderer;
use App\Support\EmbedContext;
use App\Support\ErrorCodes;
use App\Support\PublicLinkContext;
use Illuminate\Support\Facades\Log;
use Throwable;

/**
 * One question, answered inside an embedded dashboard or a public link.
 *
 * The order of the gates is the point: enablement, then availability, then
 * cost, and only then a provider call. Everything that can refuse for free
 * refuses before anything is spent — the organization is paying for its own
 * customers' curiosity, and a misconfigured integration must not be able to
 * bill it.
 *
 *   1. Is the assistant enabled AT ALL on this install (config) and on THIS
 *      credential (the token's `ai` claim / the link's `ai_enabled`)? Both
 *      default to the safe answer for the per-credential half: off.
 *   2. Does the organization fund a key? The end customer has none by
 *      definition — this is the explicit cost boundary. No key, no assistant;
 *      never a silent fallback to some user's personal credits.
 *   3. Per-credential and per-organization burst limits, then the monthly cap.
 *      The cap is its own error code so the embed can render a real "limite
 *      atingido" state instead of a generic failure.
 *   4. The turn itself, then the counter, incremented only on success.
 *
 * The answer is asserted SQL-free before it is returned, on top of the same
 * assertion each tool result already passes.
 */
class EmbedAssistantService
{
    private const SURFACE = AiUsageCounter::SURFACE_EMBED_ASSISTANT;

    public function __construct(
        private readonly EmbedAssistantScopeFactory $scopes,
        private readonly ScopedWidgetReader $reader,
        private readonly OrgLlmKeyService $keys,
        private readonly AiBudget $budget,
    ) {}

    /**
     * Answer one question within a scope already built from the credential.
     *
     * @return array{answer: string, usage: array{used: int, limit: int, remaining: int}}
     */
    public function ask(EmbedAssistantScope $scope, bool $credentialEnabled, string $question): array
    {
        $this->assertEnabled($credentialEnabled);

        $question = $this->normalizeQuestion($question);

        $provider = $this->keys->resolveProvider($scope->organizationId);

        if ($provider === null) {
            throw new ApiException(
                ErrorCodes::AI_EMBED_UNAVAILABLE,
                'The assistant is not available on this dashboard.',
                503,
            );
        }

        $this->assertWithinBudget($scope);

        $key = $this->keys->get($scope->organizationId, $provider);

        if ($key === null) {
            throw new ApiException(
                ErrorCodes::AI_EMBED_UNAVAILABLE,
                'The assistant is not available on this dashboard.',
                503,
            );
        }

        // Drivers read the key when the provider is resolved, inside prompt().
        // Set for THIS request only — never written to env, never shared.
        config(["ai.providers.{$provider}.key" => $key]);

        try {
            $response = (new EmbedAssistant($scope, $this->reader))->prompt(
                $question,
                provider: $provider,
                model: $this->keys->model($scope->organizationId, $provider),
            );
        } catch (Throwable $exception) {
            // The upstream message can name the model, the account and the
            // organization's own key state. None of that belongs in a reply
            // rendered inside someone else's product.
            Log::warning('mad-dash: embedded assistant turn failed', ExceptionSummary::context($exception) + [
                'organization' => $scope->organizationId,
                'dashboard' => $scope->dashboardUlid,
                'channel' => $scope->channel,
            ]);

            throw new ApiException(
                ErrorCodes::AI_EMBED_UNAVAILABLE,
                'The assistant could not answer right now.',
                503,
            );
        }

        $this->budget->record($scope->organizationId, self::SURFACE, $response->usage);

        $payload = [
            'answer' => trim($response->text),
            'usage' => $this->usageView($scope),
        ];

        // Belt and braces: the tools already assert this on every result.
        WidgetRenderer::assertNoSqlKey($payload);

        return $payload;
    }

    public function forEmbed(EmbedContext $context): EmbedAssistantScope
    {
        return $this->scopes->forEmbed($context);
    }

    public function forPublicLink(PublicLinkContext $context): EmbedAssistantScope
    {
        return $this->scopes->forPublicLink($context);
    }

    /** The month's counters as the embed UI shows them. */
    public function usageView(EmbedAssistantScope $scope): array
    {
        $limit = $this->monthlyLimit();
        $monthly = $this->budget->monthly($scope->organizationId, self::SURFACE, $limit);

        return [
            'used' => $monthly['used'],
            'limit' => $limit,
            'remaining' => $limit <= 0 ? -1 : $monthly['remaining'],
        ];
    }

    private function assertEnabled(bool $credentialEnabled): void
    {
        $installEnabled = (bool) config('mad-dash.ai.embed.enabled', true);

        if (! $installEnabled || ! $credentialEnabled) {
            throw new ApiException(
                ErrorCodes::AI_EMBED_DISABLED,
                'The assistant is not enabled for this dashboard.',
                403,
            );
        }
    }

    private function assertWithinBudget(EmbedAssistantScope $scope): void
    {
        $perCredential = (int) config('mad-dash.ai.embed.per_credential_per_minute', 5);
        $perOrg = (int) config('mad-dash.ai.embed.per_org_per_minute', 60);

        $retryAfter = $this->budget->throttle($scope->rateKey, $perCredential)
            ?? $this->budget->throttle('org:'.$scope->organizationId, $perOrg);

        if ($retryAfter !== null) {
            throw new ApiException(
                ErrorCodes::RATE_LIMIT_EXCEEDED,
                'Too many questions in a short time. Try again in a moment.',
                429,
                ['retryAfter' => $retryAfter],
            );
        }

        $limit = $this->monthlyLimit();

        if ($this->budget->monthlyCapReached($scope->organizationId, self::SURFACE, $limit)) {
            throw new ApiException(
                ErrorCodes::AI_EMBED_LIMIT_REACHED,
                'This dashboard has reached its monthly assistant limit.',
                429,
                ['limit' => $limit, 'period' => AiUsageCounter::period()],
            );
        }
    }

    private function monthlyLimit(): int
    {
        return (int) config('mad-dash.ai.embed.monthly_questions', 1000);
    }

    private function normalizeQuestion(string $question): string
    {
        $question = trim($question);
        $max = max(20, (int) config('mad-dash.ai.embed.max_question', 500));

        if ($question === '') {
            throw new ApiException(
                ErrorCodes::VALIDATION_FAILED,
                'Ask a question.',
                422,
                ['field' => 'q'],
            );
        }

        return mb_substr($question, 0, $max);
    }
}
