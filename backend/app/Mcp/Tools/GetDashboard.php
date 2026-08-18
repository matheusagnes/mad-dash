<?php

namespace App\Mcp\Tools;

use App\Ai\ResourceSummary;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Mcp\Request;

/**
 * The DRAFT document — layout, filters, refresh cadence and the names of the
 * widgets it places. Read it before update_dashboard: that tool replaces the
 * layout wholesale, so editing blind loses cards.
 */
class GetDashboard extends McpTool
{
    public function description(): string
    {
        return 'One dashboard draft: layout {tabs, items}, filters, refresh cadence and the widgets it places. '
            .'ALWAYS read this before update_dashboard — the layout is replaced whole, not merged.';
    }

    public function schema(JsonSchema $schema): array
    {
        return ['dashboardUlid' => $schema->string()->required()];
    }

    protected function run(Request $request): array
    {
        $dashboard = $this->dashboardQuery()
            ->where('ulid', (string) $request->get('dashboardUlid'))
            ->firstOrFail();

        return ['dashboard' => ResourceSummary::dashboard($dashboard, full: true)];
    }
}
