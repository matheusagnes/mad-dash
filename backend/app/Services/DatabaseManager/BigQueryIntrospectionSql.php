<?php

namespace App\Services\DatabaseManager;

use App\Services\DatabaseManager\Transport\BigQueryEndpoint;

/**
 * The BigQuery introspection statements, kept out of the transport so they can
 * be asserted without a live warehouse — the same split
 * {@see SqlSrvIntrospectionSql} and {@see ClickHouseIntrospectionSql} use.
 *
 * Everything comes from `INFORMATION_SCHEMA`, which BigQuery scopes to ONE
 * dataset: the views live at `project.dataset.INFORMATION_SCHEMA.TABLES`, so
 * the dataset is part of the FROM clause and not a WHERE predicate. That means
 * project and dataset are spliced as IDENTIFIERS — they are validated by
 * {@see BigQueryEndpoint::qualify()} first, which rejects anything outside
 * Google's own character rules, so no user input can escape the backticks.
 * Everything that CAN be a parameter (the table name) is one.
 *
 * Cost: INFORMATION_SCHEMA queries are metadata queries — they read no table
 * data. BigQuery still applies its 10 MB per-query minimum, so a full
 * introspection costs a few tenths of a cent, not a table scan.
 *
 * Two structural facts shape the output:
 *
 *  - CONSTRAINTS ARE NOT ENFORCED. BigQuery gained informational PRIMARY
 *    KEY / FOREIGN KEY metadata, but it is unenforced, opt-in and absent from
 *    virtually every real dataset, so the transport reports no keys rather
 *    than paying two extra metadata queries per introspection for a field that
 *    would be empty. Datasets still join freely — joins are declared in the
 *    semantic model, not discovered from constraints.
 *  - THERE ARE NO INDEXES to report (BigQuery has no b-trees; it has
 *    partitioning and clustering, which are table-level physical layout, not
 *    a schema-tree concept), so `indexes` stays empty rather than inventing
 *    entries.
 */
final class BigQueryIntrospectionSql
{
    /**
     * Tables and views of one dataset, name-ordered.
     *
     * `table_type` is 'BASE TABLE' | 'VIEW' | 'MATERIALIZED VIEW' |
     * 'EXTERNAL' | 'CLONE' | 'SNAPSHOT'.
     */
    public static function tables(string $project, string $dataset): string
    {
        return 'SELECT table_name, table_type
                FROM '.BigQueryEndpoint::qualify($project, $dataset).'.INFORMATION_SCHEMA.TABLES
                ORDER BY table_name';
    }

    /**
     * Every column of the dataset in one round trip, grouped by the caller —
     * a BigQuery dataset is flat (no schemas below it), so this replaces the
     * per-table N+1 the PDO introspector cannot avoid.
     *
     * `data_type` is the STANDARD-SQL spelling, including the nested forms
     * (`ARRAY<STRUCT<id INT64>>`), which is exactly what the schema tree
     * should show and what {@see BigQueryTypeMap} parses.
     */
    public static function columns(string $project, string $dataset): string
    {
        return 'SELECT table_name, column_name, data_type, is_nullable, ordinal_position
                FROM '.BigQueryEndpoint::qualify($project, $dataset).'.INFORMATION_SCHEMA.COLUMNS
                ORDER BY table_name, ordinal_position';
    }

    /** Columns of ONE table, in declaration order. The table name is a PARAMETER. */
    public static function tableColumns(string $project, string $dataset): string
    {
        return 'SELECT table_name, column_name, data_type, is_nullable, ordinal_position
                FROM '.BigQueryEndpoint::qualify($project, $dataset).'.INFORMATION_SCHEMA.COLUMNS
                WHERE table_name = :t
                ORDER BY ordinal_position';
    }

    /**
     * Row counts, from the storage metadata rather than a COUNT(*).
     *
     * `INFORMATION_SCHEMA.TABLE_STORAGE` carries the engine's own row counter,
     * so reading it costs nothing while a COUNT(*) per table would scan a
     * column of every table in the dataset — on BigQuery that is a BILLED
     * scan, which is exactly the kind of surprise this connector exists to
     * avoid.
     *
     * It is REGION-scoped (`project.region-us.INFORMATION_SCHEMA.TABLE_STORAGE`),
     * not dataset-scoped, so it is only available when the connection declares
     * its location — and the caller treats a failure here as "no counts",
     * never as a failed introspection (the view needs
     * `bigquery.tables.list` on the project, which a dataset-scoped reader may
     * not have).
     */
    public static function rowCounts(string $project, string $location): string
    {
        // Re-validated here rather than trusted from the caller: this is the
        // only other place a value is spliced into an identifier position.
        $region = BigQueryEndpoint::location(['location' => $location]) ?? '';

        return 'SELECT table_name, total_rows
                FROM `'.BigQueryEndpoint::assertProject($project).'`.`region-'.strtolower($region).'`'
                .'.INFORMATION_SCHEMA.TABLE_STORAGE
                WHERE table_schema = :db';
    }
}
