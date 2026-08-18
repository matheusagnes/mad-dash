<?php

namespace App\Services\Embed;

use App\Models\Dashboard;
use App\Models\DashboardVersion;
use App\Services\Dashboards\DrillDownResolver;
use App\Services\PublicLinks\PublicScopeGuard;
use App\Support\EmbedContext;
use App\Support\PublicLinkContext;

/**
 * Builds an {@see EmbedAssistantScope} from a verified credential — the only
 * place in the product that may.
 *
 * Both channels resolve their snapshot through the SAME guard the render
 * endpoints use (EmbedScopeGuard / PublicScopeGuard), so the assistant can
 * never read a version the corresponding render endpoint would refuse: an
 * unpublished dashboard is refused here exactly as it is there, and a pinned
 * embed token keeps seeing its pinned version.
 *
 * The two channels differ in one place only, and deliberately:
 *
 *  - **embed**: `lockedParams` are the token's `params` claim (the host's
 *    row-level-security assertion about who is looking) and `allowedParams`
 *    the token's `allow` claim.
 *  - **public**: a public link asserts nothing about a viewer — it IS the
 *    public. There is nothing to lock, so `lockedParams` is empty and the
 *    adjustable set is the dashboard's own published filter keys, matching
 *    PublicWidgetRenderController exactly.
 */
class EmbedAssistantScopeFactory
{
    public function __construct(
        private readonly EmbedScopeGuard $embedGuard = new EmbedScopeGuard,
        private readonly PublicScopeGuard $publicGuard = new PublicScopeGuard,
    ) {}

    public function forEmbed(EmbedContext $context): EmbedAssistantScope
    {
        $version = $this->embedGuard->resolveVersion($context);

        return $this->build(
            EmbedAssistantScope::CHANNEL_EMBED,
            $context->organizationId,
            $context->dashboardId,
            $context->dashboardUlid,
            $version,
            lockedParams: $context->lockedParams,
            allowedParams: $context->allowedParams,
            rateKey: 'embed:'.$context->jti,
            subject: $context->subject,
        );
    }

    public function forPublicLink(PublicLinkContext $context): EmbedAssistantScope
    {
        $version = $this->publicGuard->resolveVersion($context);
        $snapshot = $version->snapshot ?? [];
        $filters = is_array($snapshot['filters'] ?? null) ? $snapshot['filters'] : [];

        $dashboardUlid = (string) Dashboard::query()
            ->whereKey($context->dashboardId)
            ->value('ulid');

        return $this->build(
            EmbedAssistantScope::CHANNEL_PUBLIC,
            $context->organizationId,
            $context->dashboardId,
            $dashboardUlid,
            $version,
            lockedParams: [],
            allowedParams: DrillDownResolver::filterKeys($filters),
            rateKey: 'public:'.$context->linkId,
            subject: null,
        );
    }

    /**
     * @param  array<string, mixed>  $lockedParams
     * @param  list<string>  $allowedParams
     */
    private function build(
        string $channel,
        int $organizationId,
        int $dashboardId,
        string $dashboardUlid,
        DashboardVersion $version,
        array $lockedParams,
        array $allowedParams,
        string $rateKey,
        ?string $subject,
    ): EmbedAssistantScope {
        $snapshot = $version->snapshot ?? [];

        $widgets = [];
        foreach (is_array($snapshot['widgets'] ?? null) ? $snapshot['widgets'] : [] as $ulid => $widget) {
            if (! is_string($ulid) || ! is_array($widget)) {
                continue;
            }
            $widgets[strtolower($ulid)] = [
                'name' => (string) ($widget['name'] ?? ''),
                'kind' => (string) ($widget['kind'] ?? ''),
            ];
        }

        return new EmbedAssistantScope(
            channel: $channel,
            organizationId: $organizationId,
            dashboardId: $dashboardId,
            dashboardUlid: $dashboardUlid,
            dashboardName: (string) ($snapshot['dashboard']['name'] ?? ''),
            version: $version,
            lockedParams: $lockedParams,
            allowedParams: array_values(array_filter($allowedParams, is_string(...))),
            filters: array_values(array_filter(
                is_array($snapshot['filters'] ?? null) ? $snapshot['filters'] : [],
                is_array(...),
            )),
            widgets: $widgets,
            rateKey: $rateKey,
            subject: $subject,
        );
    }
}
