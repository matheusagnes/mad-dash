<?php

namespace App\Console\Commands;

use App\Models\DashboardCacheStat;
use App\Models\UsageEvent;
use Carbon\CarbonImmutable;
use Illuminate\Console\Command;
use Illuminate\Database\Eloquent\Builder;

/**
 * Retention sweep for `usage_events`: deletes everything older than
 * `mad-dash.usage.retention_days`.
 *
 * CHUNKED, and deliberately not a single `DELETE … WHERE occurred_at < ?`.
 * On an install that has been running for a year the first sweep would touch
 * millions of rows in one statement — a long lock on the table the render
 * path writes to, and on MySQL a binlog entry to match. Instead it collects
 * primary keys `prune_chunk` at a time and deletes them by id, which is
 * portable (no engine here supports `DELETE … LIMIT` uniformly), index-driven
 * and interruptible: killing the command mid-sweep just leaves the rest for
 * tomorrow.
 *
 * Runs unscoped across every organization — retention is an instance-level
 * policy, and the scheduler has no tenant context anyway.
 */
class PruneUsageEvents extends Command
{
    protected $signature = 'mad-dash:prune-usage
        {--days= : Override the configured retention window}
        {--dry-run : Report what would be deleted without deleting it}';

    protected $description = 'Delete usage events older than the configured retention window';

    public function handle(): int
    {
        $days = (int) ($this->option('days') ?? config('mad-dash.usage.retention_days', 90));

        if ($days < 1) {
            $this->error('Retention must be at least one day.');

            return self::FAILURE;
        }

        $cutoff = CarbonImmutable::now()->subDays($days);
        $chunk = max(1, (int) config('mad-dash.usage.prune_chunk', 1000));

        $expired = $this->expired($cutoff);

        if ($this->option('dry-run')) {
            $this->info($expired->count().' usage event(s) older than '.$cutoff->toDateTimeString().'.');

            return self::SUCCESS;
        }

        $deleted = 0;

        do {
            // Ordered by id so each pass takes the oldest rows first and the
            // sweep makes forward progress even if it is interrupted.
            $ids = $this->expired($cutoff)->orderBy('id')->limit($chunk)->pluck('id');

            if ($ids->isEmpty()) {
                break;
            }

            $deleted += (int) UsageEvent::query()
                ->withoutGlobalScope('organization')
                ->whereIn('id', $ids)
                ->delete();
        } while ($ids->count() === $chunk);

        // Cache-health counters share the retention window: they are the same
        // kind of instrumentation, they are read by the same panel, and a
        // second knob for a table that grows by one row per dashboard per day
        // would be a setting nobody could ever have a reason to change.
        // Unchunked on purpose — the row count is bounded by
        // (dashboards × days), never by traffic.
        $stats = (int) DashboardCacheStat::query()
            ->withoutGlobalScope('organization')
            ->where('day', '<', $cutoff->toDateString())
            ->delete();

        $this->info("Pruned {$deleted} usage event(s) and {$stats} cache-stat row(s) older than {$days} day(s).");

        return self::SUCCESS;
    }

    private function expired(CarbonImmutable $cutoff): Builder
    {
        return UsageEvent::query()
            ->withoutGlobalScope('organization')
            ->where('occurred_at', '<', $cutoff);
    }
}
