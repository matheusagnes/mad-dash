<?php

namespace App\Services\Notifications;

/**
 * Rendered block → the handful of NUMBERS worth putting in a chat message.
 *
 * Slack and a webhook payload cannot carry a twenty-column table and stay
 * readable on a phone, but "revenue: 1.2M, orders: 340" is exactly what a
 * team wants pushed at them. BlockMetrics already answers "which named
 * numeric series does this block expose?"; this class folds each series to
 * ONE number and picks the first few.
 *
 * Folding rule, deliberately boring so nobody has to guess:
 *  - a series with a single value (a KPI, a gauge) reports that value;
 *  - a series with many values (a chart series, a table column) reports the
 *    SUM, and says so via `aggregate` — the label is suffixed in the UIs that
 *    render it, so a total is never mistaken for a reading.
 *
 * The synthetic `value` series that BlockMetrics adds to item-shaped blocks
 * (bar/donut/funnel/progress) is dropped when the per-item entries exist: it
 * is the same numbers again under a name that means nothing to a reader.
 */
class MetricDigest
{
    public const DEFAULT_LIMIT = 6;

    public function __construct(
        private readonly BlockMetrics $metrics = new BlockMetrics,
        private readonly AlertEvaluator $evaluator = new AlertEvaluator,
    ) {}

    /**
     * @param  array<string, mixed>  $block
     * @return list<array{label: string, value: float, display: string, aggregate: string}>
     */
    public function summarize(array $block, int $limit = self::DEFAULT_LIMIT): array
    {
        $series = $this->metrics->series($block);

        if (count($series) > 1) {
            unset($series['value']);
        }

        $out = [];

        foreach ($series as $label => $values) {
            if ($values === []) {
                continue;
            }
            if (count($out) >= max(0, $limit)) {
                break;
            }

            $single = count($values) === 1;
            $value = $single ? (float) $values[0] : array_sum($values);

            $out[] = [
                'label' => (string) $label,
                'value' => $value,
                'display' => $this->evaluator->format($value),
                'aggregate' => $single ? 'value' : 'sum',
            ];
        }

        return $out;
    }

    /**
     * The same reduction across a digest's widgets, prefixed with the widget
     * name so "Revenue" from two widgets stays distinguishable.
     *
     * @param  list<array{name: string, block: array<string, mixed>}>  $widgets
     * @return list<array{label: string, value: float, display: string, aggregate: string}>
     */
    public function summarizeWidgets(array $widgets, int $limit = self::DEFAULT_LIMIT): array
    {
        $out = [];

        foreach ($widgets as $widget) {
            $name = (string) ($widget['name'] ?? '');
            foreach ($this->summarize(is_array($widget['block'] ?? null) ? $widget['block'] : [], $limit) as $metric) {
                if (count($out) >= max(0, $limit)) {
                    return $out;
                }
                $metric['label'] = $name === '' || $metric['label'] === $name
                    ? $metric['label']
                    : $name.' · '.$metric['label'];
                $out[] = $metric;
            }
        }

        return $out;
    }
}
