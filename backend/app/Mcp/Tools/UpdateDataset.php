<?php

namespace App\Mcp\Tools;

use App\Ai\ResourceSummary;
use App\Services\Semantic\DatasetWriter;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Mcp\Request;

/** Partial update; `definition` replaces the stored document wholesale. */
class UpdateDataset extends McpTool
{
    public static function minimumRole(): string
    {
        return 'editor';
    }

    public function description(): string
    {
        return 'Update a semantic model. `definition` REPLACES the stored document — '
            .'read it with get_dataset, edit, send it whole.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'datasetUlid' => $schema->string()->required(),
            'name' => $schema->string(),
            'description' => $schema->string(),
            'definition' => $schema->object()->description('Complete replacement definition.'),
        ];
    }

    protected function run(Request $request): array
    {
        $dataset = $this->datasetQuery()
            ->where('ulid', (string) $request->get('datasetUlid'))
            ->firstOrFail();
        $this->access()->assertResourceEditable($this->toolUser(), $dataset);

        $data = [];
        foreach (['name', 'description'] as $key) {
            if ($request->get($key) !== null) {
                $data[$key] = $request->get($key);
            }
        }
        if ($request->get('definition') !== null) {
            $data['definition'] = $this->doc($request, 'definition');
        }

        $dataset = app(DatasetWriter::class)->update($dataset, $data);

        return ['updated' => true, 'dataset' => ResourceSummary::dataset($dataset->load('dataSource'), withDefinition: true)];
    }
}
