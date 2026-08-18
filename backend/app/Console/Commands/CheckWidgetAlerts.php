<?php

namespace App\Console\Commands;

use App\Jobs\CheckWidgetAlert;
use App\Models\WidgetAlert;
use Carbon\CarbonImmutable;
use Illuminate\Console\Command;

/**
 * Scheduler entry point for threshold alerts: queues an evaluation job for
 * every enabled alert whose cooldown has elapsed.
 *
 * Alerts have no cadence of their own — they are checked as often as the
 * scheduler runs, and `cooldown_minutes` is what turns "the condition is
 * still true" into at most one email per window. Filtering cooled-down alerts
 * HERE saves the render; the job re-checks the cooldown before mailing, so
 * the guarantee does not depend on this filter being right.
 *
 * Runs unscoped across organizations; each job primes its own TenantContext.
 */
class CheckWidgetAlerts extends Command
{
    protected $signature = 'mad-dash:check-alerts
        {--dry-run : List the alerts that would be evaluated without queueing anything}';

    protected $description = 'Queue a threshold evaluation for every enabled widget alert past its cooldown';

    public function handle(): int
    {
        $now = CarbonImmutable::instance(now());

        $alerts = WidgetAlert::query()
            ->where('enabled', true)
            ->get()
            ->filter(fn (WidgetAlert $alert) => $alert->isCooledDown($now));

        foreach ($alerts as $alert) {
            if ($this->option('dry-run')) {
                $this->line("check: {$alert->ulid} ({$alert->metric_path} {$alert->operator} {$alert->threshold})");

                continue;
            }

            CheckWidgetAlert::dispatch($alert->id);
        }

        $this->info($this->option('dry-run')
            ? $alerts->count().' alert(s) ready to evaluate.'
            : 'Queued '.$alerts->count().' alert evaluation(s).');

        return self::SUCCESS;
    }
}
