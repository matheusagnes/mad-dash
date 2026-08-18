<?php

namespace App\Jobs;

use App\Models\Dashboard;
use App\Services\Caching\DashboardWarmer;
use App\Support\TenantContext;
use Illuminate\Bus\Queueable;
use Illuminate\Contracts\Queue\ShouldQueue;
use Illuminate\Foundation\Bus\Dispatchable;
use Illuminate\Queue\InteractsWithQueue;
use Illuminate\Queue\SerializesModels;
use Illuminate\Support\Facades\Log;

/**
 * Warms one dashboard's result cache.
 *
 * TENANCY — the critical bit, same as SendDashboardSubscription. The
 * BelongsToOrganization global scope reads TenantContext, which is a NO-OP
 * outside an HTTP request: a worker that queries `Widget::query()` without
 * priming it reads EVERY organization's rows. So the first thing this job does
 * after loading the dashboard by primary key is set the context from the
 * DASHBOARD'S OWN `organization_id`, never from anything the caller passed.
 *
 * FAILURE POLICY — `tries = 1`. A warm-up is pure optimization: if it does not
 * happen, the next human visitor pays for a cold query, which is the behavior
 * the product had before this feature existed. Retrying a broken data source
 * every few minutes would turn a warm-up into a retry storm against a system
 * that is already unwell. Per-cell failures never reach here at all — the
 * warmer isolates and logs them.
 *
 * The WATERMARK (`cache_warmed_at`) is written whether or not individual cells
 * succeeded, exactly like `last_sent_at`: it records that the occurrence was
 * SERVICED. Advancing it only on a perfect run would make a dashboard with one
 * permanently broken cell re-warm on every single tick forever.
 */
class WarmDashboardCache implements ShouldQueue
{
    use Dispatchable;
    use InteractsWithQueue;
    use Queueable;
    use SerializesModels;

    public int $tries = 1;

    public int $timeout = 600;

    public function __construct(public readonly int $dashboardId) {}

    public function handle(DashboardWarmer $warmer, TenantContext $tenant): void
    {
        $dashboard = Dashboard::query()
            ->withoutGlobalScope('organization')
            ->with(['publishedVersion', 'organization'])
            ->find($this->dashboardId);

        if ($dashboard === null || $dashboard->published_version_id === null) {
            return; // unpublished or removed between dispatch and execution
        }

        $organization = $dashboard->organization;
        if ($organization === null) {
            return;
        }

        // Derived from the row — never inherited from a request.
        $tenant->set($organization);

        try {
            $budget = max(1, (int) config('mad-dash.cache.warm_budget_s', 120));
            $result = $warmer->warm($dashboard, microtime(true) + $budget);

            Log::info('cache warm: dashboard warmed', [
                'dashboard' => $dashboard->ulid,
            ] + $result);
        } finally {
            // Serviced, warm or cold — see the class docblock.
            $dashboard->forceFill(['cache_warmed_at' => now()])->saveQuietly();
            $tenant->clear();
        }
    }
}
