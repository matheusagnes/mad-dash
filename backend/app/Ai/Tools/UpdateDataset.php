<?php

namespace App\Ai\Tools;

use App\Ai\ResourceSummary;
use App\Services\Semantic\DatasetWriter;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Ai\Tools\Request;
use Stringable;

/** Partial update of a dataset. A definition sent here REPLACES the stored one. */
class UpdateDataset extends StudioTool
{
    public function description(): Stringable|string
    {
        return 'Update a dataset. `definition` (a JSON-encoded object) REPLACES the stored definition wholesale — '
            .'read the current one with get_dataset, edit it, and send the complete document back. '
            .'The data source of a dataset can never change.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'datasetUlid' => $schema->string()->description('Ulid of the dataset to update.')->required(),
            'name' => $schema->string(),
            'description' => $schema->string(),
            'definition' => $schema->string()->description('Complete replacement definition, JSON-encoded.'),
        ];
    }

    protected function run(Request $request): array
    {
        $dataset = $this->datasetQuery()
            ->with('dataSource')
            ->where('ulid', (string) $this->arg($request, 'datasetUlid'))
            ->firstOrFail();
        $this->access()->assertResourceEditable($this->toolUser(), $dataset);

        $data = [];
        foreach (['name', 'description'] as $key) {
            if ($this->arg($request, $key) !== null) {
                $data[$key] = $this->arg($request, $key);
            }
        }
        if ($this->arg($request, 'definition') !== null) {
            $data['definition'] = $this->json($request, 'definition');
        }

        $dataset = app(DatasetWriter::class)->update($dataset, $data);

        return [
            'updated' => true,
            'dataset' => ResourceSummary::dataset($dataset, withDefinition: true),
        ];
    }
}
