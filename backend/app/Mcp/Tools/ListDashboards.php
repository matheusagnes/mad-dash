<?php

namespace App\Mcp\Tools;

use App\Ai\ResourceSummary;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Mcp\Request;

class ListDashboards extends McpTool
{
    private const MAX = 50;

    public function description(): string
    {
        return 'List dashboards with their ulid, widget count and publish state.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'search' => $schema->string()->description('Substring of the name.'),
            'limit' => $schema->integer()->description('Max rows (default and cap '.self::MAX.').'),
        ];
    }

    protected function run(Request $request): array
    {
        $query = $this->dashboardQuery()->latest('updated_at');

        if (is_string($search = $request->get('search')) && trim($search) !== '') {
            $query->where('name', 'like', '%'.trim($search).'%');
        }

        $limit = min((int) ($request->get('limit') ?: self::MAX), self::MAX);

        return ['dashboards' => $query->limit($limit)->get()
            ->map(fn ($d) => ResourceSummary::dashboard($d))->all()];
    }
}
