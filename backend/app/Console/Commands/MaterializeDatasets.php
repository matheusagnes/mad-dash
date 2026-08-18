<?php

namespace App\Console\Commands;

use App\Models\Dataset;
use App\Services\Materialization\DatasetMaterialization;
use App\Services\Materialization\DatasetMaterializer;
use App\Services\Notifications\ScheduleWindow;
use App\Services\Observability\ExceptionSummary;
use App\Support\TenantContext;
use Carbon\CarbonImmutable;
use Illuminate\Console\Command;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\Log;
use Throwable;

/**
 * Scheduler entry point for dataset materialization: refreshes every dataset
 * whose persistence schedule has come due.
 *
 * Unlike the warm-up and subscription sweeps this one WORKS IN PROCESS rather
 * than dispatching jobs, and that is a deliberate difference. A materialization
 * run is a single query plus a single bulk write — there is exactly one unit of
 * work per dataset, no fan-out — and running it here means a zero-infrastructure
 * install (no queue worker, which is the documented default stack) still gets
 * its datasets refreshed. The two bounds below are what make that safe:
 *
 *   materialize.max_datasets  how many datasets one tick may refresh
 *   materialize.budget_s      wall-clock budget for the whole run
 *
 * Both stop the sweep CLEANLY between datasets; whatever is left stays due and
 * is picked up next tick (ScheduleWindow compares against a watermark, so
 * nothing is ever skipped, only deferred).
 *
 * FAILURE IS PER DATASET. One broken source must not stop the others, and must
 * never fail a scheduler tick — every run is wrapped, the failure is recorded
 * in the dataset's own state (which is what surfaces in the UI) and logged, and
 * the sweep moves on. The previous table stays in place either way.
 *
 * TENANCY: unscoped sweep, and the TenantContext is primed per dataset from
 * that dataset's OWN organization before anything touches a tenant model.
 */
class MaterializeDatasets extends Command
{
    protected $signature = 'mad-dash:materialize-datasets
        {--dataset= : Refresh one dataset by ulid, ignoring its schedule}
        {--dry-run : List the due datasets without refreshing anything}';

    protected $description = 'Refresh every dataset whose materialization schedule is due';

    public function handle(ScheduleWindow $window, DatasetMaterializer $materializer, TenantContext $tenant): int
    {
        if (! config('mad-dash.materialize.enabled', true)) {
            $this->info('Dataset materialization is disabled (MD_MATERIALIZE_ENABLED=false).');

            return self::SUCCESS;
        }

        $now = CarbonImmutable::instance(now());
        $deadline = microtime(true) + max(1, (int) config('mad-dash.materialize.budget_s', 300));
        $limit = max(1, (int) config('mad-dash.materialize.max_datasets', 10));

        $due = $this->candidates()
            ->filter(fn (Dataset $dataset) => $this->isDue($dataset, $window, $now))
            ->take($limit);

        if ($this->option('dry-run')) {
            $due->each(fn (Dataset $dataset) => $this->line("due: {$dataset->ulid} ({$dataset->name})"));
            $this->info($due->count().' dataset(s) due for materialization.');

            return self::SUCCESS;
        }

        $ok = 0;
        $failed = 0;

        foreach ($due as $dataset) {
            if (microtime(true) >= $deadline) {
                $this->warn('Run budget exhausted; the remaining datasets stay due.');
                break;
            }

            // Derived from the row — the scheduler has no tenant of its own.
            $organization = $dataset->organization;
            if ($organization === null) {
                continue;
            }
            $tenant->set($organization);

            try {
                $state = $materializer->run($dataset);
                $ok++;
                $this->line("ok: {$dataset->ulid} ({$state->lastRowCount} rows)");
            } catch (Throwable $exception) {
                $failed++;
                // The failure is already persisted on the dataset (and shown
                // in the UI); the log line is for the operator.
                //
                // Neither line carries the message. A materialization runs a
                // customer statement, so the throwable is a driver failure
                // whose message embeds the SELECT with its bindings — and this
                // command runs from cron, where stdout is captured into a file
                // as readily as the log is. Class + SQLSTATE, plus the ULID
                // that says which dataset to go and look at.
                Log::warning('materialize: dataset refresh failed', ExceptionSummary::context($exception) + [
                    'dataset' => $dataset->ulid,
                ]);
                $this->warn("failed: {$dataset->ulid} — ".ExceptionSummary::line($exception));
            } finally {
                $tenant->clear();
            }
        }

        $this->info("Materialized {$ok} dataset(s), {$failed} failed.");

        return self::SUCCESS;
    }

    /** @return Collection<int, Dataset> */
    private function candidates(): Collection
    {
        $query = Dataset::query()
            ->withoutGlobalScope('organization')
            ->with(['organization', 'dataSource'])
            ->whereNotNull('materialization');

        $ulid = (string) ($this->option('dataset') ?? '');
        if ($ulid !== '') {
            $query->where('ulid', $ulid);
        }

        return $query->get();
    }

    /**
     * `--dataset` is an operator override ("refresh this now") and skips the
     * schedule check — but never the mode check: refreshing a dataset that is
     * not configured for persistence would write a table nothing reads.
     */
    private function isDue(Dataset $dataset, ScheduleWindow $window, CarbonImmutable $now): bool
    {
        $state = DatasetMaterialization::of($dataset);

        if (! $state->isEnabled() || $state->schedule === null) {
            return false;
        }

        if ((string) ($this->option('dataset') ?? '') !== '') {
            return true;
        }

        // Watermark: the last run, or the dataset's creation before the first
        // one — so enabling persistence at 15:00 waits for tomorrow's 06:00
        // instead of firing on the occurrence that already passed today.
        $watermark = CarbonImmutable::instance(
            $state->lastRunAt ?? $dataset->created_at ?? now(),
        );

        return $window->isDue(
            $state->schedule['kind'],
            $state->schedule['hour'],
            $state->schedule['weekday'],
            $state->schedule['monthday'],
            $state->schedule['timezone'],
            $watermark,
            $now,
        );
    }
}
