<?php

namespace App\Mcp\Tools;

use App\Ai\ResourceSummary;
use App\Services\Semantic\DatasetWriter;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Mcp\Request;

/**
 * A semantic model over one connection. The definition is compiled and
 * dry-run at save time, so an unknown column or a bad expression comes back
 * with the offending ref and a suggestion.
 */
class CreateDataset extends McpTool
{
    public static function minimumRole(): string
    {
        return 'editor';
    }

    public function description(): string
    {
        return 'Create a semantic model (dataset) over a connection: tables, joins, named fields and metrics. '
            .'See mad-dash://reference/widget-spec for how model widgets consume it.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'name' => $schema->string()->required(),
            'dataSourceUlid' => $schema->string()->description('The connection the model reads from.')->required(),
            'definition' => $schema->object()->description('The dataset definition document.')->required(),
            'description' => $schema->string(),
        ];
    }

    protected function run(Request $request): array
    {
        $dataSource = $this->dataSourceQuery()
            ->where('ulid', (string) $request->get('dataSourceUlid'))
            ->firstOrFail();

        $dataset = app(DatasetWriter::class)->create($dataSource, [
            'name' => (string) $request->get('name'),
            'description' => $request->get('description'),
            'definition' => $this->doc($request, 'definition'),
        ], $this->toolUser()->id);

        return ['created' => true, 'dataset' => ResourceSummary::dataset($dataset->load('dataSource'), withDefinition: true)];
    }
}
