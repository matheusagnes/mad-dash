<?php

namespace App\Services\Trash;

use App\Models\Collection;
use App\Models\Dashboard;
use App\Models\DashboardSubscription;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\NotificationChannel;
use App\Models\SqlSnippet;
use App\Models\Timeline;
use App\Models\TimelineEvent;
use App\Models\Widget;
use App\Models\WidgetAlert;
use Illuminate\Database\Eloquent\Model;

/**
 * The catalog of everything the trash can hold: one entry per soft-deleting
 * domain model, keyed by the SHORT TYPE that appears in the API path
 * (`/api/v1/trash/{type}/{ulid}`).
 *
 * The type keys are part of the public contract and deliberately do not echo
 * class names — `datasource`, not `data_source`; `snippet`, not `sql_snippet`
 * — so the URL reads the way the UI labels it. Adding a soft-deleting model
 * without adding it here means it silently becomes undeletable-from-the-user's
 * point of view again, which is the exact bug the trash exists to fix.
 *
 * `role` mirrors the role the DELETE endpoint of that resource requires:
 * restoring is the inverse of deleting, so it must not be easier. A viewer can
 * never restore anything.
 *
 * `label` is the SQL expression that produces a human name for the listing.
 * Two entries have no name of their own — an alert and a subscription are
 * settings ON something — so they borrow their parent's name through a
 * correlated subquery. That keeps the search box working uniformly across the
 * union instead of having two types that silently ignore it.
 */
final class TrashRegistry
{
    /**
     * @var array<string, array{model: class-string<Model>, table: string, role: string, label: string}>
     */
    private const MAP = [
        'dashboard' => [
            'model' => Dashboard::class,
            'table' => 'dashboards',
            'role' => 'admin',
            'label' => 'dashboards.name',
        ],
        'widget' => [
            'model' => Widget::class,
            'table' => 'widgets',
            'role' => 'editor',
            'label' => 'widgets.name',
        ],
        'dataset' => [
            'model' => Dataset::class,
            'table' => 'datasets',
            'role' => 'admin',
            'label' => 'datasets.name',
        ],
        'datasource' => [
            'model' => DataSource::class,
            'table' => 'data_sources',
            'role' => 'admin',
            'label' => 'data_sources.name',
        ],
        'collection' => [
            'model' => Collection::class,
            'table' => 'collections',
            'role' => 'admin',
            'label' => 'collections.name',
        ],
        'snippet' => [
            'model' => SqlSnippet::class,
            'table' => 'sql_snippets',
            'role' => 'editor',
            'label' => 'sql_snippets.name',
        ],
        'alert' => [
            'model' => WidgetAlert::class,
            'table' => 'widget_alerts',
            'role' => 'editor',
            'label' => '(select w.name from widgets w where w.id = widget_alerts.widget_id)',
        ],
        'subscription' => [
            'model' => DashboardSubscription::class,
            'table' => 'dashboard_subscriptions',
            'role' => 'editor',
            'label' => '(select d.name from dashboards d where d.id = dashboard_subscriptions.dashboard_id)',
        ],
        'channel' => [
            'model' => NotificationChannel::class,
            'table' => 'notification_channels',
            'role' => 'admin',
            'label' => 'notification_channels.name',
        ],
        'timeline' => [
            'model' => Timeline::class,
            'table' => 'timelines',
            'role' => 'editor',
            'label' => 'timelines.name',
        ],
        'event' => [
            'model' => TimelineEvent::class,
            'table' => 'timeline_events',
            'role' => 'editor',
            'label' => 'timeline_events.title',
        ],
    ];

    /** @return list<string> every type key, in listing order */
    public static function types(): array
    {
        return array_keys(self::MAP);
    }

    public static function has(string $type): bool
    {
        return array_key_exists($type, self::MAP);
    }

    /** @return class-string<Model> */
    public static function model(string $type): string
    {
        return self::MAP[$type]['model'];
    }

    public static function table(string $type): string
    {
        return self::MAP[$type]['table'];
    }

    /** Minimum organization role allowed to restore this type. */
    public static function role(string $type): string
    {
        return self::MAP[$type]['role'];
    }

    /** SQL expression yielding the row's display name. */
    public static function label(string $type): string
    {
        return self::MAP[$type]['label'];
    }
}
