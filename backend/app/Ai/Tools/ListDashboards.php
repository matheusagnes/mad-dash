<?php

namespace App\Ai\Tools;

use App\Ai\ResourceSummary;
use App\Models\Dashboard;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Ai\Tools\Request;
use Stringable;

/** Dashboards of the current organization (summaries — layouts not included). */
class ListDashboards extends StudioTool
{
    private const MAX_ROWS = 50;

    public function description(): Stringable|string
    {
        return 'List the dashboards of the current organization (ulid, name, widget count, publish state). '
            .'Fetch one with get_dashboard to see its layout.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'search' => $schema->string()->description('Case-insensitive substring matched against the name.'),
            'limit' => $schema->integer()->description('Maximum rows to return (default 25, max 50).'),
        ];
    }

    protected function run(Request $request): array
    {
        $limit = max(1, min(self::MAX_ROWS, (int) $this->arg($request, 'limit', 25)));
        $search = $this->arg($request, 'search');

        $rows = $this->dashboardQuery()
            ->when(is_string($search) && trim($search) !== '', function ($q) use ($search) {
                $escaped = addcslashes(trim((string) $search), '%_\\');

                return $q->where('name', 'like', "%{$escaped}%");
            })
            ->orderBy('name')
            ->limit($limit)
            ->get();

        return [
            'dashboards' => $rows->map(fn (Dashboard $d) => ResourceSummary::dashboard($d))->values()->all(),
            'count' => $rows->count(),
        ];
    }
}
