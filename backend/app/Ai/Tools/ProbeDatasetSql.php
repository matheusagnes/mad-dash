<?php

namespace App\Ai\Tools;

use App\Services\Query\SqlProbeRunner;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Ai\Tools\Request;
use Stringable;

/**
 * Runs a DRAFT base SELECT and reports its result columns (+ a few sample
 * rows) — the way to discover the field list of a SQL-mode dataset before
 * saving it. Nothing persists.
 */
class ProbeDatasetSql extends StudioTool
{
    public function description(): Stringable|string
    {
        return 'Run a draft read-only SELECT against a data source and return its result columns with a few sample rows. '
            .'Use it to design a SQL-mode dataset (the columns become the dataset fields) or to sanity-check SQL '
            .'before saving a widget. Declared `:placeholders` are bound to their declared defaults (missing → NULL).';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'dataSourceUlid' => $schema->string()->description('Ulid of the data source to query.')->required(),
            'sql' => $schema->string()->description('A single read-only SELECT/WITH statement, max 20000 chars.')->required(),
            'params' => $schema->string()->description(
                'Optional JSON-encoded array of param declarations, e.g. [{"name":"country","type":"string","default":"BR"}].'
            ),
        ];
    }

    protected function run(Request $request): array
    {
        $dataSource = $this->dataSourceQuery()
            ->where('ulid', (string) $this->arg($request, 'dataSourceUlid'))
            ->firstOrFail();

        $params = $this->json($request, 'params', required: false);

        $result = app(SqlProbeRunner::class)->probe(
            $dataSource,
            (string) $this->arg($request, 'sql'),
            array_is_list($params) ? $params : [],
            $this->user,
        );

        return [
            'dataSourceUlid' => $dataSource->ulid,
            'columns' => $result['columns'],
            'sampleRows' => $result['rows'],
            'meta' => $result['meta'],
        ];
    }
}
