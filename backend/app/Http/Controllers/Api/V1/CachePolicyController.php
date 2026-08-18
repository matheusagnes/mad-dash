<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Models\Dashboard;
use App\Models\DataSource;
use App\Services\Access\AccessPolicy;
use App\Services\Caching\DashboardWarmer;
use App\Services\Query\CachePolicy;
use App\Services\Query\CachePolicyResolver;
use App\Support\TenantContext;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

/**
 * Cache policies — read and write, at each of the three levels, plus the
 * manual warm-up.
 *
 * Every GET answers the SAME envelope:
 *
 *   {policy: <this level's own document, or null = inherit>,
 *    effective: <what actually applies, carrying `source`>}
 *
 * Returning both is the point. A screen that only showed `policy` would render
 * an empty form for an organization-wide `scheduled` policy and quietly imply
 * "no caching"; a screen that only showed `effective` would give the editor no
 * way to tell "I set this" from "I inherited this". Showing the pair — and the
 * level `effective.source` names — is what keeps inheritance from becoming a
 * support ticket.
 *
 * PUT `{policy: null}` — the key present, the value explicitly null — clears a
 * level back to inherit. That is a distinct operation from PUTting
 * `{mode: "off"}`, which is this level actively saying "do not cache". A body
 * with NO `policy` key is a 422: clearing is destructive for everything that
 * inherits, so it may not be reachable by mistyping the field name.
 *
 * Roles: the organization policy is admin-only (it is the default everyone
 * inherits); the dashboard and data source policies are editor+, matching who
 * may edit those objects at all. Reads are open to any member who can see the
 * object — knowing how long a dashboard caches is not privileged.
 */
class CachePolicyController extends ApiController
{
    public function __construct(
        private readonly CachePolicyResolver $policies,
        private readonly AccessPolicy $access,
        private readonly DashboardWarmer $warmer,
    ) {}

    public function showOrganization(): JsonResponse
    {
        $organization = app(TenantContext::class)->organization();

        return $this->ok([
            'policy' => CachePolicy::parse($organization->cache_policy, CachePolicy::SOURCE_ORGANIZATION)?->toApiArray(),
            'effective' => $this->policies->forOrganization($organization)->toApiArray(),
        ]);
    }

    public function updateOrganization(Request $request): JsonResponse
    {
        $organization = app(TenantContext::class)->organization();

        $organization->cache_policy = $this->payload($request, CachePolicy::SOURCE_ORGANIZATION);
        $organization->save();

        return $this->showOrganization();
    }

    public function showDataSource(Request $request, string $datasource): JsonResponse
    {
        $model = $this->dataSource($request, $datasource);

        return $this->ok([
            'policy' => CachePolicy::parse($model->cache_policy, CachePolicy::SOURCE_DATASOURCE)?->toApiArray(),
            'effective' => $this->policies->forDataSource($model)->toApiArray(),
        ]);
    }

    public function updateDataSource(Request $request, string $datasource): JsonResponse
    {
        $model = $this->dataSource($request, $datasource);

        $model->cache_policy = $this->payload($request, CachePolicy::SOURCE_DATASOURCE);
        $model->save();

        return $this->showDataSource($request, $datasource);
    }

    public function showDashboard(Request $request, string $dashboard): JsonResponse
    {
        $model = $this->dashboard($request, $dashboard);

        return $this->ok([
            'policy' => CachePolicy::parse($model->cache_policy, CachePolicy::SOURCE_DASHBOARD)?->toApiArray(),
            'effective' => $this->policies->forDashboard($model)->toApiArray(),
            'warmedAt' => $model->cache_warmed_at?->toIso8601String(),
        ]);
    }

    public function updateDashboard(Request $request, string $dashboard): JsonResponse
    {
        $model = $this->dashboard($request, $dashboard);

        $model->cache_policy = $this->payload($request, CachePolicy::SOURCE_DASHBOARD);
        $model->save();

        return $this->showDashboard($request, $dashboard);
    }

    /**
     * "Aquecer agora" — warm this dashboard's cells right now.
     *
     * Runs INLINE rather than dispatching, because the caller is a human
     * watching a button and wants the counts back: how many cells were warmed,
     * how many failed. The wall-clock budget (`cache.warm_budget_s`) bounds it,
     * the route is throttled, and per-cell failures are isolated by the warmer
     * — so the worst case is a slow-but-bounded response reporting failures,
     * never a hung request.
     */
    public function warmDashboard(Request $request, string $dashboard): JsonResponse
    {
        $model = $this->dashboard($request, $dashboard);

        $budget = max(1, (int) config('mad-dash.cache.warm_budget_s', 120));
        $result = $this->warmer->warm($model, microtime(true) + $budget);

        $model->forceFill(['cache_warmed_at' => now()])->saveQuietly();

        return $this->ok($result + ['warmedAt' => $model->cache_warmed_at?->toIso8601String()]);
    }

    /**
     * The stored document for a PUT — `null` clears the level back to
     * "inherit".
     *
     * The `policy` KEY IS REQUIRED, and `present` is the rule that says so
     * without rejecting the explicit `null` that means "clear me". Treating an
     * ABSENT key as "clear" (the previous behaviour) turned a client typo —
     * `{polcy: …}` — into a silent 200 that disabled caching for everything
     * inheriting this level, with nothing in the response to hint at it. A
     * destructive default has to be typed out.
     *
     * @return array<string, mixed>|null
     */
    private function payload(Request $request, string $source): ?array
    {
        $request->validate(['policy' => ['present', 'nullable', 'array']]);

        $policy = $request->input('policy');

        if ($policy === null) {
            return null;
        }

        return CachePolicy::validate((array) $policy, $source)->toStorageArray();
    }

    /** Tenant + collection scoped; anything unreachable is a 404, never a 403. */
    private function dashboard(Request $request, string $ulid): Dashboard
    {
        return $this->access
            ->scopeByCollection(Dashboard::query(), $request->user())
            ->where('ulid', $ulid)
            ->firstOrFail();
    }

    /** Tenant + granular-permission scoped, same 404-not-403 discipline. */
    private function dataSource(Request $request, string $ulid): DataSource
    {
        return $this->access
            ->scopeDataSources(DataSource::query(), $request->user())
            ->where('ulid', $ulid)
            ->firstOrFail();
    }
}
