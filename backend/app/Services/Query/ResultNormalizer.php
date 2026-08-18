<?php

namespace App\Services\Query;

use App\Services\DatabaseManager\ClickHouseTypeMap;
use App\Services\DatabaseManager\WarehouseTypeMap;

/**
 * ResultNormalizer — turns raw PDO output (rows fetched with PDO::FETCH_NUM +
 * per-column getColumnMeta() arrays) into the wire shape
 *
 *     {columns: [{name, type}], rows: [[…], …]}
 *
 * with properly typed scalar cells, independent of driver quirks (pdo_mysql
 * without native prepares stringifies everything; pdo_pgsql returns 't'/'f'
 * booleans and bytea streams; pdo_sqlite is dynamically typed).
 *
 * Normalized column types: number | boolean | string | date | datetime |
 * json | binary. Resolution order: sqlite declared type → driver native_type
 * map → ClickHouse type parser → inference from sampled values → 'string'.
 *
 * ClickHouse is not a PDO driver (it arrives through the HTTP transport) but
 * reaches here the same way: its JSONCompact `meta[].type` is handed over as
 * the column's native_type.
 *
 * Cell typing rules:
 *   - null passes through as null; PHP int/float/bool pass through unchanged.
 *   - Numeric STRINGS are converted to numbers only in 'number' columns, and
 *     only when lossless-ish: integers up to 15 digits become int (larger
 *     ones would lose precision in JS's 2^53 space), floats with ≤15
 *     mantissa digits become float. Strings with leading zeros ('007',
 *     MySQL ZEROFILL) and oversized decimals stay strings — precision beats
 *     prettiness.
 *   - 'boolean' columns map 't'/'f'/'true'/'false'/'1'/'0' (pgsql, mysql
 *     BIT-ish) and int 0/1 to real booleans.
 *   - BINARY / invalid UTF-8: emitted as the marker array
 *     ['__binary' => true, 'base64' => …]. Chosen over U+FFFD replacement
 *     because it is lossless and unambiguous in JSON (every other cell is a
 *     scalar or null); the frontend renders a byte badge instead of
 *     mojibake. Applies to declared binary columns, invalid-UTF-8 strings in
 *     any column, and pgsql bytea streams (PDO returns those as resources).
 *   - 'json' column values stay as strings; the frontend decides whether to
 *     parse (avoids double-decoding ambiguity for scalars like `"3"`).
 *   - MySQL reports TEXT columns as native_type BLOB; those map to 'string'
 *     and true binary payloads are still caught by the per-cell UTF-8 check.
 */
final class ResultNormalizer
{
    /** How many leading non-null values to sample when inferring a column type. */
    private const INFER_SAMPLE = 50;

    /** Lowercased driver native_type → normalized type. */
    private const NATIVE_TYPE_MAP = [
        // pgsql
        'int2' => 'number', 'int4' => 'number', 'int8' => 'number', 'oid' => 'number',
        'float4' => 'number', 'float8' => 'number', 'numeric' => 'number',
        'bool' => 'boolean',
        'date' => 'date', 'timestamp' => 'datetime', 'timestamptz' => 'datetime',
        'time' => 'string', 'timetz' => 'string', 'interval' => 'string',
        'bytea' => 'binary', 'json' => 'json', 'jsonb' => 'json',
        'uuid' => 'string', 'text' => 'string', 'varchar' => 'string',
        'bpchar' => 'string', 'name' => 'string', 'xml' => 'string', 'money' => 'string',
        // mysql (getColumnMeta reports these uppercase; keys are lowercased)
        'tiny' => 'number', 'short' => 'number', 'long' => 'number',
        'longlong' => 'number', 'int24' => 'number', 'year' => 'number',
        'float' => 'number', 'double' => 'number', 'decimal' => 'number', 'newdecimal' => 'number',
        'bit' => 'boolean',
        'newdate' => 'date', 'datetime' => 'datetime',
        'var_string' => 'string', 'string' => 'string', 'enum' => 'string', 'set' => 'string',
        'tiny_blob' => 'string', 'blob' => 'string', 'medium_blob' => 'string', 'long_blob' => 'string',
        'geometry' => 'binary',
        // sqlite
        'integer' => 'number', 'null' => 'string',
    ];

    /**
     * @param  list<array<int, mixed>>  $rows  rows fetched with PDO::FETCH_NUM
     * @param  list<array<string, mixed>>  $meta  one PDOStatement::getColumnMeta() array per column
     * @return array{columns: list<array{name: string, type: string}>, rows: list<list<mixed>>}
     */
    public function normalize(array $rows, array $meta): array
    {
        $rows = array_values(array_map('array_values', $rows));
        $meta = array_values($meta);

        $colCount = count($meta) > 0 ? count($meta) : (isset($rows[0]) ? count($rows[0]) : 0);

        $columns = [];
        for ($i = 0; $i < $colCount; $i++) {
            $m = $meta[$i] ?? [];
            $columns[] = [
                'name' => (string) ($m['name'] ?? ('col_'.$i)),
                'type' => $this->resolveType($m) ?? $this->inferType($rows, $i),
            ];
        }

        $out = [];
        foreach ($rows as $row) {
            $cells = [];
            for ($i = 0; $i < $colCount; $i++) {
                $cells[] = $this->normalizeCell($row[$i] ?? null, $columns[$i]['type']);
            }
            $out[] = $cells;
        }

        return ['columns' => $columns, 'rows' => $out];
    }

    /** Declared-type resolution; null when the meta carries nothing usable. */
    private function resolveType(array $meta): ?string
    {
        // sqlite exposes the column's declared type; it beats the (dynamic)
        // native_type of whatever the first row happened to contain.
        $decl = strtolower(trim((string) ($meta['sqlite:decl_type'] ?? '')));
        if ($decl !== '') {
            return $this->fromDeclaredType($decl);
        }

        $rawNative = trim((string) ($meta['native_type'] ?? ''));
        $native = strtolower($rawNative);
        if ($native !== '' && isset(self::NATIVE_TYPE_MAP[$native])) {
            return self::NATIVE_TYPE_MAP[$native];
        }

        // ClickHouse type names are PARAMETRIC — `Decimal(10, 2)`,
        // `DateTime64(3)`, `LowCardinality(Nullable(String))` — so no flat map
        // can hold them and they need a parser. It returns null for anything
        // that is not a ClickHouse type, which leaves every PDO driver on its
        // existing path (exact map, then value inference).
        // The cloud warehouses (BigQuery, Snowflake) report their own
        // vocabularies — `fixed`, `timestamp_ntz`, `BIGNUMERIC`, `RECORD` —
        // which no PDO driver and no ClickHouse type name can collide with, so
        // this last hop cannot disturb the engines above it.
        if ($rawNative !== '') {
            return ClickHouseTypeMap::normalize($rawNative) ?? WarehouseTypeMap::normalize($rawNative);
        }

        return null;
    }

    /** SQLite declared types are free text ('VARCHAR(80)', 'NUMERIC(10,2)', …) — match by affinity. */
    private function fromDeclaredType(string $decl): string
    {
        return match (true) {
            str_contains($decl, 'bool') => 'boolean',
            str_contains($decl, 'int') => 'number',
            str_contains($decl, 'char') || str_contains($decl, 'clob') || str_contains($decl, 'text') => 'string',
            str_contains($decl, 'blob') => 'binary',
            str_contains($decl, 'real') || str_contains($decl, 'floa')
                || str_contains($decl, 'doub') || str_contains($decl, 'dec') || str_contains($decl, 'num') => 'number',
            str_contains($decl, 'datetime') || str_contains($decl, 'timestamp') => 'datetime',
            str_contains($decl, 'date') => 'date',
            str_contains($decl, 'json') => 'json',
            default => 'string',
        };
    }

    /** Fallback when meta says nothing: sample leading non-null values. */
    private function inferType(array $rows, int $col): string
    {
        $sampled = 0;
        $allNumbers = true;
        $allBools = true;

        foreach ($rows as $row) {
            $v = $row[$col] ?? null;
            if ($v === null) {
                continue;
            }
            if (++$sampled > self::INFER_SAMPLE) {
                break;
            }

            $allBools = $allBools && is_bool($v);
            $allNumbers = $allNumbers && (
                is_int($v) || is_float($v)
                || (is_string($v) && $this->toNumber($v) !== $v)
            );
        }

        if ($sampled === 0) {
            return 'string';
        }

        return $allBools ? 'boolean' : ($allNumbers ? 'number' : 'string');
    }

    private function normalizeCell(mixed $v, string $type): mixed
    {
        if ($v === null) {
            return null;
        }

        // pgsql bytea arrives as a stream resource.
        if (is_resource($v)) {
            return $this->binaryMarker((string) stream_get_contents($v));
        }

        if (is_bool($v)) {
            return $v;
        }

        if (is_int($v) || is_float($v)) {
            if ($type === 'boolean' && ($v === 0 || $v === 1)) {
                return $v === 1;
            }

            return $v;
        }

        if (! is_string($v)) {
            // Exotic driver objects (rare); keep the payload JSON-safe.
            return json_encode($v) ?: '';
        }

        if ($type === 'binary' || ! mb_check_encoding($v, 'UTF-8')) {
            return $this->binaryMarker($v);
        }

        if ($type === 'boolean') {
            $mapped = match (strtolower($v)) {
                't', 'true', '1', "\x01" => true,
                'f', 'false', '0', "\x00" => false,
                default => null,
            };
            if ($mapped !== null) {
                return $mapped;
            }
        }

        if ($type === 'number') {
            return $this->toNumber($v);
        }

        return $v;
    }

    /**
     * Convert a numeric string to int/float only when it round-trips safely:
     *   - int: canonical form (no leading zeros), at most 15 digits (JS-safe);
     *   - float: fraction and/or exponent present, ≤15 mantissa digits.
     * Everything else — '007', 20-digit ids, 'NaN', '1,5' — stays a string.
     */
    private function toNumber(string $v): int|float|string
    {
        if (preg_match('/^-?(?:0|[1-9][0-9]{0,14})$/', $v)) {
            return (int) $v;
        }

        if (preg_match('/^-?(?:0|[1-9][0-9]*)(?:\.[0-9]+)?(?:[eE][+-]?[0-9]+)?$/', $v)
            && preg_match('/[.eE]/', $v)) {
            $mantissa = preg_replace('/[eE][+-]?[0-9]+$/', '', $v);
            if (strlen(preg_replace('/[^0-9]/', '', $mantissa)) <= 15) {
                return (float) $v;
            }
        }

        return $v;
    }

    /** @return array{__binary: true, base64: string} */
    private function binaryMarker(string $bytes): array
    {
        return ['__binary' => true, 'base64' => base64_encode($bytes)];
    }
}
