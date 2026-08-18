<?php

namespace App\Mcp\Tools;

use App\Ai\ResourceSummary;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Mcp\Request;

/** The connectors this caller may see. Restricted ones are simply absent. */
class ListDataSources extends McpTool
{
    private const MAX = 100;

    public function description(): string
    {
        return 'List the database connections available in this organization. '
            .'Start here to find the dataSourceUlid the other tools need.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [];
    }

    protected function run(Request $request): array
    {
        $rows = $this->dataSourceQuery()->orderBy('name')->limit(self::MAX)->get();

        return ['dataSources' => $rows->map(fn ($ds) => ResourceSummary::dataSource($ds))->all()];
    }
}
