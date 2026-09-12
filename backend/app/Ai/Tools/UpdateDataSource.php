<?php

namespace App\Ai\Tools;

use App\Ai\ResourceSummary;
use App\Services\DataSources\DataSourceWriter;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Ai\Tools\Request;
use Stringable;

/** Partial update of a connector — omitted fields (secrets included) are kept. */
class UpdateDataSource extends StudioTool
{
    use Concerns\DescribesDataSourceFields;

    public function description(): Stringable|string
    {
        return 'Update a data source. Only the arguments you pass are changed; omitted fields '
            .'(passwords and ssh keys included) keep their stored value. '
            .'Re-run test_data_source after changing connection details.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'dataSourceUlid' => $schema->string()->description('Ulid of the data source to update.')->required(),
            ...$this->dataSourceFields($schema, creating: false),
        ];
    }

    protected function run(Request $request): array
    {
        $dataSource = $this->dataSourceQuery()
            ->where('ulid', (string) $this->arg($request, 'dataSourceUlid'))
            ->firstOrFail();
        $this->access()->assertResourceEditable($this->toolUser(), $dataSource);

        $dataSource = app(DataSourceWriter::class)->update(
            $dataSource,
            $this->dataSourcePayload($request, creating: false),
            $this->toolUser(),
        );

        return ['updated' => true, 'dataSource' => ResourceSummary::dataSource($dataSource, full: true)];
    }
}
