<?php

namespace App\Http\Controllers\Api\Embed;

use App\Http\Controllers\ApiController;
use App\Models\Dashboard;
use App\Models\Organization;
use App\Models\UsageEvent;
use App\Services\Dashboards\LayoutDoc;
use App\Services\Embed\EmbedScopeGuard;
use App\Services\Usage\UsageRecorder;
use App\Support\EmbedContext;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

/**
 * GET /api/embed/v1/dashboards/{ulid}
 *
 * The embed bootstrap document, read from the token's pinned (or published,
 * for latest-following tokens) snapshot ONLY: dashboard name, layout (with
 * bindings), filter definitions and per-widget metadata {ulid, name, kind}.
 * Widget SPECS, dataset definitions and anything connection-shaped never
 * leave the server on this channel. Filters whose key is locked by the token
 * carry `locked: true` so the embed UI renders them read-only; meta.allow
 * lists the adjustable param keys.
 */
class EmbedDashboardController extends ApiController
{
    public function __construct(
        private readonly EmbedScopeGuard $guard,
        private readonly UsageRecorder $usage,
    ) {}

    public function show(Request $request, string $dashboard): JsonResponse
    {
        /** @var EmbedContext $context */
        $context = $request->attributes->get('embedContext');

        $version = $this->guard->resolveVersion($context);
        $snapshot = $version->snapshot ?? [];

        $locked = array_keys($context->lockedParams);
        $filters = array_map(function ($filter) use ($locked) {
            if (is_array($filter) && in_array($filter['key'] ?? null, $locked, true)) {
                $filter['locked'] = true;
            }

            return $filter;
        }, is_array($snapshot['filters'] ?? null) ? $snapshot['filters'] : []);

        $widgets = [];
        foreach (is_array($snapshot['widgets'] ?? null) ? $snapshot['widgets'] : [] as $ulid => $widget) {
            $widgets[] = [
                'ulid' => $ulid,
                'name' => $widget['name'] ?? '',
                'kind' => $widget['kind'] ?? '',
            ];
        }

        // The live dashboard row, read unscoped exactly like the tenant
        // context is derived — the token IS the authorization here. It carries
        // the refresh cadence below AND is the usage subject, so the row is
        // fetched once instead of plucking a single column.
        $live = Dashboard::query()
            ->withoutGlobalScope('organization')
            ->whereKey($context->dashboardId)
            ->first();

        // Embed `dashboard_view`: no studio user exists on this channel, so
        // the row lands with `user_id` null and the token's jti as the
        // breadcrumb — which is also what separates two embed viewers in the
        // dedupe window.
        if ($live !== null) {
            $this->usage->record(
                UsageEvent::KIND_DASHBOARD_VIEW,
                $live,
                UsageEvent::CHANNEL_EMBED,
                null,
                ['jti' => $context->jti],
            );
        }

        return $this->ok(
            [
                'ulid' => $context->dashboardUlid,
                'name' => $snapshot['dashboard']['name'] ?? '',
                'description' => $snapshot['dashboard']['description'] ?? null,
                'version' => (int) $version->version,
                // Frozen snapshots keep whichever shape they were written
                // in; the CHANNEL answers one — see LayoutDoc::normalize.
                'layout' => LayoutDoc::normalize($snapshot['layout'] ?? null),
                'filters' => $filters,
                'widgets' => $widgets,
                // Live dashboard setting (never frozen): the host embed honors
                // the cadence the owner picked today, not at publish time.
                'refreshIntervalS' => $live?->refresh_interval_s,
                // The language the WORKSPACE publishes in, or null when it
                // never chose one. The HOST still wins (host:init.locale is an
                // explicit decision by whoever embedded the iframe); this is
                // what the iframe falls back to instead of the reader's
                // browser, so a pt-BR dashboard stays pt-BR.
                'locale' => Organization::query()->whereKey($context->organizationId)->first()?->locale(),
            ],
            [
                'allow' => $context->allowedParams,
                // Whether the embedded assistant may be used with THIS token.
                // The iframe only downloads its (lazy) chunk when this is true,
                // so a host that never enables it pays nothing for it.
                'ai' => $context->aiEnabled && (bool) config('mad-dash.ai.embed.enabled', true),
            ],
        );
    }
}
