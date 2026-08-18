<?php

namespace App\Services\DatabaseManager;

use App\Services\DatabaseManager\Transport\ClickHouseHttpTransport;
use App\Services\Observability\ExceptionSummary;
use PDO;
use RuntimeException;

/**
 * Multi-engine introspection (SQLite / MySQL / PostgreSQL / SQL Server) over a
 * PDO already connected to the client database. The SQL Server statements live
 * in {@see SqlSrvIntrospectionSql} so they can be asserted without a server.
 *
 * ClickHouse, BigQuery and Snowflake are deliberately absent: none of them has a
 * PDO connection to introspect, so {@see ClickHouseHttpTransport} and the two
 * warehouse transports produce the same shape over their own HTTP APIs instead.
 *
 * Output shape (consumed by the frontend SchemaTree):
 *   [
 *     'engine' => 'sqlite'|'mysql'|'pgsql'|'sqlsrv'|'clickhouse'|'bigquery'|'snowflake',
 *     'tables' => [[
 *        'name','type'=>'table'|'view','rowCount'=>?int,
 *        'columns'=>[['name','type','isPrimary','isForeign','allowNull','references'=>?['table','column']]],
 *        'indexes'=>[['name','columns'=>[],'unique']],
 *     ]],
 *   ]
 *
 * Identifiers used in PRAGMA/SHOW (which do not accept bindings) are validated
 * by a character allowlist + per-driver quoting — injection defense.
 */
class ClientDbIntrospector
{
    /** @return array<string,mixed> */
    public function introspect(PDO $pdo, bool $withCounts = true): array
    {
        $driver = $this->driver($pdo);
        $tables = [];

        foreach ($this->listTables($pdo) as $t) {
            $name = $t['name'];
            $type = $t['type'];
            try {
                $columns = $this->columns($pdo, $name);
                $tables[] = [
                    'name' => $name,
                    'type' => $type,
                    'rowCount' => $withCounts && $type === 'table' ? $this->rowCount($pdo, $name) : null,
                    'columns' => $columns,
                    'indexes' => $this->indexes($pdo, $name),
                ];
            } catch (\Throwable $e) {
                // One problematic table never takes down the whole
                // introspection — but this array IS the schema response, so
                // the per-table failure is summarized, never quoted. A raw
                // PDO message here would put the DSN, the username and the
                // catalog statement on the wire with no gate in front of it,
                // while the class + SQLSTATE + driver code still tell an
                // admin what they need ("42000/1142" = the BI user has no
                // SELECT on this table).
                $tables[] = ['name' => $name, 'type' => $type, 'rowCount' => null, 'columns' => [], 'indexes' => [], 'error' => ExceptionSummary::line($e)];
            }
        }

        return ['engine' => $driver, 'tables' => $tables];
    }

    /** Structure of ONE table (columns + indexes). */
    public function tableStructure(PDO $pdo, string $table): array
    {
        return [
            'name' => $table,
            'columns' => $this->columns($pdo, $table),
            'indexes' => $this->indexes($pdo, $table),
        ];
    }

    public function driver(PDO $pdo): string
    {
        return strtolower((string) $pdo->getAttribute(PDO::ATTR_DRIVER_NAME));
    }

    // ── Tables + views ────────────────────────────────────────────────────
    /** @return array<int,array{name:string,type:string}> */
    private function listTables(PDO $pdo): array
    {
        $driver = $this->driver($pdo);

        if ($driver === 'sqlite') {
            $sql = "SELECT name, type FROM sqlite_master WHERE type IN ('table','view') AND name NOT LIKE 'sqlite_%' ORDER BY name";

            return array_map(fn ($r) => ['name' => (string) $r['name'], 'type' => $r['type'] === 'view' ? 'view' : 'table'], $pdo->query($sql)->fetchAll(PDO::FETCH_ASSOC));
        }

        if ($driver === 'pgsql') {
            $sql = 'SELECT table_name AS name, table_type AS type FROM information_schema.tables WHERE table_schema = current_schema() ORDER BY table_name';

            return array_map(fn ($r) => ['name' => (string) $r['name'], 'type' => stripos((string) $r['type'], 'view') !== false ? 'view' : 'table'], $pdo->query($sql)->fetchAll(PDO::FETCH_ASSOC));
        }

        if ($driver === 'sqlsrv') {
            return array_map(fn ($r) => ['name' => (string) $r['name'], 'type' => stripos((string) $r['type'], 'view') !== false ? 'view' : 'table'], $pdo->query(SqlSrvIntrospectionSql::tables())->fetchAll(PDO::FETCH_ASSOC));
        }

        // mysql / fallback
        $sql = 'SELECT table_name AS name, table_type AS type FROM information_schema.tables WHERE table_schema = DATABASE() ORDER BY table_name';

        return array_map(fn ($r) => ['name' => (string) ($r['name'] ?? $r['NAME']), 'type' => stripos((string) ($r['type'] ?? $r['TYPE']), 'view') !== false ? 'view' : 'table'], $pdo->query($sql)->fetchAll(PDO::FETCH_ASSOC));
    }

    // ── Columns (with PK + FK) ────────────────────────────────────────────
    /** @return array<int,array<string,mixed>> */
    private function columns(PDO $pdo, string $table): array
    {
        $driver = $this->driver($pdo);
        $fks = $this->foreignKeys($pdo, $table); // column => ['table','column']

        if ($driver === 'sqlite') {
            $rows = $pdo->query('PRAGMA table_info('.$this->quoteIdent($table, $driver).')')->fetchAll(PDO::FETCH_ASSOC);

            return array_map(fn ($r) => [
                'name' => $r['name'],
                'type' => $r['type'] !== '' ? $r['type'] : 'TEXT',
                'isPrimary' => (int) $r['pk'] > 0,
                'isForeign' => isset($fks[$r['name']]),
                'allowNull' => (int) $r['notnull'] === 0,
                'references' => $fks[$r['name']] ?? null,
            ], $rows);
        }

        if ($driver === 'pgsql') {
            $pks = $this->pgPrimaryKeys($pdo, $table);
            $stmt = $pdo->prepare('SELECT column_name, data_type, is_nullable FROM information_schema.columns WHERE table_name = :t AND table_schema = current_schema() ORDER BY ordinal_position');
            $stmt->execute([':t' => $table]);

            return array_map(fn ($r) => [
                'name' => $r['column_name'],
                'type' => strtoupper((string) $r['data_type']),
                'isPrimary' => in_array($r['column_name'], $pks, true),
                'isForeign' => isset($fks[$r['column_name']]),
                'allowNull' => strtoupper((string) $r['is_nullable']) === 'YES',
                'references' => $fks[$r['column_name']] ?? null,
            ], $stmt->fetchAll(PDO::FETCH_ASSOC));
        }

        if ($driver === 'sqlsrv') {
            $pks = $this->sqlSrvPrimaryKeys($pdo, $table);
            $stmt = $pdo->prepare(SqlSrvIntrospectionSql::columns());
            $stmt->execute([':t' => $table]);

            return array_map(fn ($r) => [
                'name' => $r['column_name'],
                'type' => strtoupper((string) $r['data_type']),
                'isPrimary' => in_array($r['column_name'], $pks, true),
                'isForeign' => isset($fks[$r['column_name']]),
                'allowNull' => strtoupper((string) $r['is_nullable']) === 'YES',
                'references' => $fks[$r['column_name']] ?? null,
            ], $stmt->fetchAll(PDO::FETCH_ASSOC));
        }

        // mysql / fallback
        $stmt = $pdo->prepare('SELECT column_name, column_type, is_nullable, column_key FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = :t ORDER BY ordinal_position');
        $stmt->execute([':t' => $table]);
        $rows = $stmt->fetchAll(PDO::FETCH_ASSOC);

        return array_map(function ($r) use ($fks) {
            // MySQL returns keys in lower OR upper case depending on version/OS.
            $r = array_change_key_case($r, CASE_LOWER);

            return [
                'name' => $r['column_name'],
                'type' => strtoupper((string) $r['column_type']),
                'isPrimary' => strtoupper((string) ($r['column_key'] ?? '')) === 'PRI',
                'isForeign' => isset($fks[$r['column_name']]),
                'allowNull' => strtoupper((string) ($r['is_nullable'] ?? 'YES')) === 'YES',
                'references' => $fks[$r['column_name']] ?? null,
            ];
        }, $rows);
    }

    // ── Foreign keys: column => ['table'=>, 'column'=>] ───────────────────
    /** @return array<string,array{table:string,column:string}> */
    private function foreignKeys(PDO $pdo, string $table): array
    {
        $driver = $this->driver($pdo);
        $out = [];

        try {
            if ($driver === 'sqlite') {
                $rows = $pdo->query('PRAGMA foreign_key_list('.$this->quoteIdent($table, $driver).')')->fetchAll(PDO::FETCH_ASSOC);
                foreach ($rows as $r) {
                    $out[$r['from']] = ['table' => $r['table'], 'column' => $r['to'] ?: 'id'];
                }

                return $out;
            }

            if ($driver === 'pgsql') {
                $sql = "SELECT kcu.column_name AS col, ccu.table_name AS ref_table, ccu.column_name AS ref_col
                        FROM information_schema.table_constraints tc
                        JOIN information_schema.key_column_usage kcu
                          ON tc.constraint_name = kcu.constraint_name AND tc.table_schema = kcu.table_schema
                        JOIN information_schema.constraint_column_usage ccu
                          ON ccu.constraint_name = tc.constraint_name AND ccu.table_schema = tc.table_schema
                        WHERE tc.constraint_type = 'FOREIGN KEY' AND tc.table_name = :t AND tc.table_schema = current_schema()";
                $stmt = $pdo->prepare($sql);
                $stmt->execute([':t' => $table]);
                foreach ($stmt->fetchAll(PDO::FETCH_ASSOC) as $r) {
                    $out[$r['col']] = ['table' => $r['ref_table'], 'column' => $r['ref_col']];
                }

                return $out;
            }

            if ($driver === 'sqlsrv') {
                $stmt = $pdo->prepare(SqlSrvIntrospectionSql::foreignKeys());
                $stmt->execute([':t' => $table]);
                foreach ($stmt->fetchAll(PDO::FETCH_ASSOC) as $r) {
                    $out[$r['col']] = ['table' => $r['ref_table'], 'column' => $r['ref_col']];
                }

                return $out;
            }

            // mysql
            $sql = 'SELECT column_name AS col, referenced_table_name AS ref_table, referenced_column_name AS ref_col
                    FROM information_schema.key_column_usage
                    WHERE table_schema = DATABASE() AND table_name = :t AND referenced_table_name IS NOT NULL';
            $stmt = $pdo->prepare($sql);
            $stmt->execute([':t' => $table]);
            foreach ($stmt->fetchAll(PDO::FETCH_ASSOC) as $r) {
                $r = array_change_key_case($r, CASE_LOWER);
                $out[$r['col']] = ['table' => $r['ref_table'], 'column' => $r['ref_col'] ?: 'id'];
            }
        } catch (\Throwable $e) {
            return $out;
        }

        return $out;
    }

    /** @return string[] primary keys (pgsql) */
    private function pgPrimaryKeys(PDO $pdo, string $table): array
    {
        try {
            $sql = "SELECT kcu.column_name AS col
                    FROM information_schema.table_constraints tc
                    JOIN information_schema.key_column_usage kcu
                      ON tc.constraint_name = kcu.constraint_name AND tc.table_schema = kcu.table_schema
                    WHERE tc.constraint_type = 'PRIMARY KEY' AND tc.table_name = :t AND tc.table_schema = current_schema()";
            $stmt = $pdo->prepare($sql);
            $stmt->execute([':t' => $table]);

            return array_map(fn ($r) => (string) $r['col'], $stmt->fetchAll(PDO::FETCH_ASSOC));
        } catch (\Throwable $e) {
            return [];
        }
    }

    /** @return string[] primary keys (sqlsrv) */
    private function sqlSrvPrimaryKeys(PDO $pdo, string $table): array
    {
        try {
            $stmt = $pdo->prepare(SqlSrvIntrospectionSql::primaryKeys());
            $stmt->execute([':t' => $table]);

            return array_map(fn ($r) => (string) $r['col'], $stmt->fetchAll(PDO::FETCH_ASSOC));
        } catch (\Throwable $e) {
            return [];
        }
    }

    // ── Indexes ───────────────────────────────────────────────────────────
    /** @return array<int,array<string,mixed>> */
    private function indexes(PDO $pdo, string $table): array
    {
        $driver = $this->driver($pdo);

        try {
            if ($driver === 'sqlite') {
                $out = [];
                foreach ($pdo->query('PRAGMA index_list('.$this->quoteIdent($table, $driver).')')->fetchAll(PDO::FETCH_ASSOC) as $idx) {
                    $cols = $pdo->query('PRAGMA index_info('.$this->quoteIdent($idx['name'], $driver).')')->fetchAll(PDO::FETCH_ASSOC);
                    $out[] = ['name' => $idx['name'], 'columns' => array_map(fn ($c) => $c['name'], $cols), 'unique' => (int) ($idx['unique'] ?? 0) === 1];
                }

                return $out;
            }

            if ($driver === 'pgsql') {
                $sql = 'SELECT i.relname AS name, ix.indisunique AS uniq, a.attname AS col
                        FROM pg_class t
                        JOIN pg_index ix ON t.oid = ix.indrelid
                        JOIN pg_class i ON i.oid = ix.indexrelid
                        JOIN pg_attribute a ON a.attrelid = t.oid AND a.attnum = ANY(ix.indkey)
                        WHERE t.relname = :t AND t.relnamespace = (SELECT oid FROM pg_namespace WHERE nspname = current_schema())
                        ORDER BY i.relname';
                $stmt = $pdo->prepare($sql);
                $stmt->execute([':t' => $table]);
                $byName = [];
                foreach ($stmt->fetchAll(PDO::FETCH_ASSOC) as $r) {
                    $byName[$r['name']] ??= ['name' => $r['name'], 'columns' => [], 'unique' => (bool) $r['uniq']];
                    $byName[$r['name']]['columns'][] = $r['col'];
                }

                return array_values($byName);
            }

            if ($driver === 'sqlsrv') {
                $stmt = $pdo->prepare(SqlSrvIntrospectionSql::indexes());
                $stmt->execute([':t' => $table]);
                $byName = [];
                foreach ($stmt->fetchAll(PDO::FETCH_ASSOC) as $r) {
                    $byName[$r['name']] ??= ['name' => $r['name'], 'columns' => [], 'unique' => (bool) $r['uniq']];
                    $byName[$r['name']]['columns'][] = $r['col'];
                }

                return array_values($byName);
            }

            // mysql
            $rows = $pdo->query('SHOW INDEX FROM '.$this->quoteIdent($table, $driver))->fetchAll(PDO::FETCH_ASSOC);
            $byName = [];
            foreach ($rows as $r) {
                $r = array_change_key_case($r, CASE_LOWER);
                $name = $r['key_name'];
                $byName[$name] ??= ['name' => $name, 'columns' => [], 'unique' => (int) ($r['non_unique'] ?? 1) === 0];
                $byName[$name]['columns'][] = $r['column_name'];
            }

            return array_values($byName);
        } catch (\Throwable $e) {
            return [];
        }
    }

    private function rowCount(PDO $pdo, string $table): ?int
    {
        try {
            $driver = $this->driver($pdo);

            return (int) $pdo->query('SELECT COUNT(*) FROM '.$this->quoteIdent($table, $driver))->fetchColumn();
        } catch (\Throwable $e) {
            return null;
        }
    }

    /** Identifier quoting per driver (names validated first). */
    private function quoteIdent(string $ident, string $driver): string
    {
        if (! preg_match('/^[A-Za-z0-9_$.]+$/', $ident)) {
            throw new RuntimeException("Invalid identifier: {$ident}");
        }
        if ($driver === 'mysql') {
            return '`'.str_replace('`', '``', $ident).'`';
        }
        if ($driver === 'sqlsrv') {
            // Brackets work whatever QUOTED_IDENTIFIER is set to; `]` doubles.
            return '['.str_replace(']', ']]', $ident).']';
        }

        // sqlite / pgsql / fallback — SQL-standard double quotes
        return '"'.str_replace('"', '""', $ident).'"';
    }
}
