<?php

namespace App\Mcp\Tools;

use App\Services\Dashboards\DashboardPublisher;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Mcp\Request;

/**
 * Freezes the draft into an immutable version. Publishing an unchanged
 * dashboard is deduped by content hash rather than piling up empty versions,
 * so calling this twice is safe.
 */
class PublishDashboard extends McpTool
{
    public static function minimumRole(): string
    {
        return 'editor';
    }

    public function description(): string
    {
        return 'Publish the draft as an immutable version — what viewers, embeds and public links serve. '
            .'Republishing an unchanged dashboard is deduped, so this is safe to repeat.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'dashboardUlid' => $schema->string()->required(),
            'notes' => $schema->string()->description('Short note stored on the version.'),
        ];
    }

    protected function run(Request $request): array
    {
        $dashboard = $this->dashboardQuery()
            ->where('ulid', (string) $request->get('dashboardUlid'))
            ->firstOrFail();
        $this->access()->assertResourceEditable($this->toolUser(), $dashboard);

        $result = app(DashboardPublisher::class)->publish(
            $dashboard,
            $request->get('notes') !== null ? (string) $request->get('notes') : null,
            $this->toolUser(),
        );

        return [
            'published' => true,
            'version' => $result['version']->version ?? null,
            'deduped' => $result['deduped'] ?? false,
        ];
    }
}
