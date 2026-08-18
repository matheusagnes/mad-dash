<?php

namespace App\Services\DatabaseManager;

use App\Services\Query\ResultNormalizer;

/**
 * One entry point for the cloud-warehouse type vocabularies, so
 * {@see ResultNormalizer} needs a single extra hop rather
 * than one per engine.
 *
 * Position in ResultNormalizer's resolution order:
 *
 *   sqlite declared type → driver native_type map → ClickHouse parser
 *   → THIS → value inference → 'string'
 *
 * Reaching here at all means no PDO driver claimed the name and it is not a
 * ClickHouse type either, so the only names that can arrive are the ones the
 * warehouse transports report: `fixed`, `timestamp_ntz`, `variant` (Snowflake)
 * and `BIGNUMERIC`, `RECORD`, `BYTES`, `GEOGRAPHY` (BigQuery). None of them
 * collides with a PDO driver's native type, which is why bolting this on
 * cannot disturb the five existing engines.
 *
 * BigQuery is tried first only because its vocabulary is the smaller one; the
 * overlapping names (`date`, `time`, `json`, `string`, `boolean`) resolve to
 * the same normalized type in both maps, so the order cannot change an answer.
 */
final class WarehouseTypeMap
{
    /** @return string|null normalized type, or null when the name is not ours */
    public static function normalize(string $type): ?string
    {
        return BigQueryTypeMap::normalize($type) ?? SnowflakeTypeMap::normalize($type);
    }
}
