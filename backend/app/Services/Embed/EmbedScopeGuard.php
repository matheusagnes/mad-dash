<?php

namespace App\Services\Embed;

use App\Exceptions\ApiException;
use App\Models\Dashboard;
use App\Models\DashboardVersion;
use App\Services\Access\ExternalSnapshotAccess;
use App\Services\Dashboards\LayoutDoc;
use App\Support\EmbedContext;
use App\Support\ErrorCodes;

/**
 * Scope enforcement for the embed channel: an embed token grants access to
 * ONE dashboard snapshot and nothing else.
 *
 * resolveVersion() picks the snapshot the token sees — the pinned version, or
 * the current published pointer for latest-following tokens.
 * assertWidgetInScope() then only admits widgets that appear in that
 * snapshot's LAYOUT — enumerating other widget ulids (even same-org ones) is
 * a hard 403 embed.widget_out_of_scope.
 */
class EmbedScopeGuard
{
    public function resolveVersion(EmbedContext $context): DashboardVersion
    {
        $versionId = $context->versionId;

        if ($versionId === null) {
            // Follow-latest token: read the published pointer NOW.
            $versionId = Dashboard::query()
                ->whereKey($context->dashboardId)
                ->value('published_version_id');
        }

        $version = $versionId === null ? null : DashboardVersion::query()
            ->where('dashboard_id', $context->dashboardId)
            ->whereKey($versionId)
            ->first();

        if ($version === null) {
            throw new ApiException(
                ErrorCodes::DASHBOARD_NOT_PUBLISHED,
                'This dashboard has no published version.',
                409,
            );
        }

        app(ExternalSnapshotAccess::class)->assertSnapshot($version->snapshot ?? [], $context->organizationId);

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

        throw new ApiException(
            ErrorCodes::EMBED_WIDGET_OUT_OF_SCOPE,
            'The widget is not part of the embedded dashboard.',
            403,
        );
    }
}
