<?php

namespace App\Mcp\Tools;

use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Mcp\Request;

/** Destructive, admin-only, and off the default allowlist. */
class DeleteDashboard extends McpTool
{
    public static function destructive(): bool
    {
        return true;
    }

    public static function minimumRole(): string
    {
        return 'admin';
    }

    public function description(): string
    {
        return 'Delete a dashboard. Its widgets survive — only the board and its layout go. Cannot be undone.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'dashboardUlid' => $schema->string()->required(),
            'confirm' => $schema->boolean()->description('Must be true.')->required(),
        ];
    }

    protected function run(Request $request): array
    {
        if ($request->get('confirm') !== true) {
            $this->fail('Pass confirm: true to delete this dashboard.', 'confirm');
        }

        $dashboard = $this->dashboardQuery()
            ->where('ulid', (string) $request->get('dashboardUlid'))
            ->firstOrFail();
        $this->access()->assertResourceEditable($this->toolUser(), $dashboard);

        $dashboard->delete();

        return ['deleted' => true, 'dashboardUlid' => $dashboard->ulid];
    }
}
