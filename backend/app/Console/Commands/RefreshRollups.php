<?php

namespace App\Console\Commands;

use App\Models\Dataset;
use App\Models\DatasetRollup;
use App\Services\Materialization\RollupBuilder;
use App\Services\Notifications\ScheduleWindow;
use App\Services\Observability\ExceptionSummary;
use App\Support\TenantContext;
use Carbon\CarbonImmutable;
use Illuminate\Console\Command;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\Log;
use Throwable;

/**
 * Scheduler entry point for PRE-AGGREGATIONS: rebuilds every rollup whose
 * schedule has come due, and prunes the stored tables nothing claims any more.
 *
 * Deliberately the same shape as `mad-dash:materialize-datasets` — in-process
 * rather than dispatching, because one rollup is one query plus one bulk write
 * and the documented default stack has no queue worker — with the same two
 * bounds keeping it safe:
 *
 *   materialize.rollup_max        how many rollups one tick may rebuild
 *   materialize.rollup_budget_s   wall-clock budget for the whole run
 *
 * Both stop the sweep CLEANLY between rollups; whatever is left stays due and
 * is picked up next tick (ScheduleWindow compares against a watermark, so
 * nothing is ever skipped, only deferred).
 *
 * FAILURE IS PER ROLLUP. One broken source must not stop the others and must
 * never fail a scheduler tick: the failure is recorded on the rollup's own row
 * (which is what surfaces in the UI) and logged without the driver message —
 * this runs from cron, where stdout is captured as readily as the log is.
 *
 * TENANCY: unscoped sweep, TenantContext primed per rollup from that rollup's
 * OWN organization before anything touches a tenant model.
 */
class RefreshRollups extends Command
{
    protected $signature = 'mad-dash:refresh-rollups
        {--rollup= : Rebuild one rollup by ulid, ignoring its schedule}
        {--dry-run : List the due rollups without rebuilding anything}';

    protected $description = 'Rebuild every pre-aggregation whose schedule is due';

    public function handle(ScheduleWindow $window, RollupBuilder $builder, TenantContext $tenant): int
    {
        if (! config('mad-dash.materialize.enabled', true)) {
            $this->info('Pre-aggregations are disabled (MD_MATERIALIZE_ENABLED=false).');

            return self::SUCCESS;
        }

        $now = CarbonImmutable::instance(now());
        $deadline = microtime(true) + max(1, (int) config('mad-dash.materialize.rollup_budget_s', 300));
        $limit = max(1, (int) config('mad-dash.materialize.rollup_max', 25));

        $due = $this->candidates()
            ->filter(fn (DatasetRollup $rollup) => $this->isDue($rollup, $window, $now))
            ->take($limit);

        if ($this->option('dry-run')) {
            $due->each(fn (DatasetRollup $rollup) => $this->line("due: {$rollup->ulid} ({$rollup->name})"));
            $this->info($due->count().' rollup(s) due.');

            return self::SUCCESS;
        }

        $ok = 0;
        $failed = 0;
        $pruned = 0;
        $swept = [];

        foreach ($due as $rollup) {
            if (microtime(true) >= $deadline) {
                $this->warn('Run budget exhausted; the remaining rollups stay due.');
                break;
            }

            // Derived from the row — the scheduler has no tenant of its own.
            $organization = $rollup->organization;
            if ($organization === null) {
                continue;
            }
            $tenant->set($organization);

            try {
                $builder->run($rollup);
                $ok++;
                $this->line("ok: {$rollup->ulid} ({$rollup->last_row_count} rows)");

                // Orphan sweep, once per dataset per run: a rollup deleted
                // while the store was unreachable leaves its table behind.
                if (! isset($swept[$rollup->dataset_id])) {
                    $swept[$rollup->dataset_id] = true;
                    $dataset = Dataset::query()
                        ->withoutGlobalScope('organization')
                        ->whereKey($rollup->dataset_id)
                        ->first();
                    $pruned += $dataset === null ? 0 : $builder->prune($dataset);
                }
            } catch (Throwable $exception) {
                $failed++;
                // The failure is already persisted on the rollup (and shown in
                // the UI); the log line is for the operator. Class + SQLSTATE
                // only: the throwable's message embeds the statement and its
                // bindings.
                Log::warning('rollups: refresh failed', ExceptionSummary::context($exception) + [
                    'rollup' => $rollup->ulid,
                ]);
                $this->warn("failed: {$rollup->ulid} — ".ExceptionSummary::line($exception));
            } finally {
                $tenant->clear();
            }
        }

        $this->info("Rebuilt {$ok} rollup(s), {$failed} failed, {$pruned} orphan table(s) dropped.");

        return self::SUCCESS;
    }

    /** @return Collection<int, DatasetRollup> */
    private function candidates(): Collection
    {
        $query = DatasetRollup::query()
            ->withoutGlobalScope('organization')
            ->with('organization');

        $ulid = (string) ($this->option('rollup') ?? '');
        if ($ulid !== '') {
            $query->where('ulid', $ulid);
        }

        return $query->get();
    }

    /**
     * `--rollup` is an operator override ("rebuild this now") and skips the
     * schedule check.
     */
    private function isDue(DatasetRollup $rollup, ScheduleWindow $window, CarbonImmutable $now): bool
    {
        $schedule = $rollup->schedule;

        if (! is_array($schedule) || ! is_string($schedule['kind'] ?? null)) {
            return false;
        }

        if ((string) ($this->option('rollup') ?? '') !== '') {
            return true;
        }

        // Watermark: the last run, or the rollup's creation before the first
        // one — so creating a pre-aggregation at 15:00 waits for tomorrow's
        // 06:00 instead of firing on the occurrence that already passed today.
        $watermark = CarbonImmutable::instance($rollup->last_run_at ?? $rollup->created_at ?? now());

        return $window->isDue(
            $schedule['kind'],
            (int) ($schedule['hour'] ?? 0),
            isset($schedule['weekday']) ? (int) $schedule['weekday'] : null,
            isset($schedule['monthday']) ? (int) $schedule['monthday'] : null,
            (string) ($schedule['timezone'] ?? 'UTC'),
            $watermark,
            $now,
        );
    }
}
