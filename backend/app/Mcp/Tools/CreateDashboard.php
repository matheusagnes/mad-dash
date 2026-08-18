<?php

namespace App\Mcp\Tools;

use App\Ai\ResourceSummary;
use App\Services\Dashboards\DashboardService;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Mcp\Request;

/** An empty dashboard draft. Place widgets on it with update_dashboard. */
class CreateDashboard extends McpTool
{
    public static function minimumRole(): string
    {
        return 'editor';
    }

    public function description(): string
    {
        return 'Create an empty dashboard draft. Nothing is visible to viewers until publish_dashboard.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'name' => $schema->string()->required(),
            'description' => $schema->string(),
        ];
    }

    protected function run(Request $request): array
    {
        $dashboard = app(DashboardService::class)->create([
            'name' => (string) $request->get('name'),
            'description' => $request->get('description'),
        ], $this->toolUser()->id);

        return ['created' => true, 'dashboard' => ResourceSummary::dashboard($dashboard, full: true)];
    }
}
