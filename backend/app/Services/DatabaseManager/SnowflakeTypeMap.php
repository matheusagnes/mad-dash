<?php

namespace App\Services\DatabaseManager;

use App\Services\Query\ResultNormalizer;

/**
 * Snowflake type name => mad-dash normalized type
 * (number | boolean | string | date | datetime | json | binary).
 *
 * Like BigQuery, Snowflake answers with two vocabularies and both land here:
 *
 *   the SQL API result   the INTERNAL type names —  `fixed`, `real`, `text`,
 *                        `timestamp_ntz`, `variant`. They arrive in
 *                        `resultSetMetaData.rowType[].type`, always lowercase.
 *   INFORMATION_SCHEMA   the SQL names — NUMBER(38,0), FLOAT, VARCHAR(16777216),
 *                        TIMESTAMP_NTZ(9), VARIANT, BINARY(8388608).
 *
 * ── The three families worth knowing ──────────────────────────────────────
 * NUMBER    every exact numeric is NUMBER(p, s) — INT, BIGINT, DECIMAL and
 *           NUMERIC are all aliases of it, and the API calls it `fixed`.
 *           Scale decides int-vs-float on the wire, never the type name, so
 *           the values stay STRINGS out of the transport and
 *           {@see ResultNormalizer} applies the same
 *           precision-preserving rule it applies to every other engine
 *           (>15 digits stays text rather than losing precision in JS).
 * TIMESTAMP three variants, not one: _NTZ (wall clock, no zone), _LTZ (an
 *           instant rendered in the session zone) and _TZ (an instant plus its
 *           own offset). All three are the product's `datetime`; the transport
 *           is what turns Snowflake's numeric epoch encoding into a readable
 *           timestamp, and it pins the session to UTC so _LTZ is stable.
 * VARIANT   the semi-structured family (VARIANT / OBJECT / ARRAY). Snowflake
 *           already hands these over as JSON TEXT, so they degrade to `json`
 *           (OBJECT/VARIANT) and `string` (ARRAY — a cell holding a list is
 *           text, the same call ClickHouse's Array(T) and BigQuery's REPEATED
 *           get) instead of crashing or being dropped.
 *
 * Anything unrecognized returns NULL so ResultNormalizer keeps falling through
 * to its value-based inference.
 */
final class SnowflakeTypeMap
{
    public static function normalize(string $type): ?string
    {
        $head = self::head($type);

        if ($head === '') {
            return null;
        }

        return match (true) {
            $head === 'boolean' || $head === 'bool' => 'boolean',
            // Order matters: every `timestamp*` spelling must win before the
            // bare `date` branch, and `datetime` is an alias of TIMESTAMP_NTZ.
            str_starts_with($head, 'timestamp') || $head === 'datetime' => 'datetime',
            $head === 'date' => 'date',
            // TIME has no date part; it is text like it is on the PDO engines.
            $head === 'time' => 'string',
            $head === 'fixed' || $head === 'number' || $head === 'numeric'
                || $head === 'decimal' || $head === 'int' || $head === 'integer'
                || $head === 'bigint' || $head === 'smallint' || $head === 'tinyint'
                || $head === 'byteint' => 'number',
            $head === 'real' || $head === 'float' || $head === 'float4'
                || $head === 'float8' || $head === 'double' => 'number',
            $head === 'text' || $head === 'varchar' || $head === 'char'
                || $head === 'character' || $head === 'string' => 'string',
            $head === 'binary' || $head === 'varbinary' => 'binary',
            $head === 'variant' || $head === 'object' => 'json',
            $head === 'array' => 'string',
            $head === 'geography' || $head === 'geometry' => 'string',
            default => null,
        };
    }

    /**
     * Same mapping narrowed to the five semantic FIELD types a dataset uses.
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
     * `NUMBER(38,0)` => `number`, `TIMESTAMP_NTZ(9)` => `timestamp_ntz`.
     */
    private static function head(string $type): string
    {
        preg_match('/^[A-Za-z_][A-Za-z0-9_]*/', trim($type), $m);

        return strtolower($m[0] ?? '');
    }
}
