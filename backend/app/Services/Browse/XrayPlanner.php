<?php

namespace App\Services\Browse;

/**
 * The X-ray HEURISTICS — the part users will ask about ("why did it pick those
 * charts?"). Pure and deterministic: same model + same profile in, same plan
 * out, no LLM, no randomness, no clock. It is unit-testable without a database
 * and without a single query.
 *
 * The plan is a list of WIDGET DRAFTS ({slot, kind, name, spec, w, h}) that
 * {@see XrayBuilder} persists through the ordinary writers, so everything
 * X-ray makes is a normal widget on a normal dashboard.
 *
 * ── The rules ────────────────────────────────────────────────────────────
 *
 * 1. KPI ROW (always, one widget). The row count first — the one number every
 *    table has — then up to `max_measures` numeric MEASURES. A numeric column
 *    is a measure unless it is a key (primary/foreign, or an id/code/zip-shaped
 *    name): summing `customer_id` is the classic auto-dashboard embarrassment.
 *    Money and volume names (total, valor, revenue, price, qty…) outrank
 *    anything else; rate-shaped names (rate, ratio, percent, score…) are
 *    AVERAGED instead of summed.
 *
 * 2. TIME SERIES (up to `max_time_series`, one per date column). Date columns
 *    are ranked by name (created_at/data/date/emitted…) and then by how
 *    populated they are in the profile. The GRAIN comes from the observed span
 *    (profile min/max): ≤45 days → day, ≤200 → week, ≤1100 → month, ≤4000 →
 *    quarter, beyond → year. With no profile the grain is `month`, which is
 *    readable at every scale a first look cares about.
 *
 * 3. TOP-N BREAKDOWNS (up to `max_breakdowns`). Only LOW-CARDINALITY text or
 *    boolean columns: 2 to `max_dimension_cardinality` distinct values in the
 *    profile. Free-form text (description, comment, url, json, …) is excluded
 *    by name and by type — it is data, not a dimension. Each breakdown charts
 *    the primary measure (or the row count when the table has none), ordered
 *    descending and capped at `breakdown_rows`; a column with ≤6 values gets a
 *    donut, anything wider a bar.
 *
 * 4. SAMPLE TABLE (always, last). Raw rows for a table, a grouped table for a
 *    model whose base relation X-ray does not own.
 *
 * A table with no date, no measure and no low-cardinality column still gets
 * rules 1 and 4 — a row count and a sample beat an empty page.
 */
class XrayPlanner
{
    /** Grid width the layout flows in (LayoutSanitizer's canvas). */
    public const COLUMNS = 12;

    /** Date-column names that read as "the" event date. */
    private const DATE_NAMES = '/(created|criado|inserted|occurred|ocorr|emit|issue|order|pedido|paid|pago|start|inicio|início|event|data|date|_at$|^dt_|timestamp)/i';

    /** Neutral English defaults; the client sends the user's language. */
    private const DEFAULT_LABELS = [
        'kpis' => 'KPIs',
        'rowCount' => 'Rows',
        'overTime' => 'over time',
        'by' => 'by',
        'sample' => 'Sample',
    ];

    /**
     * @param  list<array<string, mixed>>  $fields  dataset definition fields
     * @param  list<array<string, mixed>>  $metrics  dataset definition metrics
     * @param  array<string, array<string, mixed>>  $stats  column name → profile entry
     * @param  array<string, array{isPrimary: bool, isForeign: bool}>  $flags
     * @param  array<string, string>  $labels  composition vocabulary (see DEFAULT_LABELS)
     * @param  string|null  $sampleSql  raw SELECT for the sample table; null falls
     *                                  back to a grouped model table
     * @return list<array{slot: string, kind: string, name: string, spec: array<string, mixed>, w: int, h: int}>
     */
    public function plan(
        array $fields,
        array $metrics,
        array $stats = [],
        array $flags = [],
        array $labels = [],
        ?string $sampleSql = null,
    ): array {
        $labels = array_merge(self::DEFAULT_LABELS, array_filter($labels, is_string(...)));

        $rowCount = $this->rowCountMetric($metrics);
        $measures = $this->measures($metrics, $fields, $flags);
        $primary = $measures[0] ?? null;
        $charted = $primary ?? $rowCount;
        $plans = [];

        if ($rowCount !== null || $measures !== []) {
            $plans[] = $this->kpiPlan($rowCount, $measures, $labels);
        }

        // Every chart needs something to plot. A model with neither a count nor
        // a numeric measure gets the sample table and nothing else — an honest
        // outcome for a table that carries no numbers at all.
        if ($charted !== null) {
            foreach ($this->dateFields($fields, $stats) as $date) {
                $plans[] = $this->timeSeriesPlan($date, $charted, $stats, $labels);
            }

            foreach ($this->dimensions($fields, $stats, $flags) as $dimension) {
                $plans[] = $this->breakdownPlan($dimension, $charted, $stats, $labels);
            }
        }

        $sample = $this->samplePlan($fields, $rowCount, $labels, $sampleSql);
        if ($sample !== null) {
            $plans[] = $sample;
        }

        return array_slice($plans, 0, max(1, (int) config('mad-dash.browse.xray.max_widgets', 8)));
    }

    /**
     * Flow the planned cards into `{widget, x, y, w, h}` layout items on the
     * 12-column grid, wrapping when a card does not fit the current row.
     *
     * @param  list<array{w: int, h: int}>  $plans
     * @param  list<string>  $ulids  widget ulid per plan, same order
     * @return list<array<string, mixed>>
     */
    public function layout(array $plans, array $ulids): array
    {
        $items = [];
        $x = 0;
        $y = 0;
        $rowHeight = 0;

        foreach ($plans as $i => $plan) {
            if (! isset($ulids[$i])) {
                continue;
            }

            $w = max(1, min(self::COLUMNS, (int) $plan['w']));

            if ($x + $w > self::COLUMNS) {
                $x = 0;
                $y += $rowHeight;
                $rowHeight = 0;
            }

            $items[] = [
                'widget' => $ulids[$i],
                'x' => $x,
                'y' => $y,
                'w' => $w,
                'h' => max(1, (int) $plan['h']),
            ];

            $x += $w;
            $rowHeight = max($rowHeight, (int) $plan['h']);
        }

        return $items;
    }

    /**
     * The row-count metric of a generated model, or the first `count(*)` of a
     * hand-built one. Null only when a model declares no count at all.
     *
     * @param  list<array<string, mixed>>  $metrics
     * @return array<string, mixed>|null
     */
    public function rowCountMetric(array $metrics): ?array
    {
        foreach ($metrics as $metric) {
            if (($metric['agg'] ?? null) === 'count' && ($metric['field'] ?? null) === '*') {
                return $metric;
            }
        }

        return null;
    }

    /**
     * Numeric measures worth a KPI tile, best first. Keys never qualify.
     *
     * @param  list<array<string, mixed>>  $metrics
     * @param  list<array<string, mixed>>  $fields
     * @param  array<string, array{isPrimary: bool, isForeign: bool}>  $flags
     * @return list<array<string, mixed>>
     */
    public function measures(array $metrics, array $fields, array $flags = []): array
    {
        $types = [];
        foreach ($fields as $field) {
            $types[(string) ($field['name'] ?? '')] = (string) ($field['type'] ?? '');
        }

        $ranked = [];

        foreach (array_values($metrics) as $index => $metric) {
            $field = (string) ($metric['field'] ?? '');

            if ($field === '*' || ! in_array($metric['agg'] ?? null, ['sum', 'avg'], true)) {
                continue;
            }

            if (($types[$field] ?? '') !== 'number') {
                continue;
            }

            $flag = $flags[$field] ?? ['isPrimary' => false, 'isForeign' => false];
            if (ColumnTypes::isIdentifierLike($field, $flag['isPrimary'], $flag['isForeign'])) {
                continue;
            }

            // Descending score, then declaration order — a total ordering, so
            // the same model always yields the same KPI row.
            $ranked[] = ['order' => [-ColumnTypes::measureScore($field), $index], 'metric' => $metric];
        }

        usort($ranked, fn (array $a, array $b) => $a['order'] <=> $b['order']);

        return array_map(
            fn (array $entry) => $entry['metric'],
            array_slice($ranked, 0, max(1, (int) config('mad-dash.browse.xray.max_measures', 3))),
        );
    }

    /**
     * Date/datetime fields worth a time series, best first.
     *
     * @param  list<array<string, mixed>>  $fields
     * @param  array<string, array<string, mixed>>  $stats
     * @return list<array<string, mixed>>
     */
    public function dateFields(array $fields, array $stats = []): array
    {
        $ranked = [];

        foreach (array_values($fields) as $index => $field) {
            if (! in_array($field['type'] ?? null, ['date', 'datetime'], true)) {
                continue;
            }

            $name = (string) $field['name'];
            $stat = $stats[$name] ?? [];

            // An all-null date column charts nothing; push it behind the rest
            // rather than dropping it (the profile is a sample, not proof).
            $empty = ($stat['nullPercent'] ?? null) !== null && (float) $stat['nullPercent'] >= 100.0;
            $named = preg_match(self::DATE_NAMES, $name) === 1 ? 0 : 1;

            $ranked[] = ['order' => [$empty ? 1 : 0, $named, $index], 'field' => $field];
        }

        usort($ranked, fn (array $a, array $b) => $a['order'] <=> $b['order']);

        return array_slice(
            array_map(fn (array $entry) => $entry['field'], $ranked),
            0,
            max(0, (int) config('mad-dash.browse.xray.max_time_series', 2)),
        );
    }

    /**
     * Low-cardinality dimensions worth a breakdown, best first.
     *
     * @param  list<array<string, mixed>>  $fields
     * @param  array<string, array<string, mixed>>  $stats
     * @param  array<string, array{isPrimary: bool, isForeign: bool}>  $flags
     * @return list<array<string, mixed>>
     */
    public function dimensions(array $fields, array $stats = [], array $flags = []): array
    {
        $ceiling = max(2, (int) config('mad-dash.browse.xray.max_dimension_cardinality', 50));
        $ranked = [];

        foreach (array_values($fields) as $index => $field) {
            if (! in_array($field['type'] ?? null, ['string', 'boolean'], true)) {
                continue;
            }

            $name = (string) $field['name'];
            $flag = $flags[$name] ?? ['isPrimary' => false, 'isForeign' => false];

            if (ColumnTypes::isIdentifierLike($name, $flag['isPrimary'], $flag['isForeign'])) {
                continue;
            }

            if (ColumnTypes::isFreeText($name, $stats[$name]['nativeType'] ?? null)) {
                continue;
            }

            $distinct = $stats[$name]['distinctCount'] ?? null;

            if (is_int($distinct)) {
                // One value is a constant column, and anything past the ceiling
                // is an identifier in disguise — neither makes a chart.
                if ($distinct < 2 || $distinct > $ceiling) {
                    continue;
                }
                $tier = $distinct <= 12 ? 0 : 1;
            } else {
                // No profile: still eligible, ranked last. The query is capped
                // at breakdown_rows either way, so the cost is bounded even if
                // the guess is wrong.
                $tier = 2;
            }

            $ranked[] = ['order' => [$tier, $index], 'field' => $field];
        }

        usort($ranked, fn (array $a, array $b) => $a['order'] <=> $b['order']);

        return array_slice(
            array_map(fn (array $entry) => $entry['field'], $ranked),
            0,
            max(0, (int) config('mad-dash.browse.xray.max_breakdowns', 3)),
        );
    }

    /**
     * Bucket grain from the observed span of a date column.
     *
     * @param  array<string, mixed>  $stat
     */
    public function grain(array $stat): string
    {
        $min = $this->timestamp($stat['min'] ?? null);
        $max = $this->timestamp($stat['max'] ?? null);

        if ($min === null || $max === null || $max < $min) {
            return 'month';
        }

        $days = (int) floor(($max - $min) / 86400);

        return match (true) {
            $days <= 45 => 'day',
            $days <= 200 => 'week',
            $days <= 1100 => 'month',
            $days <= 4000 => 'quarter',
            default => 'year',
        };
    }

    /**
     * @param  array<string, mixed>|null  $rowCount
     * @param  list<array<string, mixed>>  $measures
     * @param  array<string, string>  $labels
     * @return array{slot: string, kind: string, name: string, spec: array<string, mixed>, w: int, h: int}
     */
    private function kpiPlan(?array $rowCount, array $measures, array $labels): array
    {
        $items = [];
        $names = [];

        if ($rowCount !== null) {
            $items[] = ['label' => $labels['rowCount'], 'col' => (string) $rowCount['name']];
            $names[] = (string) $rowCount['name'];
        }

        foreach ($measures as $measure) {
            $items[] = ['label' => (string) ($measure['label'] ?? $measure['name']), 'col' => (string) $measure['name']];
            $names[] = (string) $measure['name'];
        }

        return [
            'slot' => 'kpis',
            'kind' => 'model',
            'name' => $labels['kpis'],
            'spec' => [
                'query' => ['dimensions' => [], 'metrics' => $names],
                'params' => [],
                'map' => ['items' => $items],
                'display' => ['type' => 'kpis', 'style' => ['title' => $labels['kpis']]],
            ],
            'w' => self::COLUMNS,
            'h' => 2,
        ];
    }

    /**
     * @param  array<string, mixed>  $field
     * @param  array<string, mixed>|null  $metric
     * @param  array<string, array<string, mixed>>  $stats
     * @param  array<string, string>  $labels
     * @return array{slot: string, kind: string, name: string, spec: array<string, mixed>, w: int, h: int}
     */
    private function timeSeriesPlan(array $field, ?array $metric, array $stats, array $labels): array
    {
        $fieldName = (string) $field['name'];
        $metricName = (string) ($metric['name'] ?? '');
        $metricLabel = (string) ($metric['label'] ?? $metricName);
        $name = trim($metricLabel.' '.$labels['overTime']);

        return [
            'slot' => 'timeseries',
            'kind' => 'model',
            'name' => $name,
            'spec' => [
                'query' => [
                    'dimensions' => [['field' => $fieldName, 'bucket' => $this->grain($stats[$fieldName] ?? [])]],
                    'metrics' => [$metricName],
                    'orderBy' => [['ref' => $fieldName, 'dir' => 'asc']],
                ],
                'params' => [],
                'map' => [
                    'xCol' => $fieldName,
                    'series' => [['name' => $metricLabel, 'col' => $metricName, 'area' => true]],
                ],
                'display' => ['type' => 'area', 'style' => ['title' => $name]],
            ],
            'w' => self::COLUMNS,
            'h' => 4,
        ];
    }

    /**
     * @param  array<string, mixed>  $field
     * @param  array<string, mixed>|null  $metric
     * @param  array<string, array<string, mixed>>  $stats
     * @param  array<string, string>  $labels
     * @return array{slot: string, kind: string, name: string, spec: array<string, mixed>, w: int, h: int}
     */
    private function breakdownPlan(array $field, ?array $metric, array $stats, array $labels): array
    {
        $fieldName = (string) $field['name'];
        $fieldLabel = (string) ($field['label'] ?? $fieldName);
        $metricName = (string) ($metric['name'] ?? '');
        $metricLabel = (string) ($metric['label'] ?? $metricName);
        $distinct = $stats[$fieldName]['distinctCount'] ?? null;
        $name = trim($metricLabel.' '.$labels['by'].' '.mb_strtolower($fieldLabel));

        return [
            'slot' => 'breakdown',
            'kind' => 'model',
            'name' => $name,
            'spec' => [
                'query' => [
                    'dimensions' => [['field' => $fieldName]],
                    'metrics' => [$metricName],
                    'orderBy' => [['ref' => $metricName, 'dir' => 'desc']],
                    'limit' => max(1, (int) config('mad-dash.browse.xray.breakdown_rows', 10)),
                ],
                'params' => [],
                'map' => ['labelCol' => $fieldName, 'valueCol' => $metricName],
                'display' => [
                    'type' => is_int($distinct) && $distinct <= 6 ? 'donut' : 'bar',
                    'style' => ['title' => $name],
                ],
            ],
            'w' => 4,
            'h' => 4,
        ];
    }

    /**
     * Raw rows when X-ray owns the base table; otherwise a grouped table over
     * the model's own first few fields (a model may sit on joins and SQL this
     * service must not reinvent).
     *
     * @param  list<array<string, mixed>>  $fields
     * @param  array<string, mixed>|null  $rowCount
     * @param  array<string, string>  $labels
     * @return array{slot: string, kind: string, name: string, spec: array<string, mixed>, w: int, h: int}|null
     */
    private function samplePlan(array $fields, ?array $rowCount, array $labels, ?string $sampleSql): ?array
    {
        $rows = max(1, (int) config('mad-dash.browse.xray.sample_rows', 50));
        $name = $labels['sample'];

        if ($sampleSql !== null) {
            return [
                'slot' => 'sample',
                'kind' => 'sql',
                'name' => $name,
                'spec' => [
                    'sql' => $sampleSql,
                    'params' => [],
                    'map' => [],
                    'display' => ['type' => 'table', 'style' => ['title' => $name]],
                    'limit' => $rows,
                ],
                'w' => self::COLUMNS,
                'h' => 5,
            ];
        }

        $dimensions = array_map(
            fn (array $field) => ['field' => (string) $field['name']],
            array_slice(array_values($fields), 0, 4),
        );

        // SqlBuilder needs at least one dimension or metric; a model with
        // neither is not something X-ray can draw a table for.
        if ($dimensions === [] && $rowCount === null) {
            return null;
        }

        return [
            'slot' => 'sample',
            'kind' => 'model',
            'name' => $name,
            'spec' => [
                'query' => [
                    'dimensions' => $dimensions,
                    'metrics' => $rowCount === null ? [] : [(string) $rowCount['name']],
                    'limit' => $rows,
                ],
                'params' => [],
                'map' => [],
                'display' => ['type' => 'table', 'style' => ['title' => $name]],
            ],
            'w' => self::COLUMNS,
            'h' => 5,
        ];
    }

    /** Epoch seconds from a profile min/max cell, or null when unreadable. */
    private function timestamp(mixed $value): ?int
    {
        if (is_int($value) || is_float($value)) {
            // A bare number in a date column is an epoch, in seconds or ms.
            $value = (int) $value;

            return $value > 100_000_000_000 ? intdiv($value, 1000) : $value;
        }

        if (! is_string($value) || trim($value) === '') {
            return null;
        }

        $parsed = strtotime($value);

        return $parsed === false ? null : $parsed;
    }
}
