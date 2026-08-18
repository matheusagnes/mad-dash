<?php

namespace App\Services\Semantic;

/*
 * PORTABILITY RULE — never instantiate an Illuminate Grammar directly.
 *
 * All semantic-layer SQL is compiled through `$connection->query()` on a
 * headless connection so identifier quoting, clause assembly and binding
 * bucket ordering always come from the installed framework's own grammar
 * wiring (grammars are constructed BY the connection with `new Grammar($this)`
 * since Laravel 11 — a hand-built `new MySqlGrammar(...)` breaks on majors).
 * HeadlessConnectionCanaryTest pins a fixed query to a fixed SQL string per
 * dialect precisely so a framework upgrade that changes grammar output fails
 * loudly there instead of corrupting queries silently in production.
 */

use App\Services\Semantic\Dialects\BigQueryDialect;
use App\Services\Semantic\Dialects\ClickHouseDialect;
use App\Services\Semantic\Dialects\Dialect;
use App\Services\Semantic\Dialects\MysqlDialect;
use App\Services\Semantic\Dialects\PgsqlDialect;
use App\Services\Semantic\Dialects\SnowflakeDialect;
use App\Services\Semantic\Dialects\SqliteDialect;
use App\Services\Semantic\Dialects\SqlSrvDialect;
use Illuminate\Database\Connection;
use InvalidArgumentException;

/**
 * Builds compile-only ("headless") Illuminate connections per engine. The
 * connections carry a real per-dialect query grammar but a PDO closure that
 * throws — they can compile toSql()/getBindings() and can never execute.
 */
final class HeadlessConnectionFactory
{
    /** Server versions assumed when the data source has not reported one. */
    private const DEFAULT_VERSIONS = [
        'mysql' => '8.0.36',
        'pgsql' => '16.0',
        'sqlite' => '3.45.0',
        // SQL Server 2019 — DATEFROMPARTS/quarter parts exist since 2012.
        'sqlsrv' => '15.0.4000',
        // ClickHouse 24.8 LTS. Nothing in the grammar is version-gated (window
        // functions landed in 21.x); the string only exists so the inherited
        // MySQL group-limit check never reaches for a PDO connection.
        'clickhouse' => '24.8.4.13',
        // BigQuery and Snowflake are SERVICES, not servers: there is no
        // version to compare against and nothing in either grammar is
        // version-gated. The strings exist only so the inherited MySQL /
        // Postgres checks never reach for a PDO connection to ask one.
        'bigquery' => 'googlesql',
        'snowflake' => '9.0.0',
    ];

    /** @var array<string, Connection> */
    private static array $connections = [];

    /** @var array<string, Dialect> */
    private static array $dialects = [];

    public static function for(string $engine, ?string $serverVersion = null): Connection
    {
        $version = $serverVersion ?: self::DEFAULT_VERSIONS[$engine] ?? '';
        $key = $engine.'|'.$version;

        return self::$connections[$key] ??= match ($engine) {
            'mysql' => new HeadlessMySqlConnection($version),
            'pgsql' => new HeadlessPostgresConnection($version),
            'sqlite' => new HeadlessSQLiteConnection($version),
            'sqlsrv' => new HeadlessSqlServerConnection($version),
            'clickhouse' => new HeadlessClickHouseConnection($version),
            'bigquery' => new HeadlessBigQueryConnection($version),
            'snowflake' => new HeadlessSnowflakeConnection($version),
            default => throw new InvalidArgumentException("Unknown engine [$engine]."),
        };
    }

    public static function dialect(string $engine): Dialect
    {
        return self::$dialects[$engine] ??= match ($engine) {
            'mysql' => new MysqlDialect,
            'pgsql' => new PgsqlDialect,
            'sqlite' => new SqliteDialect,
            'sqlsrv' => new SqlSrvDialect,
            'clickhouse' => new ClickHouseDialect,
            'bigquery' => new BigQueryDialect,
            'snowflake' => new SnowflakeDialect,
            default => throw new InvalidArgumentException("Unknown engine [$engine]."),
        };
    }
}
