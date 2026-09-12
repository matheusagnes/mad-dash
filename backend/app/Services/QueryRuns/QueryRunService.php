<?php

namespace App\Services\QueryRuns;

use App\Models\DataSource;
use App\Models\QueryRun;
use App\Models\User;
use App\Models\Widget;
use App\Services\Access\AccessPolicy;
use App\Services\Access\RowConnectionPolicy;
use App\Services\Widgets\QueryErrorTranslator;
use Carbon\CarbonImmutable;
use Illuminate\Contracts\Pagination\LengthAwarePaginator;
use Illuminate\Database\Eloquent\Builder;
use Illuminate\Database\Eloquent\ModelNotFoundException;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\DB;
use RuntimeException;

/**
 * Read side of `query_runs` — the audit row QueryRunner already wrote for
 * every execution against a client database, finally surfaced.
 *
 * THE SQL RULE. mad-dash never returns SQL to a client; the render, embed and
 * public channels are pinned to that by recursive response assertions. This
 * service is the ONE deliberate exception, and it is narrow on three axes at
 * once:
 *
 *  1. by ENDPOINT — the statement is served only by the run DETAIL. A list
 *     query never even selects the `sql` column (see {@see LIST_COLUMNS}), so
 *     there is no code path where a page of history could carry it;
 *  2. by AUDIENCE — a member sees only the runs THEY ran, so the statement
 *     they get back is one they typed; an admin or owner sees every run of the
 *     organization, which is the role that already administers the connectors
 *     and the grants. Nobody else can address the row at all: a run belonging
 *     to someone else is a 404, exactly like a cross-tenant one;
 *  3. by CHANNEL — this lives under `/api/v1` behind sanctum + `org`. The
 *     embed and public routers are separate route files with their own auth,
 *     and neither mounts anything from here.
 *
 * The stored driver ERROR is treated as statement-adjacent and gated
 * identically: a ClickHouse or Postgres error commonly echoes the offending
 * query back. Lists therefore carry only a stable, derived classification
 * ({@see QueryErrorTranslator} — `errorCode` + `errorHint`), never the text.
 *
 * Current row access overrides historical authorship: governed non-admin
 * readers see activity metadata only unless a live, explicitly unrestricted
 * source review matches the execution's stored connection fingerprint. SQL,
 * driver errors, counts and related content are otherwise withheld, including
 * from SQL-text search predicates. Legacy runs have no provable fingerprint.
 *
 * BOUND VALUES ARE NOT STORED AT ALL — QueryRunner records `bindings_count`
 * and nothing else, so a parameter carrying personal data never reaches the
 * audit table. The detail reports the count for the same reason it reports
 * the row count: it explains the run without reproducing the data.
 */
class QueryRunService
{
    /** Orderings the list endpoint accepts. `slowest` IS the slow-query view. */
    public const SORTS = ['recent', 'oldest', 'slowest', 'fastest'];

    /** Longest window the performance panel may aggregate over. */
    public const MAX_STATS_DAYS = 90;

    private const SLOWEST_LIMIT = 10;

    /**
     * Columns a list row loads. `sql` is NOT among them — the statement is
     * never read on a list path, so no future refactor can accidentally
     * serialize it. The columns are enumerated rather than excluded so adding
     * one to the table is an opt-in decision, not an automatic exposure.
     *
     * `error` IS loaded, and never emitted: {@see toListArray()} feeds it to
     * QueryErrorTranslator and keeps only the derived code and hint. That is
     * the whole point — the reader learns the failure was a missing column
     * without being handed a driver message that may quote the query.
     */
    private const LIST_COLUMNS = [
        'id', 'organization_id', 'data_source_id', 'widget_id', 'dashboard_id', 'dataset_id',
        'source', 'source_fingerprint', 'user_id', 'bindings_count', 'status', 'row_count', 'exec_ms',
        'cache_hit', 'error', 'created_at',
    ];

    public function __construct(
        private readonly AccessPolicy $access,
        private readonly QueryErrorTranslator $errors,
    ) {}

    /**
     * One page of history.
     *
     * @param  array<string, mixed>  $filters
     * @return LengthAwarePaginator<int, array<string, mixed>>
     */
    public function list(?User $user, int $organizationId, array $filters = []): LengthAwarePaginator
    {
        $query = $this->visible($user, $organizationId)->select(self::LIST_COLUMNS);
        $readable = $this->readableHistorySources($user, $organizationId);

        $this->applyFilters($query, $user, $filters, $readable);

        // Ties on duration fall back to recency so paging stays stable.
        match ($filters['sort'] ?? 'recent') {
            'slowest' => $query->orderByDesc('exec_ms')->orderByDesc('id'),
            'fastest' => $query->orderBy('exec_ms')->orderByDesc('id'),
            'oldest' => $query->orderBy('id'),
            default => $query->orderByDesc('id'),
        };

        $paginator = $query->paginate(max(1, min(100, (int) ($filters['perPage'] ?? 25))));

        $context = $this->context(collect($paginator->items())->all());

        $paginator->setCollection(
            collect($paginator->items())->map(fn (QueryRun $run) => $this->toListArray($run, $context, $this->restricted($run, $readable)))
        );

        return $paginator;
    }

    /**
     * One run in full — the only response in the product that carries SQL.
     *
     * @return array<string, mixed>
     */
    public function detail(?User $user, int $organizationId, int $id): array
    {
        $run = $this->visible($user, $organizationId)->whereKey($id)->first();

        if ($run === null) {
            throw (new ModelNotFoundException)->setModel(QueryRun::class);
        }

        // Defense in depth: `visible()` already restricted a non-privileged
        // caller to their own rows, and this repeats the check on the row that
        // was actually loaded. The two must agree, and if they ever stop
        // agreeing the safe answer is to withhold the statement.
        $restricted = $this->restricted($run, $this->readableHistorySources($user, $organizationId));
        $mayReadStatement = ! $restricted && ($this->access->isPrivileged($user)
            || ($user !== null && $run->user_id !== null && (int) $run->user_id === (int) $user->id));

        $context = $this->context([$run]);

        return $this->toListArray($run, $context, $restricted) + [
            // See the class docblock: endpoint + audience + channel gated.
            'statement' => $mayReadStatement ? (string) $run->sql : null,
            // …plus the global switch, on the error only. The statement is
            // the caller's OWN query and its exposure is the axis argument
            // above; the stored error is the DRIVER's text, which is what
            // `security.expose_driver_errors` governs everywhere else in the
            // product. With the switch off this endpoint still answers with
            // the derived `errorCode` + `errorHint` from toListArray().
            'error' => $mayReadStatement && config('mad-dash.security.expose_driver_errors', true)
                ? $run->error
                : null,
            'dashboardId' => $restricted || $run->dashboard_id === null ? null : (int) $run->dashboard_id,
            'datasetId' => $restricted || $run->dataset_id === null ? null : (int) $run->dataset_id,
            // Anonymous channels carry a token id instead of a user. Only an
            // admin ever reaches a row with one, since it has no owner.
            'embedded' => $run->embed_jti !== null,
        ];
    }

    /**
     * The admin performance panel: slowest runs, failure rate over time and
     * per-connector averages, all aggregated IN SQL over one window.
     *
     * @return array<string, mixed>
     */
    public function stats(int $organizationId, int $days): array
    {
        $days = max(1, min($this->maxStatsDays(), $days));
        $from = CarbonImmutable::now()->startOfDay()->subDays($days - 1);

        $base = fn (): Builder => QueryRun::query()
            ->where('organization_id', $organizationId)
            ->where('created_at', '>=', $from);

        $totals = $base()
            ->selectRaw('count(*) as runs')
            ->selectRaw("sum(case when status = 'error' then 1 else 0 end) as failed")
            ->selectRaw('avg(exec_ms) as avg_ms')
            ->selectRaw('max(exec_ms) as max_ms')
            ->first();

        $runs = (int) ($totals->runs ?? 0);
        $failed = (int) ($totals->failed ?? 0);

        $day = self::dayExpression();

        $daily = $base()
            ->selectRaw($day.' as day')
            ->selectRaw('count(*) as runs')
            ->selectRaw("sum(case when status = 'error' then 1 else 0 end) as failed")
            ->selectRaw('avg(exec_ms) as avg_ms')
            ->groupByRaw($day)
            ->get()
            ->keyBy('day');

        // Zero-filled in PHP: a calendar table is not portable across the four
        // engines mad-dash's own schema runs on (same reason as UsageSummary).
        $byDay = [];
        for ($offset = 0; $offset < $days; $offset++) {
            $date = $from->addDays($offset)->toDateString();
            $row = $daily->get($date);
            $byDay[] = [
                'date' => $date,
                'runs' => (int) ($row->runs ?? 0),
                'failed' => (int) ($row->failed ?? 0),
                'avgMs' => $row === null || $row->avg_ms === null ? null : (int) round((float) $row->avg_ms),
            ];
        }

        $perSource = $base()
            ->selectRaw('data_source_id')
            ->selectRaw('count(*) as runs')
            ->selectRaw("sum(case when status = 'error' then 1 else 0 end) as failed")
            ->selectRaw('avg(exec_ms) as avg_ms')
            ->selectRaw('max(exec_ms) as max_ms')
            ->groupBy('data_source_id')
            ->orderByDesc('runs')
            ->limit(self::SLOWEST_LIMIT)
            ->get();

        $sources = DataSource::query()
            ->withTrashed()
            ->whereIn('id', $perSource->pluck('data_source_id')->all())
            ->get(['id', 'ulid', 'name', 'engine', 'deleted_at'])
            ->keyBy('id');

        $slowest = $base()
            ->whereNotNull('exec_ms')
            ->select(self::LIST_COLUMNS)
            ->orderByDesc('exec_ms')
            ->limit(self::SLOWEST_LIMIT)
            ->get();

        $context = $this->context($slowest->all());

        return [
            'totals' => [
                'runs' => $runs,
                'failed' => $failed,
                // Rounded to four places so a 0.1% regression is still visible.
                'failureRate' => $runs === 0 ? 0.0 : round($failed / $runs, 4),
                'avgMs' => $totals->avg_ms === null ? null : (int) round((float) $totals->avg_ms),
                'maxMs' => $totals->max_ms === null ? null : (int) $totals->max_ms,
            ],
            'byDay' => $byDay,
            'byDataSource' => $perSource->map(function ($row) use ($sources): array {
                $source = $sources->get((int) $row->data_source_id);

                return [
                    'ulid' => $source?->ulid,
                    'name' => $source?->name,
                    'engine' => $source?->engine,
                    'deleted' => $source === null || $source->trashed(),
                    'runs' => (int) $row->runs,
                    'failed' => (int) $row->failed,
                    'avgMs' => $row->avg_ms === null ? null : (int) round((float) $row->avg_ms),
                    'maxMs' => $row->max_ms === null ? null : (int) $row->max_ms,
                ];
            })->values()->all(),
            'slowest' => $slowest->map(fn (QueryRun $run) => $this->toListArray($run, $context))->values()->all(),
            'days' => $days,
        ];
    }

    /** Configured ceiling for the stats window. */
    public function maxStatsDays(): int
    {
        return max(1, (int) config('mad-dash.query_runs.max_stats_days', self::MAX_STATS_DAYS));
    }

    // ------------------------------------------------------------- internals

    /**
     * Rows this caller is allowed to address at all.
     *
     * Admins and owners see the whole organization. Everyone else sees exactly
     * their own runs — which is also what makes the statement safe to return
     * on the detail endpoint. The extra data-source scope is belt and braces:
     * a member whose grant was revoked after running a query stops seeing that
     * history too.
     */
    private function visible(?User $user, int $organizationId): Builder
    {
        $query = QueryRun::query()->where('organization_id', $organizationId);

        if ($this->access->isPrivileged($user)) {
            return $query;
        }

        if ($user === null) {
            // No user, no privilege: nothing is addressable.
            return $query->whereRaw('1 = 0');
        }

        $hidden = $this->access->hiddenDataSourceIds($user);

        return $query
            ->where('user_id', $user->id)
            ->when($hidden !== [], fn (Builder $q) => $q->whereNotIn('data_source_id', $hidden));
    }

    /** @param  array<string, mixed>  $filters */
    private function applyFilters(Builder $query, ?User $user, array $filters, ?array $readable): void
    {
        if (isset($filters['dataSource'])) {
            // Trashed connectors stay filterable — their history outlives them
            // — but a hidden one is a 404, exactly like a cross-tenant ulid.
            $dataSource = $this->access
                ->scopeDataSources(DataSource::query()->withTrashed(), $user)
                ->where('ulid', $filters['dataSource'])
                ->firstOrFail();

            $query->where('data_source_id', $dataSource->id);
        }

        if (isset($filters['user'])) {
            $target = User::query()->where('ulid', $filters['user'])->firstOrFail();
            $query->where('user_id', $target->id);
        }

        foreach (['status' => 'status', 'source' => 'source'] as $key => $column) {
            if (isset($filters[$key])) {
                $query->where($column, $filters[$key]);
            }
        }

        if (isset($filters['minMs'])) {
            $query->where('exec_ms', '>=', (int) $filters['minMs']);
        }

        if (isset($filters['maxMs'])) {
            $query->where('exec_ms', '<=', (int) $filters['maxMs']);
        }

        if (isset($filters['from'])) {
            $query->where('created_at', '>=', CarbonImmutable::parse($filters['from'])->startOfDay());
        }

        if (isset($filters['to'])) {
            $query->where('created_at', '<=', CarbonImmutable::parse($filters['to'])->endOfDay());
        }

        if (isset($filters['search'])) {
            // A predicate can reveal a hidden statement through matching ids
            // and counts. SQL search therefore uses the same current source
            // review and execution fingerprint as detail disclosure.
            //
            // Connector names match too — "the run against Sales DB" is the
            // other half of how people look for a past query.
            $ids = DataSource::query()
                ->withTrashed()
                ->where('name', 'like', '%'.$filters['search'].'%')
                ->pluck('id')
                ->all();

            $term = '%'.$filters['search'].'%';

            $query->where(fn (Builder $inner) => $inner
                ->where(fn (Builder $statement) => $statement->where('sql', 'like', $term)
                    ->when($readable !== null, fn (Builder $q) => $q->whereIn('data_source_id', array_keys($readable))
                        ->whereExists(fn ($sources) => $sources->selectRaw('1')->from('data_sources')
                            ->whereColumn('data_sources.id', 'query_runs.data_source_id')
                            ->whereColumn('data_sources.row_security_connection_hash', 'query_runs.source_fingerprint'))))
                ->when($ids !== [], fn (Builder $q) => $q->orWhereIn('data_source_id', $ids)));
        }
    }

    /**
     * Batched lookups for one page: connectors, users and widgets by id. Three
     * queries per page, never one per row.
     *
     * @param  list<QueryRun>  $runs
     * @return array{sources: Collection, users: Collection, widgets: Collection}
     */
    private function context(array $runs): array
    {
        $ids = fn (string $column) => array_values(array_unique(array_filter(array_map(
            fn (QueryRun $run) => $run->{$column} === null ? null : (int) $run->{$column},
            $runs,
        ))));

        return [
            'sources' => DataSource::query()->withTrashed()
                ->whereIn('id', $ids('data_source_id'))
                ->get(['id', 'ulid', 'name', 'engine', 'deleted_at'])->keyBy('id'),
            'users' => User::query()
                ->whereIn('id', $ids('user_id'))
                ->get(['id', 'ulid', 'name'])->keyBy('id'),
            'widgets' => Widget::query()->withTrashed()
                ->whereIn('id', $ids('widget_id'))
                ->get(['id', 'ulid', 'name', 'deleted_at'])->keyBy('id'),
        ];
    }

    /**
     * The list payload. NO statement, NO driver message — only the derived
     * classification, which is a stable ErrorCodes value and doubles as the
     * frontend's i18n key.
     *
     * @param  array{sources: Collection, users: Collection, widgets: Collection}  $context
     * @return array<string, mixed>
     */
    private function toListArray(QueryRun $run, array $context, bool $restricted = false): array
    {
        $source = $run->data_source_id === null ? null : $context['sources']->get((int) $run->data_source_id);
        $author = $run->user_id === null ? null : $context['users']->get((int) $run->user_id);
        $widget = $run->widget_id === null ? null : $context['widgets']->get((int) $run->widget_id);

        $classified = ! $restricted && $run->status === 'error' && $run->error !== null
            ? $this->errors->translate(new RuntimeException((string) $run->error), false)
            : null;

        return [
            'id' => (int) $run->id,
            'source' => $run->source,
            'status' => $run->status,
            'detailsRestricted' => $restricted,
            'rowCount' => $restricted || $run->row_count === null ? null : (int) $run->row_count,
            'execMs' => $run->exec_ms === null ? null : (int) $run->exec_ms,
            'cacheHit' => (bool) $run->cache_hit,
            'bindingsCount' => $restricted ? null : (int) $run->bindings_count,
            'createdAt' => $run->created_at?->toIso8601String(),
            'errorCode' => $classified?->errorCode,
            'errorHint' => $classified?->details['hint'] ?? null,
            'dataSource' => $source === null ? null : [
                'ulid' => $source->ulid,
                'name' => $source->name,
                'engine' => $source->engine,
                'deleted' => $source->trashed(),
            ],
            'user' => $author === null ? null : ['ulid' => $author->ulid, 'name' => $author->name],
            'widget' => $restricted || $widget === null ? null : [
                'ulid' => $widget->ulid,
                'name' => $widget->name,
                'deleted' => $widget->trashed(),
            ],
        ];
    }

    /**
     * Old SQL/errors/counts cannot be re-scoped to today's row assignments.
     * Only explicitly reviewed, live unrestricted sources can expose those
     * details to a non-admin in a governed organization. Missing/purged sources
     * must not reopen history. Null means the existing ungoverned/admin behavior.
     */
    private function readableHistorySources(?User $user, int $organizationId): ?array
    {
        $policy = app(RowConnectionPolicy::class);
        if (! $policy->governed($organizationId)) {
            return null;
        }
        $principal = $policy->principal($user);
        if (in_array($policy->role($principal, $organizationId), ['owner', 'admin'], true)) {
            return null;
        }

        return DataSource::query()->where('organization_id', $organizationId)->get()
            ->filter(fn (DataSource $source) => ! $source->row_security_enabled && $policy->reviewed($source) && ! $policy->managedStore($source))
            ->mapWithKeys(fn (DataSource $source) => [(int) $source->id => $policy->fingerprint($source)])->all();
    }

    private function restricted(QueryRun $run, ?array $readable): bool
    {
        return $readable !== null && (! isset($readable[(int) $run->data_source_id])
            || ! is_string($run->source_fingerprint)
            || ! hash_equals($readable[(int) $run->data_source_id], $run->source_fingerprint));
    }

    /**
     * `created_at` truncated to YYYY-MM-DD, per engine — mad-dash's own schema
     * runs on sqlite/mysql/pgsql/sqlsrv, so all four are spelled out.
     */
    private static function dayExpression(): string
    {
        return match (DB::connection()->getDriverName()) {
            'sqlite' => "strftime('%Y-%m-%d', created_at)",
            'pgsql' => "to_char(created_at, 'YYYY-MM-DD')",
            'sqlsrv' => 'convert(varchar(10), created_at, 23)',
            default => "date_format(created_at, '%Y-%m-%d')",
        };
    }
}
