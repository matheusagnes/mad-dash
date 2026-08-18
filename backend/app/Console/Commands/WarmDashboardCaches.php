<?php

namespace App\Console\Commands;

use App\Jobs\WarmDashboardCache;
use App\Models\Dashboard;
use App\Services\Notifications\ScheduleWindow;
use App\Services\Query\CachePolicyResolver;
use Carbon\CarbonImmutable;
use Illuminate\Console\Command;
use Illuminate\Support\Collection;
use Throwable;

/**
 * Scheduler entry point for cache warm-up: finds every PUBLISHED dashboard
 * whose effective cache policy is `scheduled` and whose occurrence has passed,
 * and queues one job each.
 *
 * The command is a DISPATCHER, never a renderer — warming a dashboard means
 * executing one query per cell against a customer database, which has no
 * business happening inside the scheduler process (a single slow source would
 * delay every other scheduled task). This mirrors `mad-dash:send-subscriptions`
 * exactly, for exactly the same reason.
 *
 * Two filters run before dispatch:
 *  - SQL: dashboards with a published version. An unpublished one has no
 *    snapshot to warm.
 *  - PHP: the EFFECTIVE policy (dashboard → organization → default) must be
 *    `scheduled`, and ScheduleWindow::isDue must be true against
 *    `cache_warmed_at ?? created_at`. The policy lives in a JSON document and
 *    the cadence is per-dashboard-timezone, so neither is expressible as
 *    portable SQL — and the row count here is bounded by published dashboards,
 *    which is small by construction.
 *
 * Watermark semantics come free from ScheduleWindow: a worker that was down
 * from 05:00 to 08:00 still finds the 06:00 warm-up owed at 08:00 and runs it
 * late rather than skipping the day, and a tick every 15 minutes can never
 * double-fire the same occurrence.
 *
 * `cache.warm_max_dashboards` caps how many are queued per tick so one sweep
 * cannot flood the queue; the rest are picked up next tick (they stay due).
 *
 * Runs UNSCOPED across every organization — each job primes its own
 * TenantContext from the dashboard row it loaded.
 */
class WarmDashboardCaches extends Command
{
    protected $signature = 'mad-dash:warm-cache
        {--dashboard= : Warm one dashboard by ulid, ignoring its schedule}
        {--dry-run : List the due dashboards without queueing anything}';

    protected $description = 'Pre-render every cell of the dashboards whose cache policy is scheduled';

    public function handle(ScheduleWindow $window, CachePolicyResolver $policies): int
    {
        $now = CarbonImmutable::instance(now());
        $limit = max(1, (int) config('mad-dash.cache.warm_max_dashboards', 25));

        $dashboards = $this->candidates()
            ->filter(fn (Dashboard $dashboard) => $this->isDue($dashboard, $window, $policies, $now))
            ->take($limit);

        foreach ($dashboards as $dashboard) {
            if ($this->option('dry-run')) {
                $this->line("due: {$dashboard->ulid} ({$dashboard->name})");

                continue;
            }

            WarmDashboardCache::dispatch($dashboard->id);
        }

        $this->info($this->option('dry-run')
            ? $dashboards->count().' dashboard(s) due for warm-up.'
            : 'Queued '.$dashboards->count().' dashboard warm-up(s).');

        return self::SUCCESS;
    }

    /** @return Collection<int, Dashboard> */
    private function candidates(): Collection
    {
        $query = Dashboard::query()
            ->withoutGlobalScope('organization')
            ->whereNotNull('published_version_id')
            // Oldest watermark first: a sweep capped by warm_max_dashboards
            // must not starve the same dashboards every tick.
            ->orderByRaw('coalesce(cache_warmed_at, created_at) asc');

        $ulid = (string) ($this->option('dashboard') ?? '');
        if ($ulid !== '') {
            $query->where('ulid', $ulid);
        }

        return $query->get();
    }

    /**
     * `--dashboard` is an operator override (a manual "warm this now" from the
     * shell) and deliberately skips both the policy and the schedule check —
     * the same affordance the studio's button offers an editor.
     */
    private function isDue(
        Dashboard $dashboard,
        ScheduleWindow $window,
        CachePolicyResolver $policies,
        CarbonImmutable $now,
    ): bool {
        if ((string) ($this->option('dashboard') ?? '') !== '') {
            return true;
        }

        try {
            $policy = $policies->forDashboard($dashboard);
        } catch (Throwable) {
            return false;
        }

        if (! $policy->isScheduled() || $policy->schedule === null) {
            return false;
        }

        $watermark = CarbonImmutable::instance(
            $dashboard->cache_warmed_at ?? $dashboard->created_at ?? now(),
        );

        return $window->isDue(
            $policy->schedule['kind'],
            $policy->schedule['hour'],
            $policy->schedule['weekday'],
            $policy->schedule['monthday'],
            $policy->schedule['timezone'],
            $watermark,
            $now,
        );
    }
}
