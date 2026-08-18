<?php

namespace App\Services\Query;

use App\Models\Dashboard;
use App\Models\DataSource;
use App\Models\Organization;
use App\Support\TenantContext;

/**
 * THE one place that decides how long a render may be cached.
 *
 * Precedence — most specific level wins, and the first level that says
 * anything ends the search:
 *
 *   1. widget        spec.display.cacheTtl (an integer; 0 means "never cache
 *                    this widget"). Pre-dates policies and stays the escape
 *                    hatch for a single misbehaving tile.
 *   2. dashboard     dashboards.cache_policy
 *   3. data source   data_sources.cache_policy
 *   4. organization  organizations.cache_policy
 *   5. default       {mode: ttl, ttl_s: mad-dash.cache.default_ttl}
 *
 * NULL at a level means "inherit" and is deliberately different from
 * `{"mode":"off"}`, which means "this level says: do not cache". Without the
 * distinction there would be no way to turn caching off for one dashboard
 * without detaching it from the organization default.
 *
 * The resolver never reads ambient state EXCEPT for the organization, which it
 * takes from TenantContext when the caller does not pass one — every render
 * path already primes that context, and threading the organization through
 * QueryCache would buy nothing but noise. Dashboards are looked up by id when
 * only an id is available (the render context carries `dashboard_id`), with a
 * per-instance memo so a dashboard page's twenty cells share one query that
 * selects two columns.
 */
class CachePolicyResolver
{
    /** @var array<int, ?CachePolicy> dashboard id => stored policy (null = inherit) */
    private array $dashboardMemo = [];

    /** @var array<int, ?CachePolicy> data source id => stored policy (null = inherit) */
    private array $dataSourceMemo = [];

    /**
     * The effective policy for one render.
     *
     * @param  array<string, mixed>  $display  the widget's spec.display
     * @param  Dashboard|int|null  $dashboard  the model when the caller has it, else its id
     */
    public function resolve(
        array $display = [],
        Dashboard|int|null $dashboard = null,
        DataSource|int|null $dataSource = null,
        ?Organization $organization = null,
    ): CachePolicy {
        return $this->widgetPolicy($display)
            ?? $this->dashboardPolicy($dashboard)
            ?? $this->dataSourcePolicy($dataSource)
            ?? $this->organizationPolicy($organization)
            ?? CachePolicy::default();
    }

    /**
     * The effective policy of a DASHBOARD, ignoring any widget. This is what
     * the warm-up sweep asks ("is this dashboard scheduled?") and what the
     * dashboard settings screen shows as the inherited value.
     */
    public function forDashboard(Dashboard $dashboard, ?Organization $organization = null): CachePolicy
    {
        return $this->dashboardPolicy($dashboard)
            ?? $this->organizationPolicy($organization ?? $dashboard->organization_id)
            ?? CachePolicy::default();
    }

    /** The effective policy of a DATA SOURCE, ignoring dashboard and widget. */
    public function forDataSource(DataSource $dataSource, ?Organization $organization = null): CachePolicy
    {
        return $this->dataSourcePolicy($dataSource)
            ?? $this->organizationPolicy($organization ?? $dataSource->organization_id)
            ?? CachePolicy::default();
    }

    /** The effective policy of an ORGANIZATION — its own policy or the default. */
    public function forOrganization(Organization $organization): CachePolicy
    {
        return $this->organizationPolicy($organization) ?? CachePolicy::default();
    }

    /**
     * Seconds to store an entry under, per mode:
     *  - off       → 0 (QueryCache::put() is then a no-op)
     *  - ttl       → clamped to [0, cache.max_ttl] — the instance ceiling is
     *                the operator's, not the editor's, to raise
     *  - scheduled → cache.scheduled_ttl, NOT clamped by max_ttl: the entry
     *                has to outlive the gap between two warm runs, which is
     *                the whole point of the mode.
     */
    public function ttl(CachePolicy $policy): int
    {
        return match ($policy->mode) {
            CachePolicy::MODE_OFF => 0,
            CachePolicy::MODE_SCHEDULED => max(0, (int) config('mad-dash.cache.scheduled_ttl', 86400)),
            default => max(0, min($policy->ttlS, (int) config('mad-dash.cache.max_ttl', 3600))),
        };
    }

    /**
     * Level 1 — the widget's own TTL. `display.cacheTtl` is read as an integer
     * (a float that is an exact integer counts, matching the pre-policy
     * behavior); anything else means the widget is not pinning a TTL and
     * resolution continues upwards.
     *
     * @param  array<string, mixed>  $display
     */
    private function widgetPolicy(array $display): ?CachePolicy
    {
        $ttl = $display['cacheTtl'] ?? null;

        if (! is_int($ttl) && ! (is_float($ttl) && $ttl == (int) $ttl)) {
            return null;
        }

        $ttl = max(0, (int) $ttl);

        return $ttl === 0
            ? new CachePolicy(CachePolicy::MODE_OFF, 0, null, CachePolicy::SOURCE_WIDGET)
            : new CachePolicy(CachePolicy::MODE_TTL, $ttl, null, CachePolicy::SOURCE_WIDGET);
    }

    private function dashboardPolicy(Dashboard|int|null $dashboard): ?CachePolicy
    {
        if ($dashboard instanceof Dashboard) {
            return CachePolicy::parse($dashboard->cache_policy, CachePolicy::SOURCE_DASHBOARD);
        }
        if (! is_int($dashboard)) {
            return null;
        }

        if (! array_key_exists($dashboard, $this->dashboardMemo)) {
            // Two columns, unscoped: the render already proved the caller may
            // see this dashboard, and the sweep runs with no tenant at all.
            $row = Dashboard::query()
                ->withoutGlobalScope('organization')
                ->whereKey($dashboard)
                ->value('cache_policy');

            $this->dashboardMemo[$dashboard] = CachePolicy::parse(
                is_string($row) ? json_decode($row, true) : $row,
                CachePolicy::SOURCE_DASHBOARD,
            );
        }

        return $this->dashboardMemo[$dashboard];
    }

    private function dataSourcePolicy(DataSource|int|null $dataSource): ?CachePolicy
    {
        if ($dataSource instanceof DataSource) {
            return CachePolicy::parse($dataSource->cache_policy, CachePolicy::SOURCE_DATASOURCE);
        }
        if (! is_int($dataSource)) {
            return null;
        }

        if (! array_key_exists($dataSource, $this->dataSourceMemo)) {
            $row = DataSource::query()
                ->withoutGlobalScope('organization')
                ->whereKey($dataSource)
                ->value('cache_policy');

            $this->dataSourceMemo[$dataSource] = CachePolicy::parse(
                is_string($row) ? json_decode($row, true) : $row,
                CachePolicy::SOURCE_DATASOURCE,
            );
        }

        return $this->dataSourceMemo[$dataSource];
    }

    private function organizationPolicy(Organization|int|null $organization): ?CachePolicy
    {
        if (is_int($organization)) {
            $organization = Organization::query()->whereKey($organization)->first();
        }

        $organization ??= app(TenantContext::class)->organization();

        return $organization === null
            ? null
            : CachePolicy::parse($organization->cache_policy, CachePolicy::SOURCE_ORGANIZATION);
    }
}
