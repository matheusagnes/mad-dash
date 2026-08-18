<?php

namespace App\Services\DatabaseManager;

/**
 * The ClickHouse introspection statements, kept out of the transport so they
 * can be asserted without a live server — the same split
 * {@see SqlSrvIntrospectionSql} uses.
 *
 * Everything comes from the `system.*` catalog (ClickHouse has no
 * INFORMATION_SCHEMA on older versions and its compatibility view is a thin
 * wrapper over these tables anyway), scoped to the data source's `database`,
 * which is the ClickHouse analogue of the pgsql branch's current_schema().
 *
 * Two structural facts shape the output:
 *
 *  - FOREIGN KEYS DO NOT EXIST in ClickHouse. There is no catalog to read and
 *    nothing to emulate, so the transport reports an empty FK list and the
 *    schema tree simply shows no relations. Datasets still join freely — joins
 *    are declared in the semantic model, not discovered from constraints.
 *  - SECONDARY INDEXES do not exist either in the b-tree sense. A MergeTree
 *    table has a sparse PRIMARY KEY (its sorting key) and optional
 *    data-skipping indices; the primary key is what a user needs to see, and
 *    it arrives per COLUMN as `is_in_primary_key`, so `indexes` stays empty
 *    rather than inventing entries.
 *
 * Both statements bind their scope (`:db`, `:t`); nothing is interpolated.
 */
final class ClickHouseIntrospectionSql
{
    /**
     * Tables and views of one database, name-ordered.
     *
     * `total_rows` is the engine's own row counter — exact for MergeTree,
     * NULL for engines that cannot answer cheaply (Distributed, Merge, most
     * table functions). Reading it costs nothing, while a COUNT(*) per table
     * would scan a column of every table in the database.
     */
    public static function tables(): string
    {
        return 'SELECT name, engine, total_rows
                FROM system.tables
                WHERE database = :db
                ORDER BY name';
    }

    /**
     * Every column of the database in one round trip, grouped by the caller.
     * ClickHouse databases are wide but shallow (no schemas), so this stays a
     * single request instead of the per-table N+1 the PDO introspector needs.
     */
    public static function columns(): string
    {
        return 'SELECT table, name, type, is_in_primary_key
                FROM system.columns
                WHERE database = :db
                ORDER BY table, position';
    }

    /** Columns of ONE table, in declaration order. */
    public static function tableColumns(): string
    {
        return 'SELECT table, name, type, is_in_primary_key
                FROM system.columns
                WHERE database = :db AND table = :t
                ORDER BY position';
    }
}
