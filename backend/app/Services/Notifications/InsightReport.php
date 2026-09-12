<?php

namespace App\Services\Notifications;

/**
 * The finished insight half of a digest, transport-agnostic — the same role
 * {@see NotificationMessage} plays for the digest as a whole.
 *
 * Its shape encodes the product's central promise: **every claim carries the
 * numbers it came from**. `findings` and `drills` are structured data measured
 * server-side, and `narrative` is prose written from them. An email, a Slack
 * message and a webhook all render the numbers whether or not there is a
 * narrative — so a reader can always check the sentence against the figures in
 * the same message, and a digest with no LLM key configured is still a digest.
 *
 * `isEmpty()` is a first-class state, not an edge case. A scheduled report
 * that says "nenhuma anomalia relevante" is doing its job; one that fills the
 * silence with a story about normal fluctuation is actively harmful, because
 * it teaches the reader to ignore it.
 */
final class InsightReport
{
    /**
     * @param  list<array<string, mixed>>  $findings  detector output, strongest first
     * @param  list<array<string, mixed>>  $drills  per-finding segment attribution
     * @param  string  $narrative  LLM prose, '' when there is no key or the call failed
     * @param  bool  $aiUsed  whether the narrative came from a provider
     * @param  int  $seriesInspected  how many named series the detector looked at
     */
    public function __construct(
        public readonly array $findings = [],
        public readonly array $drills = [],
        public readonly string $narrative = '',
        public readonly bool $aiUsed = false,
        public readonly int $seriesInspected = 0,
    ) {}

    public function isEmpty(): bool
    {
        return $this->findings === [];
    }

    /**
     * The one deterministic line the digest always carries, in the product's
     * default language. It is written HERE and not by the model on purpose:
     * the sentence that says whether anything happened must be true even when
     * there is no AI, and must not vary in tone with the provider's mood.
     */
    public function summary(): string
    {
        if ($this->isEmpty()) {
            return 'Nenhuma anomalia relevante nas séries analisadas.';
        }

        $count = count($this->findings);

        return $count === 1
            ? '1 anomalia encontrada.'
            : $count.' anomalias encontradas.';
    }

    /** Machine consumers (the webhook payload). @return array<string, mixed> */
    public function toArray(): array
    {
        return [
            'summary' => $this->summary(),
            'narrative' => $this->narrative,
            'aiUsed' => $this->aiUsed,
            'seriesInspected' => $this->seriesInspected,
            'findings' => $this->findings,
            'drills' => $this->drills,
        ];
    }

    /**
     * The findings as plain one-line strings — what a Slack context block and
     * the email's bullet list render. Numbers first, adjectives never.
     *
     * @return list<string>
     */
    public function lines(int $limit = 8): array
    {
        $formatter = new AlertEvaluator;
        $out = [];

        foreach (array_slice($this->findings, 0, max(0, $limit)) as $finding) {
            $label = trim(((string) ($finding['widget'] ?? '')).' · '.((string) ($finding['metric'] ?? '')), ' ·');
            $value = $formatter->format((float) ($finding['value'] ?? 0));

            $line = match ((string) $finding['kind']) {
                AnomalyDetector::KIND_GAP => sprintf(
                    '%s: %d período(s) sem dados (o mais recente: %s)',
                    $label,
                    (int) ($finding['missingCount'] ?? 0),
                    (string) (($finding['missing'][0] ?? null) ?? '—'),
                ),
                // STATE, not event. The digest evaluates the organization's
                // widget alerts against the blocks it just rendered; it does
                // not consult their cooldown and does not fire them (see
                // InsightDigest::breaches). "cruzou" would promise a crossing
                // that happened between two digests, when all the reader is
                // being told is where the number stands right now — a
                // condition that has been true for a week reads the same.
                AnomalyDetector::KIND_THRESHOLD => sprintf(
                    '%s: %s — fora do limite de %s no momento deste resumo',
                    $label,
                    $value.(($finding['aggregation'] ?? '') === 'percent_change' ? '%' : ''),
                    $formatter->format((float) ($finding['baseline'] ?? 0)).(($finding['aggregation'] ?? '') === 'percent_change' ? '%' : ''),
                ),
                default => sprintf(
                    '%s: %s em %s (%s%s%% vs %s)',
                    $label,
                    $value,
                    (string) ($finding['at'] ?? '—'),
                    ((float) ($finding['deltaPct'] ?? 0)) > 0 ? '+' : '',
                    $formatter->format((float) ($finding['deltaPct'] ?? 0)),
                    (string) (($finding['comparedTo'] ?? null) ?? 'a média do período'),
                ),
            };
            if (isset($finding['comparison'])) {
                $comparison = $finding['comparison'];
                $line .= ' ('.$comparison['from'].': '.$formatter->format((float) $comparison['previous'])
                    .' -> '.$comparison['to'].': '.$formatter->format((float) $comparison['current']).')';
            }
            $out[] = $line;
        }

        return $out;
    }
}
