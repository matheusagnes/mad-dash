<?php

namespace App\Mcp\Tools;

use App\Ai\ResourceSummary;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Mcp\Request;

class GetDataset extends McpTool
{
    public function description(): string
    {
        return 'One semantic model with its full definition (tables, joins, fields, metrics).';
    }

    public function schema(JsonSchema $schema): array
    {
        return ['datasetUlid' => $schema->string()->required()];
    }

    protected function run(Request $request): array
    {
        $dataset = $this->datasetQuery()->with('dataSource')
            ->where('ulid', (string) $request->get('datasetUlid'))
            ->firstOrFail();

        return ['dataset' => ResourceSummary::dataset($dataset, withDefinition: true)];
    }
}
