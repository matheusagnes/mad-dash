<?php

namespace App\Console\Commands;

use App\Jobs\SendDashboardSubscription;
use App\Models\DashboardSubscription;
use App\Services\Notifications\ScheduleWindow;
use Carbon\CarbonImmutable;
use Illuminate\Console\Command;

/**
 * Scheduler entry point for dashboard digests: finds the subscriptions whose
 * next occurrence has passed and queues one job each.
 *
 * The command is a DISPATCHER, never a sender — rendering a dashboard means
 * executing every widget's query against a customer database, which has no
 * business happening inside the scheduler process (a slow data source would
 * delay every other scheduled task). It also means the command stays cheap
 * enough to run every 15 minutes on a large install.
 *
 * Two filters run before dispatch:
 *  - SQL: enabled subscriptions whose dashboard HAS a published version
 *    (`whereHas`). An unpublished dashboard has nothing to report, and
 *    dispatching it every tick just to log a skip would bury the real logs.
 *  - PHP: ScheduleWindow::isDue against `last_sent_at ?? created_at`. The
 *    per-subscription timezone makes this un-expressible as portable SQL, and
 *    the row count here is small by construction.
 *
 * Runs unscoped on purpose: it sweeps every organization, and each job primes
 * its own TenantContext before touching a tenant model.
 */
class SendDueSubscriptions extends Command
{
    protected $signature = 'mad-dash:send-subscriptions
        {--dry-run : List the due subscriptions without queueing anything}';

    protected $description = 'Queue an email digest for every dashboard subscription whose schedule is due';

    public function handle(ScheduleWindow $window): int
    {
        $now = CarbonImmutable::instance(now());

        $subscriptions = DashboardSubscription::query()
            ->where('enabled', true)
            ->whereHas('dashboard', fn ($query) => $query->whereNotNull('published_version_id'))
            ->get()
            ->filter(fn (DashboardSubscription $subscription) => $subscription->isDue($window, $now));

        foreach ($subscriptions as $subscription) {
            if ($this->option('dry-run')) {
                $this->line("due: {$subscription->ulid} ({$subscription->schedule_kind} {$subscription->hour}h {$subscription->timezone})");

                continue;
            }

            SendDashboardSubscription::dispatch($subscription->id);
        }

        $this->info($this->option('dry-run')
            ? $subscriptions->count().' subscription(s) due.'
            : 'Queued '.$subscriptions->count().' subscription digest(s).');

        return self::SUCCESS;
    }
}
