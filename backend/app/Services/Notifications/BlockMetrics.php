<?php

namespace App\Services\Notifications;

/**
 * Block → the NAMED numeric series it exposes, `{name: [values…]}`.
 *
 * A widget alert watches one number, but "one number" lives in a different
 * place per block type: a result column of a table, a series of a line chart,
 * one KPI of a KPI strip. Rather than teach the evaluator every block shape,
 * every shape is reduced HERE to the same flat map — so `metric_path` is
 * always a plain key lookup, and an unknown path can answer with the list of
 * names that WOULD have worked (`details.available`).
 *
 * Naming rules, in the order a user would guess them:
 *  - table     one entry per column that holds numbers, keyed by column key.
 *  - kpis      one entry per item, keyed by its label.
 *  - bar/donut/funnel/progress  `value` (every item, in order) plus one entry
 *              per item label — so both "the series" and "that one slice" work.
 *  - bars/line/area  one entry per series, keyed by series name.
 *  - gauge     `value`.
 *  - list      `right` (the numeric right-hand column).
 *  - pivot     one entry per measure label (all cells, row-major).
 *
 * Non-numeric values are skipped, never coerced: a column of dates must not
 * silently become zeros under a `sum`.
 */
class BlockMetrics
{
    /**
     * @param  array<string, mixed>  $block
     * @return array<string, list<float>>
     */
    public function series(array $block): array
    {
        return match ((string) ($block['type'] ?? '')) {
            'table' => $this->fromTable($block),
            'kpis' => $this->byLabel($block['items'] ?? [], 'label', 'value'),
            'bar', 'donut' => $this->fromItems($block['data'] ?? []),
            'funnel' => $this->fromItems($block['steps'] ?? []),
            // Annotations are DERIVED (a ratio between two steps), so they are
            // deliberately not metric paths — an alert watches the measured
            // step values.
            'stages' => $this->fromItems($block['steps'] ?? []),
            'progress' => $this->fromItems($block['items'] ?? []),
            'bars' => $this->fromSeries($block['series'] ?? [], 'values'),
            'line', 'area' => $this->fromSeries($block['series'] ?? [], 'points'),
            'gauge' => $this->numericOrDrop(['value' => [$block['value'] ?? null]]),
            'trend' => $this->numericOrDrop(['value' => (array) ($block['points'] ?? [])]),
            'list' => $this->byLabel($block['items'] ?? [], null, 'right', 'right'),
            'pivot' => $this->fromPivot($block),
            default => [],
        };
    }

    /** Sorted metric names — the "did you mean" list on an unknown path. */
    public function names(array $block): array
    {
        $names = array_keys($this->series($block));
        sort($names);

        return $names;
    }

    /** @return array<string, list<float>> */
    private function fromTable(array $block): array
    {
        $out = [];
        foreach (is_array($block['rows'] ?? null) ? $block['rows'] : [] as $row) {
            foreach (is_array($row) ? $row : [] as $key => $value) {
                if (($number = $this->number($value)) !== null) {
                    $out[(string) $key][] = $number;
                }
            }
        }

        return $out;
    }

    /** `value` (the whole series) + one entry per item label. */
    private function fromItems(mixed $items): array
    {
        $out = ['value' => []];
        foreach (is_array($items) ? $items : [] as $item) {
            if (! is_array($item) || ($number = $this->number($item['value'] ?? null)) === null) {
                continue;
            }
            $out['value'][] = $number;
            $label = $this->label($item['label'] ?? null);
            if ($label !== null && $label !== 'value') {
                $out[$label][] = $number;
            }
        }

        return $out['value'] === [] ? [] : $out;
    }

    /** @return array<string, list<float>> */
    private function fromSeries(mixed $series, string $valuesKey): array
    {
        $out = [];
        foreach (is_array($series) ? $series : [] as $one) {
            if (! is_array($one) || ($name = $this->label($one['name'] ?? null)) === null) {
                continue;
            }
            foreach (is_array($one[$valuesKey] ?? null) ? $one[$valuesKey] : [] as $value) {
                if (($number = $this->number($value)) !== null) {
                    $out[$name][] = $number;
                }
            }
        }

        return $out;
    }

    /**
     * @param  string|null  $labelKey  null → every item lands under $fallback
     * @return array<string, list<float>>
     */
    private function byLabel(mixed $items, ?string $labelKey, string $valueKey, string $fallback = ''): array
    {
        $out = [];
        foreach (is_array($items) ? $items : [] as $item) {
            if (! is_array($item) || ($number = $this->number($item[$valueKey] ?? null)) === null) {
                continue;
            }
            $name = $labelKey === null ? $fallback : ($this->label($item[$labelKey] ?? null) ?? $fallback);
            if ($name !== '') {
                $out[$name][] = $number;
            }
        }

        return $out;
    }

    /** @return array<string, list<float>> */
    private function fromPivot(array $block): array
    {
        $measures = array_values(array_filter(is_array($block['measures'] ?? null) ? $block['measures'] : [], is_array(...)));
        $out = [];

        foreach (is_array($block['cells'] ?? null) ? $block['cells'] : [] as $row) {
            foreach (is_array($row) ? array_values($row) : [] as $position => $value) {
                $measure = $measures[$position % max(1, count($measures))] ?? null;
                $name = $this->label($measure['label'] ?? null);
                if ($name !== null && ($number = $this->number($value)) !== null) {
                    $out[$name][] = $number;
                }
            }
        }

        return $out;
    }

    /** @return array<string, list<float>> */
    private function numericOrDrop(array $candidate): array
    {
        $out = [];
        foreach ($candidate as $name => $values) {
            foreach ($values as $value) {
                if (($number = $this->number($value)) !== null) {
                    $out[$name][] = $number;
                }
            }
        }

        return $out;
    }

    /**
     * Numeric cells only. Numeric STRINGS count (drivers hand decimals back as
     * strings), everything else — dates, booleans, labels — does not.
     */
    private function number(mixed $value): ?float
    {
        if (is_int($value) || is_float($value)) {
            return (float) $value;
        }
        if (is_string($value) && is_numeric(trim($value)) && trim($value) !== '') {
            return (float) trim($value);
        }

        return null;
    }

    private function label(mixed $value): ?string
    {
        if (! is_string($value) && ! is_int($value) && ! is_float($value)) {
            return null;
        }

        $label = trim((string) $value);

        return $label === '' ? null : $label;
    }
}
