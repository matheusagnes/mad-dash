<?php

namespace App\Services\Timelines;

use App\Models\Timeline;
use App\Support\TenantContext;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\DB;

/**
 * The read side of timelines: ONE batched lookup per render that yields every
 * event this organization could possibly draw, which the annotator then slices
 * per widget in PHP.
 *
 * THE COST MODEL, which is the whole design:
 *
 *  - No timelines ever created → `organizations.timelines_epoch` is null. The
 *    organization row is already in the request's TenantContext, so this
 *    method answers with ZERO queries. A fresh install pays literally nothing
 *    for a feature it does not use. (`RenderQueryCountTest` pins this.)
 *  - Timelines exist → the organization's whole live event index is read ONCE
 *    (a single join, bounded by `timelines.max_events`) and cached under
 *    (organization, epoch). Every write bumps the epoch, so the cache is
 *    invalidated by construction and never has to be forgotten by hand.
 *  - Within one render the result is memoized per instance, so a dashboard
 *    card with six series still performs one lookup, never one per series.
 *
 * Events are commentary, not data, so they are resolved OUTSIDE the render
 * result cache (WidgetRenderer annotates the payload after the cache read).
 * A published dashboard therefore shows the events that exist NOW — see
 * docs/timelines.md.
 */
class TimelineEventResolver
{
    /**
     * The organization's event index, memoized for this instance.
     *
     * @var array{epoch: int, events: list<array<string, mixed>>}|null
     */
    private ?array $index = null;

    /** Per-dashboard timeline selection, memoized: dashboard id => ulid list|null. */
    private array $selections = [];

    /**
     * Every event that may be drawn for one render, newest bucket last.
     *
     * @param  int|null  $dashboardId  the dashboard the render is scoped to (null = standalone)
     * @param  int|null  $datasetId  the widget's dataset, when it has one
     * @return list<array{ulid: string, title: string, description: ?string, occurredAt: string,
     *                    allDay: bool, icon: string, color: string, timeline: string, timelineUlid: string}>
     */
    public function forRender(?int $dashboardId, ?int $datasetId): array
    {
        $index = $this->index();

        if ($index === []) {
            return [];
        }

        $selected = $dashboardId === null ? null : $this->selection($dashboardId);

        return array_values(array_filter($index, function (array $event) use ($dashboardId, $datasetId, $selected): bool {
            // Scope: org-wide always applies; a dashboard/dataset timeline only
            // applies to ITS dashboard/dataset.
            $scopeOk = match (true) {
                $event['dashboardId'] !== null => $event['dashboardId'] === $dashboardId,
                $event['datasetId'] !== null => $event['datasetId'] === $datasetId,
                default => true,
            };

            if (! $scopeOk) {
                return false;
            }

            // The per-dashboard toggle: null = every applicable timeline (the
            // default, so a new dashboard needs no setup), a list = only those,
            // an empty list = none.
            return $selected === null || in_array($event['timelineUlid'], $selected, true);
        }));
    }

    /** True when this organization has never created a timeline — the free path. */
    public function isEmpty(): bool
    {
        return $this->epoch() === null;
    }

    /** Drops the memoized index (tests, long-running workers). */
    public function flush(): void
    {
        $this->index = null;
        $this->selections = [];
    }

    /**
     * The organization's live event index.
     *
     * @return list<array<string, mixed>>
     */
    private function index(): array
    {
        $epoch = $this->epoch();

        if ($epoch === null) {
            return [];
        }

        if ($this->index !== null && $this->index['epoch'] === $epoch) {
            return $this->index['events'];
        }

        $organizationId = app(TenantContext::class)->organizationId();

        if ($organizationId === null) {
            return [];
        }

        $ttl = max(0, (int) config('mad-dash.timelines.cache_ttl', 300));
        $key = "md:timelines:{$organizationId}:{$epoch}";

        $events = $ttl === 0
            ? $this->load($organizationId)
            : Cache::remember($key, $ttl, fn () => $this->load($organizationId));

        $this->index = ['epoch' => $epoch, 'events' => $events];

        return $events;
    }

    /**
     * ONE query: every non-archived, non-deleted event of the organization
     * with the timeline fields the marker needs, oldest first and capped.
     *
     * @return list<array<string, mixed>>
     */
    private function load(int $organizationId): array
    {
        $max = max(1, (int) config('mad-dash.timelines.max_events', 5000));

        $rows = DB::table('timeline_events as e')
            ->join('timelines as t', 't.id', '=', 'e.timeline_id')
            ->where('e.organization_id', $organizationId)
            ->whereNull('e.deleted_at')
            ->whereNull('t.deleted_at')
            ->where('t.archived', false)
            ->orderBy('e.occurred_at')
            ->orderBy('e.id')
            ->limit($max)
            ->get([
                'e.ulid as ulid',
                'e.title as title',
                'e.description as description',
                'e.occurred_at as occurred_at',
                'e.all_day as all_day',
                'e.icon as icon',
                'e.color as color',
                't.ulid as timeline_ulid',
                't.name as timeline_name',
                't.icon as timeline_icon',
                't.color as timeline_color',
                't.dashboard_id as dashboard_id',
                't.dataset_id as dataset_id',
            ]);

        return $rows->map(fn (object $row): array => [
            'ulid' => (string) $row->ulid,
            'title' => (string) $row->title,
            'description' => $row->description === null ? null : (string) $row->description,
            'occurredAt' => (string) $row->occurred_at,
            'allDay' => (bool) $row->all_day,
            // Per-event overrides fall back to the timeline's look — the point
            // of a timeline is that its markers are recognizable as a set.
            'icon' => (string) ($row->icon ?: $row->timeline_icon ?: Timeline::DEFAULT_ICON),
            'color' => (string) ($row->color ?: $row->timeline_color ?: Timeline::DEFAULT_COLOR),
            'timeline' => (string) $row->timeline_name,
            'timelineUlid' => (string) $row->timeline_ulid,
            'dashboardId' => $row->dashboard_id === null ? null : (int) $row->dashboard_id,
            'datasetId' => $row->dataset_id === null ? null : (int) $row->dataset_id,
        ])->all();
    }

    /**
     * The dashboard's timeline selection: a list of timeline ulids, or null
     * for "every timeline that applies". Memoized, and only ever reached when
     * the organization actually has events.
     *
     * @return list<string>|null
     */
    private function selection(int $dashboardId): ?array
    {
        if (array_key_exists($dashboardId, $this->selections)) {
            return $this->selections[$dashboardId];
        }

        $raw = DB::table('dashboards')->where('id', $dashboardId)->value('timelines_json');
        $decoded = is_string($raw) ? json_decode($raw, true) : $raw;

        $this->selections[$dashboardId] = is_array($decoded)
            ? array_values(array_filter($decoded, 'is_string'))
            : null;

        return $this->selections[$dashboardId];
    }

    /** The organization's timeline epoch, read off the row already in memory. */
    private function epoch(): ?int
    {
        $epoch = app(TenantContext::class)->organization()?->timelines_epoch;

        return $epoch === null ? null : (int) $epoch;
    }
}
