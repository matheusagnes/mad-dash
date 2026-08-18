<?php

namespace App\Mcp\Tools;

use App\Ai\ResourceSummary;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Mcp\Request;

/** Semantic models: named fields and metrics over a connection. */
class ListDatasets extends McpTool
{
    private const MAX = 50;

    public function description(): string
    {
        return 'List semantic models (datasets) with their field and metric names. '
            .'A model widget (kind=model) references these names instead of raw SQL.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'search' => $schema->string(),
            'limit' => $schema->integer()->description('Max rows (default and cap '.self::MAX.').'),
        ];
    }

    protected function run(Request $request): array
    {
        $query = $this->datasetQuery()->with('dataSource')->orderBy('name');

        if (is_string($search = $request->get('search')) && trim($search) !== '') {
            $query->where('name', 'like', '%'.trim($search).'%');
        }

        $limit = min((int) ($request->get('limit') ?: self::MAX), self::MAX);

        return ['datasets' => $query->limit($limit)->get()
            ->map(fn ($d) => ResourceSummary::dataset($d))->all()];
    }
}
