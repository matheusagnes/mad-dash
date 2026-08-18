<?php

namespace App\Services\Widgets;

/**
 * WidgetDisplay — display-level type conversion for an already-built block.
 * Port of the reference Mad\Ai\WidgetDisplay conversion matrix.
 *
 * The user can swap the visualization between compatible families without
 * touching the SQL/map:
 *   - label+value family: bar ↔ donut ↔ funnel ↔ progress
 *   - time-series family: line ↔ area, and (single-series only) → bar/donut
 *
 * DELIBERATELY NOT PORTED: the reference's formatValues()/formatScalar()
 * (hardcoded pt-BR currency/number/date masks). mad-dash returns RAW typed
 * values; formatting descriptors ride in spec.display.style and the client
 * formats with Intl.
 *
 * Fail-safe: an impossible conversion (e.g. multi-series line → bar) returns
 * the original block untouched.
 */
final class WidgetDisplay
{
    /** Label+value family — mutually convertible. */
    private const LABEL_VALUE = ['bar', 'donut', 'funnel', 'progress', 'stages'];

    /** Time-series family. */
    private const SERIES = ['line', 'area'];

    /**
     * Visualization types allowed as an override for a base type. When the
     * built $block is provided, the answer is refined: a multi-series
     * line/area cannot faithfully collapse into the label+value family, so
     * only line ↔ area remain.
     *
     * @param  array<string, mixed>|null  $block
     * @return list<string>
     */
    public static function allowedTypes(string $baseType, ?array $block = null): array
    {
        if (in_array($baseType, self::LABEL_VALUE, true)) {
            return self::LABEL_VALUE;
        }

        if (in_array($baseType, self::SERIES, true)) {
            if ($block !== null && count((array) ($block['series'] ?? [])) !== 1) {
                return self::SERIES;
            }

            return ['line', 'area', 'bar', 'donut'];
        }

        return [];
    }

    /**
     * Convert a built block to a compatible target type. Unconvertible input
     * (unknown family, multi-series → label+value) returns the block as-is.
     *
     * @param  array<string, mixed>  $block
     * @return array<string, mixed>
     */
    public static function convertType(array $block, string $target): array
    {
        $from = (string) ($block['type'] ?? '');
        if ($from === $target || ! in_array($target, self::allowedTypes($from), true)) {
            return $block;
        }

        // line ↔ area: same shape (xLabels + series), only the type changes.
        if (in_array($from, self::SERIES, true) && in_array($target, self::SERIES, true)) {
            $input = ['xLabels' => $block['xLabels'] ?? [], 'series' => $block['series'] ?? []];
            self::carry($input, $block, ['title', 'unit']);

            return BlockValidator::build($target, $input) ?? $block;
        }

        $pairs = self::labelValuePairs($block);
        if ($pairs === null) {
            return $block; // e.g. multi-series → bar has no faithful conversion
        }

        $input = self::inputFromPairs($target, $pairs);
        self::carry($input, $block, ['title', 'unit']);

        return BlockValidator::build($target, $input) ?? $block;
    }

    /**
     * Extract the label+value list from the source block.
     *
     * @param  array<string, mixed>  $block
     * @return list<array{label: string, value: int|float}>|null
     */
    private static function labelValuePairs(array $block): ?array
    {
        $rows = match ((string) ($block['type'] ?? '')) {
            'bar', 'donut' => $block['data'] ?? [],
            'funnel', 'stages' => $block['steps'] ?? [],
            'progress' => $block['items'] ?? [],
            'line', 'area' => self::seriesPairs($block),
            default => null,
        };
        if (! is_array($rows)) {
            return null;
        }

        $out = [];
        foreach ($rows as $r) {
            if (is_array($r) && isset($r['label'], $r['value']) && is_numeric($r['value'])) {
                $out[] = ['label' => (string) $r['label'], 'value' => $r['value'] + 0];
            }
        }

        return $out === [] ? null : $out;
    }

    /**
     * Single series → (xLabel, point) pairs. Multi-series does not convert.
     *
     * @param  array<string, mixed>  $block
     * @return list<array{label: string, value: int|float}>|null
     */
    private static function seriesPairs(array $block): ?array
    {
        $series = $block['series'] ?? [];
        $labels = $block['xLabels'] ?? [];
        if (! is_array($series) || count($series) !== 1 || ! is_array($labels)) {
            return null;
        }
        $points = $series[0]['points'] ?? [];
        if (! is_array($points)) {
            return null;
        }

        $out = [];
        foreach (array_slice($labels, 0, count($points)) as $i => $label) {
            $out[] = ['label' => (string) $label, 'value' => $points[$i] + 0];
        }

        return $out === [] ? null : $out;
    }

    /**
     * @param  list<array{label: string, value: int|float}>  $pairs
     * @return array<string, mixed>
     */
    private static function inputFromPairs(string $target, array $pairs): array
    {
        return match ($target) {
            'funnel' => ['steps' => $pairs],
            // No annotations seeded: they are a pure function of
            // style.annotate, which BlockBuilder re-derives on the next build.
            // Seeding here would make a converted block disagree with it.
            'stages' => ['steps' => $pairs],
            'progress' => ['items' => array_map(
                // Bars proportional to the largest value (progress needs a cap).
                fn (array $p) => $p + ['max' => max(array_column($pairs, 'value'))],
                $pairs,
            )],
            default => ['data' => $pairs], // bar, donut
        };
    }

    /**
     * Copy optional keys (title/unit) from the source block into the new input.
     *
     * @param  array<string, mixed>  $input
     * @param  array<string, mixed>  $block
     * @param  list<string>  $keys
     */
    private static function carry(array &$input, array $block, array $keys): void
    {
        foreach ($keys as $k) {
            if (isset($block[$k]) && is_string($block[$k])) {
                $input[$k] = $block[$k];
            }
        }
    }
}
