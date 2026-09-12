<?php

namespace App\Services\Embed;

use App\Exceptions\ApiException;
use App\Models\Dashboard;
use App\Models\DashboardVersion;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\User;
use App\Models\Widget;
use App\Services\Access\AccessPolicy;
use App\Services\Access\ExternalSnapshotAccess;
use App\Services\Dashboards\LayoutDoc;
use App\Support\ErrorCodes;

/** Authorize the published graph that an embed token will delegate. */
class PublishedEmbedAccess
{
    public function __construct(private readonly AccessPolicy $access) {}

    public function resolve(Dashboard $dashboard, User $user): DashboardVersion
    {
        $this->access->assertItemVisible($user, $dashboard);
        $version = $dashboard->versions()->whereKey($dashboard->published_version_id)->first();
        if ($version === null) {
            throw new ApiException(ErrorCodes::DASHBOARD_NOT_PUBLISHED, 'Publish the dashboard before issuing embed tokens.', 409);
        }

        $snapshot = $version->snapshot;
        app(ExternalSnapshotAccess::class)->assertSnapshot($snapshot, (int) $dashboard->organization_id);
        foreach (LayoutDoc::widgetItems($snapshot['layout'] ?? []) as $item) {
            $widget = Widget::query()->where('ulid', $item['widget'])->firstOrFail();
            $this->access->assertItemVisible($user, $widget);
            $entry = $snapshot['widgets'][$widget->ulid] ?? [];
            // The draft may now point elsewhere. Authorize the connection
            // frozen into this publication, which is what the embed executes.
            $source = DataSource::query()->where('ulid', $entry['dataSource'] ?? '')->firstOrFail();
            $this->access->assertDataSourceVisible($user, $source);
            if (is_string($entry['dataset'] ?? null)) {
                $dataset = Dataset::query()->where('ulid', $entry['dataset'])->firstOrFail();
                $this->access->assertItemVisible($user, $dataset);
            }
        }

        return $version;
    }
}
