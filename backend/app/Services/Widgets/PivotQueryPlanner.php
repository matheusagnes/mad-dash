<?php

namespace App\Services\Widgets;

use App\Exceptions\ApiException;
use App\Services\Semantic\CompiledDataset;
use App\Services\Semantic\CompiledQuery;
use App\Services\Semantic\DatasetValidator;
use App\Services\Semantic\SemanticFormat;
use App\Services\Semantic\SqlBuilder;
use App\Services\Semantic\TableRowScope;
use App\Support\ErrorCodes;

/**
 * PivotQueryPlanner — turns spec.pivot ({rows, cols, values, filters?,
 * options?}) into ONE flat grouped query plan PivotBuilder can fold:
 *
 *     SELECT <row dims>, <col dims>, <value aggs>, <avg companions>
 *     GROUP BY <all dims> ORDER BY <row dims asc>, <col dims asc>
 *     LIMIT <pivot cell cap>
 *
 * built entirely through SqlBuilder's public API (dimensions + metrics +
 * filters + orderBy + rowCap), so every ref resolves ONLY by dataset lookup —
 * the pivot path inherits the model path's injection defense verbatim.
 *
 * avg companions: for every avg value the planner injects synthetic SUM and
 * COUNT metrics over the SAME field and metric filter, appended AFTER the real
 * value columns. PivotBuilder weights totals from them (never an
 * average-of-averages). They are extra result columns only — never exposed as
 * measures, never serialized to the wire. countDistinct values get no
 * companions by design (PivotBuilder nulls their totals and warns).
 *
 * Design guards (422 widget.invalid_spec): 1–3 row dims, 0–2 col dims,
 * 1–5 values, no duplicate fields across the two axes (the rows-then-cols
 * ORDER BY could not address both), no duplicate value metrics (measure keys
 * must stay unique). The RESULT-size caps (pivot_rows/pivot_cols/pivot_cells)
 * live in config and are enforced by PivotBuilder as 422 pivot.too_large.
 */
final class PivotQueryPlanner
{
    public const MAX_ROW_DIMS = 3;

    public const MAX_COL_DIMS = 2;

    public const MAX_VALUES = 5;

    private const OPTION_KEYS = ['rowTotals', 'colTotals', 'grandTotal', 'rowSubtotals'];

    public function __construct(private readonly SqlBuilder $sqlBuilder = new SqlBuilder) {}

    /**
     * @param  array<string, mixed>  $pivot  spec.pivot (filters already param-merged
     *                                       by the caller; {param} placeholders must
     *                                       be gone)
     * @param  int|null  $rowCap  flat-query row cap (defaults to the pivot cell cap)
     * @param  array<string, mixed>  $baseParams  resolved base-param values for
     *                                            SQL-based datasets (see
     *                                            SqlBuilder::resolveBaseParams)
     * @return array{
     *     query: CompiledQuery,
     *     rowDims: int,
     *     colDims: int,
     *     measures: list<array{key: string, label: string, agg: string, valueIndex: int, sumIndex?: int, countIndex?: int, format?: array}>,
     *     rowFields: list<string>,
     *     colFields: list<string>,
     *     options: array{rowTotals?: bool, colTotals?: bool, grandTotal?: bool, rowSubtotals?: bool},
     * }
     */
    public function plan(
        CompiledDataset $dataset,
        array $pivot,
        string $engine,
        ?string $serverVersion = null,
        ?int $rowCap = null,
        array $baseParams = [],
        ?string $timezone = null,
        ?TableRowScope $rowScope = null,
    ): array {
        $rows = $this->normalizeAxis($pivot['rows'] ?? [], 'rows', 1, self::MAX_ROW_DIMS);
        $cols = $this->normalizeAxis($pivot['cols'] ?? [], 'cols', 0, self::MAX_COL_DIMS);
        $values = $this->normalizeValues($pivot['values'] ?? []);
        $options = $this->normalizeOptions($pivot['options'] ?? []);

        // One field, one axis: the rows-then-cols ORDER BY resolves refs by
        // field name, so a field repeated across axes would be unaddressable.
        $seen = [];
        foreach ([...$rows, ...$cols] as $dim) {
            if (isset($seen[$dim['field']])) {
                $this->fail(
                    "Field '{$dim['field']}' appears on both pivot axes; each field may be used once.",
                    ['field' => $dim['field']],
                );
            }
            $seen[$dim['field']] = true;
        }

        // Value metrics must exist BEFORE the query builds — avg companions
        // derive from the metric definition (same error contract as SqlBuilder).
        foreach ($values as $value) {
            $this->assertMetricExists($value['metric'], $dataset);
        }

        // Companion SUM/COUNT metrics for every avg value (same field, same
        // metric filter — identical row population, so the weights are exact).
        $companions = [];
        $companionOf = [];
        foreach ($values as $i => $value) {
            $metric = $dataset->metric($value['metric']);
            if ($metric['agg'] !== 'avg' || ($metric['field'] ?? '*') === '*') {
                continue;
            }

            $sumName = $this->companionName($dataset, $companions, "__pivot_sum_{$i}");
            $countName = $this->companionName($dataset, $companions, "__pivot_count_{$i}");
            $companions[$sumName] = [
                'name' => $sumName,
                'label' => $metric['label'].' (sum)',
                'agg' => 'sum',
                'field' => $metric['field'],
                'filter' => $metric['filter'] ?? [],
            ];
            $companions[$countName] = [
                'name' => $countName,
                'label' => $metric['label'].' (count)',
                'agg' => 'count',
                'field' => $metric['field'],
                'filter' => $metric['filter'] ?? [],
            ];
            $companionOf[$i] = ['sum' => $sumName, 'count' => $countName];
        }

        $queryDataset = $companions === [] ? $dataset : $this->withCompanions($dataset, $companions);

        $dimensions = array_map(
            fn (array $dim) => array_intersect_key($dim, array_flip(['field', 'bucket', 'label'])),
            [...$rows, ...$cols],
        );

        $cap = $rowCap ?? (int) config('mad-dash.limits.pivot_cells', 20000);

        $compiled = $this->sqlBuilder->build($queryDataset, [
            'dimensions' => $dimensions,
            'metrics' => [
                ...array_map(fn (array $v) => $v['metric'], $values),
                ...array_keys($companions),
            ],
            'filters' => $pivot['filters'] ?? [],
            'orderBy' => array_map(
                fn (array $dim) => ['ref' => $dim['field'], 'dir' => 'asc'],
                [...$rows, ...$cols],
            ),
        ], $engine, $serverVersion, $cap, $baseParams, $timezone, $rowScope);

        $nDims = count($rows) + count($cols);
        $companionBase = $nDims + count($values);
        $companionIndex = array_flip(array_keys($companions));

        $measures = [];
        foreach ($values as $i => $value) {
            $metric = $dataset->metric($value['metric']);
            $measure = [
                'key' => $value['metric'],
                'label' => $value['label'] ?? $metric['label'],
                'agg' => $metric['agg'],
                'valueIndex' => $nDims + $i,
            ];
            if (isset($companionOf[$i])) {
                $measure['sumIndex'] = $companionBase + $companionIndex[$companionOf[$i]['sum']];
                $measure['countIndex'] = $companionBase + $companionIndex[$companionOf[$i]['count']];
            }
            // Presentation intent inherited from the aggregated field — the
            // pivot renderer formats each measure's column with it.
            $format = SemanticFormat::forMetric(
                $metric,
                ($metric['field'] ?? '*') !== '*' && $dataset->hasField($metric['field'])
                    ? $dataset->field($metric['field'])
                    : null,
            );
            if ($format !== null) {
                $measure['format'] = $format;
            }
            $measures[] = $measure;
        }

        $labels = array_map(fn (array $c) => $c['label'], $compiled->columns);

        return [
            'query' => $compiled,
            'rowDims' => count($rows),
            'colDims' => count($cols),
            'measures' => $measures,
            'rowFields' => array_slice($labels, 0, count($rows)),
            'colFields' => array_slice($labels, count($rows), count($cols)),
            'options' => $options,
        ];
    }

    /**
     * @return list<array{field: string, bucket?: string, label?: string}>
     */
    private function normalizeAxis(mixed $axis, string $key, int $min, int $max): array
    {
        if (! is_array($axis) || ! array_is_list($axis)) {
            $this->fail("spec.pivot.{$key} must be a list of dimensions.", ['field' => "pivot.{$key}"]);
        }
        if (count($axis) < $min || count($axis) > $max) {
            $this->fail(
                "spec.pivot.{$key} must have between {$min} and {$max} entries.",
                ['field' => "pivot.{$key}", 'count' => count($axis), 'max' => $max],
            );
        }

        $normalized = [];
        foreach ($axis as $i => $dim) {
            if (is_string($dim)) {
                $dim = ['field' => $dim];
            }
            if (! is_array($dim) || array_is_list($dim) || ! is_string($dim['field'] ?? null) || $dim['field'] === '') {
                $this->fail(
                    "spec.pivot.{$key}[{$i}] must be a field name or {field, bucket?}.",
                    ['field' => "pivot.{$key}.{$i}"],
                );
            }
            // Bucket/label shapes are re-validated by SqlBuilder against the
            // dataset (bucket whitelist, date-typed field requirement).
            $normalized[] = $dim;
        }

        return $normalized;
    }

    /**
     * @return list<array{metric: string, label?: string}>
     */
    private function normalizeValues(mixed $values): array
    {
        if (! is_array($values) || ! array_is_list($values)) {
            $this->fail('spec.pivot.values must be a list of {metric} entries.', ['field' => 'pivot.values']);
        }
        if (count($values) < 1 || count($values) > self::MAX_VALUES) {
            $this->fail(
                'spec.pivot.values must have between 1 and '.self::MAX_VALUES.' entries.',
                ['field' => 'pivot.values', 'count' => count($values), 'max' => self::MAX_VALUES],
            );
        }

        $normalized = [];
        $seen = [];
        foreach ($values as $i => $value) {
            if (is_string($value)) {
                $value = ['metric' => $value];
            }
            if (! is_array($value) || array_is_list($value) || ! is_string($value['metric'] ?? null) || $value['metric'] === '') {
                $this->fail(
                    "spec.pivot.values[{$i}] must be a metric name or {metric}.",
                    ['field' => "pivot.values.{$i}"],
                );
            }
            if (isset($value['label']) && ! is_string($value['label'])) {
                $this->fail("spec.pivot.values[{$i}].label must be a string.", ['field' => "pivot.values.{$i}.label"]);
            }
            if (isset($seen[$value['metric']])) {
                $this->fail(
                    "Duplicate pivot value metric '{$value['metric']}' (measure keys must be unique).",
                    ['metric' => $value['metric']],
                );
            }
            $seen[$value['metric']] = true;
            $normalized[] = $value;
        }

        return $normalized;
    }

    /**
     * @return array{rowTotals?: bool, colTotals?: bool, grandTotal?: bool, rowSubtotals?: bool}
     */
    private function normalizeOptions(mixed $options): array
    {
        if ($options === []) {
            return [];
        }
        if (! is_array($options) || array_is_list($options)) {
            $this->fail('spec.pivot.options must be an object of booleans.', ['field' => 'pivot.options']);
        }

        $normalized = [];
        foreach ($options as $key => $value) {
            if (! in_array($key, self::OPTION_KEYS, true)) {
                $this->fail(
                    "Unknown pivot option \"{$key}\" (use: ".implode(', ', self::OPTION_KEYS).').',
                    ['field' => 'pivot.options.'.$key],
                );
            }
            if (! is_bool($value)) {
                $this->fail("spec.pivot.options.{$key} must be a boolean.", ['field' => 'pivot.options.'.$key]);
            }
            $normalized[$key] = $value;
        }

        return $normalized;
    }

    /** Mirror of SqlBuilder::assertMetricExists — same code, same suggestion. */
    private function assertMetricExists(string $name, CompiledDataset $dataset): void
    {
        if ($dataset->hasMetric($name)) {
            return;
        }

        $message = $dataset->hasField($name)
            ? "'{$name}' is a field; pivot values must reference metrics."
            : "Unknown metric '{$name}'.";

        throw new ApiException(
            ErrorCodes::DATASET_UNKNOWN_FIELD,
            $message,
            422,
            array_filter([
                'metric' => $name,
                'suggestion' => $dataset->hasField($name)
                    ? null
                    : DatasetValidator::suggest($name, [...$dataset->metricNames(), ...$dataset->fieldNames()]),
            ]),
        );
    }

    /** A companion name that collides with nothing in the dataset (or a prior companion). */
    private function companionName(CompiledDataset $dataset, array $companions, string $candidate): string
    {
        while ($dataset->hasMetric($candidate) || $dataset->hasField($candidate) || isset($companions[$candidate])) {
            $candidate .= '_';
        }

        return $candidate;
    }

    /**
     * Same dataset plus the synthetic companion metrics. The definition hash
     * is deliberately unchanged — the query fingerprint already folds in the
     * metric NAME list, so companion-bearing queries key distinctly.
     *
     * @param  array<string, array>  $companions
     */
    private function withCompanions(CompiledDataset $dataset, array $companions): CompiledDataset
    {
        $fields = [];
        foreach ($dataset->fieldNames() as $name) {
            $fields[$name] = $dataset->field($name);
        }
        $metrics = [];
        foreach ($dataset->metricNames() as $name) {
            $metrics[$name] = $dataset->metric($name);
        }

        return new CompiledDataset(
            $dataset->definitionHash,
            $dataset->definition,
            $dataset->primary,
            $dataset->tables,
            $dataset->joins,
            $fields,
            [...$metrics, ...$companions],
            $dataset->baseSql,
            $dataset->baseParams,
        );
    }

    private function fail(string $message, array $details = []): never
    {
        throw new ApiException(ErrorCodes::WIDGET_INVALID_SPEC, $message, 422, $details);
    }
}
