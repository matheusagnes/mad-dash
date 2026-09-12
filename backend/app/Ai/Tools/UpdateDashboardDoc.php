<?php

namespace App\Ai\Tools;

use App\Ai\ResourceSummary;
use App\Services\Dashboards\DashboardService;
use App\Services\Dashboards\LayoutDoc;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Ai\Tools\Request;
use Stringable;

/**
 * The dashboard draft write path: rename, replace the layout/filters
 * documents, or — the common case — append one widget to the grid.
 *
 * `addWidgetUlid` reproduces the placement the Studio's "add widget" button
 * uses (frontend/src/features/dashboards/lib/layout.ts): a half-width tile at
 * the bottom of the 12-column grid, alternating left/right column so tiles do
 * not all stack at x=0. Already-placed widgets are left untouched.
 */
class UpdateDashboardDoc extends StudioTool
{
    private const DEFAULT_W = 6;

    private const DEFAULT_H = 4;

    /** The domain whitelist — the same one HTTP validation enforces. */
    private const REFRESH_INTERVALS = DashboardService::REFRESH_INTERVALS;

    public function description(): Stringable|string
    {
        return 'Update a dashboard draft: rename it, append a widget to the grid (addWidgetUlid — the usual way to '
            .'put a widget on a dashboard), set the auto-refresh cadence, or REPLACE the whole layout/filters '
            .'document. `layout` is a JSON-encoded object {tabs: [{id, title}], items: [...]} where each item is '
            .'either {kind: "widget", widget, x (0-11), y, w (1-12), h, tabId?, bindings?} or '
            .'{kind: "text", id, x, y, w, h, tabId?, text (markdown, max 4000 chars), variant: "text"|"heading"}. '
            .'`tabs` may be empty (one implicit tab, no tab bar) and `tabId` must name a declared tab. A bare '
            .'JSON array of items is still accepted and is stored as a tab-less document. '
            .'`filters` is a JSON-encoded array of {key, label, type, ...}. Replacing means sending the complete '
            .'document — read the current one with get_dashboard first. Every referenced widget must exist.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'dashboardUlid' => $schema->string()->description('Ulid of the dashboard to update.')->required(),
            'name' => $schema->string(),
            'description' => $schema->string(),
            'addWidgetUlid' => $schema->string()->description(
                'Append this widget at the bottom of the grid (no-op when already placed). Ignored when `layout` is given.'
            ),
            'layout' => $schema->string()->description(
                'Complete replacement layout, JSON-encoded {tabs, items} object (a bare item array is also accepted).'
            ),
            'filters' => $schema->string()->description('Complete replacement filter definitions, JSON-encoded array.'),
            'refreshIntervalS' => $schema->integer()->description(
                'Viewer auto-refresh cadence in seconds. One of 30, 60, 300, 900, 1800; 0 turns it off.'
            ),
        ];
    }

    protected function run(Request $request): array
    {
        $dashboard = $this->dashboardQuery()
            ->where('ulid', (string) $this->arg($request, 'dashboardUlid'))
            ->firstOrFail();
        $this->access()->assertResourceEditable($this->toolUser(), $dashboard);

        $attributes = [];
        foreach (['name', 'description'] as $key) {
            if ($this->arg($request, $key) !== null) {
                $attributes[$key] = $this->arg($request, $key);
            }
        }

        if ($this->arg($request, 'layout') !== null) {
            $attributes['layout'] = $this->json($request, 'layout');
        } elseif (is_string($add = $this->arg($request, 'addWidgetUlid')) && $add !== '') {
            $attributes['layout'] = $this->appendWidget($dashboard->layout_json ?? [], $add);
        }

        if ($this->arg($request, 'filters') !== null) {
            $attributes['filters'] = $this->json($request, 'filters');
        }

        $refresh = $this->arg($request, 'refreshIntervalS');
        if ($refresh !== null) {
            // 0 (or anything off the whitelist) means "off" — the tool never
            // fails a whole update over a cadence the model guessed wrong.
            $refresh = (int) $refresh;
            $attributes['refreshIntervalS'] = in_array($refresh, self::REFRESH_INTERVALS, true) ? $refresh : null;
        }

        $dashboard = app(DashboardService::class)->update($dashboard, $attributes);

        return ['updated' => true, 'dashboard' => ResourceSummary::dashboard($dashboard, full: true)];
    }

    /**
     * Appends to the STORED shape (legacy list or {tabs, items}) and returns
     * it unchanged in kind — the sanitizer normalizes on the way to the
     * column. New items land on the FIRST tab (no tabId = first/implicit tab).
     *
     * @param  array<int|string, mixed>  $layout
     * @return array<int|string, mixed>
     */
    private function appendWidget(array $layout, string $widgetUlid): array
    {
        $items = LayoutDoc::items($layout);

        foreach ($items as $item) {
            if (($item['widget'] ?? null) === $widgetUlid) {
                return $layout;
            }
        }

        $maxY = 0;
        foreach ($items as $item) {
            $maxY = max($maxY, (int) ($item['y'] ?? 0) + (int) ($item['h'] ?? 0));
        }

        $items[] = [
            'kind' => 'widget',
            'widget' => $widgetUlid,
            'x' => (count($items) % 2) * self::DEFAULT_W,
            'y' => $maxY,
            'w' => self::DEFAULT_W,
            'h' => self::DEFAULT_H,
        ];

        return LayoutDoc::withItems($layout, $items);
    }
}
