<?php

namespace App\Services\Materialization;

use App\Exceptions\ApiException;
use App\Services\Semantic\CompiledDataset;
use App\Support\ErrorCodes;

/**
 * The bridge between a rollup's DEFINITION and the two query specs it turns
 * into: the one that BUILDS it (an aggregate over the source) and the one that
 * READS it (the same aggregate over the stored table).
 *
 * Both are ordinary model-query specs handed to the ordinary SqlBuilder. There
 * is no second query engine here and no hand-written SQL — a pre-aggregation
 * is "the same compiler, pointed at a smaller table", exactly as
 * materialization is.
 *
 * PHYSICAL LAYOUT of `rollup_{ulid}`, and why it looks like this:
 *
 *   country     TEXT     one column per stored dimension, named after the
 *   order_date  TEXT     field, plus the time dimension already truncated to
 *                        its grain (so re-bucketing coarser is a plain
 *                        date_trunc over a date, not a timezone problem)
 *   mdr_v0      NUMERIC  one column per ADDITIVE metric
 *   mdr_s1      NUMERIC  a re-derivable metric (avg) stores the PAIR the
 *   mdr_n1      NUMERIC  average is recoverable from: sum and count
 *
 * The `mdr_` prefix is reserved: a model that already uses it is refused
 * rather than silently overwritten (see {@see assertReservedPrefixFree()}).
 * Metric columns are numbered rather than named after their metric because a
 * metric name may be 64 characters — the identifier ceiling — and a prefixed
 * copy of it would not fit.
 *
 * SUM IS THE RE-AGGREGATOR OF COUNT. Reading a `count` metric back sums the
 * stored counts; only `min`/`max` re-aggregate with themselves. That single
 * substitution is the whole of "aggregate awareness" at the SQL level; every
 * other guarantee lives in {@see RollupMatcher}, which decides whether the
 * substitution is legitimate for the query at hand.
 */
final class RollupSchema
{
    /** FROM alias of the rollup table in the derived definition. */
    public const ALIAS = 'r';

    /** Reserved column/metric prefix — see the class docblock. */
    public const PREFIX = 'mdr_';

    /**
     * Refuse a model whose own names would collide with the generated ones.
     * Absurdly unlikely, and cheap to make impossible.
     */
    public static function assertReservedPrefixFree(CompiledDataset $dataset): void
    {
        foreach ([...$dataset->fieldNames(), ...$dataset->metricNames()] as $name) {
            if (str_starts_with($name, self::PREFIX)) {
                throw new ApiException(
                    ErrorCodes::ROLLUP_INVALID,
                    'This model uses the reserved name prefix "'.self::PREFIX.'" ('.$name.'); '
                        .'rename that field or metric to build a pre-aggregation.',
                    422,
                    ['field' => 'definition', 'reason' => 'reserved_prefix', 'name' => $name],
                );
            }
        }
    }

    /**
     * The BUILD plan: a dataset definition carrying the extra metrics an
     * average decomposes into, the query spec that produces one row per stored
     * group, and the physical columns that query writes — in SELECT order,
     * which is the order the rows arrive in.
     *
     * @return array{definition: array, query: array, columns: list<array{name: string, type: string}>}
     */
    public function buildPlan(CompiledDataset $dataset, RollupDefinition $rollup, int $limit): array
    {
        self::assertReservedPrefixFree($dataset);

        $definition = $dataset->definition;
        $dimensions = [];
        $columns = [];

        foreach ($rollup->dimensions as $name) {
            $field = $this->field($dataset, $name);
            $dimensions[] = ['field' => $name];
            $columns[] = ['name' => $name, 'type' => (string) $field['type']];
        }

        if ($rollup->timeDimension !== null) {
            $name = $rollup->timeDimension['field'];
            $field = $this->field($dataset, $name);
            if (! in_array($field['type'], ['date', 'datetime'], true)) {
                throw new ApiException(
                    ErrorCodes::ROLLUP_INVALID,
                    "The time dimension '$name' is not a date field.",
                    422,
                    ['field' => 'timeDimension.field', 'reason' => 'not_a_date'],
                );
            }
            $dimensions[] = ['field' => $name, 'bucket' => $rollup->timeDimension['grain']];
            // Truncation yields a DATE on every engine (see the semantic-layer
            // date-bucketing contract), whatever the source column was.
            $columns[] = ['name' => $name, 'type' => 'date'];
        }

        $metrics = [];
        foreach ($rollup->metrics as $index => $name) {
            $metric = $this->metric($dataset, $name);

            if (in_array($metric['agg'], RollupDefinition::DERIVED_AGGS, true)) {
                // An average is stored as the pair it is recoverable from.
                // Both halves carry the metric's own filter, so `avg(total)
                // where status = 'paid'` decomposes into the sum and the count
                // OF THE PAID ROWS — and `count(field)` (never `count(*)`)
                // because AVG ignores NULLs and so must the divisor.
                foreach ([['s', 'sum'], ['n', 'count']] as [$suffix, $agg]) {
                    $synthetic = self::PREFIX.$suffix.$index;
                    $definition['metrics'][] = [
                        'name' => $synthetic,
                        'label' => $metric['label'],
                        'agg' => $agg,
                        'field' => $metric['field'],
                        'filter' => $metric['filter'],
                    ];
                    $metrics[] = $synthetic;
                    $columns[] = ['name' => $synthetic, 'type' => 'number'];
                }

                continue;
            }

            if (! in_array($metric['agg'], RollupDefinition::ADDITIVE_AGGS, true)) {
                throw new ApiException(
                    ErrorCodes::ROLLUP_INVALID,
                    "Metric '$name' (".$metric['agg'].') cannot be pre-aggregated: its value at one grain '
                        .'says nothing about its value at another.',
                    422,
                    ['field' => 'metrics', 'reason' => 'metric_not_additive', 'metric' => $name],
                );
            }

            $metrics[] = $name;
            $columns[] = ['name' => self::valueColumn($index), 'type' => $this->columnType($dataset, $metric)];
        }

        return [
            'definition' => $definition,
            'query' => [
                'dimensions' => $dimensions,
                'metrics' => $metrics,
                'filters' => $rollup->filters,
                'limit' => $limit,
            ],
            'columns' => $columns,
        ];
    }

    /**
     * The stored table described back to the compiler as a dataset: one field
     * per physical column, and one metric per rollup metric that
     * RE-AGGREGATES it (`sum` over stored counts, `min` over stored minima).
     *
     * Presentation intent is copied onto the value columns so a rollup-served
     * render carries the same currency/percent descriptors as a live one —
     * the numbers being identical would not be enough if the money stopped
     * looking like money.
     */
    public function derivedDefinition(CompiledDataset $dataset, RollupDefinition $rollup, string $table): array
    {
        $fields = [];
        $metrics = [];

        foreach ($rollup->dimensions as $name) {
            $fields[] = $this->dimensionField($dataset, $name, (string) $this->field($dataset, $name)['type']);
        }

        if ($rollup->timeDimension !== null) {
            $fields[] = $this->dimensionField($dataset, $rollup->timeDimension['field'], 'date');
        }

        foreach ($rollup->metrics as $index => $name) {
            $metric = $this->metric($dataset, $name);
            $intent = $this->intent($dataset, $metric);

            if (in_array($metric['agg'], RollupDefinition::DERIVED_AGGS, true)) {
                $fields[] = [
                    'name' => self::sumColumn($index),
                    'label' => $metric['label'],
                    'type' => 'number',
                    'table' => self::ALIAS,
                    'column' => self::sumColumn($index),
                ] + $intent;
                $fields[] = [
                    'name' => self::countColumn($index),
                    'label' => $metric['label'],
                    'type' => 'number',
                    'table' => self::ALIAS,
                    'column' => self::countColumn($index),
                ];
                $metrics[] = [
                    'name' => self::sumMetric($index),
                    'label' => $metric['label'],
                    'agg' => 'sum',
                    'field' => self::sumColumn($index),
                ];
                $metrics[] = [
                    'name' => self::countMetric($index),
                    'label' => $metric['label'],
                    'agg' => 'sum',
                    'field' => self::countColumn($index),
                ];

                continue;
            }

            $fields[] = [
                'name' => self::valueColumn($index),
                'label' => $metric['label'],
                'type' => $this->columnType($dataset, $metric),
                'table' => self::ALIAS,
                'column' => self::valueColumn($index),
            ] + $intent;
            $metrics[] = [
                'name' => $name,
                'label' => $metric['label'],
                // THE substitution: a stored count re-aggregates by SUM.
                'agg' => $metric['agg'] === 'count' ? 'sum' : $metric['agg'],
                'field' => self::valueColumn($index),
            ];
        }

        return [
            'primary' => self::ALIAS,
            'tables' => [['alias' => self::ALIAS, 'name' => $table]],
            'joins' => [],
            'fields' => $fields,
            'metrics' => $metrics,
        ];
    }

    /**
     * The query the rollup actually executes: same dimensions (a bucket is
     * idempotent — truncating month-starts to months changes nothing), same
     * ordering and limit, metrics swapped for their stored counterparts, and
     * only the filters {@see RollupMatcher} said to keep.
     *
     * @param  array<string, mixed>  $query
     * @return array<string, mixed>
     */
    public function rewriteQuery(array $query, RollupMatch $match, RollupDefinition $rollup): array
    {
        $metrics = [];

        foreach ($match->metrics as $metric) {
            $index = array_search($metric['ref'], $rollup->metrics, true);

            if ($metric['derive'] === RollupMatch::DERIVE_AVG) {
                $metrics[] = self::sumMetric((int) $index);
                $metrics[] = self::countMetric((int) $index);

                continue;
            }

            $metrics[] = $metric['ref'];
        }

        $query['metrics'] = $metrics;
        $query['filters'] = $match->filters;

        return $query;
    }

    public static function valueColumn(int $index): string
    {
        return self::PREFIX.'v'.$index;
    }

    public static function sumColumn(int $index): string
    {
        return self::PREFIX.'s'.$index;
    }

    public static function countColumn(int $index): string
    {
        return self::PREFIX.'n'.$index;
    }

    public static function sumMetric(int $index): string
    {
        return self::PREFIX.'as'.$index;
    }

    public static function countMetric(int $index): string
    {
        return self::PREFIX.'an'.$index;
    }

    /** A stored dimension, described back with its original presentation. */
    private function dimensionField(CompiledDataset $dataset, string $name, string $type): array
    {
        $field = $this->field($dataset, $name);

        $derived = [
            'name' => $name,
            'label' => $field['label'] ?? $name,
            'type' => $type,
            'table' => self::ALIAS,
            'column' => $name,
        ];

        foreach (['semanticType', 'formatOptions'] as $key) {
            // A truncated time column is a DATE whatever the source column
            // meant, exactly as a bucketed dimension is on the live path.
            if (($field[$key] ?? null) !== null && $type === ($field['type'] ?? null)) {
                $derived[$key] = $field[$key];
            }
        }

        return $derived;
    }

    /**
     * The presentation intent a metric's stored column must carry so that
     * SemanticFormat produces the same descriptor over the rollup as over the
     * source: counts are a number of ROWS (quantity, options dropped),
     * everything else inherits the aggregated field.
     *
     * @param  array<string, mixed>  $metric
     * @return array<string, mixed>
     */
    private function intent(CompiledDataset $dataset, array $metric): array
    {
        if (in_array($metric['agg'], ['count', 'countDistinct'], true)) {
            return ['semanticType' => 'quantity'];
        }

        $field = ($metric['field'] ?? '*') !== '*' && $dataset->hasField($metric['field'])
            ? $dataset->field($metric['field'])
            : null;

        if ($field === null) {
            return [];
        }

        $intent = [];
        foreach (['semanticType', 'formatOptions'] as $key) {
            if (($field[$key] ?? null) !== null) {
                $intent[$key] = $field[$key];
            }
        }

        return $intent;
    }

    /**
     * The physical type of a metric column: a count or a sum is a number; a
     * min/max keeps the aggregated field's type, so a `min(order_date)` comes
     * back as the date it is rather than as a mangled number.
     *
     * @param  array<string, mixed>  $metric
     */
    private function columnType(CompiledDataset $dataset, array $metric): string
    {
        if (! in_array($metric['agg'], ['min', 'max'], true)) {
            return 'number';
        }

        $field = $metric['field'] ?? '*';

        return $field !== '*' && $dataset->hasField($field)
            ? (string) $dataset->field($field)['type']
            : 'number';
    }

    private function field(CompiledDataset $dataset, string $name): array
    {
        if (! $dataset->hasField($name)) {
            throw new ApiException(
                ErrorCodes::ROLLUP_INVALID,
                "Unknown field '$name'.",
                422,
                ['field' => 'dimensions', 'reason' => 'unknown_field', 'name' => $name],
            );
        }

        return $dataset->field($name);
    }

    private function metric(CompiledDataset $dataset, string $name): array
    {
        if (! $dataset->hasMetric($name)) {
            throw new ApiException(
                ErrorCodes::ROLLUP_INVALID,
                "Unknown metric '$name'.",
                422,
                ['field' => 'metrics', 'reason' => 'unknown_metric', 'name' => $name],
            );
        }

        return $dataset->metric($name);
    }
}
