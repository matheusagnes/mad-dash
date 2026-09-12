<?php

namespace App\Services\Notifications;

use App\Exceptions\ApiException;
use App\Models\WidgetAlert;
use App\Support\ErrorCodes;

/**
 * Folds a rendered block down to the ONE number an alert watches, and decides
 * whether the threshold is crossed.
 *
 * The two steps are deliberately separate: `value()` is where a
 * misconfiguration surfaces (an unknown metric path is an ApiException
 * carrying the names that would have worked), while `crosses()` is pure
 * arithmetic with no failure mode. Float equality for `eq` uses an epsilon —
 * an exact `==` on a SUM of decimals coming back from a driver is a coin flip.
 */
class AlertEvaluator
{
    /** `eq` tolerance — relative to the operand magnitudes, floored at 1e-9. */
    private const EPSILON = 1e-9;

    public function __construct(private readonly BlockMetrics $metrics = new BlockMetrics) {}

    /**
     * @param  array<string, mixed>  $block
     *
     * @throws ApiException alert.metric_unavailable when the path names nothing
     */
    public function value(array $block, string $metricPath, string $aggregation): float
    {
        if ($aggregation === 'age_hours') {
            return (new DataAge)->reading($block, $metricPath)['value'];
        }
        if ($aggregation === 'percent_change') {
            return (new PercentChange)->reading($block, $metricPath)['value'];
        }

        $series = $this->metrics->series($block);
        $values = $series[$metricPath] ?? null;

        // Case-insensitive second chance: column names come back cased by the
        // driver, and users type what they see in the builder.
        if ($values === null) {
            foreach ($series as $name => $candidate) {
                if (strcasecmp((string) $name, $metricPath) === 0) {
                    $values = $candidate;
                    break;
                }
            }
        }

        if ($values === null || $values === []) {
            throw new ApiException(
                ErrorCodes::ALERT_METRIC_UNAVAILABLE,
                "The widget render exposes no numeric metric named \"{$metricPath}\".",
                422,
                ['metric' => $metricPath, 'available' => $this->metrics->names($block)],
            );
        }

        return match ($aggregation) {
            'max' => max($values),
            'min' => min($values),
            'sum' => array_sum($values),
            default => (float) $values[0],
        };
    }

    /** Same calculation and evidence for scheduled alerts and insight digests. */
    public function reading(array $block, string $metricPath, string $aggregation, array $meta = []): array
    {
        if ($aggregation === 'age_hours') {
            return (new DataAge)->reading($block, $metricPath, $meta);
        }

        return $aggregation === 'percent_change'
            ? (new PercentChange)->reading($block, $metricPath)
            : ['value' => $this->value($block, $metricPath, $aggregation)];
    }

    public function crosses(float $value, string $operator, float $threshold): bool
    {
        return match ($operator) {
            'gt' => $value > $threshold,
            'gte' => $value >= $threshold,
            'lt' => $value < $threshold,
            'lte' => $value <= $threshold,
            'eq' => abs($value - $threshold) <= max(self::EPSILON, self::EPSILON * max(abs($value), abs($threshold))),
            default => false,
        };
    }

    /** Human-readable condition for the mail subject: "23 > 10". */
    public function describe(WidgetAlert $alert, float $value, ?array $comparison = null, ?array $freshness = null): string
    {
        $symbol = match ($alert->operator) {
            'gt' => '>',
            'gte' => '>=',
            'lt' => '<',
            'lte' => '<=',
            default => '=',
        };

        $unit = match ($alert->aggregation) {
            'percent_change' => '%', 'age_hours' => ' h', default => ''
        };
        $description = $this->format($value).$unit.' '.$symbol.' '.$this->format((float) $alert->threshold).$unit;
        if ($comparison !== null) {
            $description .= ' ('.$comparison['from'].': '.$this->format($comparison['previous'])
                .' -> '.$comparison['to'].': '.$this->format($comparison['current']).')';
        }

        if ($freshness !== null) {
            $description .= ' (latest date: '.$freshness['latestAt'].')';
        }

        return $description;
    }

    /** Locale-free: trailing zeros trimmed, never a thousands separator. */
    public function format(float $value): string
    {
        if ($value === floor($value) && abs($value) < 1e15) {
            return (string) (int) $value;
        }

        return rtrim(rtrim(number_format($value, 6, '.', ''), '0'), '.');
    }
}
