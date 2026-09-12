<?php

namespace App\Services\DatabaseManager\Transport;

use App\Models\DataSource;
use App\Services\Demo\DemoSqliteTransport;
use RuntimeException;

/**
 * Resolves the right {@see DbTransport} for a data source.
 *
 * ENGINE first, then `mode`: ClickHouse speaks HTTP, not a PDO wire protocol,
 * so it gets its own transport which handles BOTH modes itself (direct, or
 * over an SSH forward it opens). Every PDO engine then splits on mode:
 *
 *   clickhouse         → ClickHouseHttpTransport
 *   bigquery           → BigQueryHttpTransport   (REST, no host to tunnel to)
 *   snowflake          → SnowflakeHttpTransport  (REST, no host to tunnel to)
 *   anything + direct  → DirectPdoTransport
 *   anything + ssh     → SshTunnelTransport
 */
class TransportFactory
{
    public function make(DataSource $dataSource): DbTransport
    {
        if (config('demo.enabled') && $dataSource->engine === 'sqlite' && $dataSource->mode === 'direct') {
            return new DemoSqliteTransport($dataSource);
        }

        if ($dataSource->engine === 'clickhouse') {
            return ClickHouseHttpTransport::fromDataSource($dataSource);
        }

        if ($dataSource->engine === 'bigquery') {
            return BigQueryHttpTransport::fromDataSource($dataSource);
        }

        if ($dataSource->engine === 'snowflake') {
            return SnowflakeHttpTransport::fromDataSource($dataSource);
        }

        return match ($dataSource->mode) {
            'direct' => DirectPdoTransport::fromDataSource($dataSource),
            'ssh' => SshTunnelTransport::fromDataSource($dataSource),
            default => throw new RuntimeException("Unknown connection mode: {$dataSource->mode}"),
        };
    }
}
