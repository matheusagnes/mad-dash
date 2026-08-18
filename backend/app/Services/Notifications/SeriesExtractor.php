<?php

namespace App\Services\Notifications;

/**
 * Block → the LABELLED series it exposes: `[{metric, labels[], values[]}]`.
 *
 * {@see BlockMetrics} already flattens a block to bare numbers, which is all a
 * threshold alert needs ("is the total above 1000?"). Anomaly detection needs
 * the other half: WHEN each number happened. A period-over-period delta is
 * meaningless without knowing which two points are adjacent, and a
 * weekday-aware band is impossible without dates. So this class keeps the
 * x-axis that BlockMetrics deliberately drops.
 *
 * Only the block types that actually carry an ordered axis produce output:
 *
 *  - line / area   `xLabels` + one entry per `series[].points`
 *  - bars          `categories` + one entry per `series[].values`
 *  - bar           `data[].label` / `data[].value` as a single series
 *  - trend         `points` with `labels` when the block carries them
 *  - table         every numeric column, labelled by the first non-numeric one
 *
 * KPI strips, gauges, donuts, funnels and pivots are intentionally absent:
 * they are a snapshot of one instant, so "did it move?" cannot be answered
 * from the block alone, and inventing an ordering over them would produce
 * confident nonsense — the one thing an insight digest must never do.
 */
class SeriesExtractor
{
    /**
     * @param  array<string, mixed>  $block
     * @return list<array{metric: string, labels: list<string>, values: list<float>}>
     */
    public function extract(array $block): array
    {
        return match ((string) ($block['type'] ?? '')) {
            'line', 'area' => $this->fromSeries($block['xLabels'] ?? [], $block['series'] ?? [], 'points'),
            'bars' => $this->fromSeries($block['categories'] ?? [], $block['series'] ?? [], 'values'),
            'bar' => $this->fromItems($block['data'] ?? []),
            'trend' => $this->fromTrend($block),
            'table' => $this->fromTable($block),
            default => [],
        };
    }

    /**
     * @return list<array{metric: string, labels: list<string>, values: list<float>}>
     */
    private function fromSeries(mixed $labels, mixed $series, string $valuesKey): array
    {
        $labels = array_values(array_map($this->text(...), is_array($labels) ? $labels : []));
        $out = [];

        foreach (is_array($series) ? $series : [] as $index => $one) {
            if (! is_array($one)) {
                continue;
            }

            $name = $this->text($one['name'] ?? null);
            $name = $name === '' ? 'série '.($index + 1) : $name;

            $pairs = $this->pairs($labels, is_array($one[$valuesKey] ?? null) ? $one[$valuesKey] : []);

            if ($pairs !== null) {
                $out[] = ['metric' => $name] + $pairs;
            }
        }

        return $out;
    }

    /**
     * @return list<array{metric: string, labels: list<string>, values: list<float>}>
     */
    private function fromItems(mixed $items): array
    {
        $labels = [];
        $values = [];

        foreach (is_array($items) ? $items : [] as $item) {
            if (! is_array($item) || ($number = $this->number($item['value'] ?? null)) === null) {
                continue;
            }
            $labels[] = $this->text($item['label'] ?? null);
            $values[] = $number;
        }

        return $values === [] ? [] : [['metric' => 'value', 'labels' => $labels, 'values' => $values]];
    }

    /**
     * @return list<array{metric: string, labels: list<string>, values: list<float>}>
     */
    private function fromTrend(array $block): array
    {
        $labels = array_values(array_map($this->text(...), is_array($block['labels'] ?? null) ? $block['labels'] : []));
        $pairs = $this->pairs($labels, is_array($block['points'] ?? null) ? $block['points'] : []);

        return $pairs === null ? [] : [['metric' => $this->text($block['label'] ?? null) ?: 'value'] + $pairs];
    }

    /**
     * A table's axis is its first non-numeric column (a date bucket, a
     * category); every numeric column is a series over it. When no such column
     * exists the row index stands in, which still gives adjacency — the only
     * thing period-over-period needs.
     *
     * @return list<array{metric: string, labels: list<string>, values: list<float>}>
     */
    private function fromTable(array $block): array
    {
        $rows = array_values(array_filter(is_array($block['rows'] ?? null) ? $block['rows'] : [], is_array(...)));

        if ($rows === []) {
            return [];
        }

        $labelKey = null;
        foreach (array_keys($rows[0]) as $key) {
            $allNumeric = true;
            foreach ($rows as $row) {
                if ($this->number($row[$key] ?? null) === null) {
                    $allNumeric = false;
                    break;
                }
            }
            if (! $allNumeric) {
                $labelKey = $key;
                break;
            }
        }

        $labels = [];
        foreach ($rows as $index => $row) {
            $labels[] = $labelKey === null ? (string) ($index + 1) : $this->cell($row[$labelKey] ?? null);
        }

        $columns = [];
        foreach (is_array($block['columns'] ?? null) ? $block['columns'] : [] as $column) {
            if (is_array($column) && isset($column['key'])) {
                $columns[(string) $column['key']] = $this->text($column['label'] ?? $column['key']);
            }
        }

        $out = [];
        foreach (array_keys($rows[0]) as $key) {
            if ($key === $labelKey) {
                continue;
            }

            $values = [];
            $numeric = true;
            foreach ($rows as $row) {
                $number = $this->number($row[$key] ?? null);
                if ($number === null) {
                    $numeric = false;
                    break;
                }
                $values[] = $number;
            }

            if ($numeric && $values !== []) {
                $out[] = [
                    'metric' => $columns[(string) $key] ?? (string) $key,
                    'labels' => $labels,
                    'values' => $values,
                ];
            }
        }

        return $out;
    }

    /**
     * Aligns labels to values. A series whose points do not line up with the
     * axis is DROPPED rather than zipped short: a misaligned series would date
     * every reading wrong, which is worse than not reporting it.
     *
     * @return array{labels: list<string>, values: list<float>}|null
     */
    private function pairs(array $labels, array $values): ?array
    {
        $numbers = [];
        foreach ($values as $value) {
            $number = $this->number($value);
            if ($number === null) {
                return null;
            }
            $numbers[] = $number;
        }

        if ($numbers === []) {
            return null;
        }

        if ($labels !== [] && count($labels) !== count($numbers)) {
            return null;
        }

        if ($labels === []) {
            $labels = array_map(strval(...), range(1, count($numbers)));
        }

        return ['labels' => array_values($labels), 'values' => $numbers];
    }

    private function cell(mixed $value): string
    {
        // Badge cells ({label, tone}) reduce to their label, like the tabulator.
        return is_array($value) ? $this->text($value['label'] ?? null) : $this->text($value);
    }

    private function text(mixed $value): string
    {
        return is_scalar($value) ? trim((string) $value) : '';
    }

    private function number(mixed $value): ?float
    {
        if (is_bool($value)) {
            return null;
        }
        if (is_int($value) || is_float($value)) {
            return (float) $value;
        }
        if (is_string($value) && trim($value) !== '' && is_numeric(trim($value))) {
            return (float) trim($value);
        }

        return null;
    }
}
