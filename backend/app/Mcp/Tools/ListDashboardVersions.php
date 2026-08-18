<?php

namespace App\Mcp\Tools;

use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Mcp\Request;

/** The publish history — what rollback_dashboard can go back to. */
class ListDashboardVersions extends McpTool
{
    private const MAX = 20;

    public function description(): string
    {
        return 'Published versions of a dashboard, newest first — the targets rollback_dashboard accepts.';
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

        $versions = $dashboard->versions()->latest('version')->limit(self::MAX)->get();

        return ['versions' => $versions->map(fn ($v) => [
            'version' => $v->version,
            'source' => $v->source,
            'notes' => $v->notes,
            'current' => $v->id === $dashboard->published_version_id,
            'createdAt' => $v->created_at?->toIso8601String(),
        ])->all()];
    }
}
