<?php

namespace App\Services\Materialization;

use App\Exceptions\ApiException;
use App\Models\Dataset;
use App\Models\DatasetRollup;
use App\Models\DataSource;
use App\Models\Organization;
use App\Services\Access\AccelerationAccess;
use App\Services\DatabaseManager\QueryRunner;
use App\Services\Query\QueryCache;
use App\Services\Semantic\CompiledDataset;
use App\Services\Semantic\CompiledQuery;
use App\Services\Semantic\DatasetCompiler;
use App\Services\Semantic\HeadlessConnectionFactory;
use App\Services\Semantic\JoinPlanner;
use App\Services\Semantic\SqlBuilder;
use App\Services\Widgets\QueryErrorTranslator;
use App\Support\ErrorCodes;
use Carbon\CarbonImmutable;
use Illuminate\Support\Str;
use Throwable;

/**
 * Runs one rollup: an aggregate query against the source in, a small stored
 * table out.
 *
 * The pipeline is deliberately the SAME one materialization uses —
 *
 *   guard rails → compile through the ordinary semantic compiler → execute
 *   through the AUDITED read-only runner → replace the table inside ONE
 *   transaction → record the run → bust the result cache
 *
 * — with exactly one difference: the query it compiles is a GROUP BY rather
 * than a row-grain projection. Nothing here opens its own connection, writes
 * anywhere but the organization's managed store, or reimplements a single
 * clause of SQL generation.
 *
 * THE FAN-OUT GUARD is the one rule that is specific to pre-aggregation. When
 * a to-many join makes the compiler deduplicate an aggregate, the stored
 * numbers are right AT THE ROLLUP'S GRAIN but only re-aggregate correctly if
 * every deduplicated row belongs to exactly one stored group. A dimension
 * taken from the multiplying side breaks that: one order spanning two product
 * categories is stored under both, and summing the two double counts it.
 * {@see assertReaggregable()} refuses to build such a rollup at all — a
 * pre-aggregation nobody can safely read is worse than none.
 *
 * Required parameters are refused for the same reason materialization refuses
 * them: one stored table can only ever hold one of the relations a required
 * parameter describes.
 */
class RollupBuilder
{
    public function __construct(
        private readonly MaterializedStore $store = new MaterializedStore,
        private readonly DatasetCompiler $compiler = new DatasetCompiler,
        private readonly RollupSchema $schema = new RollupSchema,
        private readonly SqlBuilder $sqlBuilder = new SqlBuilder,
        private readonly JoinPlanner $joins = new JoinPlanner,
        private readonly QueryRunner $runner = new QueryRunner,
        private readonly QueryCache $cache = new QueryCache,
        private readonly QueryErrorTranslator $errors = new QueryErrorTranslator,
    ) {}

    /**
     * Build (or rebuild) `$rollup` now. On failure the state is persisted as
     * `error` — keeping the previous table AND the previous run facts, so a
     * rollup whose refresh has been failing keeps answering only while it is
     * still fresh — and the exception is re-thrown for the caller to report.
     */
    public function run(DatasetRollup $rollup): DatasetRollup
    {
        if (($dataset = $this->datasetOf($rollup)) !== null) {
            app(AccelerationAccess::class)->assertAllowed($dataset);
        }
        try {
            return $this->execute($rollup);
        } catch (Throwable $exception) {
            // `error` is a STORED column handed to every reader, so it holds
            // the TRANSLATED sentence: a failed aggregate against a customer
            // database raises a QueryException whose message interpolates the
            // statement and its bindings.
            $rollup->forceFill([
                'status' => DatasetRollup::STATUS_ERROR,
                'error' => mb_substr($this->errors->translate($exception, false)->getMessage(), 0, 500),
            ])->save();

            throw $exception;
        }
    }

    /** Drop the stored table and forget the run facts (the config survives). */
    public function purge(DatasetRollup $rollup): void
    {
        $dataset = $this->datasetOf($rollup);

        if ($dataset !== null) {
            $this->store->dropTable($dataset, MaterializedStore::tableForRollup($rollup));
            $this->cache->forgetDataset($dataset->id);
        }

        if ($rollup->exists && ($rollup->last_run_at !== null || $rollup->status !== DatasetRollup::STATUS_IDLE)) {
            $rollup->forgetRun();
        }
    }

    /**
     * Every rollup of one dataset loses its stored table — the dataset's
     * definition moved, or the dataset itself was deleted. The rows survive
     * (a restored dataset gets its pre-aggregations back, empty and due for a
     * rebuild); the customer data in the managed store does not.
     */
    public function forgetDataset(Dataset $dataset): void
    {
        DatasetRollup::query()
            ->withoutGlobalScope('organization')
            ->where('dataset_id', $dataset->id)
            ->get()
            ->each(function (DatasetRollup $rollup) use ($dataset): void {
                $this->store->dropTable($dataset, MaterializedStore::tableForRollup($rollup));
                if ($rollup->last_run_at !== null || $rollup->status !== DatasetRollup::STATUS_IDLE) {
                    $rollup->forgetRun();
                }
            });

        $this->cache->forgetDataset($dataset->id);
    }

    /**
     * Drop the tables in a dataset's managed store that no live rollup claims
     * any more — the sweep that keeps a deleted pre-aggregation from leaving
     * customer aggregates behind if its DELETE ran while the store was
     * unreachable.
     *
     * @return int tables dropped
     */
    public function prune(Dataset $dataset): int
    {
        $live = DatasetRollup::query()
            ->withoutGlobalScope('organization')
            ->where('dataset_id', $dataset->id)
            ->pluck('ulid')
            ->map(fn (string $ulid) => MaterializedStore::ROLLUP_PREFIX.strtolower($ulid))
            ->all();

        $dropped = 0;
        foreach ($this->store->tablesWithPrefix($dataset, MaterializedStore::ROLLUP_PREFIX) as $table) {
            if (in_array($table, $live, true)) {
                continue;
            }

            $this->store->dropTable($dataset, $table);
            $dropped++;
        }

        return $dropped;
    }

    /**
     * Forget every rollup run recorded against ONE organization, because the
     * managed store that held the tables no longer exists. Unscoped by tenant
     * on purpose: this runs from the retention sweep, which carries no tenant
     * context, and the organization id is the authority.
     *
     * @return int rollups whose run facts were dropped
     */
    public function forgetOrganization(int $organizationId): int
    {
        $forgotten = 0;

        DatasetRollup::query()
            ->withoutGlobalScope('organization')
            ->where('organization_id', $organizationId)
            ->where(fn ($query) => $query->whereNotNull('last_run_at')->orWhere('status', '!=', DatasetRollup::STATUS_IDLE))
            ->chunkById(200, function ($rollups) use (&$forgotten): void {
                foreach ($rollups as $rollup) {
                    $rollup->forgetRun();
                    $forgotten++;
                }
            });

        return $forgotten;
    }

    /**
     * Everything a build does EXCEPT touching a database: compile the model,
     * plan the columns, compile the aggregate query, and prove the result can
     * be re-aggregated.
     *
     * The write path calls it to get the query; the API calls it on save, so a
     * pre-aggregation that could never work is refused while the editor is
     * still looking at the form rather than at the first failed refresh.
     */
    public function assertBuildable(Dataset $dataset, RollupDefinition $definition): void
    {
        $this->compilePlan($dataset, $definition);
    }

    /**
     * @return array{
     *     source: DataSource,
     *     plan: array{definition: array, query: array, columns: list<array{name: string, type: string}>},
     *     compiled: CompiledQuery,
     *     timezone: ?string,
     *     maxRows: int,
     * }
     */
    private function compilePlan(Dataset $dataset, RollupDefinition $definition): array
    {
        // Refuses when the feature (or SQLite itself) is switched off, before
        // anything touches a customer database.
        $this->store->uploads($dataset);

        $source = $dataset->dataSource;
        if ($source === null) {
            throw new ApiException(
                ErrorCodes::MATERIALIZATION_FAILED,
                'The model\'s data source no longer exists.',
                500,
                ['reason' => 'datasource_missing'],
            );
        }

        $compiled = $this->compiler->compile(
            is_array($dataset->definition) ? $dataset->definition : [],
            $source->engine,
        );

        $this->assertNoRequiredParams($compiled);

        $maxRows = max(1, (int) config('mad-dash.materialize.rollup_max_rows', 200000));
        $timezone = $this->timezone($dataset);

        $plan = $this->schema->buildPlan($compiled, $definition, $maxRows);

        // The build definition is the model's own, plus the synthetic sum/count
        // metrics an average decomposes into. It goes through the SAME
        // validator and compiler as any other definition.
        $build = $this->compiler->compile($plan['definition'], $source->engine);

        $compiledQuery = $this->sqlBuilder->build(
            $build,
            $plan['query'],
            $source->engine,
            $source->server_version,
            $maxRows,
            // Base params resolve from their DEFAULTS: that is the one
            // relation a stored table can represent, and exactly the relation
            // the router will require a request to be asking for.
            $this->sqlBuilder->resolveBaseParams($build, []),
            $timezone,
        );

        $this->assertReaggregable($build, $definition, $compiledQuery->fanoutSafe, $compiledQuery->deduplicatedAliases);

        return [
            'source' => $source,
            'plan' => $plan,
            'compiled' => $compiledQuery,
            'timezone' => $timezone,
            'maxRows' => $maxRows,
        ];
    }

    private function execute(DatasetRollup $rollup): DatasetRollup
    {
        $dataset = $this->datasetOf($rollup);
        if ($dataset === null) {
            throw new ApiException(
                ErrorCodes::MATERIALIZATION_FAILED,
                'The rollup\'s model no longer exists.',
                500,
                ['reason' => 'dataset_missing'],
            );
        }

        [
            'source' => $source,
            'plan' => $plan,
            'compiled' => $compiledQuery,
            'timezone' => $timezone,
            'maxRows' => $maxRows,
        ] = $this->compilePlan($dataset, $rollup->rollupDefinition());

        $maxBytes = max(1, (int) config('mad-dash.materialize.max_kb', 51200)) * 1024;

        try {
            $result = $this->runner->run($source, $compiledQuery->sql, $compiledQuery->bindings, [
                'source' => 'rollup',
                'dataset_id' => $dataset->id,
            ]);
        } catch (Throwable $exception) {
            // The audit row is already written by the runner; translate for
            // the wire exactly like the render path does, so a broken source
            // reports `query.failed` with a hint instead of a raw PDO message.
            throw $this->errors->translate($exception, false);
        }

        $rows = is_array($result['rows'] ?? null) ? $result['rows'] : [];

        // The compiled query asked for maxRows+1 — the sentinel row means the
        // rollup does not fit, and a truncated pre-aggregation would answer
        // with wrong totals rather than obviously-missing ones.
        if (count($rows) > $maxRows) {
            throw new ApiException(
                ErrorCodes::MATERIALIZATION_TOO_LARGE,
                'The pre-aggregation produced more than '.$maxRows.' rows.',
                422,
                ['rows' => count($rows), 'limit' => $maxRows, 'axis' => 'rows'],
            );
        }

        $written = $this->store->replaceTable(
            $dataset,
            MaterializedStore::tableForRollup($rollup),
            $plan['columns'],
            $rows,
            $maxRows,
            $maxBytes,
        );

        // Provision (or refresh) the managed connection here rather than
        // lazily on the first routed render: the table and the connection that
        // reads it are one artifact, and this also drops the introspection
        // cache so the new table is visible immediately.
        $this->store->dataSource($dataset);

        $rollup->forceFill([
            'status' => DatasetRollup::STATUS_OK,
            'last_run_at' => CarbonImmutable::now(),
            'last_row_count' => $written['rowCount'],
            'error' => null,
            // A fresh token per run: it rides in the render cache key, so a
            // rebuild mints a fresh key space instead of reusing entries built
            // over the previous contents.
            'token' => strtolower((string) Str::ulid()),
            'columns' => $plan['columns'],
            'timezone' => $timezone,
            'definition_hash' => $dataset->definition_hash,
        ])->save();

        $this->cache->forgetDataset($dataset->id);

        return $rollup;
    }

    /**
     * Can the stored groups be summed into coarser ones without counting a
     * source row twice?
     *
     * Only a fan-out (to-many join) can break this, and only in one shape:
     * a dimension taken from the MULTIPLYING side of a join whose other side
     * an aggregate had to be deduplicated against. Everything else — no
     * fan-out at all, or dimensions that sit at or above the deduplicated
     * grain — re-aggregates exactly.
     *
     * A model the compiler could not deduplicate at all (`fanoutSafe: false`,
     * a legacy definition with no `tables[].key`) is refused outright: its
     * numbers are already an over-count at ONE grain, and freezing them into a
     * stored table would spread that quietly across every dashboard.
     *
     * @param  list<string>  $deduplicated
     */
    private function assertReaggregable(
        CompiledDataset $dataset,
        RollupDefinition $rollup,
        bool $fanoutSafe,
        array $deduplicated,
    ): void {
        if (! $fanoutSafe) {
            $this->refuseFanout(
                'This model has a to-many join the compiler cannot deduplicate (no key declared), '
                    .'so its aggregates cannot be stored and re-aggregated safely.',
                'fanout_unsafe',
            );
        }

        if ($deduplicated === []) {
            return;
        }

        $connection = HeadlessConnectionFactory::for('sqlite', null);
        $dialect = HeadlessConnectionFactory::dialect('sqlite');

        // Aliases that MULTIPLY another alias — the to-many sides. A stored
        // dimension on one of them makes a deduplicated row belong to several
        // groups at once.
        $multipliers = [];
        $plan = $this->joins->plan($dataset, array_keys($dataset->tables));
        foreach ($plan['multipliedBy'] ?? [] as $children) {
            foreach ($children as $child) {
                $multipliers[$child] = true;
            }
        }

        foreach ($rollup->groupFields() as $name) {
            foreach ($dataset->resolveField($name, $connection, $dialect)['aliases'] as $alias) {
                if (isset($multipliers[$alias])) {
                    $this->refuseFanout(
                        "Dimension '$name' comes from a to-many side of this model, so its stored groups "
                            .'repeat rows that other aggregates deduplicate — summing them would double count.',
                        'fanout_dimension',
                        ['dimension' => $name],
                    );
                }
            }
        }
    }

    private function refuseFanout(string $message, string $reason, array $details = []): never
    {
        throw new ApiException(
            ErrorCodes::ROLLUP_INVALID,
            $message,
            422,
            ['field' => 'dimensions', 'reason' => $reason] + $details,
        );
    }

    private function assertNoRequiredParams(CompiledDataset $dataset): void
    {
        $required = [];
        foreach ($dataset->baseParams as $param) {
            if (($param['required'] ?? false) === true) {
                $required[] = $param['name'];
            }
        }

        if ($required !== []) {
            throw new ApiException(
                ErrorCodes::MATERIALIZATION_PARAMS_REQUIRED,
                'A model with required parameters cannot be pre-aggregated: '.implode(', ', $required).'.',
                422,
                ['params' => $required],
            );
        }
    }

    /** The dataset, read WITHOUT the tenant scope (this also runs from cron). */
    private function datasetOf(DatasetRollup $rollup): ?Dataset
    {
        return Dataset::query()
            ->withoutGlobalScope('organization')
            ->withTrashed()
            ->whereKey($rollup->dataset_id)
            ->first();
    }

    /**
     * The organization's bucketing zone, read from the dataset's OWN row —
     * never from ambient state, because this runs from a scheduler tick as
     * often as from a request.
     */
    private function timezone(Dataset $dataset): ?string
    {
        $timezone = Organization::query()
            ->whereKey($dataset->organization_id)
            ->value('timezone');

        return is_string($timezone) && $timezone !== '' ? $timezone : null;
    }
}
