<?php

namespace App\Services\Usage;

use App\Models\Dashboard;
use App\Models\DashboardCacheStat;
use App\Models\UsageEvent;
use App\Models\User;
use Carbon\CarbonImmutable;
use Illuminate\Database\Eloquent\Builder;
use Illuminate\Support\Facades\DB;

/**
 * The read side of usage analytics: one window of `usage_events` rolled up
 * into the payload `GET /api/v1/usage/summary` serves.
 *
 * EVERYTHING IS AGGREGATED IN SQL. The table is the one that grows without
 * bound, so nothing here ever loads rows into PHP to count them — five
 * GROUP BY queries answer the whole page, and only the ≤10 winners of the top
 * lists are hydrated for their names. Zero-filling the day series happens in
 * PHP because a database-side calendar table is not portable across the four
 * engines mad-dash runs its own schema on.
 *
 * DAY BUCKETS ARE UTC (strictly: the app connection's own zone). The
 * organization time zone deliberately does NOT apply — that setting exists to
 * bucket CLIENT data, and dragging it in here would mean a per-driver time
 * zone conversion on the single hottest table for a chart whose only job is
 * to show the shape of the week.
 *
 * DELETED SUBJECTS survive: usage rows carry raw ids and no foreign key, so a
 * dashboard that was removed still shows its historical views. Names come
 * from a `withTrashed()` join, and the row reports `deleted: true` so the UI
 * can label it in the reader's own language (the API never emits UI copy).
 */
class UsageSummary
{
    /** Longest window the endpoint will report on. */
    public const MAX_DAYS = 365;

    private const TOP_LIMIT = 10;

    /**
     * @return array{
     *     totals: array{dashboardViews: int, widgetRenders: int, activeUsers: int},
     *     byDay: list<array{date: string, views: int, renders: int}>,
     *     topDashboards: list<array{ulid: ?string, name: ?string, views: int, lastViewedAt: ?string, deleted: bool}>,
     *     topUsers: list<array{ulid: ?string, name: ?string, views: int}>,
     *     channels: array<string, int>,
     *     cacheHealth: list<array{ulid: ?string, name: ?string, hits: int, misses: int, hitRate: float, avgRenderMs: int, deleted: bool}>,
     * }
     */
    public function build(int $organizationId, int $days): array
    {
        // Inclusive window: `days = 7` means today plus the six days before
        // it, so the bar chart always has exactly `days` columns.
        $today = CarbonImmutable::now()->startOfDay();
        $from = $today->subDays($days - 1);

        $daily = $this->daily($organizationId, $from);

        return [
            'totals' => [
                'dashboardViews' => array_sum(array_column($daily, UsageEvent::KIND_DASHBOARD_VIEW)),
                'widgetRenders' => array_sum(array_column($daily, UsageEvent::KIND_WIDGET_RENDER)),
                'activeUsers' => $this->activeUsers($organizationId, $from),
            ],
            'byDay' => $this->byDay($daily, $from, $days),
            'topDashboards' => $this->topDashboards($organizationId, $from),
            'topUsers' => $this->topUsers($organizationId, $from),
            'channels' => $this->channels($organizationId, $from),
            'cacheHealth' => $this->cacheHealth($organizationId, $from),
        ];
    }

    /**
     * Cache health per dashboard: hit rate and average render time over the
     * window, busiest first.
     *
     * Read from the PRE-AGGREGATED `dashboard_cache_stats` counters rather than
     * from `usage_events`, so this costs one grouped query over
     * (dashboards × days) rows instead of a JSON extraction over the hottest
     * table in the schema — see the migration for the full reasoning.
     *
     * The average is computed HERE, from the stored sum and count, because a
     * stored average could not survive concurrent increments.
     *
     * @return list<array{ulid: ?string, name: ?string, hits: int, misses: int, hitRate: float, avgRenderMs: int, deleted: bool}>
     */
    private function cacheHealth(int $organizationId, CarbonImmutable $from): array
    {
        $rows = DashboardCacheStat::query()
            ->withoutGlobalScope('organization')
            ->where('organization_id', $organizationId)
            ->where('day', '>=', $from->toDateString())
            ->select('dashboard_id')
            ->selectRaw('sum(hits) as hits')
            ->selectRaw('sum(misses) as misses')
            ->selectRaw('sum(render_ms) as render_ms')
            ->groupBy('dashboard_id')
            ->orderByRaw('sum(hits) + sum(misses) desc')
            ->orderBy('dashboard_id')
            ->limit(self::TOP_LIMIT)
            ->get();

        // Same withTrashed() join as the top lists: counters outlive their
        // dashboard, and the history is the point.
        $dashboards = Dashboard::query()
            ->withTrashed()
            ->whereIn('id', $rows->pluck('dashboard_id')->all())
            ->get(['id', 'ulid', 'name', 'deleted_at'])
            ->keyBy('id');

        return $rows->map(function ($row) use ($dashboards): array {
            $dashboard = $dashboards->get((int) $row->dashboard_id);
            $hits = (int) $row->hits;
            $misses = (int) $row->misses;
            $renders = $hits + $misses;

            return [
                'ulid' => $dashboard?->ulid,
                'name' => $dashboard?->name,
                'hits' => $hits,
                'misses' => $misses,
                'hitRate' => $renders === 0 ? 0.0 : round($hits / $renders, 4),
                'avgRenderMs' => $renders === 0 ? 0 : (int) round((int) $row->render_ms / $renders),
                'deleted' => $dashboard === null || $dashboard->deleted_at !== null,
            ];
        })->all();
    }

    /**
     * One grouped query answers both the totals and the day series.
     *
     * @return array<string, array<string, int>> date => kind => count
     */
    private function daily(int $organizationId, CarbonImmutable $from): array
    {
        $rows = $this->scope($organizationId, $from)
            ->selectRaw(self::dayExpression().' as day')
            ->addSelect('kind')
            ->selectRaw('count(*) as total')
            // Grouped by the EXPRESSION, not by the `day` alias: sqlsrv
            // rejects an alias in GROUP BY and the others accept both.
            ->groupByRaw(self::dayExpression().', kind')
            ->get();

        $daily = [];
        foreach ($rows as $row) {
            // SQLite hands back a plain string; MySQL/Postgres may hand back
            // a date — normalize to the wire format either way.
            $daily[substr((string) $row->day, 0, 10)][(string) $row->kind] = (int) $row->total;
        }

        return $daily;
    }

    /**
     * @param  array<string, array<string, int>>  $daily
     * @return list<array{date: string, views: int, renders: int}>
     */
    private function byDay(array $daily, CarbonImmutable $from, int $days): array
    {
        $series = [];

        for ($offset = 0; $offset < $days; $offset++) {
            $date = $from->addDays($offset)->toDateString();
            $series[] = [
                'date' => $date,
                'views' => (int) ($daily[$date][UsageEvent::KIND_DASHBOARD_VIEW] ?? 0),
                'renders' => (int) ($daily[$date][UsageEvent::KIND_WIDGET_RENDER] ?? 0),
            ];
        }

        return $series;
    }

    /** Distinct signed-in people; the anonymous channels have no user id. */
    private function activeUsers(int $organizationId, CarbonImmutable $from): int
    {
        return (int) $this->scope($organizationId, $from)
            ->whereNotNull('user_id')
            ->distinct()
            ->count('user_id');
    }

    /**
     * @return list<array{ulid: ?string, name: ?string, views: int, lastViewedAt: ?string, deleted: bool}>
     */
    private function topDashboards(int $organizationId, CarbonImmutable $from): array
    {
        $rows = $this->scope($organizationId, $from)
            ->where('kind', UsageEvent::KIND_DASHBOARD_VIEW)
            ->where('subject_type', UsageEvent::SUBJECT_DASHBOARD)
            ->select('subject_id')
            ->selectRaw('count(*) as views')
            ->selectRaw('max(occurred_at) as last_viewed_at')
            ->groupBy('subject_id')
            ->orderByDesc('views')
            ->orderBy('subject_id')
            ->limit(self::TOP_LIMIT)
            ->get();

        // Soft-deleted dashboards are still named: the history is the point.
        $dashboards = Dashboard::query()
            ->withTrashed()
            ->whereIn('id', $rows->pluck('subject_id')->all())
            ->get(['id', 'ulid', 'name', 'deleted_at'])
            ->keyBy('id');

        return $rows->map(function ($row) use ($dashboards): array {
            $dashboard = $dashboards->get((int) $row->subject_id);

            return [
                'ulid' => $dashboard?->ulid,
                'name' => $dashboard?->name,
                'views' => (int) $row->views,
                'lastViewedAt' => $row->last_viewed_at === null
                    ? null
                    : CarbonImmutable::parse((string) $row->last_viewed_at)->toIso8601String(),
                // True for a soft-deleted dashboard AND for one purged
                // outright — from the reader's side both are "gone".
                'deleted' => $dashboard === null || $dashboard->deleted_at !== null,
            ];
        })->all();
    }

    /** @return list<array{ulid: ?string, name: ?string, views: int}> */
    private function topUsers(int $organizationId, CarbonImmutable $from): array
    {
        $rows = $this->scope($organizationId, $from)
            ->where('kind', UsageEvent::KIND_DASHBOARD_VIEW)
            ->whereNotNull('user_id')
            ->select('user_id')
            ->selectRaw('count(*) as views')
            ->groupBy('user_id')
            ->orderByDesc('views')
            ->orderBy('user_id')
            ->limit(self::TOP_LIMIT)
            ->get();

        $users = User::query()
            ->whereIn('id', $rows->pluck('user_id')->all())
            ->get(['id', 'ulid', 'name'])
            ->keyBy('id');

        return $rows->map(function ($row) use ($users): array {
            $user = $users->get((int) $row->user_id);

            return [
                'ulid' => $user?->ulid,
                'name' => $user?->name,
                'views' => (int) $row->views,
            ];
        })->all();
    }

    /**
     * Total events (views AND renders) per channel — the question this answers
     * is "how much of our traffic is embedded", not "how many pages".
     *
     * @return array<string, int>
     */
    private function channels(int $organizationId, CarbonImmutable $from): array
    {
        $counts = $this->scope($organizationId, $from)
            ->select('channel')
            ->selectRaw('count(*) as total')
            ->groupBy('channel')
            ->pluck('total', 'channel');

        // Always all three keys, always in reporting order: the UI renders a
        // fixed set of chips and must not have to guess at a missing one.
        $channels = [];
        foreach (UsageEvent::CHANNELS as $channel) {
            $channels[$channel] = (int) ($counts[$channel] ?? 0);
        }

        return $channels;
    }

    /**
     * The one predicate every rollup shares. Explicitly scoped by id rather
     * than leaning on the global scope: this runs for the caller's own
     * organization, resolved by the controller, and being explicit keeps the
     * query honest if it is ever called from a console context.
     */
    private function scope(int $organizationId, CarbonImmutable $from): Builder
    {
        return UsageEvent::query()
            ->withoutGlobalScope('organization')
            ->where('organization_id', $organizationId)
            ->where('occurred_at', '>=', $from);
    }

    /**
     * `occurred_at` truncated to a YYYY-MM-DD string, per engine. mad-dash's
     * OWN schema runs on sqlite/mysql/pgsql/sqlsrv, so the four are spelled
     * out instead of relying on a portable-but-absent standard function.
     */
    private static function dayExpression(): string
    {
        return match (DB::connection()->getDriverName()) {
            'sqlite' => "strftime('%Y-%m-%d', occurred_at)",
            'pgsql' => "to_char(occurred_at, 'YYYY-MM-DD')",
            'sqlsrv' => 'convert(varchar(10), occurred_at, 23)',
            default => "date_format(occurred_at, '%Y-%m-%d')",
        };
    }
}
