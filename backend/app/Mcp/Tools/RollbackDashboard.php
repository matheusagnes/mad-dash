<?php

namespace App\Mcp\Tools;

use App\Services\Dashboards\DashboardPublisher;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Mcp\Request;

/**
 * Append-only rollback: the draft is restored from the target snapshot and a
 * NEW version is published. Nothing in the history is rewritten, which is why
 * this is not a destructive tool.
 */
class RollbackDashboard extends McpTool
{
    public static function minimumRole(): string
    {
        return 'editor';
    }

    public function description(): string
    {
        return 'Restore a dashboard to a previous published version. Append-only: it publishes a NEW '
            .'version identical to the target, so the history is never rewritten.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'dashboardUlid' => $schema->string()->required(),
            'version' => $schema->integer()->description('Version number from list_dashboard_versions.')->required(),
        ];
    }

    protected function run(Request $request): array
    {
        $dashboard = $this->dashboardQuery()
            ->where('ulid', (string) $request->get('dashboardUlid'))
            ->firstOrFail();
        $this->access()->assertResourceEditable($this->toolUser(), $dashboard);

        $version = app(DashboardPublisher::class)->rollback(
            $dashboard,
            (int) $request->get('version'),
            $this->toolUser(),
        );

        return ['rolledBack' => true, 'newVersion' => $version->version];
    }
}
