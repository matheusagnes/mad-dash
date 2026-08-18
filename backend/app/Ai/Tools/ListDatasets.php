<?php

namespace App\Ai\Tools;

use App\Ai\ResourceSummary;
use App\Models\Dataset;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Ai\Tools\Request;
use Stringable;

/** Datasets (semantic models) of the current organization, newest first. */
class ListDatasets extends StudioTool
{
    private const MAX_ROWS = 50;

    public function description(): Stringable|string
    {
        return 'List the datasets (semantic models) of the current organization with their field and metric names. '
            .'Use it to find the datasetUlid a model or pivot widget should query.';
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

        $rows = $this->datasetQuery()
            ->with('dataSource')
            ->when(
                is_string($search) && trim($search) !== '',
                fn ($q) => $q->where('name', 'like', '%'.trim((string) $search).'%'),
            )
            ->orderByDesc('updated_at')
            ->limit($limit)
            ->get();

        return [
            'datasets' => $rows->map(fn (Dataset $d) => ResourceSummary::dataset($d))->values()->all(),
            'count' => $rows->count(),
        ];
    }
}
