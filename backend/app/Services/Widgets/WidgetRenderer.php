<?php

namespace App\Services\Widgets;

use App\Exceptions\ApiException;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\User;
use App\Models\Widget;
use App\Services\Access\AccelerationAccess;
use App\Services\Access\RowAccessResolver;
use App\Services\Access\RowQueryPermit;
use App\Services\Dashboards\DashboardFilterResolver;
use App\Services\Dashboards\DrillDownResolver;
use App\Services\Dashboards\FieldBindingResolver;
use App\Services\DatabaseManager\QueryRunner;
use App\Services\Materialization\MaterializationRouter;
use App\Services\Materialization\RollupRouter;
use App\Services\Materialization\RoutedDataset;
use App\Services\Materialization\RoutedRollup;
use App\Services\Observability\RenderWatcher;
use App\Services\Query\CacheStatsRecorder;
use App\Services\Query\NamedParamBinder;
use App\Services\Query\QueryCache;
use App\Services\Query\ResultLimiter;
use App\Services\Query\ResultNormalizer;
use App\Services\Query\SqlGuard;
use App\Services\Semantic\CompiledQuery;
use App\Services\Semantic\DatasetCompiler;
use App\Services\Semantic\SqlBuilder;
use App\Services\Timelines\TimelineAnnotator;
use App\Support\ErrorCodes;
use App\Support\Json;
use App\Support\TenantContext;
use Throwable;

/**
 * WidgetRenderer — the single pipeline turning a widget (saved or transient)
 * into a renderable block.
 *
 * kind=sql:   resolve params (declared only) → SqlGuard → NamedParamBinder →
 *             ResultLimiter::wrap → QueryRunner (audited) → ResultNormalizer →
 *             truncate + cell caps → SqlColumnFormats (inferred presentation
 *             intent, the semantic layer's stand-in for a widget that has no
 *             dataset) → BlockBuilder (+BlockValidator) → envelope.
 * kind=model: resolve params → merge them into spec.query.filters ({param}
 *             entries pull the coerced value; an absent optional param DROPS
 *             the clause) → DatasetCompiler (memoized) → SqlBuilder (dialect
 *             from the data source engine + server version; the compiled SQL
 *             already carries the clamped LIMIT+1) → QueryRunner →
 *             ResultNormalizer → BlockBuilder over ref-named columns.
 *             SQL-BASED datasets additionally resolve the dataset's declared
 *             params from the same request params (request → default → null)
 *             and forward them to the base compile — they are extra accepted
 *             param names, participate in the cache key (`ds:` prefixed) and
 *             may be targeted by {param} filter entries.
 *             ROUTING, in order: a PRE-AGGREGATION whose stored aggregate
 *             provably answers this query (RollupRouter — the query is
 *             rewritten and, for an average, folded back from the stored
 *             sum/count pair), else the dataset's materialized table
 *             (MaterializationRouter), else the source. Every step down is
 *             silent and correct.
 * kind=pivot: resolve params → merge into spec.pivot.filters (same {param}
 *             semantics as model) → DatasetCompiler → PivotQueryPlanner (ONE
 *             flat grouped query via SqlBuilder; avg values gain companion
 *             SUM/COUNT columns) → QueryRunner → ResultNormalizer →
 *             PivotBuilder (folds the matrix, computes totals/subtotals in
 *             PHP, enforces the config size caps) → BlockValidator. A
 *             truncated flat result refuses with pivot.too_large — a partial
 *             pivot would render lies. Companion columns never reach the wire.
 *
 * Result cache (QueryCache): RENDERS ONLY — previews always execute. The key
 * folds in data source, kind, spec hash, dataset hash+version, resolved
 * params, effective limit and dialect; the value is the finished payload.
 * `context.refresh` (editor-gated by the controller) bypasses the read but
 * still refreshes the entry. Errors are never cached.
 *
 * Invariants:
 *  - The response NEVER contains the SQL — no `sql` key exists anywhere in
 *    the returned structure (asserted recursively by tests and defensively by
 *    the controllers). The SQL only reaches clients through the widget `show`
 *    endpoint, which the builder needs.
 *  - Only DECLARED params are read from the request; unknown keys are
 *    silently dropped. Values are coerced by the declared type; a required
 *    param that resolves to null → 422 params.invalid.
 *  - A LIMIT is forced on every execution (spec limits are clamped to the
 *    preview/render row cap, never raised above it).
 *  - Driver errors are translated by QueryErrorTranslator — never verbatim
 *    on the wire (raw message only for owner/admin via details.driverMessage).
 *
 * $context: ['source' => 'render'|'preview'|'embed'|'public', 'user' => ?User,
 *            'user_id' => ?int, 'dashboard_id' => ?int, 'refresh' => bool,
 *            'embed_jti' => ?string]
 *
 * Frozen renders (dashboard-scoped viewer/embed paths) pass a TRANSIENT
 * widget built by SpecSourceResolver::freeze — snapshot spec + snapshot
 * dataset definition with recomputed hashes — so this pipeline (and the
 * cache keys) treat frozen vs live specs as simply different content.
 */
class WidgetRenderer
{
    /** Matches the SQL date/datetime shapes queries emit — no free-text strtotime. */
    private const ISO_DATE_PATTERN = '/^\d{4}-\d{2}-\d{2}([ T]\d{2}:\d{2}(:\d{2})?)?$/';

    public function __construct(
        private readonly QueryRunner $runner = new QueryRunner,
        private readonly SqlGuard $sqlGuard = new SqlGuard,
        private readonly NamedParamBinder $binder = new NamedParamBinder,
        private readonly ResultLimiter $limiter = new ResultLimiter,
        private readonly ResultNormalizer $normalizer = new ResultNormalizer,
        private readonly BlockBuilder $blockBuilder = new BlockBuilder,
        private readonly SqlColumnFormats $sqlFormats = new SqlColumnFormats,
        private readonly QueryErrorTranslator $errors = new QueryErrorTranslator,
        private readonly DatasetCompiler $datasets = new DatasetCompiler,
        private readonly SqlBuilder $sqlBuilder = new SqlBuilder,
        private readonly QueryCache $cache = new QueryCache,
        private readonly PivotQueryPlanner $pivotPlanner = new PivotQueryPlanner,
        private readonly PivotBuilder $pivotBuilder = new PivotBuilder,
        private readonly MaterializationRouter $materialization = new MaterializationRouter,
        private readonly RollupRouter $rollups = new RollupRouter,
    ) {}

    /**
     * @param  array<string, mixed>  $requestParams  raw request params (only declared names are read)
     * @param  array<string, mixed>  $context  see class docblock
     * @return array{block: array, columns: array, meta: array}
     */
    public function render(Widget $widget, array $requestParams = [], array $context = []): array
    {
        $resolved = app(DashboardFilterResolver::class)->resolve($widget, $requestParams, $context);
        $requestParams = $resolved['params'];
        $widget = app(FieldBindingResolver::class)->apply($widget, $resolved['fields']);
        $spec = is_array($widget->spec) ? $widget->spec : [];
        (new PeriodGoal)->assertKind($spec, (string) $widget->kind);
        // `embed` behaves like `render` (cached, render row caps) but is
        // audited as its own source with the token's jti alongside.
        $source = match ($context['source'] ?? 'render') {
            'preview' => 'preview',
            'embed' => 'embed',
            'public' => 'public',
            default => 'render',
        };

        $startedAt = microtime(true);

        $payload = match ($widget->kind) {
            'sql' => $this->renderSql($widget, $spec, $requestParams, $context, $source),
            'model' => $this->renderModel($widget, $spec, $requestParams, $context, $source),
            'pivot' => $this->renderPivot($widget, $spec, $requestParams, $context, $source),
            default => throw new ApiException(
                ErrorCodes::WIDGET_INVALID_SPEC,
                "Widget kind \"{$widget->kind}\" is not yet supported.",
                422,
                ['kind' => $widget->kind, 'reason' => 'kind_unsupported'],
            ),
        };

        // Cache health, buffered in memory and drained after the response —
        // this line does no I/O. Only counted for dashboard-scoped renders
        // (the metric is per dashboard) and never for previews, which
        // deliberately bypass the cache and would drag the hit rate to zero.
        if ($source !== 'preview') {
            app(CacheStatsRecorder::class)->record(
                (int) $widget->organization_id ?: null,
                is_int($context['dashboard_id'] ?? null) ? $context['dashboard_id'] : null,
                (string) ($payload['meta']['cache'] ?? 'miss'),
                (int) round((microtime(true) - $startedAt) * 1000),
            );
        }

        // Prometheus counters + the `widget.render` span. Same contract as the
        // line above — buffered in memory, drained after the response — and a
        // no-op unless MD_METRICS_ENABLED / MD_TRACING_ENABLED are on. Unlike
        // the cache stats this DOES count previews and dashboard-less renders:
        // the histogram describes the pipeline, not a dashboard's hit rate.
        app(RenderWatcher::class)->record(
            $source,
            (string) ($payload['meta']['cache'] ?? 'miss'),
            microtime(true) - $startedAt,
        );

        // TIMELINE EVENTS, attached AFTER the result cache on purpose.
        //
        // Events are commentary about the data, not the data: the numbers a
        // published dashboard shows are frozen, the annotations beside them
        // are always the ones that exist right now. Baking them into the
        // cached payload would mean an event added at 09:00 only appears when
        // the TTL of every widget happens to expire. The annotator itself
        // costs zero queries for an organization that has no timelines — see
        // TimelineEventResolver.
        //
        // A preview is the widget editor's own canvas; annotating it would put
        // markers on a chart whose axis the author is still changing.
        if ($source !== 'preview') {
            $payload['block'] = app(TimelineAnnotator::class)->annotate(
                $payload['block'],
                is_int($context['dashboard_id'] ?? null) ? $context['dashboard_id'] : null,
                $widget->dataset_id === null ? null : (int) $widget->dataset_id,
            );
        }

        return $payload;
    }

    /**
     * @return array{block: array, columns: array, meta: array}
     */
    private function renderSql(Widget $widget, array $spec, array $requestParams, array $context, string $source): array
    {
        $dataSource = $widget->dataSource;
        if ($dataSource === null) {
            throw new ApiException(
                ErrorCodes::DATASOURCE_INVALID,
                'The widget\'s data source no longer exists.',
                422,
            );
        }
        $engine = $dataSource->engine;

        app(RowAccessResolver::class)->assertUnrestricted($dataSource, $context);

        $values = $this->resolveParams(is_array($spec['params'] ?? null) ? $spec['params'] : [], $requestParams);

        $sql = (string) ($spec['sql'] ?? '');
        // Re-validated at render time (defense in depth — the spec was already
        // guarded at save, but specs can predate guard fixes).
        $this->sqlGuard->validate($sql, $engine);

        [$boundSql, $bindings] = $this->binder->bind($sql, $values, $engine);

        $limit = $this->rowLimit($spec, $source);

        $cacheKey = $this->cache->key(
            $dataSource->id,
            'sql',
            $widget->spec_hash ?? Json::hash($spec),
            null,
            $values,
            $limit,
            $engine.'|'.(string) $dataSource->server_version,
        );
        if (($hit = $this->cached($cacheKey, $source, $context)) !== null) {
            return $hit;
        }

        $wrapped = $this->limiter->wrap($boundSql, $limit);

        $result = $this->execute($dataSource, $wrapped, $bindings, [
            'source' => $source,
            'widget_id' => $widget->id,
            'dashboard_id' => $context['dashboard_id'] ?? null,
            'user_id' => $context['user_id'] ?? null,
            'embed_jti' => $context['embed_jti'] ?? null,
        ], $context);

        $normalized = $this->normalizer->normalize(
            $result['rows'] ?? [],
            $this->columnMeta($result['columns'] ?? []),
        );

        ['rows' => $rows, 'truncated' => $truncated] = $this->limiter->truncate($normalized['rows'], $limit);
        ['rows' => $rows, 'truncatedCells' => $truncatedCells] = $this->limiter->capCells(
            $rows,
            (int) config('mad-dash.limits.cell_bytes', 4096),
        );

        $display = is_array($spec['display'] ?? null) ? $spec['display'] : [];

        // A SQL widget has no dataset and therefore no semantic types, so its
        // measures used to reach the client as unformatted canonical strings
        // (a KPI reading `116952.36` beside a table reading `3.604,54`). The
        // intent is INFERRED here, from the column name and the shape of its
        // values, and only where a measure is provable — see SqlColumnFormats.
        // An explicit spec.display.style.format still wins in BlockBuilder.
        $columns = $this->sqlFormats->decorate(
            $normalized['columns'],
            $rows,
            SqlColumnFormats::configuredCurrency(),
        );

        // BlockBuilder validates its output through BlockValidator internally;
        // an unmappable result surfaces as 422 widget.invalid_spec. The drill
        // emit plan rides raw column values as `k` keys (spec-driven, so the
        // cached payload stays correct: the spec hash is part of the key).
        $block = $this->blockBuilder->build(
            (string) ($display['type'] ?? ''),
            $columns,
            $rows,
            is_array($spec['map'] ?? null) ? $spec['map'] : [],
            is_array($display['style'] ?? null) ? $display['style'] : [],
            DrillDownResolver::emitPlan($spec, 'sql'),
        );

        $payload = [
            'block' => $block,
            'columns' => $columns,
            'meta' => $this->meta(count($rows), $truncated, $result['execMs'] ?? null, $truncatedCells ? ['cells_truncated'] : []),
        ];

        $this->store($cacheKey, $payload, $display, $source, [
            'widget' => $widget->id,
            'datasource' => $dataSource->id,
        ], $context, $dataSource);

        return $payload;
    }

    /**
     * @return array{block: array, columns: array, meta: array}
     */
    private function renderModel(Widget $widget, array $spec, array $requestParams, array $context, string $source): array
    {
        $dataset = $widget->dataset;
        if ($dataset === null) {
            throw new ApiException(
                ErrorCodes::WIDGET_INVALID_SPEC,
                'The widget\'s dataset no longer exists.',
                422,
                ['reason' => 'dataset_missing'],
            );
        }

        $dataSource = $dataset->dataSource;
        if ($dataSource === null) {
            throw new ApiException(
                ErrorCodes::DATASOURCE_INVALID,
                'The dataset\'s data source no longer exists.',
                422,
            );
        }

        $rowAccess = app(RowAccessResolver::class)->resolve($dataSource, $context);
        $canAccelerate = $rowAccess === null && app(AccelerationAccess::class)->allowed($dataset, $context);
        $values = $this->resolveParams(is_array($spec['params'] ?? null) ? $spec['params'] : [], $requestParams);

        // Compilation is memoized per (definition hash, engine); refs resolve
        // ONLY by dataset lookup (the model path's entire injection defense).
        // The compiled SQL already carries the clamped LIMIT (+1 sentinel row).
        $compiledDataset = $this->datasets->compile(
            is_array($dataset->definition) ? $dataset->definition : [],
            $dataSource->engine,
        );

        // SQL-based datasets: base params resolve from the SAME raw request
        // params (request → default → null; required missing → 422
        // params.invalid) and forward to the base compile. A {param} filter
        // entry may target them too — spec params win on a name collision.
        $datasetParams = $this->sqlBuilder->resolveBaseParams($compiledDataset, $requestParams);

        $timezone = $this->organizationTimezone();

        // `$policyDataSource` stays the USER's connection whatever the routing
        // decides below, because the cache policy is attached to it, not to
        // the internal store.
        $policyDataSource = $dataSource;

        $query = is_array($spec['query'] ?? null) && ! array_is_list($spec['query']) ? $spec['query'] : [];
        $query['filters'] = $this->mergeParamFilters($query['filters'] ?? [], $values + $datasetParams);
        $query = (new PeriodGoal)->query($query, $spec, $compiledDataset);

        // PRE-AGGREGATION ROUTING, tried FIRST because it is the larger win:
        // a rollup answers "revenue by month and country" from a few hundred
        // stored rows instead of scanning (or copying) the fact table. It only
        // ever applies when RollupMatcher can prove the question is derivable
        // from what was stored — see that class; everything it refuses falls
        // through to the all-or-nothing materialization routing below, and
        // from there to the source. Every step down is silent and correct.
        //
        // The query is assembled BEFORE routing because the decision depends
        // on it (dimensions, metrics and the filters the params merged into),
        // and it is REWRITTEN by the router: metrics are swapped for their
        // stored counterparts and filters the rollup already baked in are
        // dropped.
        $rollup = $canAccelerate ? $this->rollups->route($dataset, $compiledDataset, $query, $requestParams, $timezone) : null;
        $routed = null;

        if ($rollup !== null) {
            $dataSource = $rollup->dataSource;
            $compiledDataset = $rollup->dataset;
            $query = $rollup->query;
        } else {
            // MATERIALIZATION ROUTING. When the dataset has a fresh table in
            // the managed store, `$compiledDataset` is replaced by the same
            // fields and metrics expressed over that table and `$dataSource`
            // by the managed connection — everything below is unchanged and
            // unaware. The router fails closed: any doubt (stale, wrong
            // timezone, non-default params, missing file) keeps the source
            // path.
            $routed = $canAccelerate ? $this->materialization->route($dataset, $dataSource, $compiledDataset, $requestParams, $timezone) : null;
            if ($routed !== null) {
                $dataSource = $routed->dataSource;
                $compiledDataset = $routed->dataset;
            }
        }

        $rowCap = (int) ($source === 'preview'
            ? config('mad-dash.limits.preview_rows', 100)
            : config('mad-dash.limits.render_rows', 1000));
        $compiled = $this->sqlBuilder->build(
            $compiledDataset,
            $query,
            $dataSource->engine,
            $dataSource->server_version,
            $rowCap,
            $datasetParams,
            $timezone,
            $rowAccess?->scope,
        );

        $cacheKey = $this->cache->key(
            $dataSource->id,
            'model',
            $widget->spec_hash ?? Json::hash($spec),
            $this->datasetFingerprint($dataset, $routed, $rollup),
            $this->cacheParams($values, $datasetParams),
            $compiled->limit,
            $dataSource->engine.'|'.(string) $dataSource->server_version,
            $timezone,
            $rowAccess?->fingerprint,
        );
        if (($hit = $this->cached($cacheKey, $source, $context)) !== null) {
            return $hit;
        }

        $result = $this->execute($dataSource, $compiled->sql, $compiled->bindings, [
            'source' => $source,
            'widget_id' => $widget->id,
            'dataset_id' => $dataset->id,
            'dashboard_id' => $context['dashboard_id'] ?? null,
            'user_id' => $context['user_id'] ?? null,
            'embed_jti' => $context['embed_jti'] ?? null,
            'row_permit' => $rowAccess === null ? null : RowQueryPermit::issue($rowAccess, $compiled),
        ], $context);

        $normalized = $this->normalizer->normalize(
            $result['rows'] ?? [],
            $this->columnMeta($result['columns'] ?? []),
        );

        ['rows' => $rows, 'truncated' => $truncated] = $this->limiter->truncate($normalized['rows'], $compiled->limit);
        ['rows' => $rows, 'truncatedCells' => $truncatedCells] = $this->limiter->capCells(
            $rows,
            (int) config('mad-dash.limits.cell_bytes', 4096),
        );

        // A rollup that stored an average stored the SUM/COUNT pair instead,
        // so the executed query carries one extra column per average; folding
        // them back is the last step before anything is labelled. An identity
        // when no average is involved, which is the common case.
        $queryColumns = $compiled->columns;
        if ($rollup !== null) {
            ['rows' => $rows, 'columns' => $queryColumns] = $rollup->projection->apply($rows, $queryColumns);
        }

        // Block columns are named by REF (falling back to the d0/m0 key on a
        // duplicate ref), typed by the compiled column's semantic type — so
        // spec.map addresses fields/metrics by name and the auto-map heuristics
        // see date buckets as dates and metrics as numbers.
        $blockColumns = [];
        $seen = [];
        foreach ($queryColumns as $column) {
            $name = in_array($column['ref'], $seen, true) ? $column['key'] : $column['ref'];
            $seen[] = $name;
            // `format` rides along so BlockBuilder can decorate the block with
            // the field's semantic intent (currency/percent/url/…).
            $blockColumns[] = ['name' => $name, 'type' => $column['type']]
                + (isset($column['format']) ? ['format' => $column['format']] : []);
        }

        $display = is_array($spec['display'] ?? null) ? $spec['display'] : [];
        $display['style'] = (new PeriodGoal)->style($display['style'] ?? [], $spec);

        // Drill keys address columns by REF — exactly how block columns are
        // named above (the duplicate-ref d0 fallback simply yields no key).
        $block = $this->blockBuilder->build(
            (string) ($display['type'] ?? ''),
            $blockColumns,
            $rows,
            is_array($spec['map'] ?? null) ? $spec['map'] : [],
            is_array($display['style'] ?? null) ? $display['style'] : [],
            DrillDownResolver::emitPlan($spec, 'model'),
        );

        $block = (new PeriodGoal)->block($block, $spec);

        $warnings = $compiled->warnings;
        if ($truncatedCells) {
            $warnings = [...$warnings, 'cells_truncated'];
        }

        $payload = [
            'block' => $block,
            // Wire columns keep the full CompiledQuery shape: d0/m0 keys with
            // ref + label (+ bucket) so clients can label axes and bind drills.
            'columns' => $queryColumns,
            'meta' => $this->withFreshness(
                $this->meta(count($rows), $truncated, $result['execMs'] ?? null, $warnings)
                    + self::fanoutMeta($compiled),
                $routed,
                // Which pre-aggregation answered, and when it was built. A
                // query that silently comes back a hundred times faster is a
                // query nobody can verify.
            ) + ($rollup?->meta() ?? []),
        ];

        $this->store($cacheKey, $payload, $display, $source, [
            'widget' => $widget->id,
            'dataset' => $dataset->id,
            'datasource' => $dataSource->id,
        ], $context, $policyDataSource);

        return $payload;
    }

    /**
     * @return array{block: array, columns: array, meta: array}
     */
    private function renderPivot(Widget $widget, array $spec, array $requestParams, array $context, string $source): array
    {
        $dataset = $widget->dataset;
        if ($dataset === null) {
            throw new ApiException(
                ErrorCodes::WIDGET_INVALID_SPEC,
                'The widget\'s dataset no longer exists.',
                422,
                ['reason' => 'dataset_missing'],
            );
        }

        $dataSource = $dataset->dataSource;
        if ($dataSource === null) {
            throw new ApiException(
                ErrorCodes::DATASOURCE_INVALID,
                'The dataset\'s data source no longer exists.',
                422,
            );
        }

        $rowAccess = app(RowAccessResolver::class)->resolve($dataSource, $context);
        $canAccelerate = $rowAccess === null && app(AccelerationAccess::class)->allowed($dataset, $context);
        $values = $this->resolveParams(is_array($spec['params'] ?? null) ? $spec['params'] : [], $requestParams);

        // ONE flat grouped query (SELECT dims + value aggs + avg companions
        // GROUP BY dims ORDER BY rows, cols) — refs resolve only by dataset
        // lookup; the row cap is the pivot CELL budget, since every returned
        // tuple lands in at least one matrix cell.
        $compiledDataset = $this->datasets->compile(
            is_array($dataset->definition) ? $dataset->definition : [],
            $dataSource->engine,
        );

        // SQL-based datasets: same base-param passthrough as the model path.
        $datasetParams = $this->sqlBuilder->resolveBaseParams($compiledDataset, $requestParams);

        $timezone = $this->organizationTimezone();

        // Same all-or-nothing materialization routing as the model path.
        $policyDataSource = $dataSource;
        $routed = $canAccelerate ? $this->materialization->route($dataset, $dataSource, $compiledDataset, $requestParams, $timezone) : null;
        if ($routed !== null) {
            $dataSource = $routed->dataSource;
            $compiledDataset = $routed->dataset;
        }

        $pivot = is_array($spec['pivot'] ?? null) && ! array_is_list($spec['pivot']) ? $spec['pivot'] : [];
        $pivot['filters'] = $this->mergeParamFilters($pivot['filters'] ?? [], $values + $datasetParams);

        $plan = $this->pivotPlanner->plan(
            $compiledDataset,
            $pivot,
            $dataSource->engine,
            $dataSource->server_version,
            (int) config('mad-dash.limits.pivot_cells', 20000),
            $datasetParams,
            $timezone,
            $rowAccess?->scope,
        );
        $compiled = $plan['query'];

        $cacheKey = $this->cache->key(
            $dataSource->id,
            'pivot',
            $widget->spec_hash ?? Json::hash($spec),
            $this->datasetFingerprint($dataset, $routed),
            $this->cacheParams($values, $datasetParams),
            $compiled->limit,
            $dataSource->engine.'|'.(string) $dataSource->server_version,
            $timezone,
            $rowAccess?->fingerprint,
        );
        if (($hit = $this->cached($cacheKey, $source, $context)) !== null) {
            return $hit;
        }

        $result = $this->execute($dataSource, $compiled->sql, $compiled->bindings, [
            'source' => $source,
            'widget_id' => $widget->id,
            'dataset_id' => $dataset->id,
            'dashboard_id' => $context['dashboard_id'] ?? null,
            'user_id' => $context['user_id'] ?? null,
            'embed_jti' => $context['embed_jti'] ?? null,
            'row_permit' => $rowAccess === null ? null : RowQueryPermit::issue($rowAccess, $compiled),
        ], $context);

        $normalized = $this->normalizer->normalize(
            $result['rows'] ?? [],
            $this->columnMeta($result['columns'] ?? []),
        );

        ['rows' => $rows, 'truncated' => $truncated] = $this->limiter->truncate($normalized['rows'], $compiled->limit);
        if ($truncated) {
            // A silently truncated pivot would present missing groups as
            // zeros — refuse instead, mirroring PivotBuilder's axis caps.
            throw new ApiException(
                ErrorCodes::PIVOT_TOO_LARGE,
                'The pivot result exceeds the configured size limits.',
                422,
                [
                    'axis' => 'cells',
                    'count' => count($normalized['rows']),
                    'max' => $compiled->limit,
                    'hint' => 'Add a filter or remove a row/column dimension.',
                ],
            );
        }

        $display = is_array($spec['display'] ?? null) ? $spec['display'] : [];
        $style = is_array($display['style'] ?? null) ? $display['style'] : [];

        if ($rows === []) {
            // Same legitimate empty state as BlockBuilder's chart path.
            $block = [
                'type' => 'callout',
                'intent' => 'info',
                'text' => 'No results for the current filters.',
            ];
            $pivotWarnings = [];
        } else {
            ['block' => $block, 'warnings' => $pivotWarnings] = $this->pivotBuilder->build(
                $rows,
                $plan['rowDims'],
                $plan['colDims'],
                $plan['measures'],
                $plan['rowFields'],
                $plan['colFields'],
                $plan['options'],
            );

            if (is_string($style['title'] ?? null) && $style['title'] !== '') {
                $block['title'] = $style['title'];
            }

            // Drill: the pivot header tuples already carry the stringified raw
            // dimension values, so the block only needs the per-depth key
            // NAMES (`as`, or null for a dimension outside the emit plan) —
            // the click handler pairs rowPath/colPath with these.
            $drillPlan = DrillDownResolver::emitPlan($spec, 'pivot');
            if ($drillPlan !== []) {
                $asByRef = array_column($drillPlan, 'as', 'from');
                $dimRefs = array_column(
                    array_slice($compiled->columns, 0, $plan['rowDims'] + $plan['colDims']),
                    'ref',
                );
                $keyFor = fn (mixed $ref) => is_string($ref) ? ($asByRef[$ref] ?? null) : null;
                $rowKeys = array_map($keyFor, array_slice($dimRefs, 0, $plan['rowDims']));
                $colKeys = array_map($keyFor, array_slice($dimRefs, $plan['rowDims']));
                if ($rowKeys !== array_fill(0, count($rowKeys), null)) {
                    $block['kRowKeys'] = $rowKeys;
                }
                if ($colKeys !== [] && $colKeys !== array_fill(0, count($colKeys), null)) {
                    $block['kColKeys'] = $colKeys;
                }
            }

            // Defense in depth — the same mirror-validation BlockBuilder runs
            // for its own types; a builder bug fails loudly, never on the wire.
            $block = BlockValidator::build('pivot', $block);
            if ($block === null) {
                throw new ApiException(
                    ErrorCodes::WIDGET_INVALID_SPEC,
                    'The pivot did not produce a valid block.',
                    422,
                );
            }
        }

        $payload = [
            'block' => $block,
            // Wire columns: dimensions + VALUE measures only — the avg
            // companion columns are an internal detail and never leave here.
            'columns' => array_slice(
                $compiled->columns,
                0,
                $plan['rowDims'] + $plan['colDims'] + count($plan['measures']),
            ),
            'meta' => $this->withFreshness(
                $this->meta(
                    count($rows),
                    false,
                    $result['execMs'] ?? null,
                    [...$compiled->warnings, ...$pivotWarnings],
                ) + self::fanoutMeta($compiled),
                $routed,
            ),
        ];

        $this->store($cacheKey, $payload, $display, $source, [
            'widget' => $widget->id,
            'dataset' => $dataset->id,
            'datasource' => $dataSource->id,
        ], $context, $policyDataSource);

        return $payload;
    }

    /**
     * The organization's bucketing timezone, read ONCE here and passed down
     * explicitly (SqlBuilder/PivotQueryPlanner never touch ambient state).
     * null — the default — keeps the pre-existing UTC bucketing.
     *
     * The embed and subscription paths reach this through the same
     * TenantContext their entry point primed, so a frozen render and a live
     * one bucket identically.
     */
    private function organizationTimezone(): ?string
    {
        $timezone = app(TenantContext::class)->organization()?->timezone;

        return is_string($timezone) && $timezone !== '' ? $timezone : null;
    }

    /**
     * Cache-key param map: resolved spec params + `ds:`-prefixed dataset base
     * params. The prefix rules out name collisions between the two pools, and
     * distinct dataset-param values MUST mint distinct cache keys (the base
     * SQL's bindings depend on them).
     *
     * @param  array<string, mixed>  $values  resolved spec params
     * @param  array<string, mixed>  $datasetParams  resolved dataset base params
     * @return array<string, mixed>
     */
    private function cacheParams(array $values, array $datasetParams): array
    {
        foreach ($datasetParams as $name => $value) {
            $values['ds:'.$name] = $value;
        }

        return $values;
    }

    /**
     * Merge resolved request params into the query filters: a `{param: name}`
     * entry pulls the coerced value; a param that resolved to null (absent
     * and optional) DROPS the whole clause — the model-kind analogue of the
     * `(:x IS NULL OR col = :x)` idiom.
     *
     * @param  array<string, mixed>  $values  resolved param values
     */
    private function mergeParamFilters(mixed $filters, array $values): mixed
    {
        if (! is_array($filters) || ! array_is_list($filters)) {
            return $filters; // shape errors are reported by SqlBuilder
        }

        $merged = [];
        foreach ($filters as $filter) {
            if (! is_array($filter) || ! array_key_exists('param', $filter)) {
                $merged[] = $filter;

                continue;
            }

            $name = $filter['param'];
            unset($filter['param']);

            // Only declared params were resolved; save-time validation makes
            // an unknown name unreachable — treated as absent defensively.
            $value = is_string($name) ? ($values[$name] ?? null) : null;

            $op = $filter['op'] ?? null;
            if (in_array($op, ['is_null', 'is_not_null'], true)) {
                $merged[] = $filter; // no value slot for these ops

                continue;
            }

            if ($value === null) {
                continue; // absent optional param → clause dropped
            }

            $filter['value'] = in_array($op, ['in', 'not_in'], true) ? [$value] : $value;
            $merged[] = $filter;
        }

        return $merged;
    }

    /** Run through the audited funnel; driver errors translate for the wire. */
    private function execute(DataSource $dataSource, string $sql, array $bindings, array $runContext, array $context): array
    {
        try {
            return $this->runner->run($dataSource, $sql, $bindings, $runContext + ['user' => $context['user'] ?? null]);
        } catch (Throwable $e) {
            // The audit row was already written by the runner; translate for the wire.
            throw $this->errors->translate($e, $this->mayExposeDriverErrors($context));
        }
    }

    /**
     * The transport reports column meta as {name, type(NATIVE_TYPE)}; re-shape
     * into the getColumnMeta()-style arrays the normalizer reads.
     */
    private function columnMeta(array $columns): array
    {
        return array_map(
            fn (array $c) => ['name' => $c['name'], 'native_type' => $c['type']],
            $columns,
        );
    }

    /**
     * Fan-out trust signal for the two DATASET-backed kinds (model, pivot):
     * whether a to-many join could still inflate the numbers, and which
     * aliases were deduplicated so that it cannot (see FanoutPlanner). SQL
     * widgets have no join graph and never carry it.
     *
     * @return array{fanoutSafe: bool, dedupedAliases: list<string>}
     */
    private static function fanoutMeta(CompiledQuery $compiled): array
    {
        return [
            'fanoutSafe' => $compiled->fanoutSafe,
            'dedupedAliases' => $compiled->deduplicatedAliases,
        ];
    }

    private function meta(int $rowCount, bool $truncated, ?int $execMs, array $warnings): array
    {
        return [
            'rowCount' => $rowCount,
            'truncated' => $truncated,
            'execMs' => $execMs,
            'cache' => 'miss',
            'generatedAt' => now()->toIso8601String(),
            'warnings' => $warnings,
        ];
    }

    /** Cache read — renders/embeds only, skipped when the (editor-gated) refresh flag is set. */
    private function cached(string $key, string $source, array $context): ?array
    {
        if ($source === 'preview' || ($context['refresh'] ?? false) === true) {
            return null;
        }

        $hit = $this->cache->get($key);
        if ($hit === null) {
            return null;
        }

        $hit['meta']['cache'] = 'hit';

        return $hit;
    }

    /**
     * Cache write — renders/embeds only, successful payloads only (errors threw
     * earlier). The TTL comes from the POLICY chain (widget → dashboard → data
     * source → organization → default), which is why the dashboard id and the
     * user's data source are threaded through: they are two of its levels.
     */
    private function store(
        string $key,
        array $payload,
        array $display,
        string $source,
        array $entities,
        array $context = [],
        ?DataSource $dataSource = null,
    ): void {
        if ($source === 'preview') {
            return;
        }

        $dashboard = is_int($context['dashboard_id'] ?? null) ? $context['dashboard_id'] : null;

        $this->cache->put($key, $payload, $this->cache->ttlFor($display, $dashboard, $dataSource), $entities);
    }

    /**
     * The dataset ingredient of the cache key. `definition_hash:version` alone
     * would let a render served from the MATERIALIZED table and one served
     * from the SOURCE share an entry — same dataset, same params, different
     * relation. The route token closes that: `src` while querying the source,
     * the run token once answering from a table, so a refresh also mints a
     * fresh key space and the previous entries become unreachable.
     */
    private function datasetFingerprint(
        Dataset $dataset,
        ?RoutedDataset $routed,
        ?RoutedRollup $rollup = null,
    ): string {
        if ($rollup !== null) {
            // A rollup-served render answers the same question from a
            // different relation, and a rebuild changes the numbers it can
            // return — both have to be in the key, or a rebuilt rollup would
            // keep serving the previous answer until the TTL ran out.
            return $dataset->definition_hash.':'.$dataset->version.':rollup:'.$rollup->ulid.':'.$rollup->token;
        }

        return $dataset->definition_hash.':'.$dataset->version.':'
            .($routed === null ? 'src' : 'mat:'.$routed->token);
    }

    /**
     * Stamps the render meta with WHEN the underlying data was last refreshed.
     *
     * Only present on a materialized render, and deliberately part of the
     * CACHED payload: the badge has to say when the numbers were produced, not
     * when the cache entry was written, and those are different instants.
     */
    private function withFreshness(array $meta, ?RoutedDataset $routed): array
    {
        if ($routed !== null) {
            $meta['dataSource'] = 'materialized';
            $meta['materializedAt'] = $routed->materializedAt->toIso8601String();
        }

        return $meta;
    }

    /**
     * Resolve declared params against the request: request value → declared
     * default → null. Unknown request keys are never read (silently dropped).
     * The empty string means "no filter" and resolves to null — the documented
     * optional-filter idiom `WHERE (:x IS NULL OR col = :x)` depends on it.
     *
     * @param  list<mixed>  $declarations  spec.params (validated at save time)
     * @param  array<string, mixed>  $requestParams
     * @return array<string, mixed> name => coerced value
     */
    private function resolveParams(array $declarations, array $requestParams): array
    {
        $values = [];

        foreach ($declarations as $declaration) {
            if (! is_array($declaration) || ! is_string($declaration['name'] ?? null)) {
                continue; // save-time validation makes this unreachable
            }

            $name = $declaration['name'];
            $raw = array_key_exists($name, $requestParams)
                ? $requestParams[$name]
                : ($declaration['default'] ?? null);

            $value = $this->coerce($name, $raw, (string) ($declaration['type'] ?? 'string'));

            if ($value !== null && ($declaration['kind'] ?? null) === 'select') {
                $options = array_map(strval(...), array_values((array) ($declaration['options'] ?? [])));
                if ($options !== [] && ! in_array((string) $value, $options, true)) {
                    $this->failParam($name, "Value for param \"{$name}\" is not one of the allowed options.");
                }
            }

            if (($declaration['required'] ?? false) === true && $value === null) {
                $this->failParam($name, "Param \"{$name}\" is required.");
            }

            $values[$name] = $value;
        }

        return $values;
    }

    /** Coerce a raw request value by declared type; null/'' → null (no filter). */
    private function coerce(string $name, mixed $raw, string $type): string|int|float|null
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

    /** Forced row cap: spec.limit can lower the per-source cap, never raise it. */
    private function rowLimit(array $spec, string $source): int
    {
        $cap = (int) ($source === 'preview'
            ? config('mad-dash.limits.preview_rows', 100)
            : config('mad-dash.limits.render_rows', 1000));

        $specLimit = $spec['limit'] ?? null;
        if (is_int($specLimit) && $specLimit >= 1) {
            return min($specLimit, $cap);
        }

        return $cap;
    }

    /**
     * Raw driver messages are owner/admin-only (and globally switchable via
     * config `mad-dash.security.expose_driver_errors`).
     */
    private function mayExposeDriverErrors(array $context): bool
    {
        if (! config('mad-dash.security.expose_driver_errors', true)) {
            return false;
        }

        $user = $context['user'] ?? null;
        $organization = app(TenantContext::class)->organization();

        if (! $user instanceof User || $organization === null) {
            return false;
        }

        return in_array($user->roleIn($organization), ['owner', 'admin'], true);
    }

    private function failParam(string $param, string $message): never
    {
        throw new ApiException(ErrorCodes::PARAMS_INVALID, $message, 422, ['param' => $param]);
    }

    /**
     * Last-line defense used by the render/preview controllers: a render
     * payload must not contain a `sql` key ANYWHERE. The pipeline never puts
     * one there; if a future change does, failing loudly beats leaking.
     */
    public static function assertNoSqlKey(mixed $payload): void
    {
        if (! is_array($payload)) {
            return;
        }

        foreach ($payload as $key => $value) {
            if (is_string($key) && strtolower($key) === 'sql') {
                throw new ApiException(
                    ErrorCodes::INTERNAL_ERROR,
                    'Render payload invariant violated.',
                    500,
                );
            }
            self::assertNoSqlKey($value);
        }
    }
}
