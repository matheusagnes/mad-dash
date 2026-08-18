<?php

namespace App\Services\DatabaseManager;

use App\Services\Query\ResultNormalizer;

/**
 * BigQuery type name => mad-dash normalized type
 * (number | boolean | string | date | datetime | json | binary).
 *
 * BigQuery answers with TWO vocabularies and both reach this map:
 *
 *   the REST schema      legacy names — INTEGER, FLOAT, BOOLEAN, RECORD.
 *                        `jobs.query` still reports these in `schema.fields[].type`.
 *   INFORMATION_SCHEMA   standard-SQL names — INT64, FLOAT64, BOOL, STRUCT<…>,
 *                        ARRAY<…>, NUMERIC(38, 9).
 *
 * They are aliases of the same types, so both spellings are accepted here and
 * the parametric/parametrized forms (`NUMERIC(10, 2)`, `ARRAY<STRUCT<a INT64>>`)
 * are reduced to their head first — a flat lookup could not hold them.
 *
 * ── How the nested types degrade ──────────────────────────────────────────
 * BigQuery is not flat: a column may be a STRUCT, an ARRAY, or an ARRAY of
 * STRUCTs nested several levels deep. mad-dash renders a TABLE of scalar
 * cells, so instead of failing on such a column the transport serializes the
 * value to compact JSON text and reports it here as:
 *
 *   STRUCT / RECORD  → `json`   the frontend already renders json cells
 *   ARRAY / REPEATED → `string` a list is text, exactly like ClickHouse's
 *                               Array(T) — the elements are NOT unwrapped to
 *                               their element type, because the CELL holds a
 *                               list, not a number
 *   GEOGRAPHY        → `string` WKT text
 *   RANGE / INTERVAL → `string`
 *
 * Nothing crashes and nothing is silently dropped: the cell shows the JSON.
 *
 * Anything unrecognized returns NULL, which lets
 * {@see ResultNormalizer} keep falling through to its
 * existing value-based inference instead of being disturbed by this map.
 */
final class BigQueryTypeMap
{
    /**
     * Normalize a BigQuery type name; null when it is not one.
     */
    public static function normalize(string $type): ?string
    {
        $head = self::head($type);

        if ($head === '') {
            return null;
        }

        return match (true) {
            $head === 'bool' || $head === 'boolean' => 'boolean',
            // Order matters: `datetime` must win before the `date` prefix.
            $head === 'datetime' || $head === 'timestamp' => 'datetime',
            $head === 'date' => 'date',
            $head === 'time' => 'string',
            $head === 'int64' || $head === 'integer' || $head === 'smallint'
                || $head === 'bigint' || $head === 'tinyint' || $head === 'byteint'
                || $head === 'float64' || $head === 'float'
                || $head === 'numeric' || $head === 'decimal'
                || $head === 'bignumeric' || $head === 'bigdecimal' => 'number',
            $head === 'string' => 'string',
            $head === 'bytes' => 'binary',
            $head === 'json' => 'json',
            // Nested/semi-structured — see the class docblock.
            $head === 'struct' || $head === 'record' => 'json',
            $head === 'array' || $head === 'repeated' => 'string',
            $head === 'geography' || $head === 'interval' || $head === 'range' => 'string',
            default => null,
        };
    }

    /**
     * Same mapping narrowed to the five semantic FIELD types a dataset uses
     * (json/binary collapse to string). A field always needs a type, so an
     * unknown one becomes `string` rather than null.
     */
    public static function fieldType(string $type): string
    {
        return match (self::normalize($type)) {
            'number' => 'number',
            'boolean' => 'boolean',
            'date' => 'date',
            'datetime' => 'datetime',
            default => 'string',
        };
    }

    /**
     * The bare type name, lowercased and without parameters:
     * `NUMERIC(10, 2)` => `numeric`, `ARRAY<STRUCT<a INT64>>` => `array`.
     */
    private static function head(string $type): string
    {
        preg_match('/^[A-Za-z_][A-Za-z0-9_]*/', trim($type), $m);

        return strtolower($m[0] ?? '');
    }
}
