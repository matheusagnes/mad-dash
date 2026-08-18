<?php

namespace App\Ai\Tools;

use App\Ai\ResourceSummary;
use App\Services\Dashboards\DashboardService;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Ai\Tools\Request;
use Stringable;

/** Creates an empty dashboard draft; widgets are placed with update_dashboard_doc. */
class CreateDashboard extends StudioTool
{
    public function description(): Stringable|string
    {
        return 'Create an empty dashboard. It starts with no layout and no filters — '
            .'place widgets afterwards with update_dashboard_doc (addWidgetUlid).';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'name' => $schema->string()->description('Display name of the dashboard.')->required(),
            'description' => $schema->string(),
        ];
    }

    protected function run(Request $request): array
    {
        $dashboard = app(DashboardService::class)->create([
            'name' => (string) $this->arg($request, 'name'),
            'description' => $this->arg($request, 'description'),
        ], $this->user->id);

        return ['created' => true, 'dashboard' => ResourceSummary::dashboard($dashboard, full: true)];
    }
}
