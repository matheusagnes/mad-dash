<?php

namespace App\Services\Semantic;

use App\Exceptions\ApiException;
use App\Services\Query\NamedParamBinder;
use App\Services\Query\ResultLimiter;
use App\Services\Semantic\Dialects\Dialect;
use App\Support\ErrorCodes;
use App\Support\Json;
use Illuminate\Database\Connection;
use Illuminate\Database\Query\Builder;
use Illuminate\Database\Query\Grammars\Grammar;
use Illuminate\Database\Query\JoinClause;

/**
 * Orchestrates a model-widget query spec into a CompiledQuery. Steps:
 *
 *  1. Normalize + shape-check the query spec; every ref (dimension field,
 *     metric name, filter field, orderBy ref) resolves ONLY by lookup in the
 *     CompiledDataset — an unknown ref is a 422 dataset.unknown_field with a
 *     Levenshtein suggestion. This lookup discipline is the entire injection
 *     defense of the model path: no request string ever reaches SQL text.
 *  2. Resolve dimensions d0..dN (date buckets via Dialect::dateTrunc, spliced
 *     with binding duplication; the org timezone, when passed, converts UTC →
 *     local INSIDE the truncation) and metrics m0..mN (MetricCompiler).
 *  3. Split filters: field refs → WHERE, metric refs → HAVING (metric
 *     fragment compiled even when the metric is not selected).
 *  4. Plan joins (JoinPlanner BFS pruning) from the aliases touched by all
 *     resolved fragments, then the fan-out analysis (FanoutPlanner): which
 *     aggregates read rows a to-many join multiplies.
 *  4b. FAN-OUT-SAFE SHAPE — when at least one aggregate is at risk, the
 *     joined row set moves into a derived table carrying one ROW_NUMBER per
 *     dedup partition and the outer aggregation guards each affected metric
 *     with `case when rn = 1 then …` (see buildDeduplicated). Nothing is
 *     wrapped when nothing is at risk: the plain path below stays
 *     byte-identical, which the tests assert.
 *  5. Assemble on a headless connection's query builder. Table-based datasets
 *     FROM their primary table; SQL-BASED datasets FROM the bound base SELECT
 *     as a derived table — `FROM (<sql with :params → ?>) as "__md_base"` via
 *     fromRaw(), whose bindings land in Illuminate's 'from' bucket (resolved
 *     base-param values, occurrence order). BINDING-ORDER INVARIANT: every
 *     raw fragment enters through the matching *Raw($sql, $bindings) so
 *     Illuminate's per-clause binding buckets
 *     (select → from → join → where → groupBy → having → order) flatten in
 *     exactly the SQL text order. GROUP BY repeats the FULL dimension
 *     expression (and its bindings) — never the alias, which pgsql would
 *     refuse in HAVING-bearing queries and ONLY_FULL_GROUP_BY treats
 *     differently.
 *  6. ORDER BY references d0../m0.. aliases of declared refs only, direction
 *     clamped to asc|desc.
 *  7. LIMIT is clamped to [1, rowCap] and emitted as limit+1 (truncation
 *     sentinel row for the caller).
 *  8. Output: CompiledQuery {sql, bindings, columns, fingerprint, warnings}.
 */
final class SqlBuilder
{
    public const BUCKETS = ['day', 'week', 'month', 'quarter', 'year'];

    public const MAX_DIMENSIONS = 20;

    public const MAX_METRICS = 50;

    public const MAX_FILTERS = 50;

    public const MAX_ORDER_BY = 10;

    /** FROM alias of the deduplicating derived table (fan-out-safe shape). */
    public const FAN_ALIAS = '__md_fan';

    /** Prefix of the generated ROW_NUMBER columns inside that derived table. */
    public const ROW_NUMBER_PREFIX = '__md_rn_';

    /** Matches the SQL date/datetime shapes params accept — no free-text strtotime. */
    private const ISO_DATE_PATTERN = '/^\d{4}-\d{2}-\d{2}([ T]\d{2}:\d{2}(:\d{2})?)?$/';

    private MetricCompiler $metrics;

    private FilterCompiler $filters;

    private JoinPlanner $joins;

    private FanoutPlanner $fanout;

    private NamedParamBinder $binder;

    private ResultLimiter $limiter;

    public function __construct(
        ?MetricCompiler $metrics = null,
        ?FilterCompiler $filters = null,
        ?JoinPlanner $joins = null,
        ?NamedParamBinder $binder = null,
        ?ResultLimiter $limiter = null,
        ?FanoutPlanner $fanout = null,
    ) {
        $this->metrics = $metrics ?? new MetricCompiler;
        $this->filters = $filters ?? new FilterCompiler;
        $this->joins = $joins ?? new JoinPlanner;
        $this->binder = $binder ?? new NamedParamBinder;
        $this->limiter = $limiter ?? new ResultLimiter;
        $this->fanout = $fanout ?? new FanoutPlanner;
    }

    /**
     * @param  array  $query  {dimensions?, metrics?, filters?, orderBy?, limit?}
     * @param  int|null  $rowCap  max rows (defaults to mad-dash.limits.render_rows)
     * @param  array<string, mixed>  $baseParams  RESOLVED base-param values for
     *                                            SQL-based datasets (see
     *                                            resolveBaseParams()); ignored
     *                                            for table-based ones.
     * @param  string|null  $timezone  the ORGANIZATION's IANA timezone, passed
     *                                 explicitly by the caller (never read from
     *                                 ambient state here). Date buckets convert
     *                                 UTC → this zone before truncating; null
     *                                 keeps the pre-existing UTC bucketing.
     * @param  TableRowScope|null  $rowScope  trusted, resolved physical-table
     *                                        restrictions; never taken from $query
     */
    public function build(
        CompiledDataset $dataset,
        array $query,
        string $engine,
        ?string $serverVersion = null,
        ?int $rowCap = null,
        array $baseParams = [],
        ?string $timezone = null,
        ?TableRowScope $rowScope = null,
    ): CompiledQuery {
        $rowScope?->assertTableBased($dataset);
        $connection = HeadlessConnectionFactory::for($engine, $serverVersion);
        $dialect = HeadlessConnectionFactory::dialect($engine);
        $grammar = $connection->getQueryGrammar();

        // 1. Shape.
        $dimensions = $this->normalizeDimensions($query['dimensions'] ?? []);
        $metricNames = $this->normalizeMetricNames($query['metrics'] ?? []);
        $filterSpecs = $this->normalizeList($query['filters'] ?? [], 'filters', self::MAX_FILTERS);
        $orderSpecs = $this->normalizeList($query['orderBy'] ?? [], 'orderBy', self::MAX_ORDER_BY);

        if ($dimensions === [] && $metricNames === []) {
            $this->fail('Query must have at least one dimension or metric.');
        }

        // 2. Resolve dimensions and metrics (refs by lookup only).
        $touched = [$dataset->primary => true];
        $columns = [];
        $dims = [];

        foreach ($dimensions as $i => $dim) {
            $dims[$i] = $this->resolveDimension($dim, $dataset, $connection, $dialect, $touched, $timezone);
            $columns[] = $dims[$i]['column'] + ['key' => 'd'.$i];
        }

        // Aggregate SLOTS: one compiled {agg, argument} per DISTINCT metric
        // name of the query (selected or only filtered on). The metric
        // columns m0..mN and the HAVING conditions both address a slot, which
        // is what lets the fan-out-safe shape project each argument once into
        // the derived table and aggregate it once per use.
        $slots = [];
        $slotOf = [];
        $metricSlot = [];

        foreach ($metricNames as $i => $name) {
            $this->assertMetricExists($name, $dataset);
            $metricSlot[$i] = $this->slotFor($name, $dataset, $connection, $dialect, $slots, $slotOf, $touched);
            $metric = $dataset->metric($name);
            $column = [
                'ref' => $name,
                'label' => $metric['label'],
                'type' => 'number',
                'key' => 'm'.$i,
            ];
            // Presentation intent inherited from the aggregated field (see
            // SemanticFormat) — pure metadata, the SQL is unchanged.
            $format = SemanticFormat::forMetric(
                $metric,
                ($metric['field'] ?? '*') !== '*' && $dataset->hasField($metric['field'])
                    ? $dataset->field($metric['field'])
                    : null,
            );
            if ($format !== null) {
                $column['format'] = $format;
            }
            $columns[] = $column;
        }

        // 3. WHERE / HAVING split.
        $wheres = [];
        $havings = [];
        foreach ($filterSpecs as $filter) {
            $ref = $filter['field'] ?? null;
            if (is_string($ref) && $dataset->hasMetric($ref)) {
                $slot = $this->slotFor($ref, $dataset, $connection, $dialect, $slots, $slotOf, $touched);
                // Compiled EAGERLY (against the plain aggregate) so an
                // unusable op stays the first error the caller sees, exactly
                // as before; the fan-out shape recompiles it against the
                // guarded expression below.
                $havings[] = [
                    'slot' => $slot,
                    'ref' => $ref,
                    'filter' => $filter,
                    'condition' => $this->filters->havingCondition(
                        $filter,
                        $this->plainFragment($slots[$slot]),
                        $ref,
                        $dialect,
                    ),
                ];

                continue;
            }

            $where = $this->filters->condition($filter, $dataset, $connection, $dialect);
            foreach ($where['aliases'] as $alias) {
                $touched[$alias] = true;
            }
            $wheres[] = $where;
        }

        // 4. Join plan + fan-out analysis (which aggregates must be computed
        //    over deduplicated rows, and which alias keys deduplicate them).
        $plan = $this->joins->plan($dataset, array_keys($touched));
        $fanout = $this->fanout->plan($dataset, $plan['joins'], $plan['multipliedBy'], $slots);

        // 5. Assemble. The fan-out-safe shape is a strictly bigger query, so
        //    it is only built when at least one aggregate is actually at
        //    risk — the common case stays byte-identical to the plain one.
        if ($fanout['partitions'] !== []) {
            $builder = $this->buildDeduplicated(
                $dataset, $connection, $dialect, $grammar, $plan, $fanout,
                $dims, $slots, $metricSlot, $wheres, $havings,
                $rowScope,
            );
        } else {
            $builder = $this->buildFrom($dataset, $connection, $grammar, $engine, $baseParams, $rowScope);

            foreach ($dims as $i => $dim) {
                $builder->selectRaw($dim['sql'].' as '.$grammar->wrap('d'.$i), $dim['bindings']);
            }
            foreach ($metricSlot as $i => $slot) {
                $fragment = $this->plainFragment($slots[$slot]);
                $builder->selectRaw($fragment['sql'].' as '.$grammar->wrap('m'.$i), $fragment['bindings']);
            }

            foreach ($plan['joins'] as $planned) {
                $this->applyJoin($builder, $dataset, $planned, $rowScope);
            }

            foreach ($wheres as $where) {
                $builder->whereRaw($where['sql'], $where['bindings']);
            }

            foreach ($dims as $dim) {
                // FULL expression in GROUP BY, never the alias (pgsql refuses
                // aliases here; ONLY_FULL_GROUP_BY treats them differently).
                // Known v1 limitation: a dimension whose expression carries
                // bindings (calculated field with literals) repeats them as
                // distinct placeholders, which strict pgsql/mysql grouping
                // analysis may reject at execution; column and date-bucket
                // dimensions (the common cases) carry no bindings.
                $builder->groupByRaw($dim['sql'], $dim['bindings']);
            }

            foreach ($havings as $having) {
                $builder->havingRaw($having['condition']['sql'], $having['condition']['bindings']);
            }
        }

        // 6. ORDER BY declared refs only.
        $orderBy = [];
        foreach ($orderSpecs as $order) {
            [$key, $direction] = $this->resolveOrder($order, $dimensions, $metricNames, $dataset);
            $builder->orderByRaw($grammar->wrap($key).' '.$direction);
            $orderBy[] = ['ref' => $order['ref'], 'dir' => $direction];
        }

        // 7. Limit clamp + truncation sentinel.
        $cap = $rowCap ?? (int) config('mad-dash.limits.render_rows', 1000);
        $limit = (int) ($query['limit'] ?? $cap);
        $limit = max(1, min($limit, $cap));
        $builder->limit($limit + 1);

        // 8. Output.
        $fingerprintInput = [
            'dataset' => $dataset->definitionHash,
            'dimensions' => array_map(
                fn (array $d) => ['field' => $d['field'], 'bucket' => $d['bucket'] ?? null],
                $dimensions,
            ),
            'metrics' => $metricNames,
            'filters' => $filterSpecs,
            'orderBy' => $orderBy,
            'limit' => $limit,
            'engine' => $engine,
            'serverVersion' => $serverVersion,
        ];
        if ($timezone !== null) {
            // The bucket SQL itself changes with the zone — a fingerprint that
            // ignored it would let a re-timezoned org read another zone's
            // cached buckets. (Key added only when set, so the fingerprints of
            // every pre-existing query stay byte-stable.)
            $fingerprintInput['timezone'] = $timezone;
        }
        if ($dataset->isSqlBased()) {
            // Base-param VALUES shape the executed SQL's bindings — distinct
            // values must fingerprint distinctly. (Key added only here so
            // table-mode fingerprints stay byte-stable.)
            $fingerprintInput['baseParams'] = $baseParams;
        }
        if ($rowScope !== null) {
            $fingerprintInput['rowScope'] = $rowScope->fingerprint;
        }
        $fingerprint = Json::hash($fingerprintInput);

        return new CompiledQuery(
            $builder->toSql(),
            $builder->getBindings(),
            $columns,
            $fingerprint,
            $limit,
            $fanout['warnings'],
            $fanout['safe'],
            $fanout['deduplicated'],
            $rowScope?->fingerprint,
        );
    }

    /**
     * The query's FROM: the primary table, or the bound base SELECT as a
     * derived table for SQL-based datasets.
     */
    private function buildFrom(
        CompiledDataset $dataset,
        Connection $connection,
        Grammar $grammar,
        string $engine,
        array $baseParams,
        ?TableRowScope $rowScope,
    ): Builder {
        if (! $dataset->isSqlBased()) {
            return $this->fromTable($dataset->tables[$dataset->primary], $connection, $rowScope);
        }

        // The base SELECT becomes a derived table: `:name` placeholders
        // rewrite to `?` (values NEVER touch the SQL text) and the bindings
        // land in the 'from' bucket in occurrence order — which flattens
        // after 'select' and before join/where/…, matching the final SQL text
        // order. The newline guards a trailing `-- comment` in the user SQL
        // from swallowing the closing parenthesis.
        [$baseSql, $baseBindings] = $this->binder->bind(
            $this->limiter->stripTrailingSemicolon(trim($dataset->baseSql)),
            $baseParams,
            $engine,
        );

        return $connection->query()->fromRaw(
            '('.$baseSql."\n".') as '.$grammar->wrap(CompiledDataset::BASE_ALIAS),
            $baseBindings,
        );
    }

    /**
     * FAN-OUT-SAFE ASSEMBLY — used only when FanoutPlanner found at least one
     * aggregate reading rows the join plan multiplies.
     *
     * The joined row set moves into a derived table that projects each
     * dimension (d0..), each aggregate ARGUMENT (e0.., unaggregated) and one
     * ROW_NUMBER per distinct dedup partition (__md_rn_0..), partitioned by
     * the group-by dimensions plus the key columns of the fanned aliases. The
     * outer query then aggregates, guarding every at-risk aggregate with
     * `case when <rn> = 1 then <argument> end` so each source row is counted
     * exactly once per group:
     *
     *   select "__md_fan"."d0" as "d0",
     *          sum(case when "__md_fan"."__md_rn_0" = 1 then "__md_fan"."e0" end) as "m0"
     *   from (select "c"."country" as "d0", "o"."total" as "e0",
     *                row_number() over (partition by "c"."country", "o"."id") as "__md_rn_0"
     *         from orders as o left join order_items as i on "o"."id" = "i"."order_id" …) as "__md_fan"
     *   group by "__md_fan"."d0"
     *
     * BINDING-ORDER INVARIANT (same discipline as the plain path): the inner
     * builder's own buckets flatten as select (dimensions, arguments, window
     * partitions) → from → join → where, matching its text; the whole inner binding
     * list then enters the outer builder's 'from' bucket, which flattens
     * before groupBy/having/order — again matching the text.
     *
     * @param  array{joins: list<array>, multipliedBy: array<string, list<string>>}  $plan
     * @param  array{partitions: array<int, list<string>>, deduplicated: list<string>, safe: bool, warnings: list<string>}  $fanout
     * @param  list<array{sql: string, bindings: list<mixed>, column: array}>  $dims
     * @param  list<array{agg: string, argument: string, bindings: list<mixed>, aliases: list<string>}>  $slots
     * @param  array<int, int>  $metricSlot  m-index => slot index
     * @param  list<array{sql: string, bindings: list<mixed>}>  $wheres
     * @param  list<array{slot: int, ref: string, filter: array, condition: array}>  $havings
     */
    private function buildDeduplicated(
        CompiledDataset $dataset,
        Connection $connection,
        Dialect $dialect,
        Grammar $grammar,
        array $plan,
        array $fanout,
        array $dims,
        array $slots,
        array $metricSlot,
        array $wheres,
        array $havings,
        ?TableRowScope $rowScope,
    ): Builder {
        // One ROW_NUMBER column per DISTINCT alias set — two metrics fanned
        // by the same tables share a single window.
        $windows = [];
        $windowOf = [];
        foreach ($fanout['partitions'] as $slot => $aliases) {
            $signature = implode(',', $aliases);
            if (! isset($windows[$signature])) {
                $windows[$signature] = [
                    'aliases' => $aliases,
                    'column' => self::ROW_NUMBER_PREFIX.count($windows),
                ];
            }
            $windowOf[$slot] = $windows[$signature]['column'];
        }

        // Table-based only: a SQL-based dataset has no join graph, so
        // FanoutPlanner can never hand this method a partition.
        $inner = $this->fromTable($dataset->tables[$dataset->primary], $connection, $rowScope);

        foreach ($dims as $i => $dim) {
            $inner->selectRaw($dim['sql'].' as '.$grammar->wrap('d'.$i), $dim['bindings']);
        }
        foreach ($slots as $i => $slot) {
            $inner->selectRaw(
                MetricCompiler::starSafeArgument($slot['argument']).' as '.$grammar->wrap('e'.$i),
                $slot['bindings'],
            );
        }
        foreach ($windows as $window) {
            $partition = [];
            $bindings = [];
            foreach ($dims as $dim) {
                // The dimension EXPRESSION, never the d0 alias: window
                // functions are evaluated before select aliases exist.
                $partition[] = $dim['sql'];
                $bindings = [...$bindings, ...$dim['bindings']];
            }
            foreach ($window['aliases'] as $alias) {
                foreach ($this->fanout->keyOf($dataset, $alias) ?? [] as $column) {
                    $partition[] = $grammar->wrap($alias.'.'.$column);
                }
            }
            $inner->selectRaw(
                $dialect->rowNumberOver($partition).' as '.$grammar->wrap($window['column']),
                $bindings,
            );
        }

        foreach ($plan['joins'] as $planned) {
            $this->applyJoin($inner, $dataset, $planned, $rowScope);
        }
        foreach ($wheres as $where) {
            $inner->whereRaw($where['sql'], $where['bindings']);
        }

        $builder = $connection->query()->fromRaw(
            '('.$inner->toSql().') as '.$grammar->wrap(self::FAN_ALIAS),
            $inner->getBindings(),
        );

        $outer = function (int $slot) use ($grammar, $slots, $windowOf): string {
            $column = $grammar->wrap(self::FAN_ALIAS.'.e'.$slot);
            $argument = isset($windowOf[$slot])
                ? 'case when '.$grammar->wrap(self::FAN_ALIAS.'.'.$windowOf[$slot]).' = 1 then '.$column.' end'
                : $column;

            return MetricCompiler::assemble($slots[$slot]['agg'], $argument);
        };

        foreach (array_keys($dims) as $i) {
            $builder->selectRaw($grammar->wrap(self::FAN_ALIAS.'.d'.$i).' as '.$grammar->wrap('d'.$i));
        }
        foreach ($metricSlot as $i => $slot) {
            $builder->selectRaw($outer($slot).' as '.$grammar->wrap('m'.$i));
        }
        foreach (array_keys($dims) as $i) {
            // A real derived-table COLUMN here, not a select alias — legal on
            // every engine and free of the plain path's binding duplication.
            $builder->groupByRaw($grammar->wrap(self::FAN_ALIAS.'.d'.$i));
        }
        foreach ($havings as $having) {
            $condition = $this->filters->havingCondition(
                $having['filter'],
                ['sql' => $outer($having['slot']), 'bindings' => [], 'aliases' => []],
                $having['ref'],
                $dialect,
            );
            $builder->havingRaw($condition['sql'], $condition['bindings']);
        }

        return $builder;
    }

    /**
     * Compile (once per query) the aggregate slot of a metric and register
     * the aliases it touches. Repeating a metric — selected twice, or
     * selected and filtered on — reuses the same slot.
     *
     * @param  list<array{agg: string, argument: string, bindings: list<mixed>, aliases: list<string>}>  $slots
     * @param  array<string, int>  $slotOf
     * @param  array<string, true>  $touched
     */
    private function slotFor(
        string $name,
        CompiledDataset $dataset,
        Connection $connection,
        Dialect $dialect,
        array &$slots,
        array &$slotOf,
        array &$touched,
    ): int {
        if (isset($slotOf[$name])) {
            return $slotOf[$name];
        }

        $parts = $this->metrics->parts($name, $dataset, $connection, $dialect);

        // `count(*)` names no column, so nothing would mark it as reading the
        // model's rows — yet it is exactly the metric a to-many join inflates
        // most visibly. It counts rows of the PRIMARY table by definition, so
        // that is the alias it is attributed to.
        if (($dataset->metric($name)['field'] ?? '*') === '*') {
            $parts['aliases'] = array_values(array_unique([...$parts['aliases'], $dataset->primary]));
        }

        foreach ($parts['aliases'] as $alias) {
            $touched[$alias] = true;
        }

        $slots[] = $parts;

        return $slotOf[$name] = array_key_last($slots);
    }

    /**
     * A slot as the plain (non-deduplicated) aggregated fragment — the exact
     * shape MetricCompiler::compile() returns.
     *
     * @param  array{agg: string, argument: string, bindings: list<mixed>, aliases: list<string>}  $slot
     * @return array{sql: string, bindings: list<mixed>, aliases: list<string>}
     */
    private function plainFragment(array $slot): array
    {
        return [
            'sql' => MetricCompiler::assemble($slot['agg'], $slot['argument']),
            'bindings' => $slot['bindings'],
            'aliases' => $slot['aliases'],
        ];
    }

    /** @return list<array{field: string, bucket?: string, label?: string}> */
    private function normalizeDimensions(mixed $dimensions): array
    {
        if (! is_array($dimensions) || ! array_is_list($dimensions)) {
            $this->fail('"dimensions" must be a list.');
        }
        if (count($dimensions) > self::MAX_DIMENSIONS) {
            $this->fail('Too many dimensions (max '.self::MAX_DIMENSIONS.').');
        }

        $normalized = [];
        foreach ($dimensions as $i => $dim) {
            if (is_string($dim)) {
                $dim = ['field' => $dim];
            }
            if (! is_array($dim) || ! is_string($dim['field'] ?? null)) {
                $this->fail("dimensions[$i] must be a field name or {field, bucket?}.");
            }
            $normalized[] = $dim;
        }

        return $normalized;
    }

    /** @return list<string> */
    private function normalizeMetricNames(mixed $metrics): array
    {
        if (! is_array($metrics) || ! array_is_list($metrics)) {
            $this->fail('"metrics" must be a list of metric names.');
        }
        if (count($metrics) > self::MAX_METRICS) {
            $this->fail('Too many metrics (max '.self::MAX_METRICS.').');
        }
        foreach ($metrics as $i => $name) {
            if (! is_string($name)) {
                $this->fail("metrics[$i] must be a metric name string.");
            }
        }

        return $metrics;
    }

    /** @return list<array> */
    private function normalizeList(mixed $items, string $key, int $max): array
    {
        if (! is_array($items) || ! array_is_list($items)) {
            $this->fail("\"$key\" must be a list.");
        }
        if (count($items) > $max) {
            $this->fail("Too many $key entries (max $max).");
        }
        foreach ($items as $i => $item) {
            if (! is_array($item)) {
                $this->fail("{$key}[$i] must be an object.");
            }
        }

        return $items;
    }

    /**
     * @param  array<string, true>  $touched
     * @return array{sql: string, bindings: list<mixed>, column: array}
     */
    private function resolveDimension(
        array $dim,
        CompiledDataset $dataset,
        Connection $connection,
        Dialect $dialect,
        array &$touched,
        ?string $timezone = null,
    ): array {
        $field = $dim['field'];

        if ($dataset->hasMetric($field)) {
            $this->fail("'$field' is a metric; list it under \"metrics\", not \"dimensions\".", ['field' => $field]);
        }
        if (! $dataset->hasField($field)) {
            throw new ApiException(
                ErrorCodes::DATASET_UNKNOWN_FIELD,
                "Unknown field '$field'.",
                422,
                array_filter([
                    'field' => $field,
                    'suggestion' => DatasetValidator::suggest($field, [...$dataset->fieldNames(), ...$dataset->metricNames()]),
                ]),
            );
        }

        $definition = $dataset->field($field);
        $resolved = $dataset->resolveField($field, $connection, $dialect);
        foreach ($resolved['aliases'] as $alias) {
            $touched[$alias] = true;
        }

        $bucket = $dim['bucket'] ?? null;
        $type = $definition['type'];

        if ($bucket !== null) {
            if (! in_array($bucket, self::BUCKETS, true)) {
                $this->fail("Unknown bucket '$bucket' (use: ".implode(', ', self::BUCKETS).').', ['field' => $field]);
            }
            if (! in_array($type, ['date', 'datetime'], true)) {
                $this->fail("Bucket requires a date field ('$field' is $type).", ['field' => $field]);
            }

            // The dialect may splice the expression more than once (the more
            // so with a timezone conversion wrapped inside); bindings are
            // duplicated in occurrence order.
            $resolved = ExpressionCompiler::spliceThrough(
                fn (string $e) => $dialect->dateTrunc($e, $bucket, $timezone),
                [['sql' => $resolved['sql'], 'bindings' => $resolved['bindings']]],
            ) + ['aliases' => $resolved['aliases']];
            $type = 'date';
        }

        $column = [
            'ref' => $field,
            'label' => is_string($dim['label'] ?? null) && $dim['label'] !== '' ? $dim['label'] : $definition['label'],
            'type' => $type,
        ];
        if ($bucket !== null) {
            $column['bucket'] = $bucket;
        }
        // A bucketed dimension is a DATE, whatever the base field meant — its
        // semantic intent (if any) no longer describes the emitted values.
        $format = $bucket === null ? SemanticFormat::forField($definition) : null;
        if ($format !== null) {
            $column['format'] = $format;
        }

        return ['sql' => $resolved['sql'], 'bindings' => $resolved['bindings'], 'column' => $column];
    }

    private function assertMetricExists(string $name, CompiledDataset $dataset): void
    {
        if ($dataset->hasMetric($name)) {
            return;
        }

        $message = $dataset->hasField($name)
            ? "'$name' is a field; use it as a dimension or define a metric over it."
            : "Unknown metric '$name'.";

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

    /** @param  array{alias: string, join: array}  $planned */
    private function applyJoin(Builder $builder, CompiledDataset $dataset, array $planned, ?TableRowScope $rowScope): void
    {
        $join = $planned['join'];
        $table = $dataset->tables[$planned['alias']];
        $on = function (JoinClause $clause) use ($join) {
            foreach ($join['on'] as $pair) {
                $clause->on($join['left'].'.'.$pair['left'], '=', $join['right'].'.'.$pair['right']);
            }
        };

        if ($rowScope !== null) {
            $builder->joinSub(
                $rowScope->query($table, $builder->getConnection()),
                $table['alias'], $on, type: $join['type'],
            );
        } else {
            $builder->join($this->tableExpression($table), $on, type: $join['type']);
        }
    }

    private function fromTable(array $table, Connection $connection, ?TableRowScope $rowScope): Builder
    {
        return $rowScope === null
            ? $connection->query()->from($this->tableExpression($table))
            : $connection->query()->fromSub($rowScope->query($table, $connection), $table['alias']);
    }

    /** @param  array{alias: string, name: string, schema: ?string}  $table */
    private function tableExpression(array $table): string
    {
        $name = $table['schema'] !== null ? $table['schema'].'.'.$table['name'] : $table['name'];

        return $name.' as '.$table['alias'];
    }

    /**
     * @param  list<array>  $dimensions
     * @param  list<string>  $metricNames
     * @return array{0: string, 1: string} [select alias, clamped direction]
     */
    private function resolveOrder(array $order, array $dimensions, array $metricNames, CompiledDataset $dataset): array
    {
        $ref = $order['ref'] ?? null;
        if (! is_string($ref)) {
            $this->fail('orderBy entries must be {ref, dir?}.');
        }

        $direction = strtolower((string) ($order['dir'] ?? 'asc')) === 'desc' ? 'desc' : 'asc';

        foreach ($dimensions as $i => $dim) {
            if ($dim['field'] === $ref) {
                return ['d'.$i, $direction];
            }
        }
        foreach ($metricNames as $i => $name) {
            if ($name === $ref) {
                return ['m'.$i, $direction];
            }
        }

        if ($dataset->hasField($ref) || $dataset->hasMetric($ref)) {
            $this->fail("orderBy ref '$ref' must be one of the queried dimensions or metrics.", ['ref' => $ref]);
        }

        throw new ApiException(
            ErrorCodes::DATASET_UNKNOWN_FIELD,
            "Unknown orderBy ref '$ref'.",
            422,
            array_filter([
                'ref' => $ref,
                'suggestion' => DatasetValidator::suggest($ref, [...$dataset->fieldNames(), ...$dataset->metricNames()]),
            ]),
        );
    }

    /**
     * Resolve a SQL-based dataset's declared params against raw request
     * params: request value → declared default → null (the documented
     * `(:x IS NULL OR col = :x)` optional-filter idiom). Values coerce by the
     * DECLARED type; a required param resolving to null → 422 params.invalid
     * with details.param. Unknown request keys are never read. Table-based
     * datasets trivially resolve to [] — callers may pass through
     * unconditionally.
     *
     * Same precedence and coercion semantics as WidgetRenderer::resolveParams
     * for spec params (dataset params have no kind/options).
     *
     * @param  array<string, mixed>  $requestParams
     * @return array<string, mixed> name => coerced value
     */
    public function resolveBaseParams(CompiledDataset $dataset, array $requestParams): array
    {
        $values = [];

        foreach ($dataset->baseParams as $declaration) {
            $name = $declaration['name'];
            $raw = array_key_exists($name, $requestParams)
                ? $requestParams[$name]
                : ($declaration['default'] ?? null);

            $value = $this->coerceBaseParam($name, $raw, (string) ($declaration['type'] ?? 'string'));

            if (($declaration['required'] ?? false) === true && $value === null) {
                $this->failParam($name, "Param \"{$name}\" is required.");
            }

            $values[$name] = $value;
        }

        return $values;
    }

    /** Coerce a raw request value by declared type; null/'' → null (no filter). */
    private function coerceBaseParam(string $name, mixed $raw, string $type): string|int|float|null
    {
        if ($raw === null || $raw === '') {
            return null;
        }

        if (! is_scalar($raw)) {
            $this->failParam($name, "Param \"{$name}\" must be a scalar value.");
        }

        return match ($type) {
            'number' => is_numeric($raw)
                ? $raw + 0
                : $this->failParam($name, "Param \"{$name}\" must be a number."),
            'date' => (is_string($raw) && preg_match(self::ISO_DATE_PATTERN, trim($raw)))
                ? trim($raw)
                : $this->failParam($name, "Param \"{$name}\" must be an ISO date (YYYY-MM-DD)."),
            default => (string) $raw,
        };
    }

    private function failParam(string $param, string $message): never
    {
        throw new ApiException(ErrorCodes::PARAMS_INVALID, $message, 422, ['param' => $param]);
    }

    private function fail(string $message, array $details = []): never
    {
        throw new ApiException(ErrorCodes::VALIDATION_FAILED, $message, 422, $details);
    }
}
