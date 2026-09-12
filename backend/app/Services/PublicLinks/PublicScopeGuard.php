<?php

namespace App\Services\PublicLinks;

use App\Exceptions\ApiException;
use App\Models\Dashboard;
use App\Models\DashboardVersion;
use App\Services\Access\ExternalSnapshotAccess;
use App\Services\Dashboards\LayoutDoc;
use App\Services\Embed\EmbedScopeGuard;
use App\Support\ErrorCodes;
use App\Support\PublicLinkContext;

/**
 * Scope enforcement for the public channel — the twin of
 * {@see EmbedScopeGuard}, with two deliberate differences:
 *
 *  1. There is no version PIN. A public link always follows the published
 *     pointer, so what the world sees is whatever the org published last.
 *  2. Every refusal is a 404, not a 409/403. The embed channel talks to a
 *     developer integrating an iframe and can afford to say "not published";
 *     a public URL talks to a stranger, so an unpublished dashboard and an
 *     unknown widget are both simply "not found".
 *
 * assertWidgetInScope() admits only widgets that appear in the published
 * snapshot's LAYOUT: possessing the link never becomes a licence to enumerate
 * the organization's other widget ulids.
 */
class PublicScopeGuard
{
    public function resolveVersion(PublicLinkContext $context): DashboardVersion
    {
        $versionId = Dashboard::query()
            ->whereKey($context->dashboardId)
            ->value('published_version_id');

        $version = $versionId === null ? null : DashboardVersion::query()
            ->where('dashboard_id', $context->dashboardId)
            ->whereKey($versionId)
            ->first();

        if ($version === null) {
            throw $this->notFound();
        }

        try {
            app(ExternalSnapshotAccess::class)->assertSnapshot($version->snapshot ?? [], $context->organizationId);
        } catch (ApiException) {
            throw $this->notFound();
        }

        return $version;
    }

    public function assertWidgetInScope(DashboardVersion $version, string $widgetUlid): void
    {
        $snapshot = $version->snapshot ?? [];

        // Both layout shapes are read (legacy list and {tabs, items}) — an old
        // snapshot must keep admitting its widgets forever. Text/heading cards
        // reference no widget and can never widen the scope.
        foreach (LayoutDoc::widgetItems($snapshot['layout'] ?? []) as $item) {
            if (($item['widget'] ?? null) === $widgetUlid) {
                return;
            }
        }

        throw $this->notFound();
    }

    private function notFound(): ApiException
    {
        return new ApiException(ErrorCodes::RESOURCE_NOT_FOUND, 'Not found.', 404);
    }
}
