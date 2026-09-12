<?php

namespace App\Mcp\Tools;

use App\Models\PublicLink;
use App\Services\Access\ExternalSnapshotAccess;
use App\Services\Dashboards\DashboardPublisher;
use App\Services\Dashboards\VersionSnapshotter;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Mcp\Request;

/**
 * "Give me a link I can open." — the last step of a build, in one call.
 *
 * A public link only serves a PUBLISHED version, so an agent that just built a
 * dashboard would otherwise hit 409 dashboard.not_published and have to work
 * out that publish comes first. This publishes when needed and hands back the
 * URL, because that is what the human asked for.
 *
 * Idempotent: one active link per dashboard, so calling twice returns the same
 * URL rather than rotating it.
 */
class ShareDashboard extends McpTool
{
    public static function minimumRole(): string
    {
        return 'editor';
    }

    public function description(): string
    {
        return 'Get a shareable, no-login URL for a dashboard — publishing it first if it has unpublished '
            .'changes. This is the "send me a test link" tool. Returns the same link on repeat calls; '
            .'The link NEVER expires and needs no login — it lives until revoke_public_link kills it, '
            .'which mints a different one next time.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'dashboardUlid' => $schema->string()->required(),
            'publishIfNeeded' => $schema->boolean()->description(
                'Publish the current draft first when it has never been published. Default true.'
            ),
        ];
    }

    protected function run(Request $request): array
    {
        $dashboard = $this->dashboardQuery()
            ->where('ulid', (string) $request->get('dashboardUlid'))
            ->firstOrFail();
        $this->access()->assertResourceEditable($this->toolUser(), $dashboard);

        $published = false;
        if ($dashboard->published_version_id === null && $request->get('publishIfNeeded') !== false) {
            app(ExternalSnapshotAccess::class)->assertSnapshot(app(VersionSnapshotter::class)->snapshot($dashboard),
                (int) $dashboard->organization_id);
            app(DashboardPublisher::class)->publish($dashboard, 'Published for sharing', $this->toolUser());
            $dashboard->refresh();
            $published = true;
        }

        if ($dashboard->published_version_id === null) {
            $this->fail('This dashboard has no published version; publish it first.', 'dashboardUlid');
        }

        $version = $dashboard->versions()->whereKey($dashboard->published_version_id)->firstOrFail();
        app(ExternalSnapshotAccess::class)->assertSnapshot($version->snapshot ?? [], (int) $dashboard->organization_id);

        $link = $dashboard->publicLinks()->whereNull('revoked_at')->where('enabled', true)->first()
            ?? PublicLink::create([
                'organization_id' => $dashboard->organization_id,
                'dashboard_id' => $dashboard->id,
                'token' => PublicLink::mintToken(),
                'enabled' => true,
                'created_by' => $this->toolUser()->id,
            ]);

        return [
            'url' => $link->toApiArray()['url'],
            'publishedNow' => $published,
            'dashboardUlid' => $dashboard->ulid,
        ];
    }
}
