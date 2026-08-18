<?php

namespace App\Http\Controllers\Api\PublicLink;

use App\Http\Controllers\ApiController;
use App\Models\Dashboard;
use App\Models\Organization;
use App\Models\UsageEvent;
use App\Services\Dashboards\LayoutDoc;
use App\Services\PublicLinks\PublicScopeGuard;
use App\Services\Usage\UsageRecorder;
use App\Support\PublicLinkContext;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

/**
 * GET /api/public/v1/dashboards/{token}
 *
 * The public bootstrap document, read from the CURRENT PUBLISHED snapshot
 * only: dashboard name, layout (with bindings), filter definitions and
 * per-widget metadata {ulid, name, kind}. Widget SPECS, dataset definitions
 * and anything connection-shaped never leave the server on this channel —
 * exactly as on the embed channel.
 *
 * The dashboard's own ulid is deliberately absent: the public page addresses
 * everything by token, so there is no reason to publish an internal id that
 * the studio channel also keys on.
 */
class PublicDashboardController extends ApiController
{
    public function __construct(
        private readonly PublicScopeGuard $guard,
        private readonly UsageRecorder $usage,
    ) {}

    public function show(Request $request, string $token): JsonResponse
    {
        /** @var PublicLinkContext $context */
        $context = $request->attributes->get('publicLinkContext');

        $version = $this->guard->resolveVersion($context);
        $snapshot = $version->snapshot ?? [];

        $widgets = [];
        foreach (is_array($snapshot['widgets'] ?? null) ? $snapshot['widgets'] : [] as $ulid => $widget) {
            $widgets[] = [
                'ulid' => $ulid,
                'name' => $widget['name'] ?? '',
                'kind' => $widget['kind'] ?? '',
            ];
        }

        // Read once: this row is both the live refresh cadence below and the
        // usage subject. PublicLinkAuth already primed the tenant context
        // from the link, so the ordinary organization scope applies.
        $live = Dashboard::query()->whereKey($context->dashboardId)->first();

        // Public `dashboard_view`: anonymous by definition — `user_id` stays
        // null and the link row id (never the token, which IS the credential)
        // is the breadcrumb and the dedupe actor.
        if ($live !== null) {
            $this->usage->record(
                UsageEvent::KIND_DASHBOARD_VIEW,
                $live,
                UsageEvent::CHANNEL_PUBLIC,
                null,
                ['linkId' => $context->linkId],
            );
        }

        return $this->ok([
            'name' => $snapshot['dashboard']['name'] ?? '',
            'description' => $snapshot['dashboard']['description'] ?? null,
            'version' => (int) $version->version,
            // Frozen snapshots keep whichever shape they were written in;
            // the CHANNEL answers one — see LayoutDoc::normalize.
            'layout' => LayoutDoc::normalize($snapshot['layout'] ?? null),
            'filters' => is_array($snapshot['filters'] ?? null) ? $snapshot['filters'] : [],
            'widgets' => $widgets,
            // Live dashboard setting (never frozen): the public page honors the
            // cadence the owner picked today, not at publish time.
            'refreshIntervalS' => $live?->refresh_interval_s,
            // The language the WORKSPACE publishes in, or null when it never
            // chose one. A published link has an author, not a reader: a
            // pt-BR dashboard shared with an English-locale visitor must not
            // relabel itself "Export PDF" around numbers nobody translated.
            // Null hands the decision back to the visitor's browser.
            'locale' => Organization::query()->whereKey($context->organizationId)->first()?->locale(),
        ], [
            // Whether the assistant may be used on THIS link. The public page
            // only downloads its (lazy) chunk when this is true.
            'ai' => $context->aiEnabled && (bool) config('mad-dash.ai.embed.enabled', true),
        ]);
    }
}
