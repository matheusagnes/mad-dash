<?php

namespace App\Ai\Tools;

use App\Ai\ResourceSummary;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Ai\Tools\Request;
use Stringable;

/** One dataset with its full (normalized) definition. */
class GetDataset extends StudioTool
{
    public function description(): Stringable|string
    {
        return 'Read one dataset including its full definition (tables, joins, fields, metrics, or the sql base). '
            .'Read it before update_dataset so you edit the stored definition instead of replacing it blindly.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'datasetUlid' => $schema->string()->description('Ulid of the dataset.')->required(),
        ];
    }

    protected function run(Request $request): array
    {
        $dataset = $this->datasetQuery()
            ->with('dataSource')
            ->where('ulid', (string) $this->arg($request, 'datasetUlid'))
            ->firstOrFail();

        return ['dataset' => ResourceSummary::dataset($dataset, withDefinition: true)];
    }
}
