<?php

namespace App\Services\DatabaseManager;

/**
 * ClickHouse type name => mad-dash normalized type
 * (number | boolean | string | date | datetime | json | binary).
 *
 * Why this cannot be a flat lookup like ResultNormalizer::NATIVE_TYPE_MAP:
 * ClickHouse type names are a small ALGEBRA, not an enum. `Decimal(10, 2)`,
 * `DateTime64(3, 'UTC')`, `LowCardinality(Nullable(String))`, `Array(UInt8)`
 * and `Enum8('a' = 1)` are all legal column types, so the wrappers are peeled
 * first and the head of what remains decides.
 *
 * Wrappers peeled:
 *   Nullable(T)        nullability is not a type here — the frontend already
 *                      renders NULL cells on every engine
 *   LowCardinality(T)  a STORAGE encoding (dictionary), never a semantic type
 *
 * Containers (Array/Map/Tuple/Nested) deliberately do NOT unwrap to their
 * element type: a cell holding a list is rendered as text, so `Array(UInt8)`
 * is a string column, not a number one.
 *
 * Anything unrecognized falls back to `string` — the same fail-soft default
 * ResultNormalizer uses — because an unknown type still serializes as text.
 */
final class ClickHouseTypeMap
{
    /**
     * Normalize a ClickHouse type name.
     *
     * Returns NULL when the input is not a ClickHouse type at all, which is
     * what lets ResultNormalizer try this map for every driver without
     * disturbing the PDO engines: their unknown native types keep falling
     * through to value-based inference.
     */
    public static function normalize(string $type): ?string
    {
        $head = self::head(self::unwrap($type));

        if ($head === '') {
            return null;
        }

        return match (true) {
            // Bool is a UInt8 alias, but a column DECLARED Bool means boolean.
            $head === 'bool' || $head === 'boolean' => 'boolean',
            // Order matters: datetime/datetime64 must win over the date prefix.
            str_starts_with($head, 'datetime') => 'datetime',
            $head === 'date' || $head === 'date32' => 'date',
            $head === 'json' || $head === 'object' => 'json',
            str_starts_with($head, 'int') || str_starts_with($head, 'uint')
                || str_starts_with($head, 'float') || str_starts_with($head, 'decimal')
                || $head === 'bfloat16' => 'number',
            $head === 'string' || $head === 'fixedstring' || $head === 'uuid'
                || str_starts_with($head, 'enum') || $head === 'ipv4' || $head === 'ipv6'
                || $head === 'array' || $head === 'map' || $head === 'tuple'
                || $head === 'nested' || $head === 'interval'
                || str_starts_with($head, 'aggregatefunction')
                || str_starts_with($head, 'simpleaggregatefunction') => 'string',
            default => null,
        };
    }

    /**
     * Same mapping, narrowed to the five semantic FIELD types a dataset uses
     * (json/binary collapse to string). Unknown types become `string` rather
     * than null — a field always needs a type.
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
     * Does this type admit NULL? ClickHouse columns are NOT NULL unless they
     * are explicitly wrapped, so nullability is readable from the type name
     * alone — there is no is_nullable catalog column to consult.
     * LowCardinality(Nullable(String)) counts, hence the nesting-aware match.
     */
    public static function isNullable(string $type): bool
    {
        return preg_match('/\bNullable\s*\(/i', $type) === 1;
    }

    /** Strip the Nullable()/LowCardinality() wrappers, innermost last. */
    private static function unwrap(string $type): string
    {
        $type = trim($type);

        // Loop, not recursion on a regex: LowCardinality(Nullable(String))
        // nests, and each pass peels exactly one layer.
        for ($i = 0; $i < 8; $i++) {
            if (preg_match('/^(?:Nullable|LowCardinality)\s*\((.*)\)$/is', $type, $m) !== 1) {
                break;
            }
            $type = trim($m[1]);
        }

        return $type;
    }

    /** The bare type name, without parameters: `Decimal(10, 2)` => `decimal`. */
    private static function head(string $type): string
    {
        preg_match('/^[A-Za-z_][A-Za-z0-9_]*/', $type, $m);

        return strtolower($m[0] ?? '');
    }
}
