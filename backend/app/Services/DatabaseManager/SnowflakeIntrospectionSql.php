<?php

namespace App\Services\DatabaseManager;

use App\Services\DatabaseManager\Transport\SnowflakeIdentifier;

/**
 * The Snowflake introspection statements, kept out of the transport so they
 * can be asserted without a live warehouse — the same split
 * {@see SqlSrvIntrospectionSql} and {@see ClickHouseIntrospectionSql} use.
 *
 * Everything comes from `INFORMATION_SCHEMA`, which Snowflake scopes to ONE
 * DATABASE: the views live at `DATABASE.INFORMATION_SCHEMA.TABLES` and carry
 * every schema of that database, so the database is spliced as an IDENTIFIER
 * (already resolved and quoted by {@see SnowflakeIdentifier}) and the schema
 * is a PARAMETER.
 *
 * Cost: INFORMATION_SCHEMA is metadata served from the cloud services layer.
 * It does not touch a virtual warehouse and does not consume credits, which is
 * why the schema sync can run every six hours against a suspended warehouse.
 *
 * Two structural facts shape the output:
 *
 *  - CONSTRAINTS ARE NOT ENFORCED and Snowflake's INFORMATION_SCHEMA has no
 *    KEY_COLUMN_USAGE view to read the columns of one from; the column list
 *    only exists behind `SHOW PRIMARY KEYS`, which is not a query. So the
 *    transport reports no keys — datasets still join freely, because joins are
 *    declared in the semantic model, not discovered from constraints.
 *  - THERE ARE NO INDEXES. Snowflake has micro-partitions and clustering keys,
 *    which are physical layout rather than a schema-tree concept, so `indexes`
 *    stays empty rather than inventing entries.
 *
 * Bindings are POSITIONAL (`?`), which is what the SQL API's `bindings` map
 * expects; nothing is interpolated.
 */
final class SnowflakeIntrospectionSql
{
    /**
     * Tables and views of one schema, name-ordered.
     *
     * `row_count` is Snowflake's own counter (populated for base tables, NULL
     * for views and external tables). Reading it costs nothing, while a
     * COUNT(*) per table would resume the warehouse and scan every table.
     *
     * @param  string  $database  a STORED database name (see SnowflakeIdentifier)
     */
    public static function tables(string $database): string
    {
        return 'SELECT table_name, table_type, row_count
                FROM '.SnowflakeIdentifier::quote($database).'.INFORMATION_SCHEMA.TABLES
                WHERE table_schema = ?
                ORDER BY table_name';
    }

    /**
     * Every column of the schema in one round trip, grouped by the caller —
     * this replaces the per-table N+1 the PDO introspector cannot avoid.
     */
    public static function columns(string $database): string
    {
        return 'SELECT table_name, column_name, data_type, is_nullable, ordinal_position
                FROM '.SnowflakeIdentifier::quote($database).'.INFORMATION_SCHEMA.COLUMNS
                WHERE table_schema = ?
                ORDER BY table_name, ordinal_position';
    }

    /** Columns of ONE table, in declaration order. */
    public static function tableColumns(string $database): string
    {
        return 'SELECT table_name, column_name, data_type, is_nullable, ordinal_position
                FROM '.SnowflakeIdentifier::quote($database).'.INFORMATION_SCHEMA.COLUMNS
                WHERE table_schema = ? AND table_name = ?
                ORDER BY ordinal_position';
    }
}
