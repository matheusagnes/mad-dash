<?php

namespace App\Ai\Insights;

use App\Models\AiUsageCounter;
use App\Services\Ai\AiBudget;
use App\Services\Ai\OrgLlmKeyService;
use App\Services\Observability\ExceptionSummary;
use Illuminate\Support\Facades\Log;
use Throwable;

/**
 * Turns measured findings into a paragraph — and returns null the moment it
 * cannot, which is the point.
 *
 * The insight digest is designed so this class is OPTIONAL. It is called after
 * the detector has already produced everything the email will print; if there
 * is no organization key, if the provider is down, if the call times out or if
 * it comes back empty, the digest still goes out with its findings and its
 * numbers. Nothing downstream branches on "did the AI work?" beyond showing or
 * not showing a paragraph.
 *
 * Cost is the organization's, like the embedded assistant's, and lands on the
 * same monthly counter under its own surface so a host can see what the
 * digests cost separately from what their customers' questions cost.
 */
class DigestNarrator
{
    public function __construct(
        private readonly OrgLlmKeyService $keys,
        private readonly AiBudget $budget,
    ) {}

    /** Is a narration even possible for this organization? */
    public function available(int $organizationId): bool
    {
        return (bool) config('mad-dash.ai.digest.enabled', true)
            && $this->keys->resolveProvider($organizationId) !== null;
    }

    /**
     * The narrative, or null. Never throws: a digest must not fail because a
     * provider did.
     *
     * @param  list<array<string, mixed>>  $findings
     * @param  list<array<string, mixed>>  $drills
     */
    public function narrate(int $organizationId, string $dashboardName, array $findings, array $drills): ?string
    {
        if ($findings === [] || ! $this->available($organizationId)) {
            return null;
        }

        $provider = $this->keys->resolveProvider($organizationId);
        $key = $provider === null ? null : $this->keys->get($organizationId, $provider);

        if ($provider === null || $key === null) {
            return null;
        }

        config(["ai.providers.{$provider}.key" => $key]);

        try {
            $response = (new InsightAgent)->prompt(
                $this->payload($dashboardName, $findings, $drills),
                provider: $provider,
                model: $this->keys->model($organizationId, $provider),
            );
        } catch (Throwable $exception) {
            Log::warning('mad-dash: insight digest narration failed', ExceptionSummary::context($exception) + [
                'organization' => $organizationId,
            ]);

            return null;
        }

        $this->budget->record($organizationId, AiUsageCounter::SURFACE_DIGEST, $response->usage);

        $text = trim($response->text);

        return $text === '' ? null : $text;
    }

    /**
     * The prompt body: the findings and drills as JSON, capped.
     *
     * Only the measured fields travel — no widget ulids, no dashboard ids, no
     * spec, no SQL. There is nothing here for a model to leak because there is
     * nothing here but numbers and the names a viewer already sees.
     *
     * @param  list<array<string, mixed>>  $findings
     * @param  list<array<string, mixed>>  $drills
     */
    private function payload(string $dashboardName, array $findings, array $drills): string
    {
        $max = max(1, (int) config('mad-dash.ai.digest.max_findings', 8));

        $keep = static fn (array $row, array $fields): array => array_intersect_key(
            $row,
            array_flip($fields),
        );

        $document = [
            'dashboard' => $dashboardName,
            'findings' => array_map(
                static fn (array $f): array => $keep($f, [
                    'widget', 'metric', 'kind', 'direction', 'at', 'value', 'baseline',
                    'comparedTo', 'delta', 'deltaPct', 'z', 'missingCount', 'missing', 'seasonal',
                ]),
                array_slice($findings, 0, $max),
            ),
            'drills' => array_map(
                static fn (array $d): array => $keep($d, ['widget', 'metric', 'at', 'dimension', 'segments', 'leader']),
                array_slice($drills, 0, $max),
            ),
        ];

        return (string) json_encode($document, JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE);
    }
}
