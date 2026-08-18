<?php

namespace App\Services\DatabaseManager;

/**
 * The SQL Server introspection statements, kept out of
 * {@see ClientDbIntrospector} so they can be asserted without a live server.
 *
 * Source split, mirroring how the mysql/pgsql branches are written:
 *  - INFORMATION_SCHEMA for the portable parts (tables, columns, primary
 *    keys) — the same shape the other engines already use;
 *  - sys.* catalog views for the parts INFORMATION_SCHEMA reports badly on
 *    SQL Server: FOREIGN KEYS (its CONSTRAINT_COLUMN_USAGE loses the
 *    parent→referenced column pairing on composite keys) and INDEXES (which
 *    INFORMATION_SCHEMA does not expose at all).
 *
 * Every statement is scoped to SCHEMA_NAME() — the caller's default schema,
 * normally `dbo` — which is the SQL Server analogue of the pgsql branch's
 * current_schema() and the mysql branch's DATABASE(). The table name always
 * travels as the `:t` binding; nothing is interpolated.
 */
final class SqlSrvIntrospectionSql
{
    /** Tables and views of the default schema, name-ordered. */
    public static function tables(): string
    {
        return 'SELECT table_name AS name, table_type AS type
                FROM information_schema.tables
                WHERE table_schema = SCHEMA_NAME()
                ORDER BY table_name';
    }

    /** Columns of one table in declaration order. */
    public static function columns(): string
    {
        return 'SELECT column_name, data_type, is_nullable
                FROM information_schema.columns
                WHERE table_name = :t AND table_schema = SCHEMA_NAME()
                ORDER BY ordinal_position';
    }

    /** Primary-key column names of one table. */
    public static function primaryKeys(): string
    {
        return "SELECT kcu.column_name AS col
                FROM information_schema.table_constraints tc
                JOIN information_schema.key_column_usage kcu
                  ON tc.constraint_name = kcu.constraint_name AND tc.table_schema = kcu.table_schema
                WHERE tc.constraint_type = 'PRIMARY KEY'
                  AND tc.table_name = :t AND tc.table_schema = SCHEMA_NAME()
                ORDER BY kcu.ordinal_position";
    }

    /** Foreign keys of one table as (column → referenced table.column) rows. */
    public static function foreignKeys(): string
    {
        return 'SELECT pc.name AS col, rt.name AS ref_table, rc.name AS ref_col
                FROM sys.foreign_key_columns fkc
                JOIN sys.tables pt ON pt.object_id = fkc.parent_object_id
                JOIN sys.columns pc ON pc.object_id = fkc.parent_object_id AND pc.column_id = fkc.parent_column_id
                JOIN sys.tables rt ON rt.object_id = fkc.referenced_object_id
                JOIN sys.columns rc ON rc.object_id = fkc.referenced_object_id AND rc.column_id = fkc.referenced_column_id
                WHERE pt.name = :t AND SCHEMA_NAME(pt.schema_id) = SCHEMA_NAME()';
    }

    /**
     * Indexes of one table, one row per indexed column in key order. Heaps
     * report an unnamed index (name IS NULL) which is filtered out.
     */
    public static function indexes(): string
    {
        return 'SELECT i.name AS name, i.is_unique AS uniq, c.name AS col
                FROM sys.indexes i
                JOIN sys.tables t ON t.object_id = i.object_id
                JOIN sys.index_columns ic ON ic.object_id = i.object_id AND ic.index_id = i.index_id
                JOIN sys.columns c ON c.object_id = ic.object_id AND c.column_id = ic.column_id
                WHERE t.name = :t AND SCHEMA_NAME(t.schema_id) = SCHEMA_NAME() AND i.name IS NOT NULL
                ORDER BY i.name, ic.key_ordinal';
    }
}
