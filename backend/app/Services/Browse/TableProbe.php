<?php

namespace App\Services\Browse;

use App\Exceptions\ApiException;
use App\Models\BrowseTable;
use App\Models\DataSource;
use App\Models\User;
use App\Services\Access\ResolvedRowAccess;
use App\Services\Access\RowAccessResolver;
use App\Services\Access\RowQueryPermit;
use App\Services\DatabaseManager\QueryRunner;
use App\Services\Metadata\MetadataMap;
use App\Services\Query\ResultLimiter;
use App\Services\Query\ResultNormalizer;
use App\Services\Query\SqlGuard;
use App\Services\Semantic\CompiledQuery;
use App\Services\Semantic\HeadlessConnectionFactory;
use App\Services\Semantic\ScopedTableCompiler;
use App\Services\Widgets\QueryErrorTranslator;
use App\Support\ErrorCodes;
use App\Support\TenantContext;
use Illuminate\Support\Facades\Cache;
use Throwable;

/**
 * The two client-database reads behind the table preview: the first rows, and
 * the per-column mini profile.
 *
 * Both go through the ordinary read path — SqlGuard → ResultLimiter →
 * QueryRunner (which owns the transport, the read-only session and the
 * `query_runs` audit row) → ResultNormalizer. Nothing here opens a connection
 * and nothing here builds an unbounded query.
 *
 * COST MODEL. This is the first screen a new user opens, over a database
 * mad-dash knows nothing about, so every probe is bounded up front:
 *
 *  - the preview is `SELECT * FROM t` wrapped by ResultLimiter at
 *    `browse.preview_rows` (never above `limits.preview_rows`);
 *  - the profile aggregates over a SAMPLE — `SELECT aggs FROM (SELECT * FROM t
 *    LIMIT n)` — so it reads at most `browse.profile.sample_rows` rows however
 *    large the table is. Its numbers are therefore indicative, and the payload
 *    says so (`sampled`, `sampleRows`);
 *  - a table wider than `browse.profile.skip_over_columns` is never profiled;
 *    at most `browse.profile.max_columns` columns are profiled otherwise,
 *    chosen by usefulness (dates, then numbers, then short text);
 *  - the result is cached per (connection, table, schema sync stamp). A probe
 *    that fails caches its failure for `failure_ttl`, so a broken table costs
 *    one query per ten minutes rather than one per page view;
 *  - a probe that overruns `budget_ms` keeps its result but caches it four
 *    times longer: an expensive table is re-probed rarely instead of never.
 *    The hard stop on a runaway statement stays where it always was —
 *    `timeouts.statement_ms`, applied by the transport.
 *
 * The profile is fetched by the client AFTER the preview, on its own endpoint,
 * so a slow profile never delays the rows a user came to see.
 */
class TableProbe
{
    /** FROM alias of the sampling subquery. */
    private const SAMPLE_ALIAS = '__md_sample';

    /** Cache key prefix — one namespace, easy to reason about when flushing. */
    private const CACHE_PREFIX = 'md:browse:profile:';

    public const STATUS_OK = 'ok';

    public const STATUS_UNAVAILABLE = 'unavailable';

    public const STATUS_SKIPPED_WIDE = 'skipped_wide';

    public function __construct(
        private readonly QueryRunner $runner,
        private readonly SqlGuard $guard,
        private readonly ResultLimiter $limiter,
        private readonly ResultNormalizer $normalizer,
        private readonly QueryErrorTranslator $errors,
    ) {}

    /**
     * First rows of one table.
     *
     * @return array{columns: list<array{name: string, type: string}>, rows: list<list<mixed>>, meta: array<string, mixed>}
     */
    public function preview(DataSource $dataSource, BrowseTable $table, ?User $user = null): array
    {
        $rowAccess = app(RowAccessResolver::class)->resolve($dataSource, ['user' => $user]);
        $this->assertProbable($table);

        $limit = $this->previewLimit();
        $sql = 'select * from '.$this->quote($dataSource, (string) $table->table_name);

        $this->guard->validate($sql, $dataSource->engine);

        $compiled = $rowAccess === null ? null : (new ScopedTableCompiler($dataSource->engine, $dataSource->server_version))
            ->preview($rowAccess->scope, (string) $table->table_name, $limit);
        $result = $this->run($dataSource, $this->limiter->wrap($sql, $limit), $user, compiled: $compiled, rowAccess: $rowAccess);

        $normalized = $this->normalizer->normalize(
            $result['rows'] ?? [],
            array_map(
                fn (array $c) => ['name' => $c['name'], 'native_type' => $c['type']],
                $result['columns'] ?? [],
            ),
        );

        ['rows' => $rows, 'truncated' => $truncated] = $this->limiter->truncate($normalized['rows'], $limit);
        ['rows' => $rows, 'truncatedCells' => $truncatedCells] = $this->limiter->capCells(
            $rows,
            (int) config('mad-dash.limits.cell_bytes', 4096),
        );

        return [
            'columns' => $normalized['columns'],
            'rows' => $rows,
            'meta' => [
                'rowCount' => count($rows),
                'limit' => $limit,
                'truncated' => $truncated,
                'truncatedCells' => $truncatedCells,
                'execMs' => $result['execMs'] ?? null,
            ],
        ];
    }

    /**
     * Per-column mini profile, cached. Never throws for a database-side
     * failure: an unprofilable table reports `status = unavailable` and the UI
     * shows "perfil indisponível" beside a perfectly usable preview.
     *
     * @return array{status: string, columns: list<array<string, mixed>>, meta: array<string, mixed>}
     */
    public function profile(
        DataSource $dataSource,
        BrowseTable $table,
        ?User $user = null,
        bool $refresh = false,
        ?MetadataMap $map = null,
    ): array {
        $rowAccess = app(RowAccessResolver::class)->resolve($dataSource, ['user' => $user]);
        $this->assertProbable($table);

        // Authorization errors precede cache lookup and the fail-soft probe.
        $rowAccess?->scope->queryNamed((string) $table->table_name,
            HeadlessConnectionFactory::for($dataSource->engine, $dataSource->server_version));

        $key = $this->cacheKey($dataSource, $table, $map)
            .($rowAccess === null ? '' : ':'.$rowAccess->fingerprint);

        if (! $refresh) {
            $cached = Cache::get($key);
            if (is_array($cached)) {
                $cached['meta']['cache'] = 'hit';

                return $cached;
            }
        }

        $skipOver = (int) config('mad-dash.browse.profile.skip_over_columns', 60);
        if ($table->columns_count > $skipOver) {
            return $this->skipped(self::STATUS_SKIPPED_WIDE, [
                'columnsCount' => (int) $table->columns_count,
                'skipOverColumns' => $skipOver,
            ]);
        }

        $targets = $this->profileTargets($table, $map);

        if ($targets === []) {
            return $this->skipped(self::STATUS_UNAVAILABLE, ['reason' => 'no_profilable_columns']);
        }

        $budgetMs = (int) config('mad-dash.browse.profile.budget_ms', 4000);
        $ttl = (int) config('mad-dash.browse.profile.ttl', 900);
        $startedAt = microtime(true);

        try {
            $sql = $this->profileSql($dataSource, $table, $targets);
            $this->guard->validate($sql, $dataSource->engine);
            $compiled = $rowAccess === null ? null : (new ScopedTableCompiler($dataSource->engine, $dataSource->server_version))
                ->profile($rowAccess->scope, (string) $table->table_name, $targets, $this->sampleRows());
            $result = $this->run($dataSource, $this->limiter->wrap($sql, 1), $user, 'preview', $compiled, $rowAccess);
        } catch (Throwable) {
            // The audit row is already written by QueryRunner; the browser only
            // needs to know the profile is not coming.
            $failure = $this->skipped(self::STATUS_UNAVAILABLE, ['reason' => 'probe_failed']);
            Cache::put($key, $failure, (int) config('mad-dash.browse.profile.failure_ttl', 600));

            return $failure;
        }

        $elapsedMs = (int) round((microtime(true) - $startedAt) * 1000);
        $overBudget = $elapsedMs > $budgetMs;

        $payload = [
            'status' => self::STATUS_OK,
            'columns' => $this->readProfile($result, $targets),
            'meta' => [
                'sampled' => true,
                'sampleRows' => $this->sampleRows(),
                'profiledColumns' => count($targets),
                'columnsCount' => (int) $table->columns_count,
                'execMs' => $result['execMs'] ?? null,
                'elapsedMs' => $elapsedMs,
                'budgetExceeded' => $overBudget,
                'cache' => 'miss',
            ],
        ];

        // An expensive table is re-profiled four times less often. Keeping the
        // computed answer beats discarding it — the user already paid for it.
        Cache::put($key, $payload, $overBudget ? $ttl * 4 : $ttl);

        return $payload;
    }

    /**
     * Defense in depth. Grammar quoting already neutralizes an exotic table
     * name, but a name this feature cannot model is a name it refuses to probe
     * either — one rule, one answer, no surprising half-support.
     */
    public function assertProbable(BrowseTable $table): void
    {
        if (! ColumnTypes::isSafeTableName((string) $table->table_name)) {
            throw new ApiException(
                ErrorCodes::VALIDATION_FAILED,
                'This table name cannot be queried by the data browser.',
                422,
                ['reason' => 'table_not_supported', 'table' => $table->table_name],
            );
        }
    }

    /** Row cap of the preview, bounded by the global preview limit. */
    public function previewLimit(): int
    {
        return max(1, min(
            (int) config('mad-dash.browse.preview_rows', 50),
            (int) config('mad-dash.limits.preview_rows', 100),
        ));
    }

    /**
     * Columns worth profiling, best first: dates (they decide the time-series
     * grain), then numbers (KPI candidates), then short text (breakdown
     * candidates). Free-text and non-identifier columns are excluded — the
     * first cannot become a dimension, the second cannot be addressed.
     *
     * A column an admin marked HIDDEN is skipped too: profiling it would burn
     * one of the sixteen aggregate slots on something nobody will be shown.
     * That is a cost decision, not a correctness one — the probe is advisory
     * either way.
     *
     * @return list<array{name: string, type: string, native: string}>
     */
    public function profileTargets(BrowseTable $table, ?MetadataMap $map = null): array
    {
        $rank = ['date' => 0, 'datetime' => 0, 'number' => 1, 'boolean' => 2, 'string' => 3];
        $tableName = (string) $table->table_name;
        $candidates = [];

        foreach (array_values($table->columns()) as $index => $column) {
            $name = (string) $column['name'];
            $native = (string) ($column['type'] ?? '');

            if (! ColumnTypes::isSafeIdentifier($name)) {
                continue;
            }

            if ($map !== null && $map->isColumnHidden($tableName, $name)) {
                continue;
            }

            $type = ColumnTypes::fieldType($native, $name);

            if ($type === 'string' && ColumnTypes::isFreeText($name, $native)) {
                continue;
            }

            $candidates[] = [
                'order' => [$rank[$type] ?? 4, $index],
                'column' => ['name' => $name, 'type' => $type, 'native' => $native],
            ];
        }

        usort($candidates, fn (array $a, array $b) => $a['order'] <=> $b['order']);

        $max = max(1, (int) config('mad-dash.browse.profile.max_columns', 16));

        return array_map(
            fn (array $entry) => $entry['column'],
            array_slice($candidates, 0, $max),
        );
    }

    /**
     * The single aggregate probe. Every identifier is checked against the
     * semantic layer's identifier rule and then quoted by the engine's own
     * grammar, so nothing user-controlled reaches the SQL as text.
     *
     * @param  list<array{name: string, type: string, native: string}>  $targets
     */
    private function profileSql(DataSource $dataSource, BrowseTable $table, array $targets): string
    {
        $select = ['count(*) as '.$this->quote($dataSource, 'md_rows')];

        foreach ($targets as $i => $target) {
            $column = $this->quote($dataSource, $target['name']);
            $select[] = 'count('.$column.') as '.$this->quote($dataSource, 'md_nn_'.$i);
            $select[] = 'count(distinct '.$column.') as '.$this->quote($dataSource, 'md_dc_'.$i);

            if (in_array($target['type'], ['number', 'date', 'datetime'], true)) {
                $select[] = 'min('.$column.') as '.$this->quote($dataSource, 'md_mn_'.$i);
                $select[] = 'max('.$column.') as '.$this->quote($dataSource, 'md_mx_'.$i);
            }
        }

        return 'select '.implode(', ', $select)
            .' from ('.$this->sampleSql($dataSource, $table).') as '.$this->quote($dataSource, self::SAMPLE_ALIAS);
    }

    /**
     * The sampling subquery. `LIMIT` is not portable to SQL Server, which is
     * the one engine here that spells the same idea `TOP (n)`.
     */
    private function sampleSql(DataSource $dataSource, BrowseTable $table): string
    {
        $from = $this->quote($dataSource, (string) $table->table_name);
        $rows = $this->sampleRows();

        return $dataSource->engine === 'sqlsrv'
            ? 'select top ('.$rows.') * from '.$from
            : 'select * from '.$from.' limit '.$rows;
    }

    private function sampleRows(): int
    {
        return max(1, (int) config('mad-dash.browse.profile.sample_rows', 5000));
    }

    /**
     * Map the single probe row back onto the profiled columns.
     *
     * @param  array<string, mixed>  $result
     * @param  list<array{name: string, type: string, native: string}>  $targets
     * @return list<array<string, mixed>>
     */
    private function readProfile(array $result, array $targets): array
    {
        $names = array_map(fn (array $c) => (string) $c['name'], $result['columns'] ?? []);
        $row = $result['rows'][0] ?? [];
        $row = array_values(is_array($row) ? $row : []);

        $value = function (string $key) use ($names, $row): mixed {
            // Engines echo the alias in their own case (pgsql lowercases,
            // others keep it); compare case-insensitively.
            foreach ($names as $i => $name) {
                if (strcasecmp($name, $key) === 0) {
                    return $row[$i] ?? null;
                }
            }

            return null;
        };

        $sampled = $value('md_rows');
        $sampled = is_numeric($sampled) ? (int) $sampled : 0;

        $columns = [];

        foreach ($targets as $i => $target) {
            $nonNull = $value('md_nn_'.$i);
            $nonNull = is_numeric($nonNull) ? (int) $nonNull : null;
            $distinct = $value('md_dc_'.$i);

            $columns[] = [
                'name' => $target['name'],
                'type' => $target['type'],
                'nativeType' => $target['native'],
                'sampledRows' => $sampled,
                'nonNull' => $nonNull,
                'nullPercent' => $sampled > 0 && $nonNull !== null
                    ? round((($sampled - $nonNull) / $sampled) * 100, 1)
                    : null,
                'distinctCount' => is_numeric($distinct) ? (int) $distinct : null,
                'min' => $this->scalar($value('md_mn_'.$i)),
                'max' => $this->scalar($value('md_mx_'.$i)),
            ];
        }

        return $columns;
    }

    /** Only scalars cross the wire — ResultNormalizer boxes binary as arrays. */
    private function scalar(mixed $value): string|int|float|bool|null
    {
        return is_scalar($value) ? $value : null;
    }

    /**
     * @return array{status: string, columns: list<array<string, mixed>>, meta: array<string, mixed>}
     */
    private function skipped(string $status, array $meta = []): array
    {
        return ['status' => $status, 'columns' => [], 'meta' => $meta + ['sampled' => false]];
    }

    /**
     * @return array<string, mixed>
     */
    private function run(DataSource $dataSource, string $sql, ?User $user, string $source = 'preview', ?CompiledQuery $compiled = null, ?ResolvedRowAccess $rowAccess = null): array
    {
        try {
            return $this->runner->run($dataSource, $compiled?->sql ?? $sql, $compiled?->bindings ?? [], [
                'source' => $source,
                'user_id' => $user?->id,
                'user' => $user,
                'row_permit' => $rowAccess === null ? null : RowQueryPermit::issue($rowAccess, $compiled),
            ]);
        } catch (Throwable $e) {
            throw $this->errors->translate($e, $this->mayExposeDriverErrors($user));
        }
    }

    /**
     * Identifier quoting always comes from the engine's own grammar (never a
     * hand-rolled backtick), through the compile-only headless connection.
     */
    private function quote(DataSource $dataSource, string $identifier): string
    {
        return HeadlessConnectionFactory::for($dataSource->engine, $dataSource->server_version)
            ->getQueryGrammar()
            ->wrap($identifier);
    }

    /**
     * Keyed on (connection, table, schema sync stamp, METADATA fingerprint):
     * hiding a column changes which columns are profiled, so a cached profile
     * from before the change must not be served afterwards.
     */
    private function cacheKey(DataSource $dataSource, BrowseTable $table, ?MetadataMap $map = null): string
    {
        return self::CACHE_PREFIX.$dataSource->id.':'.sha1(
            $table->table_name
            .'|'.($table->synced_at?->getTimestamp() ?? 0)
            .'|'.($map?->fingerprint() ?? 'none')
        );
    }

    /** Raw driver messages are owner/admin-only (same gate as every read). */
    private function mayExposeDriverErrors(?User $user): bool
    {
        if (! config('mad-dash.security.expose_driver_errors', true)) {
            return false;
        }

        $organization = app(TenantContext::class)->organization();
        $role = $organization !== null ? $user?->roleIn($organization) : null;

        return in_array($role, ['owner', 'admin'], true);
    }
}
