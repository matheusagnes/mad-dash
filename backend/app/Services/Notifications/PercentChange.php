<?php

namespace App\Services\Notifications;

use App\Exceptions\ApiException;
use App\Support\ErrorCodes;
use DateTimeImmutable;
use DateTimeZone;

/** Compare the final two consecutive dated buckets, never arbitrary categories. */
class PercentChange
{
    /** @return array{value: float, comparison: array{previous: float, current: float, from: string, to: string}} */
    public function reading(array $block, string $metric): array
    {
        [$labels, $values] = $this->series($block, $metric);
        if (count($labels) < 2 || count($labels) !== count($values)) {
            $this->invalid();
        }
        $dates = [];
        $precision = strlen((string) $labels[0]);
        foreach ($labels as $label) {
            $date = $this->date($label);
            if ($date === null || strlen($label) !== $precision || ($dates !== [] && $date <= end($dates))) {
                $this->invalid();
            }
            $dates[] = $date;
        }
        $last = count($labels) - 1;
        $expected = $dates[$last - 1]->modify($precision === 7 ? 'first day of next month' : '+1 day');
        if ($dates[$last] != $expected) {
            $this->invalid();
        }
        // Do not drop missing points and accidentally compare a different period.
        foreach ($values as $value) {
            if (! is_numeric($value) || ! is_finite((float) $value)) {
                $this->invalid();
            }
        }
        $previous = (float) $values[$last - 1];
        $current = (float) $values[$last];
        if ($previous == 0.0) {
            $this->invalid();
        }
        $change = (($current - $previous) / abs($previous)) * 100;
        if (! is_finite($change) || abs($change) >= 1e14) {
            $this->invalid();
        }

        return ['value' => $change, 'comparison' => [
            'previous' => $previous, 'current' => $current,
            'from' => $labels[$last - 1], 'to' => $labels[$last],
        ]];
    }

    private function series(array $block, string $metric): array
    {
        $type = $block['type'] ?? '';
        if (in_array($type, ['line', 'area', 'bars'], true)) {
            $matches = array_values(array_filter($block['series'] ?? [],
                fn ($series) => is_array($series) && strcasecmp((string) ($series['name'] ?? ''), $metric) === 0));
            if (count($matches) !== 1) {
                $this->invalid();
            }

            return [array_values($block[$type === 'bars' ? 'categories' : 'xLabels'] ?? []),
                array_values($matches[0][$type === 'bars' ? 'values' : 'points'] ?? [])];
        }
        if ($type === 'trend' && strcasecmp($metric, 'value') === 0) {
            return [array_values($block['xLabels'] ?? []), array_values($block['points'] ?? [])];
        }
        if ($type === 'bar' && strcasecmp($metric, 'value') === 0) {
            return [array_map(fn ($item) => $item['label'] ?? null, $block['data'] ?? []),
                array_map(fn ($item) => $item['value'] ?? null, $block['data'] ?? [])];
        }
        if ($type === 'table') {
            $rows = array_values($block['rows'] ?? []);
            $keys = array_keys($rows[0] ?? []);
            $metrics = array_values(array_filter($keys, fn ($key) => strcasecmp((string) $key, $metric) === 0));
            if (count($metrics) !== 1) {
                $this->invalid();
            }
            $metricKey = $metrics[0];
            $axes = [];
            foreach ($keys as $key) {
                if ($key === $metricKey) {
                    continue;
                }
                $labels = array_map(fn ($row) => $row[$key] ?? null, $rows);
                if ($labels !== [] && count(array_filter($labels, fn ($label) => $this->date($label) !== null)) === count($labels)) {
                    $axes[] = $labels;
                }
            }
            if (count($axes) !== 1) {
                $this->invalid();
            }

            return [$axes[0], array_map(fn ($row) => $row[$metricKey] ?? null, $rows)];
        }
        $this->invalid();
    }

    private function date(mixed $label): ?DateTimeImmutable
    {
        if (! is_string($label) || ! preg_match('/^(\d{4})-(\d{2})(?:-(\d{2}))?$/D', $label, $parts)) {
            return null;
        }
        $day = isset($parts[3]) ? (int) $parts[3] : 1;
        if (! checkdate((int) $parts[2], $day, (int) $parts[1])) {
            return null;
        }

        return new DateTimeImmutable(sprintf('%04d-%02d-%02d', $parts[1], $parts[2], $day), new DateTimeZone('UTC'));
    }

    private function invalid(): never
    {
        throw new ApiException(ErrorCodes::ALERT_METRIC_UNAVAILABLE,
            'Percentage change needs one metric with finite values and one ascending date axis (YYYY-MM or YYYY-MM-DD), ending in two consecutive periods with a nonzero baseline.',
            422, ['reason' => 'percent_change_unavailable']);
    }
}
