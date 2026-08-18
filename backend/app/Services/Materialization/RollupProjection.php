<?php

namespace App\Services\Materialization;

/**
 * The last step of a rollup-served render: fold the stored sum/count pairs
 * back into the averages the query actually asked for.
 *
 * Everything else about a rollup render is a definition swap — the same
 * SqlBuilder, the same runner, the same normalizer. An average is the one
 * thing SQL cannot give back on its own, because the semantic layer's metric
 * grammar is `agg(field)` and `sum(a) / sum(b)` is not of that shape. Rather
 * than teach the compiler a division it would need everywhere else, the pair
 * travels as two columns and is divided HERE, over the normalized rows, one
 * arithmetic operation from the answer.
 *
 *   avg = Σ sum / Σ count
 *
 * — which is the true weighted average, not the average of averages. The
 * divisor is a `count(field)`, never `count(*)`, because SQL's AVG ignores
 * NULLs; an empty divisor yields NULL, exactly as `AVG` over no rows does.
 *
 * When the query asks for no average at all — the common case — this class is
 * an identity and the renderer skips it entirely.
 */
final class RollupProjection
{
    /**
     * @param  int  $dimensions  how many leading columns are dimensions
     * @param  list<array{ref: string, derive: string}>  $metrics  in QUERY order
     */
    public function __construct(
        private readonly int $dimensions,
        private readonly array $metrics,
    ) {}

    /** True when the executed columns are already the requested ones. */
    public function isIdentity(): bool
    {
        foreach ($this->metrics as $metric) {
            if ($metric['derive'] === RollupMatch::DERIVE_AVG) {
                return false;
            }
        }

        return true;
    }

    /**
     * @param  list<list<mixed>>  $rows  normalized, positional, in column order
     * @param  list<array<string, mixed>>  $columns  the CompiledQuery columns
     * @return array{rows: list<list<mixed>>, columns: list<array<string, mixed>>}
     */
    public function apply(array $rows, array $columns): array
    {
        if ($this->isIdentity()) {
            return ['rows' => $rows, 'columns' => $columns];
        }

        // One entry per OUTPUT column: either "take this position" or
        // "divide these two". Built once, applied to every row.
        $plan = [];
        $outputColumns = [];

        for ($i = 0; $i < $this->dimensions; $i++) {
            $plan[] = ['take' => $i];
            $outputColumns[] = $columns[$i] ?? [];
        }

        $position = $this->dimensions;
        foreach ($this->metrics as $index => $metric) {
            if ($metric['derive'] === RollupMatch::DERIVE_AVG) {
                $plan[] = ['divide' => [$position, $position + 1]];
                // The SUM half already carries the metric's label and its
                // inherited format descriptor (RollupSchema copies the
                // presentation intent onto that column), so the folded column
                // only has to re-announce the metric's own name and slot.
                $column = $columns[$position] ?? [];
                $column['ref'] = $metric['ref'];
                $column['key'] = 'm'.$index;
                $column['type'] = 'number';
                $outputColumns[] = $column;
                $position += 2;

                continue;
            }

            $plan[] = ['take' => $position];
            $column = $columns[$position] ?? [];
            $column['key'] = 'm'.$index;
            $outputColumns[] = $column;
            $position++;
        }

        $projected = [];
        foreach ($rows as $row) {
            $out = [];
            foreach ($plan as $step) {
                if (isset($step['take'])) {
                    $out[] = $row[$step['take']] ?? null;

                    continue;
                }

                [$sum, $count] = $step['divide'];
                $out[] = self::divide($row[$sum] ?? null, $row[$count] ?? null);
            }
            $projected[] = $out;
        }

        return ['rows' => $projected, 'columns' => $outputColumns];
    }

    /**
     * The average of a stored pair. NULL when nothing was counted — the same
     * answer `AVG` gives over an empty (or all-NULL) group, and the reason
     * this is not a plain division: a zero divisor here means "no rows", not
     * "an error".
     */
    private static function divide(mixed $sum, mixed $count): ?float
    {
        if (! is_numeric($sum) || ! is_numeric($count) || (float) $count === 0.0) {
            return null;
        }

        return (float) $sum / (float) $count;
    }
}
