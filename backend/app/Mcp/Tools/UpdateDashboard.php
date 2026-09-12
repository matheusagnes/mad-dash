<?php

namespace App\Mcp\Tools;

use App\Ai\ResourceSummary;
use App\Services\Dashboards\DashboardService;
use App\Services\Dashboards\LayoutDoc;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Mcp\Request;

/**
 * Edits the dashboard DRAFT: name, the grid, the global filters, the refresh
 * cadence.
 *
 * `layout` and `filters` REPLACE their documents wholesale — read the current
 * one with get_dashboard, edit it, send it whole. For the common case of
 * "put this widget somewhere sensible" there is `addWidgetUlid`, which appends
 * at the bottom without the agent having to compute geometry.
 */
class UpdateDashboard extends McpTool
{
    private const DEFAULT_W = 6;

    private const DEFAULT_H = 4;

    public static function minimumRole(): string
    {
        return 'editor';
    }

    public function description(): string
    {
        return 'Update a dashboard draft. `layout` and `filters` REPLACE the whole document — '
            .'read it with get_dashboard first. To just place one widget, pass addWidgetUlid instead: '
            .'it lands BELOW everything already placed, alternating between the left and right half '
            .'of the 12-column grid (w:6, h:4), so repeated calls build a two-column stack. '
            .'See mad-dash://reference/dashboard-layout.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'dashboardUlid' => $schema->string()->required(),
            'name' => $schema->string(),
            'description' => $schema->string(),
            'addWidgetUlid' => $schema->string()->description(
                'Place this widget below the existing ones, alternating left/right half (no-op when '
                .'already placed). Ignored when `layout` is given.'
            ),
            'layout' => $schema->object()->description('Complete replacement {tabs, items} document.'),
            'filters' => $schema->array()->description('Complete replacement list of global filter definitions.'),
            'refreshIntervalS' => $schema->integer()->description(
                'Viewer auto-refresh: 30, 60, 300, 900 or 1800 seconds; 0 turns it off.'
            ),
        ];
    }

    protected function run(Request $request): array
    {
        $dashboard = $this->dashboardQuery()
            ->where('ulid', (string) $request->get('dashboardUlid'))
            ->firstOrFail();
        $this->access()->assertResourceEditable($this->toolUser(), $dashboard);

        $attributes = [];
        foreach (['name', 'description'] as $key) {
            if ($request->get($key) !== null) {
                $attributes[$key] = $request->get($key);
            }
        }

        if ($request->get('layout') !== null) {
            $attributes['layout'] = $this->doc($request, 'layout');
        } elseif (is_string($add = $request->get('addWidgetUlid')) && $add !== '') {
            $attributes['layout'] = $this->appendWidget($dashboard->layout_json ?? [], $add);
        }

        if ($request->get('filters') !== null) {
            $attributes['filters'] = $this->doc($request, 'filters');
        }

        $refresh = $request->get('refreshIntervalS');
        if ($refresh !== null) {
            // Anything off the whitelist means "off" — never fail a whole
            // update over a cadence the agent guessed wrong.
            $refresh = (int) $refresh;
            $attributes['refreshIntervalS'] = in_array($refresh, DashboardService::REFRESH_INTERVALS, true)
                ? $refresh
                : null;
        }

        $dashboard = app(DashboardService::class)->update($dashboard, $attributes);

        return ['updated' => true, 'dashboard' => ResourceSummary::dashboard($dashboard, full: true)];
    }

    /**
     * Place one widget below everything already placed, alternating between the
     * left and right half of the grid so repeated calls build two columns
     * rather than one tall stack. Idempotent: a widget already on the grid is
     * left where the human put it.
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
