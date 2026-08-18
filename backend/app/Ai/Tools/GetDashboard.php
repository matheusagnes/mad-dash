<?php

namespace App\Ai\Tools;

use App\Ai\ResourceSummary;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Ai\Tools\Request;
use Stringable;

/**
 * One dashboard draft with its layout, filters and the names of the widgets
 * it places (the layout only stores ulids, which say nothing on their own).
 */
class GetDashboard extends StudioTool
{
    public function description(): Stringable|string
    {
        return 'Read one dashboard draft: its grid layout (12 columns; a {tabs, items} document whose items are '
            .'{kind: "widget", widget, x, y, w, h, tabId?, bindings?} or '
            .'{kind: "text", id, x, y, w, h, tabId?, text, variant} — older dashboards store a bare item array '
            .'instead, which means one implicit tab), its global filters, its auto-refresh cadence and the name of '
            .'every placed widget. '
            .'Read it before update_dashboard_doc so you edit the stored layout instead of replacing it blindly.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'dashboardUlid' => $schema->string()->description('Ulid of the dashboard.')->required(),
        ];
    }

    protected function run(Request $request): array
    {
        $dashboard = $this->dashboardQuery()
            ->where('ulid', (string) $this->arg($request, 'dashboardUlid'))
            ->firstOrFail();

        $names = $this->widgetQuery()
            ->whereIn('ulid', $dashboard->widgetUlids())
            ->pluck('name', 'ulid')
            ->all();

        return [
            'dashboard' => ResourceSummary::dashboard($dashboard, full: true) + ['widgetNames' => $names],
        ];
    }
}
