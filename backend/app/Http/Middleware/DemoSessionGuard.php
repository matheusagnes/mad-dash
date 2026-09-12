<?php

namespace App\Http\Middleware;

use App\Exceptions\ApiException;
use App\Models\DemoSession;
use App\Support\ErrorCodes;
use Closure;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\DB;
use Symfony\Component\HttpFoundation\Response;

/** Named-route allowlist for temporary visitors, after Sanctum authentication. */
class DemoSessionGuard
{
    private const PUBLIC_ROUTES = ['v1.demo.config', 'v1.demo.start', 'v1.health', 'v1.health.ready', 'v1.health.metrics'];

    // Explicit names, not prefixes: adding a feature never silently exposes it in the demo.
    private const ROUTES = [
        'v1.auth.me', 'v1.auth.logout', 'v1.demo.reset',
        'v1.organizations.current', 'v1.organizations.timezones',
        'v1.onboarding.show', 'v1.onboarding.start', 'v1.onboarding.skip', 'v1.onboarding.steps.complete',
        'v1.widgets.index', 'v1.widgets.store', 'v1.widgets.show', 'v1.widgets.update', 'v1.widgets.destroy', 'v1.widgets.preview', 'v1.widgets.render',
        'v1.datasets.index', 'v1.datasets.store', 'v1.datasets.show', 'v1.datasets.update', 'v1.datasets.preview', 'v1.datasets.probe', 'v1.datasets.field-values',
        'v1.datasets.materialization.show', 'v1.datasets.rollups.index',
        'v1.dashboards.index', 'v1.dashboards.store', 'v1.dashboards.show', 'v1.dashboards.update', 'v1.dashboards.publish',
        'v1.dashboards.versions.index', 'v1.dashboards.versions.show', 'v1.dashboards.versions.rollback',
        'v1.datasources.index', 'v1.datasources.show', 'v1.datasources.schema', 'v1.datasources.query',
        'v1.browse.datasources', 'v1.browse.tables', 'v1.browse.tables.preview', 'v1.browse.tables.profile',
        'v1.browse.models.store', 'v1.browse.xray.store', 'v1.browse.xray.show', 'v1.browse.xray.destroy',
        'v1.browse.business-kits.fields', 'v1.browse.business-kits.preview', 'v1.browse.business-kits.store',
        'v1.collections.index', 'v1.collections.show', 'v1.collections.store', 'v1.collections.update',
        'v1.search', 'v1.governance.home', 'v1.governance.favorites.index', 'v1.governance.favorites.store', 'v1.governance.favorites.destroy',
        'v1.governance.recents.index', 'v1.governance.pins.index', 'v1.governance.verifications.show',
        'v1.timelines.index', 'v1.timelines.events.index', 'v1.timelines.show',
        'v1.snippets.index', 'v1.snippets.show',
        'v1.lineage.graph', 'v1.lineage.impact', 'v1.lineage.counts', 'v1.lineage.overview', 'v1.lineage.datasets.usage',
        'v1.cache.organization.show', 'v1.cache.datasources.show', 'v1.cache.dashboards.show',
        'v1.metadata.show', 'v1.metadata.tables', 'v1.metadata.columns',
    ];

    public function handle(Request $request, Closure $next): Response
    {
        $user = $request->user();
        if (! config('demo.enabled') && $user?->demo_expires_at === null) {
            return $next($request);
        }
        $route = $request->route()?->getName();
        if (in_array($route, self::PUBLIC_ROUTES, true)) {
            return $next($request);
        }
        if (! config('demo.enabled') || ! $user || $user->demo_expires_at === null || $user->demo_expires_at->isPast()) {
            throw new ApiException(ErrorCodes::AUTH_UNAUTHENTICATED, 'Start a new demonstration session.', 401, ['reason' => 'demo_expired']);
        }
        $session = DemoSession::where('user_id', $user->id)->first();
        if (! $session || $session->expires_at->isPast() || $session->organization_id !== $user->current_organization_id) {
            throw new ApiException(ErrorCodes::AUTH_UNAUTHENTICATED, 'Start a new demonstration session.', 401, ['reason' => 'demo_expired']);
        }
        if (! in_array($route, self::ROUTES, true)) {
            throw new ApiException(ErrorCodes::AUTH_FORBIDDEN, 'This action is available in your own installation. The demo uses sample data only.', 403, ['reason' => 'demo_action_unavailable']);
        }
        if (strlen($request->getContent()) > 262144) {
            throw new ApiException(ErrorCodes::REQUEST_MALFORMED, 'This example is too large for the demonstration.', 413, ['reason' => 'demo_limit']);
        }
        $request->attributes->set('demoSession', $session);
        if ($request->isMethodSafe() || in_array($route, ['v1.demo.reset', 'v1.auth.logout'], true)) {
            return $next($request);
        }

        // Keep the content budget atomic, including kits that create several objects.
        return DB::transaction(function () use ($request, $next, $session) {
            $locked = DemoSession::lockForUpdate()->find($session->id);
            if (! $locked || $locked->expires_at->isPast()) {
                throw new ApiException(ErrorCodes::AUTH_UNAUTHENTICATED, 'Start a new demonstration session.', 401, ['reason' => 'demo_expired']);
            }
            $response = $next($request);
            foreach (['widgets' => 30, 'datasets' => 15, 'dashboards' => 10, 'collections' => 10, 'dashboard_versions' => 30] as $table => $maximum) {
                $query = DB::table($table);
                if ($table === 'dashboard_versions') {
                    $query->whereIn('dashboard_id', DB::table('dashboards')->where('organization_id', $session->organization_id)->select('id'));
                } else {
                    $query->where('organization_id', $session->organization_id);
                }
                if ($query->count() > $maximum) {
                    throw new ApiException(ErrorCodes::REQUEST_MALFORMED, 'This session reached its example limit. Restart the demonstration to continue.', 422, ['reason' => 'demo_limit']);
                }
            }

            return $response;
        });
    }
}
