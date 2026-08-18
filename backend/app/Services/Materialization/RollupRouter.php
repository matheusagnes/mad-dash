<?php

namespace App\Services\Materialization;

use App\Models\Dataset;
use App\Models\DatasetRollup;
use App\Services\Semantic\CompiledDataset;
use App\Services\Semantic\DatasetCompiler;
use App\Services\Semantic\SqlBuilder;
use Carbon\CarbonImmutable;
use Throwable;

/**
 * Decides, per render, whether a query can be answered from one of the model's
 * pre-aggregations instead of from its fact rows.
 *
 * This is the aggregate-aware counterpart to {@see MaterializationRouter}, and
 * the two are deliberately layered: a rollup is tried FIRST (it reads hundreds
 * of rows where a materialization reads millions), and anything it refuses
 * falls through to the existing all-or-nothing routing, and from there to the
 * source. Every step down is silent and correct.
 *
 * The router itself decides almost nothing. It:
 *
 *  1. refuses outright when the request would not produce the relation that
 *     was pre-aggregated — a SQL model whose base parameters resolve to
 *     something other than their defaults, or an organization that has been
 *     re-timezoned since the buckets were cut (the buckets are computed at
 *     BUILD time against the source engine, because the managed store is
 *     SQLite and SQLite has no timezone database);
 *  2. hands each candidate to {@see RollupMatcher} — the pure function that
 *     owns every correctness rule;
 *  3. picks the SMALLEST rollup among those that matched, which is the whole
 *     cost model: they all answer the question exactly, so the cheapest scan
 *     wins and there is nothing to estimate;
 *  4. describes the winner back to the compiler as an ordinary dataset over
 *     the stored table.
 *
 * EVERY FAILURE PATH RETURNS NULL. A store that cannot be opened, a definition
 * the compiler refuses, a rollup row that disagrees with itself — all of them
 * fall back to a slower query. There is no state of the world in which this
 * class can make a number wrong; the worst it can do is fail to make one fast.
 */
class RollupRouter
{
    public function __construct(
        private readonly MaterializedStore $store = new MaterializedStore,
        private readonly DatasetCompiler $compiler = new DatasetCompiler,
        private readonly RollupMatcher $matcher = new RollupMatcher,
        private readonly RollupSchema $schema = new RollupSchema,
        private readonly SqlBuilder $sqlBuilder = new SqlBuilder,
    ) {}

    /**
     * @param  CompiledDataset  $compiled  the dataset compiled against its SOURCE
     * @param  array<string, mixed>  $query  the widget query spec, params already merged in
     * @param  array<string, mixed>  $requestParams  raw request params
     */
    public function route(
        Dataset $dataset,
        CompiledDataset $compiled,
        array $query,
        array $requestParams = [],
        ?string $timezone = null,
    ): ?RoutedRollup {
        if (! config('mad-dash.materialize.enabled', true)) {
            return null;
        }

        try {
            if (! $this->paramsAreDefault($compiled, $requestParams)) {
                return null;
            }

            $candidates = $this->candidates($dataset);
            if ($candidates === []) {
                return null;
            }

            $shape = $this->queryShape($query, $compiled, (string) $dataset->definition_hash);
            $now = CarbonImmutable::now();

            $best = null;
            $bestMatch = null;
            foreach ($candidates as $rollup) {
                if ($rollup->timezone !== $timezone) {
                    continue;
                }

                $definition = $rollup->rollupDefinition();
                $match = $this->matcher->match(
                    $this->rollupShape($rollup, $definition, $compiled, $now),
                    $shape,
                );

                if (! $match->matched) {
                    continue;
                }

                // Cheapest scan wins: two matching rollups answer identically,
                // so there is nothing to weigh but their size.
                if ($best === null || (int) $rollup->last_row_count < (int) $best->last_row_count) {
                    $best = $rollup;
                    $bestMatch = $match;
                }
            }

            if ($best === null || $bestMatch === null) {
                return null;
            }

            if (! $this->store->fileExists($dataset)) {
                return null;
            }

            $definition = $best->rollupDefinition();

            return new RoutedRollup(
                $this->store->dataSource($dataset),
                $this->compiler->compile(
                    $this->schema->derivedDefinition(
                        $compiled,
                        $definition,
                        MaterializedStore::tableForRollup($best),
                    ),
                    'sqlite',
                ),
                $this->schema->rewriteQuery($query, $bestMatch, $definition),
                new RollupProjection(count($shape['dimensions']), $bestMatch->metrics),
                (string) $best->ulid,
                (string) $best->name,
                CarbonImmutable::instance($best->last_run_at),
                (string) $best->token,
            );
        } catch (Throwable) {
            // Routing is an optimization and must never be able to break a
            // render — including when the rollup row and the model have drifted
            // apart in a way the matcher did not anticipate.
            return null;
        }
    }

    /**
     * Every rollup of this dataset that has something stored, cheapest first.
     *
     * Read WITHOUT the tenant scope and filtered by the dataset's OWN
     * organization: renders also run on the embed and public channels, where
     * the tenant context is derived from a token rather than a session.
     *
     * @return list<DatasetRollup>
     */
    private function candidates(Dataset $dataset): array
    {
        return DatasetRollup::query()
            ->withoutGlobalScope('organization')
            ->where('organization_id', $dataset->organization_id)
            ->where('dataset_id', $dataset->id)
            ->where('status', DatasetRollup::STATUS_OK)
            ->whereNotNull('last_run_at')
            ->orderBy('last_row_count')
            ->limit(DatasetRollup::MAX_PER_DATASET)
            ->get()
            ->all();
    }

    /**
     * @param  array<string, mixed>  $query
     * @return array<string, mixed>
     */
    private function queryShape(array $query, CompiledDataset $compiled, string $definitionHash): array
    {
        $dimensions = [];
        foreach ($this->listOf($query['dimensions'] ?? []) as $dimension) {
            // SqlBuilder accepts a bare field name; normalize it the same way
            // so the matcher only ever sees one shape.
            if (is_string($dimension)) {
                $dimensions[] = ['field' => $dimension, 'bucket' => null];

                continue;
            }
            if (is_array($dimension) && is_string($dimension['field'] ?? null)) {
                $dimensions[] = [
                    'field' => $dimension['field'],
                    'bucket' => is_string($dimension['bucket'] ?? null) ? $dimension['bucket'] : null,
                ];

                continue;
            }

            // Unreadable dimension: let the normal path report it.
            $dimensions[] = ['field' => '', 'bucket' => null];
        }

        $catalog = [];
        foreach ($compiled->metricNames() as $name) {
            $catalog[$name] = ['agg' => (string) $compiled->metric($name)['agg']];
        }

        return [
            'dimensions' => $dimensions,
            'metrics' => array_values(array_filter(
                $this->listOf($query['metrics'] ?? []),
                is_string(...),
            )),
            'filters' => array_values(array_filter($this->listOf($query['filters'] ?? []), is_array(...))),
            'orderBy' => array_values(array_filter($this->listOf($query['orderBy'] ?? []), is_array(...))),
            'catalog' => $catalog,
            'definitionHash' => $definitionHash,
        ];
    }

    /** @return array<string, mixed> */
    private function rollupShape(
        DatasetRollup $rollup,
        RollupDefinition $definition,
        CompiledDataset $compiled,
        CarbonImmutable $now,
    ): array {
        $time = null;
        if ($definition->timeDimension !== null) {
            $field = $definition->timeDimension['field'];
            $time = [
                'field' => $field,
                'grain' => $definition->timeDimension['grain'],
                // The DECLARED type decides whether truncation lost anything:
                // a `date` at day grain is stored verbatim, a `datetime` is
                // not. An unknown field can never be identity.
                'type' => $compiled->hasField($field) ? (string) $compiled->field($field)['type'] : 'unknown',
            ];
        }

        return [
            'dimensions' => $definition->dimensions,
            'timeDimension' => $time,
            'metrics' => $definition->metrics,
            'filters' => $definition->filters,
            'fresh' => $rollup->isFresh($now),
            'definitionHash' => (string) $rollup->definition_hash,
        ];
    }

    /** @return list<mixed> */
    private function listOf(mixed $value): array
    {
        return is_array($value) && array_is_list($value) ? $value : [];
    }

    /**
     * True when this request would produce exactly the relation that was
     * pre-aggregated — i.e. every declared base param resolves to the value it
     * had when the rollup was built (its default). Table-based models have no
     * base params at all, so this is trivially true for them.
     *
     * @param  array<string, mixed>  $requestParams
     */
    private function paramsAreDefault(CompiledDataset $compiled, array $requestParams): bool
    {
        if ($compiled->baseParams === []) {
            return true;
        }

        try {
            return $this->sqlBuilder->resolveBaseParams($compiled, $requestParams)
                === $this->sqlBuilder->resolveBaseParams($compiled, []);
        } catch (Throwable) {
            return false;
        }
    }
}
