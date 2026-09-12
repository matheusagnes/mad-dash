<?php

namespace App\Services\Materialization;

use App\Exceptions\ApiException;
use App\Models\Dataset;
use App\Models\Organization;
use App\Services\Access\AccelerationAccess;
use App\Services\DatabaseManager\QueryRunner;
use App\Services\Query\QueryCache;
use App\Services\Semantic\DatasetCompiler;
use App\Services\Semantic\SqlBuilder;
use App\Services\Widgets\QueryErrorTranslator;
use App\Support\ErrorCodes;
use Carbon\CarbonImmutable;
use Throwable;

/**
 * Runs one dataset's materialization: source query in, managed table out.
 *
 * The pipeline is short on purpose —
 *
 *   guard rails → compile the projection → execute through the AUDITED runner
 *   → stream into the managed store inside ONE transaction → record the run
 *   → bust the result cache
 *
 * — and every step fails toward the safe state. A refusal or a driver error
 * leaves the previous table exactly where it was: the dataset keeps answering
 * from it if it is still fresh, and from the source once it is not, while the
 * UI shows the failure. There is no intermediate state in which a caller reads
 * half a table.
 *
 * REQUIRED PARAMETERS ARE REFUSED, not worked around. A dataset whose base
 * SELECT needs `:customer_id` describes a different relation per request; one
 * stored table could only ever hold one of those answers, and materializing it
 * would mean quietly serving one customer's rows to everybody. Optional
 * parameters ARE allowed — the table is built with their defaults and
 * {@see MaterializationRouter} sends any request that overrides one to the
 * source.
 *
 * The row and byte caps are enforced WHILE STREAMING (see MaterializedStore),
 * not after: a runaway dataset must be stopped before it fills the disk, not
 * discovered afterwards.
 */
class DatasetMaterializer
{
    public function __construct(
        private readonly MaterializedStore $store = new MaterializedStore,
        private readonly DatasetCompiler $compiler = new DatasetCompiler,
        private readonly ProjectionCompiler $projection = new ProjectionCompiler,
        private readonly SqlBuilder $sqlBuilder = new SqlBuilder,
        private readonly QueryRunner $runner = new QueryRunner,
        private readonly QueryCache $cache = new QueryCache,
        private readonly QueryErrorTranslator $errors = new QueryErrorTranslator,
    ) {}

    /**
     * Materialize `$dataset` now. Returns the new state; on failure the state
     * is persisted as `error` and the exception is re-thrown for the caller to
     * report (the sweep logs it, the API renders it).
     */
    public function run(Dataset $dataset): DatasetMaterialization
    {
        app(AccelerationAccess::class)->assertAllowed($dataset);
        $state = DatasetMaterialization::of($dataset);

        try {
            return $this->execute($dataset, $state);
        } catch (Throwable $exception) {
            // `error` is a STORED column that {@see DatasetMaterialization::toApiArray()}
            // hands to every reader of the dataset, so it is filled with the
            // same translated sentence the wire would carry — never a raw
            // message. The source query is already translated inside
            // execute(); what this catches on top of it is the write side,
            // and a failed bulk INSERT into the materialized table is a
            // QueryException whose message interpolates the customer ROWS it
            // was carrying. Translating here (a no-op for an ApiException)
            // means nothing raw can ever be written to the column.
            $this->persist($dataset, $state->withFailure($this->errors->translate($exception, false)->getMessage()));

            throw $exception;
        }
    }

    /** Switch materialization off: drop the table and forget every run fact. */
    public function purge(Dataset $dataset): void
    {
        $this->store->drop($dataset);

        $state = DatasetMaterialization::of($dataset);
        if ($state->hasTable() || $state->lastRunAt !== null) {
            // Renders cached over the table must not outlive it.
            $this->cache->forgetDataset($dataset->id);
        }
    }

    /**
     * Drop the table AND write the run bookkeeping back to `idle`, in one call.
     *
     * {@see purge()} deliberately does not persist anything — its two API
     * callers compose their own document around it. The paths that merely
     * DESTROY a table (a delete, a store that went away) have no such document
     * to write, and leaving `status = ok` behind them is what turns a restore
     * into a render against a table that is no longer there. The mode and the
     * schedule survive: the dataset is still configured for persistence, it
     * just has nothing persisted right now, and the next scheduled run
     * rebuilds it.
     */
    public function forget(Dataset $dataset): void
    {
        $this->purge($dataset);

        // A force-deleted model is already gone from the database and
        // `exists` is false — saving here would INSERT the row back.
        if (! $dataset->exists) {
            return;
        }

        $state = DatasetMaterialization::of($dataset);

        if ($state->lastRunAt === null && $state->token === null
            && $state->status === DatasetMaterialization::STATUS_IDLE) {
            return;
        }

        $dataset->materialization = $state->withoutRun()->toStorageArray();
        $dataset->saveQuietly();
    }

    /**
     * Invalidate every materialization recorded against ONE organization's
     * managed store, because the store itself no longer exists.
     *
     * The tables lived inside `uploads/org_{ulid}.sqlite`; when that file is
     * destroyed (the trash sweep force-deleting the connection that owned it)
     * every dataset whose document still claims a fresh table is claiming one
     * from a file that is gone. {@see MaterializationRouter} already fails
     * closed on a missing file, so nothing renders wrong — but the freshness
     * badge would keep saying "data from 04:00" about data that no longer
     * exists, and the studio would offer a materialized read that silently is
     * not one. So the facts are dropped here, at the moment they stop being
     * true, rather than left for a reader to disbelieve.
     *
     * Unscoped by tenant on purpose: this runs from the retention sweep, which
     * carries no tenant context, and the organization id is the authority.
     *
     * @return int datasets whose run facts were dropped
     */
    public function forgetOrganization(int $organizationId): int
    {
        // The pre-aggregations lived in the same file and are just as gone.
        app(RollupBuilder::class)->forgetOrganization($organizationId);

        $forgotten = 0;

        Dataset::query()
            ->withoutGlobalScope('organization')
            ->withTrashed()
            ->where('organization_id', $organizationId)
            ->whereNotNull('materialization')
            ->chunkById(200, function ($datasets) use (&$forgotten): void {
                foreach ($datasets as $dataset) {
                    $state = DatasetMaterialization::of($dataset);

                    if ($state->lastRunAt === null && $state->token === null
                        && $state->status === DatasetMaterialization::STATUS_IDLE) {
                        continue;
                    }

                    $dataset->materialization = $state->withoutRun()->toStorageArray();
                    $dataset->saveQuietly();
                    $this->cache->forgetDataset($dataset->id);
                    $forgotten++;
                }
            });

        return $forgotten;
    }

    private function execute(Dataset $dataset, DatasetMaterialization $state): DatasetMaterialization
    {
        // Refuses when the feature (or SQLite itself) is switched off, before
        // anything touches a customer database.
        $this->store->uploads($dataset);

        $source = $dataset->dataSource;
        if ($source === null) {
            throw new ApiException(
                ErrorCodes::MATERIALIZATION_FAILED,
                'The dataset\'s data source no longer exists.',
                500,
                ['reason' => 'datasource_missing'],
            );
        }

        $compiled = $this->compiler->compile(
            is_array($dataset->definition) ? $dataset->definition : [],
            $source->engine,
        );

        $this->assertNoRequiredParams($compiled->baseParams);

        if ($compiled->fieldNames() === []) {
            throw new ApiException(
                ErrorCodes::MATERIALIZATION_FAILED,
                'The dataset declares no fields to materialize.',
                500,
                ['reason' => 'no_fields'],
            );
        }

        $maxRows = max(1, (int) config('mad-dash.materialize.max_rows', 200000));
        $maxBytes = max(1, (int) config('mad-dash.materialize.max_kb', 51200)) * 1024;
        $timezone = $this->timezone($dataset);

        // Base params resolve from their DEFAULTS: that is the one relation a
        // stored table can represent, and it is exactly the relation the
        // router will require a request to be asking for.
        $projection = $this->projection->compile(
            $compiled,
            $source->engine,
            $source->server_version,
            $maxRows,
            $this->sqlBuilder->resolveBaseParams($compiled, []),
            $timezone,
        );

        try {
            $result = $this->runner->run($source, $projection['sql'], $projection['bindings'], [
                'source' => 'materialize',
                'dataset_id' => $dataset->id,
            ]);
        } catch (Throwable $exception) {
            // The audit row is already written by the runner; translate for
            // the wire exactly like the render path does, so a broken source
            // reports `query.failed` with a hint instead of a raw PDO message.
            // Driver text is withheld: this also runs from the scheduler,
            // where there is no user whose role could authorize seeing it.
            throw $this->errors->translate($exception, false);
        }

        $rows = is_array($result['rows'] ?? null) ? $result['rows'] : [];

        // The projection asked for maxRows+1 — the sentinel row means the
        // dataset does not fit, and a truncated table would answer with wrong
        // totals rather than obviously-missing ones.
        if (count($rows) > $maxRows) {
            throw new ApiException(
                ErrorCodes::MATERIALIZATION_TOO_LARGE,
                'The dataset produced more than '.$maxRows.' rows.',
                422,
                ['rows' => count($rows), 'limit' => $maxRows, 'axis' => 'rows'],
            );
        }

        $written = $this->store->replace($dataset, $projection['columns'], $rows, $maxRows, $maxBytes);

        // Provision (or refresh) the managed connection right here rather than
        // lazily on the first routed render: the table and the connection that
        // reads it are one artifact, and this also drops the introspection
        // cache so the new table is visible immediately.
        $this->store->dataSource($dataset);

        $next = $state->withRun(
            CarbonImmutable::now(),
            $written['rowCount'],
            $projection['columns'],
            $timezone,
        );

        $this->persist($dataset, $next);

        // The new run token already mints a fresh key space, so this is a
        // courtesy eviction of the now-unreachable entries rather than a
        // correctness fix — without it they would linger until their TTL.
        $this->cache->forgetDataset($dataset->id);

        return $next;
    }

    /**
     * @param  list<array{name: string, type: string, default: mixed, required: bool}>  $params
     */
    private function assertNoRequiredParams(array $params): void
    {
        $required = [];
        foreach ($params as $param) {
            if (($param['required'] ?? false) === true) {
                $required[] = $param['name'];
            }
        }

        if ($required !== []) {
            throw new ApiException(
                ErrorCodes::MATERIALIZATION_PARAMS_REQUIRED,
                'A dataset with required parameters cannot be materialized: '.implode(', ', $required).'.',
                422,
                ['params' => $required],
            );
        }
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

    /** Writes the document without firing model events (no version bump). */
    private function persist(Dataset $dataset, DatasetMaterialization $state): void
    {
        $dataset->materialization = $state->toStorageArray();
        $dataset->saveQuietly();
    }
}
