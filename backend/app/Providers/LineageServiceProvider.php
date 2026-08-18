<?php

namespace App\Providers;

use App\Models\AccessGrant;
use App\Models\Dashboard;
use App\Models\DashboardShare;
use App\Models\DashboardSubscription;
use App\Models\DashboardVersion;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\EmbedToken;
use App\Models\PublicLink;
use App\Models\Widget;
use App\Models\WidgetAlert;
use App\Services\Lineage\LineageCache;
use App\Support\TenantContext;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Support\ServiceProvider;

/**
 * Wires lineage cache invalidation to the writes that can change the graph.
 *
 * It lives here rather than inside each model's `booted()` for two reasons:
 * the rule is one rule ("any write to any of these reshapes the org's
 * lineage"), and eleven models spread across as many owners should not each
 * grow a copy of it. Every hook is a single cache put — see LineageCache.
 *
 * Deletes are covered too, and `deleted` fires on a SOFT delete, which is what
 * a studio "delete" actually does.
 */
class LineageServiceProvider extends ServiceProvider
{
    /** Every model whose rows are nodes or edges of the graph. */
    private const WATCHED = [
        DataSource::class,
        Dataset::class,
        Widget::class,
        Dashboard::class,
        DashboardVersion::class,
        DashboardSubscription::class,
        WidgetAlert::class,
        PublicLink::class,
        EmbedToken::class,
        DashboardShare::class,
        // Grants do not add nodes, but they decide who SEES them — a revoked
        // grant must not keep serving a cached graph that includes the subject.
        AccessGrant::class,
    ];

    public function register(): void
    {
        $this->app->singleton(LineageCache::class);
    }

    public function boot(): void
    {
        foreach (self::WATCHED as $model) {
            $model::saved(fn (Model $row) => $this->invalidate($row));
            $model::deleted(fn (Model $row) => $this->invalidate($row));
        }
    }

    /**
     * The row's own organization when it carries one (jobs and console
     * commands must never read the request's tenant), otherwise the resolved
     * tenant — DashboardShare and DashboardVersion inherit tenancy through
     * their dashboard and have no column of their own.
     */
    private function invalidate(Model $row): void
    {
        $organizationId = $row->getAttribute('organization_id');

        if ($organizationId === null) {
            $organizationId = app(TenantContext::class)->organizationId();
        }

        app(LineageCache::class)->bump($organizationId === null ? null : (int) $organizationId);
    }
}
