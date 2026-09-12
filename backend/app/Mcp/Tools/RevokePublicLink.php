<?php

namespace App\Mcp\Tools;

use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Mcp\Request;

/**
 * Kills the shared URL. Not marked destructive: revoking a link destroys no
 * work, and being able to undo an over-share without a human round-trip is
 * worth more than the guard.
 */
class RevokePublicLink extends McpTool
{
    public static function minimumRole(): string
    {
        return 'editor';
    }

    public function description(): string
    {
        return 'Revoke the public link of a dashboard. The URL stops working immediately; '
            .'share_dashboard afterwards mints a DIFFERENT one.';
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
        $this->access()->assertResourceEditable($this->toolUser(), $dashboard);

        // Both flags flip: `enabled` is the intent, `revoked_at` the audit.
        $count = $dashboard->publicLinks()->whereNull('revoked_at')
            ->update(['enabled' => false, 'revoked_at' => now()]);

        return ['revoked' => $count > 0, 'dashboardUlid' => $dashboard->ulid];
    }
}
