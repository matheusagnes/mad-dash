<?php

namespace App\Ai\Tools;

use App\Ai\ResourceSummary;
use App\Services\Semantic\DatasetWriter;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Ai\Tools\Request;
use Stringable;

/**
 * Creates a semantic model. The definition is validated before anything
 * persists and the NORMALIZED form is what gets stored, so the result is the
 * authoritative shape to keep working from.
 */
class CreateDataset extends StudioTool
{
    public function description(): Stringable|string
    {
        return 'Create a dataset (semantic model) over a data source. `definition` is a JSON OBJECT ENCODED AS A STRING. '
            .'Table mode: {"primary":"o","tables":[{"alias":"o","name":"orders"}],"joins":[...],'
            .'"fields":[{"name":"country","type":"string","table":"c","column":"country"}],'
            .'"metrics":[{"name":"revenue","agg":"sum","field":"amount"}]}. '
            .'SQL mode: {"base":"sql","sql":"SELECT ...","params":[...],"fields":[{"name":"x","type":"number","column":"x"}],"metrics":[...]}. '
            .'Confirm table and column names with get_data_source_schema first; the stored definition is the normalized one in the result.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'name' => $schema->string()->description('Display name of the dataset.')->required(),
            'dataSourceUlid' => $schema->string()->description('Ulid of the data source the model reads from.')->required(),
            'definition' => $schema->string()->description('The dataset definition as a JSON-encoded object.')->required(),
            'description' => $schema->string(),
        ];
    }

    protected function run(Request $request): array
    {
        $dataSource = $this->dataSourceQuery()
            ->where('ulid', (string) $this->arg($request, 'dataSourceUlid'))
            ->firstOrFail();

        $dataset = app(DatasetWriter::class)->create($dataSource, [
            'name' => (string) $this->arg($request, 'name'),
            'description' => $this->arg($request, 'description'),
            'definition' => $this->json($request, 'definition'),
        ], $this->user->id);

        return [
            'created' => true,
            'dataset' => ResourceSummary::dataset($dataset->load('dataSource'), withDefinition: true),
        ];
    }
}
