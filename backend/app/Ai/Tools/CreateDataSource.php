<?php

namespace App\Ai\Tools;

use App\Ai\ResourceSummary;
use App\Services\DataSources\DataSourceWriter;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Ai\Tools\Request;
use Stringable;

/**
 * Creates a connector. Credentials the user typed into the chat are accepted
 * and stored encrypted; the result only ever reports whether a secret exists.
 */
class CreateDataSource extends StudioTool
{
    use Concerns\DescribesDataSourceFields;

    public function description(): Stringable|string
    {
        return 'Create a data source (database connector). Engines: mysql, pgsql, sqlite, sqlsrv, '
            .'clickhouse, bigquery, snowflake. '
            .'For sqlite, `database` is the file path and host/port/username are unused. '
            .'For sqlsrv, `options` accepts `encrypt` and `trust_server_certificate` booleans. '
            .'For clickhouse, `port` is the HTTP port (8123, or 8443 with `options.secure` = true) '
            .'and `database` is required. '
            .'bigquery and snowflake need a credential FILE (a service-account JSON / an RSA private '
            .'key) plus engine options this tool cannot set, so point the user at '
            .'Connections → New connection in the studio instead of creating them here. '
            .'Call test_data_source afterwards to confirm it connects. '
            .'Never repeat the password back to the user.';
    }

    public function schema(JsonSchema $schema): array
    {
        return $this->dataSourceFields($schema, creating: true);
    }

    protected function run(Request $request): array
    {
        $dataSource = app(DataSourceWriter::class)->create(
            $this->dataSourcePayload($request, creating: true),
            $this->user->id,
            $this->toolUser(),
        );

        return ['created' => true, 'dataSource' => ResourceSummary::dataSource($dataSource, full: true)];
    }
}
