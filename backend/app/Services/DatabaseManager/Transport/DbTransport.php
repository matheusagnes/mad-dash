<?php

namespace App\Services\DatabaseManager\Transport;

/**
 * Single contract for the connection modes of the data source layer (direct
 * PDO, PDO through an SSH tunnel). High-level operations so callers —
 * QueryRunner and controllers — never know which transport is underneath.
 * mad-dash is a read-only product: there is deliberately no write operation
 * on this interface.
 */
interface DbTransport
{
    /** Full schema (tables/views/columns/PK/FK/indexes). */
    public function introspect(bool $withCounts = true): array;

    /** Structure of a single table (columns + indexes). */
    public function tableStructure(string $table): array;

    /**
     * Executes SQL. Returns:
     *   ['columns'=>[['name','type']], 'rows'=>[[...]], 'rowCount'=>int, 'execMs'=>int]
     */
    public function run(string $sql, array $params = []): array;

    /** Execution plan (EXPLAIN) — shape ['driver'=>, 'rows'=>[...]]. */
    public function explain(string $sql): array;

    /** Ping/handshake — ['ok'=>bool, 'version'=>?string, 'latencyMs'=>int]. */
    public function ping(): array;

    /** Releases resources (closes PDO / SSH tunnel). */
    public function close(): void;
}
