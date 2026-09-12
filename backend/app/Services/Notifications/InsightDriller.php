<?php

namespace App\Services\Notifications;

use App\Models\DashboardVersion;
use App\Models\Widget;
use App\Services\Dashboards\SpecSourceResolver;
use App\Services\Widgets\WidgetRenderer;
use Throwable;

/**
 * Root cause, by drilling — the "which segment moved?" half of an insight
 * digest.
 *
 * A finding says "receita caiu 32% na semana passada". That is true and
 * useless on its own; what a human wants next is "porque a região Sul caiu
 * 61%, e ela é 40% do total". Getting there means breaking the flagged metric
 * down by a dimension the dashboard already has, and that is all this class
 * does.
 *
 * TWO STRATEGIES, cheapest first:
 *
 *  1. **From the block itself, for free.** A widget already drawn as several
 *     named series (revenue per region, per plan, per channel) contains its
 *     own breakdown. Attributing the movement across those series costs zero
 *     queries, so it is always tried first.
 *
 *  2. **Through the existing render path, once per segment.** When the widget
 *     is a single series, the dashboard's own filters are its dimensions: the
 *     widget is re-rendered with one published filter value at a time, through
 *     `SpecSourceResolver::freeze` + `WidgetRenderer` — the SAME path a viewer
 *     uses. No new SQL surface exists here, and none can: this class cannot
 *     author a query, only choose published filter values for one.
 *
 * BOUNDED, because it runs in a queue worker against someone's production
 * database on a schedule: a hard cap on extra renders (`max_drills`) and a
 * wall-clock budget (`drill_budget_s`) shared across the whole digest. When
 * either runs out the drill stops and reports what it has — a partial cause is
 * still better than a late email, and an unbounded one would eventually be the
 * reason a nightly report takes an hour.
 *
 * Every segment carries its own before/after numbers and its share of the
 * total movement, so the narrative built on top can be checked against them.
 */
class InsightDriller
{
    public function __construct(
        private readonly WidgetRenderer $renderer,
        private readonly SpecSourceResolver $resolver,
        private readonly SeriesExtractor $extractor = new SeriesExtractor,
    ) {}

    /**
     * @param  list<array<string, mixed>>  $findings  detector output, strongest first
     * @param  array<string, array{name: string, block: array<string, mixed>}>  $blocks  ulid => rendered widget
     * @param  list<array<string, mixed>>  $filters  the snapshot's filter definitions
     * @return list<array<string, mixed>>
     */
    public function drill(DashboardVersion $version, array $findings, array $blocks, array $filters, array $context = []): array
    {
        $maxDrills = max(0, (int) config('mad-dash.ai.digest.max_drills', 4));
        $budget = max(1, (int) config('mad-dash.ai.digest.drill_budget_s', 20));

        if ($maxDrills === 0) {
            return [];
        }

        $startedAt = microtime(true);
        $renders = 0;
        $out = [];
        // The z-rule and the period-over-period rule frequently flag the SAME
        // metric from two angles. Drilling it twice would spend the budget on
        // the same answer, so the first drill of a metric is its only one.
        $drilled = [];

        foreach ($findings as $finding) {
            if ($renders >= $maxDrills || (microtime(true) - $startedAt) > $budget) {
                break;
            }

            // Only movement findings can be attributed. A threshold breach is
            // already a statement about one number, and a data gap has no
            // segments — drilling either would be theatre.
            if (! in_array($finding['kind'] ?? '', [
                AnomalyDetector::KIND_POP,
                AnomalyDetector::KIND_ZSCORE,
                AnomalyDetector::KIND_SEASONAL,
            ], true)) {
                continue;
            }

            $ulid = $finding['widgetUlid'] ?? null;
            if (! is_string($ulid) || ! isset($blocks[$ulid])) {
                continue;
            }

            $signature = $ulid.'::'.(string) ($finding['metric'] ?? '');
            if (isset($drilled[$signature])) {
                continue;
            }
            $drilled[$signature] = true;

            $block = $blocks[$ulid]['block'];

            $drill = $this->fromSeries($finding, $block);

            if ($drill === null) {
                $drill = $this->fromFilters($version, $finding, $ulid, $block, $filters, $maxDrills - $renders, $renders, $context);
            }

            if ($drill !== null) {
                $out[] = $drill;
            }
        }

        return $out;
    }

    /**
     * Strategy 1 — attribute the movement across the block's own series.
     *
     * @param  array<string, mixed>  $finding
     * @param  array<string, mixed>  $block
     * @return array<string, mixed>|null
     */
    private function fromSeries(array $finding, array $block): ?array
    {
        $series = $this->extractor->extract($block);

        if (count($series) < 2) {
            return null;
        }

        $segments = [];

        foreach ($series as $one) {
            $pair = $this->endpoints($one['values'], $finding);

            if ($pair === null) {
                continue;
            }

            $segments[] = $this->segment((string) $one['metric'], $pair['current'], $pair['baseline']);
        }

        return $segments === []
            ? null
            : $this->report($finding, 'series', 'séries do widget', $segments, 0);
    }

    /**
     * Strategy 2 — re-render the widget once per published filter value.
     *
     * @param  array<string, mixed>  $finding
     * @param  array<string, mixed>  $block
     * @param  list<array<string, mixed>>  $filters
     * @param  int  $allowance  renders this drill may still spend
     * @param  int  $renders  running total, updated by reference
     * @return array<string, mixed>|null
     */
    private function fromFilters(
        DashboardVersion $version,
        array $finding,
        string $widgetUlid,
        array $block,
        array $filters,
        int $allowance,
        int &$renders,
        array $context,
    ): ?array {
        $dimension = $this->dimension($filters);

        if ($dimension === null || $allowance < 2) {
            // Fewer than two segments cannot explain anything — one segment is
            // just the same number again.
            return null;
        }

        $widget = Widget::query()
            ->with(['dataSource', 'dataset.dataSource'])
            ->where('ulid', $widgetUlid)
            ->first();

        if ($widget === null) {
            return null;
        }

        try {
            $frozen = $this->resolver->freeze($widget, $version);
        } catch (Throwable) {
            return null;
        }

        $metric = (string) ($finding['metric'] ?? '');
        $segments = [];
        $spent = 0;

        foreach (array_slice($dimension['values'], 0, $allowance) as $value) {
            try {
                $result = $this->renderer->render($frozen, [$dimension['key'] => $value], [
                    'source' => 'render',
                    'dashboard_id' => $version->dashboard_id,
                ] + $context);
            } catch (Throwable) {
                // One segment failing is not a reason to lose the others.
                $spent++;

                continue;
            }

            $spent++;

            $segmentBlock = is_array($result['block'] ?? null) ? $result['block'] : [];

            foreach ($this->extractor->extract($segmentBlock) as $one) {
                if ($metric !== '' && (string) $one['metric'] !== $metric && count($dimension['values']) > 1) {
                    // Prefer the series the finding is about; fall through to
                    // the first one when the widget renamed it under a filter.
                    continue;
                }

                $pair = $this->endpoints($one['values'], $finding);

                if ($pair !== null) {
                    $segments[] = $this->segment((string) $value, $pair['current'], $pair['baseline']);
                }

                break;
            }
        }

        $renders += $spent;

        return count($segments) < 2
            ? null
            : $this->report($finding, 'filter', $dimension['label'], $segments, $spent);
    }

    /**
     * The dashboard filter to break the metric down by: the first published
     * one that enumerates its own values. A free-text filter is useless here —
     * there is nothing to iterate — and inventing values to try would be
     * exactly the "new SQL surface" this design refuses.
     *
     * @param  list<array<string, mixed>>  $filters
     * @return array{key: string, label: string, values: list<string>}|null
     */
    private function dimension(array $filters): ?array
    {
        foreach ($filters as $filter) {
            if (! is_array($filter) || ! is_array($filter['options'] ?? null)) {
                continue;
            }

            $values = [];
            foreach ($filter['options'] as $option) {
                $value = is_array($option) ? ($option['value'] ?? null) : $option;
                if (is_scalar($value) && (string) $value !== '') {
                    $values[] = (string) $value;
                }
            }

            $values = array_values(array_unique($values));

            if (count($values) >= 2) {
                return [
                    'key' => (string) ($filter['key'] ?? ''),
                    'label' => (string) ($filter['label'] ?? $filter['key'] ?? ''),
                    'values' => $values,
                ];
            }
        }

        return null;
    }

    /**
     * The two readings a segment is compared on — the same two the finding
     * itself used, so a drill can never be measured over a different window
     * than the anomaly it explains.
     *
     * @param  list<float>  $values
     * @param  array<string, mixed>  $finding
     * @return array{current: float, baseline: float}|null
     */
    private function endpoints(array $values, array $finding): ?array
    {
        $count = count($values);

        if ($count < 2) {
            return null;
        }

        // A seasonal finding compared the same weekday a week back; anything
        // else compared the immediately preceding point.
        $lag = ($finding['seasonal'] ?? false) === true && $count >= 8 ? 7 : 1;

        return [
            'current' => (float) $values[$count - 1],
            'baseline' => (float) $values[$count - 1 - $lag],
        ];
    }

    /** @return array<string, mixed> */
    private function segment(string $label, float $current, float $baseline): array
    {
        $delta = $current - $baseline;

        return [
            'label' => $label,
            'current' => $current,
            'baseline' => $baseline,
            'delta' => $delta,
            'deltaPct' => $baseline == 0.0 ? null : round(($delta / abs($baseline)) * 100, 2),
        ];
    }

    /**
     * @param  array<string, mixed>  $finding
     * @param  list<array<string, mixed>>  $segments
     * @return array<string, mixed>
     */
    private function report(array $finding, string $source, string $dimension, array $segments, int $renders): array
    {
        $total = 0.0;
        foreach ($segments as $segment) {
            $total += (float) $segment['delta'];
        }

        // Share of the TOTAL movement, which is the number that turns a list
        // of deltas into an explanation. Null when the movements cancel out —
        // "this segment is 400% of a total of zero" is not a fact.
        foreach ($segments as $index => $segment) {
            $segments[$index]['share'] = $total == 0.0
                ? null
                : round(((float) $segment['delta'] / $total) * 100, 1);
        }

        usort($segments, static fn (array $a, array $b): int => abs((float) $b['delta']) <=> abs((float) $a['delta']));

        return [
            'widget' => $finding['widget'] ?? '',
            'metric' => $finding['metric'] ?? '',
            'at' => $finding['at'] ?? null,
            'source' => $source,
            'dimension' => $dimension,
            'segments' => $segments,
            'leader' => $segments[0]['label'] ?? null,
            'renders' => $renders,
        ];
    }
}
