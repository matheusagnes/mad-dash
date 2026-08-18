<?php

namespace App\Console\Commands;

use App\Models\QueryRun;
use Carbon\CarbonImmutable;
use Illuminate\Console\Command;
use Illuminate\Database\Eloquent\Builder;

/**
 * Retention sweep for `query_runs`: deletes audit rows older than
 * `mad-dash.query_runs.retention_days`.
 *
 * `query_runs` is the second table that grows with TRAFFIC rather than with
 * content — one row per execution against a client database, on every channel
 * — and until the history endpoints existed nothing read it, so nothing swept
 * it either. Same shape as `mad-dash:prune-usage`, for the same reasons:
 * chunked deletes by primary key (portable, index-driven, interruptible)
 * instead of one long-locking `DELETE … WHERE created_at < ?`, and unscoped
 * across organizations because retention is an instance-level policy.
 */
class PruneQueryRuns extends Command
{
    protected $signature = 'mad-dash:prune-query-runs
        {--days= : Override the configured retention window}
        {--dry-run : Report what would be deleted without deleting it}';

    protected $description = 'Delete query audit rows older than the configured retention window';

    public function handle(): int
    {
        $days = (int) ($this->option('days') ?? config('mad-dash.query_runs.retention_days', 90));

        if ($days < 1) {
            $this->error('Retention must be at least one day.');

            return self::FAILURE;
        }

        $cutoff = CarbonImmutable::now()->subDays($days);
        $chunk = max(1, (int) config('mad-dash.query_runs.prune_chunk', 1000));

        if ($this->option('dry-run')) {
            $this->info($this->expired($cutoff)->count().' query run(s) older than '.$cutoff->toDateTimeString().'.');

            return self::SUCCESS;
        }

        $deleted = 0;

        do {
            // Oldest ids first, so the sweep makes forward progress even when
            // it is interrupted halfway through a backlog.
            $ids = $this->expired($cutoff)->orderBy('id')->limit($chunk)->pluck('id');

            if ($ids->isEmpty()) {
                break;
            }

            $deleted += (int) QueryRun::query()->whereIn('id', $ids)->delete();
        } while ($ids->count() === $chunk);

        $this->info("Pruned {$deleted} query run(s) older than {$days} day(s).");

        return self::SUCCESS;
    }

    private function expired(CarbonImmutable $cutoff): Builder
    {
        return QueryRun::query()->where('created_at', '<', $cutoff);
    }
}
