<?php

namespace App\Services\Widgets;

use App\Exceptions\ApiException;
use App\Support\ErrorCodes;

/**
 * PivotBuilder — folds ONE flat grouped query result (row dims + col dims +
 * aggregated measures per group) into the dense PivotBlock matrix the
 * frontend renders (frontend/src/shared/blocks/types.ts::PivotBlock).
 *
 * The SQL layer produces:  SELECT <row dims>, <col dims>, <measure aggs>
 *                          GROUP BY <row dims>, <col dims> ORDER BY <row>, <col>
 * and the builder pivots in PHP — no SQL PIVOT/crosstab, no second round trip.
 *
 * Totals/subtotals are computed here, correctly per aggregation:
 *  - sum/count: cells add up.
 *  - min/max:   cells fold.
 *  - avg:       NEVER average-of-averages. The query must inject companion
 *               SUM and COUNT columns (measure.sumIndex/countIndex); totals
 *               are weighted from those. Missing companions → null totals +
 *               an "avg_totals_unavailable" warning.
 *  - countDistinct: cannot be derived from cells at all → null totals +
 *               "countdistinct_totals_unavailable" warning.
 *
 * Row/column key order preserves the SQL ordering (first-seen), so the
 * ORDER BY chosen by the query layer is what the user sees.
 */
final class PivotBuilder
{
    private const ADDITIVE = ['sum', 'count'];

    private const FOLDABLE = ['min', 'max'];

    /**
     * @param  list<list<mixed>>  $rows  normalized result tuples
     * @param  int  $rowDims  number of leading row-dimension columns
     * @param  int  $colDims  number of column-dimension columns following them
     * @param  list<array{key: string, label: string, agg: string, valueIndex: int, sumIndex?: int, countIndex?: int, format?: array}>  $measures
     * @param  list<string>  $rowFields  row-axis field labels, outermost first
     * @param  list<string>  $colFields  column-axis field labels, outermost first
     * @param  array{rowTotals?: bool, colTotals?: bool, grandTotal?: bool, rowSubtotals?: bool}  $options
     * @return array{block: array<string, mixed>, warnings: list<string>}
     */
    public function build(
        array $rows,
        int $rowDims,
        int $colDims,
        array $measures,
        array $rowFields,
        array $colFields,
        array $options = [],
    ): array {
        $limits = config('mad-dash.limits');
        $warnings = [];

        // --- collect distinct axis keys in first-seen (SQL) order ------------
        $rowKeys = [];   // key => index
        $rowTuples = [];
        $colKeys = [];
        $colTuples = [];
        $cellMap = [];   // "rowKey\x1EcolKey" => list<mixed> (raw measure tuple)

        foreach ($rows as $tuple) {
            $rowTuple = array_map($this->stringify(...), array_slice($tuple, 0, $rowDims));
            $colTuple = array_map($this->stringify(...), array_slice($tuple, $rowDims, $colDims));
            $rowKey = implode("\x1F", $rowTuple);
            $colKey = implode("\x1F", $colTuple);

            if (! array_key_exists($rowKey, $rowKeys)) {
                $rowKeys[$rowKey] = count($rowKeys);
                $rowTuples[] = $rowTuple;

                if (count($rowTuples) > ($limits['pivot_rows'] ?? 500)) {
                    $this->tooLarge('rows', count($rowTuples), $limits['pivot_rows'] ?? 500);
                }
            }

            if (! array_key_exists($colKey, $colKeys)) {
                $colKeys[$colKey] = count($colKeys);
                $colTuples[] = $colTuple;

                if (count($colTuples) > ($limits['pivot_cols'] ?? 200)) {
                    $this->tooLarge('cols', count($colTuples), $limits['pivot_cols'] ?? 200);
                }
            }

            $cellMap[$rowKey."\x1E".$colKey] = $tuple;
        }

        // Degenerate 0-col pivot: exactly one column group with an empty tuple.
        if ($colDims === 0) {
            $colTuples = [[]];
            $colKeys = ['' => 0];
        }

        $cellCount = count($rowTuples) * count($colTuples) * count($measures);

        if ($cellCount > ($limits['pivot_cells'] ?? 20000)) {
            $this->tooLarge('cells', $cellCount, $limits['pivot_cells'] ?? 20000);
        }

        // --- dense matrix ----------------------------------------------------
        $measureCount = count($measures);
        $cells = [];

        foreach ($rowTuples as $r => $rowTuple) {
            $rowKey = implode("\x1F", $rowTuple);
            $line = array_fill(0, count($colTuples) * $measureCount, null);

            foreach ($colTuples as $c => $colTuple) {
                $tuple = $cellMap[$rowKey."\x1E".implode("\x1F", $colTuple)] ?? null;

                if ($tuple === null) {
                    continue;
                }

                foreach ($measures as $m => $measure) {
                    $line[$c * $measureCount + $m] = $this->numeric($tuple[$measure['valueIndex']] ?? null);
                }
            }

            $cells[] = $line;
        }

        $block = [
            'type' => 'pivot',
            'rowFields' => array_values($rowFields),
            'colFields' => array_values($colFields),
            'rowHeaders' => $rowTuples,
            'colHeaders' => $colTuples,
            'measures' => array_map(
                fn (array $m) => ['key' => $m['key'], 'label' => $m['label']]
                    + (isset($m['format']) ? ['format' => $m['format']] : []),
                $measures,
            ),
            'cells' => $cells,
        ];

        // --- totals ----------------------------------------------------------
        $fold = fn (array $tuples, int $m) => $this->foldMeasure($measures[$m], $tuples, $warnings);

        if ($options['rowTotals'] ?? true) {
            $block['rowTotals'] = array_map(
                function (array $rowTuple) use ($cellMap, $colTuples, $measures, &$warnings) {
                    $rowKey = implode("\x1F", $rowTuple);
                    $tuples = $this->tuplesFor($cellMap, [$rowKey], array_map(fn ($c) => implode("\x1F", $c), $colTuples));

                    return array_map(
                        fn (int $m) => $this->foldMeasure($measures[$m], $tuples, $warnings),
                        array_keys($measures),
                    );
                },
                $rowTuples,
            );
        }

        if (($options['colTotals'] ?? true) && $rowDims > 0) {
            $colTotals = [];

            foreach ($colTuples as $colTuple) {
                $colKey = implode("\x1F", $colTuple);
                $tuples = $this->tuplesFor($cellMap, array_map(fn ($r) => implode("\x1F", $r), $rowTuples), [$colKey]);

                foreach (array_keys($measures) as $m) {
                    $colTotals[] = $this->foldMeasure($measures[$m], $tuples, $warnings);
                }
            }

            $block['colTotals'] = $colTotals;
        }

        if ($options['grandTotal'] ?? true) {
            $all = array_values($cellMap);
            $block['grandTotal'] = array_map(
                fn (int $m) => $this->foldMeasure($measures[$m], $all, $warnings),
                array_keys($measures),
            );
        }

        if (($options['rowSubtotals'] ?? false) && $rowDims > 1) {
            $block['rowSubtotals'] = $this->rowSubtotals(
                $rowTuples, $colTuples, $cellMap, $measures, $warnings,
            );
        }

        return ['block' => $block, 'warnings' => array_values(array_unique($warnings))];
    }

    /**
     * Subtotals for every row-axis prefix group (depth 1..rowDims-1), in the
     * order the groups appear. `total` folds the whole group across columns.
     *
     * @return list<array{path: list<string>, cells: list<int|float|null>, total: list<int|float|null>}>
     */
    private function rowSubtotals(
        array $rowTuples,
        array $colTuples,
        array $cellMap,
        array $measures,
        array &$warnings,
    ): array {
        $depths = count($rowTuples[0] ?? []) - 1;
        $out = [];

        for ($depth = 1; $depth <= $depths; $depth++) {
            $groups = [];

            foreach ($rowTuples as $tuple) {
                $path = array_slice($tuple, 0, $depth);
                $groups[implode("\x1F", $path)] ??= ['path' => $path, 'rows' => []];
                $groups[implode("\x1F", $path)]['rows'][] = implode("\x1F", $tuple);
            }

            foreach ($groups as $group) {
                $line = [];

                foreach ($colTuples as $colTuple) {
                    $tuples = $this->tuplesFor($cellMap, $group['rows'], [implode("\x1F", $colTuple)]);

                    foreach (array_keys($measures) as $m) {
                        $line[] = $this->foldMeasure($measures[$m], $tuples, $warnings);
                    }
                }

                $groupTuples = $this->tuplesFor(
                    $cellMap,
                    $group['rows'],
                    array_map(fn ($c) => implode("\x1F", $c), $colTuples),
                );

                $out[] = [
                    'path' => $group['path'],
                    'cells' => $line,
                    'total' => array_map(
                        fn (int $m) => $this->foldMeasure($measures[$m], $groupTuples, $warnings),
                        array_keys($measures),
                    ),
                ];
            }
        }

        return $out;
    }

    /** @return list<list<mixed>> raw tuples for the (rows × cols) selection */
    private function tuplesFor(array $cellMap, array $rowKeys, array $colKeys): array
    {
        $out = [];

        foreach ($rowKeys as $rowKey) {
            foreach ($colKeys as $colKey) {
                $tuple = $cellMap[$rowKey."\x1E".$colKey] ?? null;

                if ($tuple !== null) {
                    $out[] = $tuple;
                }
            }
        }

        return $out;
    }

    /**
     * Folds one measure across a set of source tuples, honoring its agg.
     * Returns null (and records a warning) when the agg cannot be folded.
     */
    private function foldMeasure(array $measure, array $tuples, array &$warnings): int|float|null
    {
        if ($tuples === []) {
            return null;
        }

        $agg = $measure['agg'];
        $values = [];

        foreach ($tuples as $tuple) {
            $value = $this->numeric($tuple[$measure['valueIndex']] ?? null);

            if ($value !== null) {
                $values[] = $value;
            }
        }

        if (in_array($agg, self::ADDITIVE, true)) {
            return $values === [] ? null : array_sum($values);
        }

        if (in_array($agg, self::FOLDABLE, true)) {
            return $values === [] ? null : ($agg === 'min' ? min($values) : max($values));
        }

        if ($agg === 'avg') {
            // Weighted average from companion SUM/COUNT columns — never an
            // average of averages.
            if (! isset($measure['sumIndex'], $measure['countIndex'])) {
                $warnings[] = 'avg_totals_unavailable';

                return null;
            }

            $sum = 0.0;
            $count = 0.0;

            foreach ($tuples as $tuple) {
                $sum += (float) ($this->numeric($tuple[$measure['sumIndex']] ?? null) ?? 0);
                $count += (float) ($this->numeric($tuple[$measure['countIndex']] ?? null) ?? 0);
            }

            return $count > 0.0 ? $sum / $count : null;
        }

        if ($agg === 'countDistinct') {
            // Distinct counts do not compose across groups.
            $warnings[] = 'countdistinct_totals_unavailable';

            return null;
        }

        $warnings[] = 'unknown_agg_totals_unavailable';

        return null;
    }

    private function numeric(mixed $value): int|float|null
    {
        if ($value === null || is_int($value) || is_float($value)) {
            return $value;
        }

        if (is_numeric($value)) {
            $float = (float) $value;

            return floor($float) === $float && abs($float) < PHP_INT_MAX ? (int) $float : $float;
        }

        return null;
    }

    private function stringify(mixed $value): string
    {
        if ($value === null) {
            return '∅';
        }

        if (is_bool($value)) {
            return $value ? 'true' : 'false';
        }

        return (string) $value;
    }

    private function tooLarge(string $axis, int $count, int $max): never
    {
        throw new ApiException(
            ErrorCodes::PIVOT_TOO_LARGE,
            'The pivot result exceeds the configured size limits.',
            422,
            [
                'axis' => $axis,
                'count' => $count,
                'max' => $max,
                'hint' => 'Add a filter or remove a row/column dimension.',
            ],
        );
    }
}
