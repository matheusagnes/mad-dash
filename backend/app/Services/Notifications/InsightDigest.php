<?php

namespace App\Services\Notifications;

use App\Ai\Insights\DigestNarrator;
use App\Models\DashboardVersion;
use App\Models\Widget;
use App\Models\WidgetAlert;
use Throwable;

/**
 * Assembles one insight report, in the order that keeps it honest:
 *
 *   1. **Detect, deterministically.** Period-over-period, robust z-score with
 *      a seasonality-aware band, and cadence gaps — all from the blocks the
 *      digest already rendered, no extra queries, no model.
 *   2. **Fold in the thresholds the organization already set.** The widget
 *      alerts configured on this dashboard's own widgets are evaluated with
 *      the same {@see AlertEvaluator} the alert scheduler uses, so the digest
 *      and the alerts can never disagree about the same number.
 *   3. **Drill, bounded.** Only for what step 1 or 2 flagged, and only through
 *      the existing render path.
 *   4. **Narrate, optionally.** Only over what the previous steps produced,
 *      and only if the organization funds a key. This step can fail without
 *      the digest failing.
 *
 * Steps 1-3 never call a provider. That is what makes "the AI is an
 * enhancement, never a dependency" a structural fact rather than a promise:
 * removing step 4 removes prose, not information.
 */
class InsightDigest
{
    public function __construct(
        private readonly AnomalyDetector $detector,
        private readonly InsightDriller $driller,
        private readonly DigestNarrator $narrator,
        private readonly AlertEvaluator $alerts = new AlertEvaluator,
        private readonly SeriesExtractor $extractor = new SeriesExtractor,
    ) {}

    /**
     * @param  list<array{ulid: string, name: string, block: array<string, mixed>}>  $widgets
     * @param  list<array<string, mixed>>  $filters  the snapshot's filter definitions
     */
    public function build(
        DashboardVersion $version,
        string $dashboardName,
        int $organizationId,
        array $widgets,
        array $filters,
        bool $drillEnabled = true,
        array $context = [],
        ?\Closure $beforeNarrate = null,
    ): InsightReport {
        $findings = array_merge(
            $this->detector->detect($widgets),
            $this->detector->fromThresholdBreaches($this->breaches($widgets)),
        );

        usort($findings, static fn (array $a, array $b): int => $b['severity'] <=> $a['severity']);

        $findings = array_slice(
            $findings,
            0,
            max(1, (int) config('mad-dash.ai.digest.max_findings', 8)),
        );

        $inspected = 0;
        $blocks = [];
        foreach ($widgets as $widget) {
            $blocks[(string) $widget['ulid']] = ['name' => (string) $widget['name'], 'block' => $widget['block']];
            $inspected += count($this->extractor->extract($widget['block']));
        }

        $drills = $drillEnabled && $findings !== []
            ? $this->driller->drill($version, $findings, $blocks, $filters, $context)
            : [];

        $beforeNarrate?->__invoke();
        $narrative = $this->narrator->narrate($organizationId, $dashboardName, $findings, $drills);

        return new InsightReport(
            findings: array_values($findings),
            drills: $drills,
            narrative: $narrative ?? '',
            aiUsed: $narrative !== null,
            seriesInspected: $inspected,
        );
    }

    /**
     * The dashboard's own widget alerts, evaluated against the blocks that
     * were just rendered.
     *
     * Only ENABLED alerts count, and an alert whose `metric_path` names
     * nothing in today's block is skipped silently rather than reported as a
     * finding: "this alert is misconfigured" is a real problem, but it belongs
     * on the alerts screen, not in a business digest.
     *
     * THE COOLDOWN IS DELIBERATELY NOT CONSULTED, and `last_triggered_at` is
     * never written here. `cooldown_minutes` exists to stop a persistently
     * true condition from MAILING every scheduler tick — it is a property of
     * firing, and the digest does not fire anything. What it reports is a
     * STATE at render time: where this number stands right now, whether it
     * has been there for an hour or a month. Honouring the cooldown would
     * silently drop a still-breached metric from a weekly summary because an
     * unrelated alert email went out yesterday, which is exactly the kind of
     * hole that makes a digest untrustworthy. The copy carries the same
     * claim — see InsightReport::lines(), which says "fora do limite … no
     * momento deste resumo", never "cruzou".
     *
     * @param  list<array{ulid: string, name: string, block: array<string, mixed>}>  $widgets
     * @return list<array{widget: string, widgetUlid: ?string, metric: string, operator: string, threshold: float, value: float, aggregation: string}>
     */
    private function breaches(array $widgets): array
    {
        $byUlid = [];
        foreach ($widgets as $widget) {
            $byUlid[(string) $widget['ulid']] = $widget;
        }

        if ($byUlid === []) {
            return [];
        }

        $widgetIds = Widget::query()
            ->whereIn('ulid', array_keys($byUlid))
            ->pluck('id', 'ulid');

        if ($widgetIds->isEmpty()) {
            return [];
        }

        $alerts = WidgetAlert::query()
            ->where('enabled', true)
            ->whereIn('widget_id', $widgetIds->values()->all())
            ->get();

        $ulidById = array_flip($widgetIds->all());
        $out = [];

        foreach ($alerts as $alert) {
            $ulid = $ulidById[$alert->widget_id] ?? null;
            $widget = $ulid === null ? null : ($byUlid[$ulid] ?? null);

            if ($widget === null) {
                continue;
            }

            try {
                $reading = $this->alerts->reading(
                    $widget['block'],
                    (string) $alert->metric_path,
                    (string) $alert->aggregation,
                );
            } catch (Throwable) {
                // The alert names a series this render does not expose.
                continue;
            }

            $value = $reading['value'];
            if (! $this->alerts->crosses($value, (string) $alert->operator, (float) $alert->threshold)) {
                continue;
            }

            $out[] = [
                'widget' => (string) $widget['name'],
                'widgetUlid' => $ulid,
                'metric' => (string) $alert->metric_path,
                'operator' => (string) $alert->operator,
                'threshold' => (float) $alert->threshold,
                'value' => $value,
                'aggregation' => (string) $alert->aggregation,
                ...(isset($reading['comparison']) ? ['comparison' => $reading['comparison']] : []),
            ];
        }

        return $out;
    }
}
