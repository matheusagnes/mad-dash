<?php

namespace App\Services\Metadata;

use App\Models\ColumnMetadata;
use App\Models\DataSource;
use App\Models\TableMetadata;

/**
 * Reconciles the metadata rows of one connection against what introspection
 * currently reports — the "sync-safe" half of the feature.
 *
 * A schema sync is a full rebuild of the browse index, and a customer schema
 * changes for boring reasons: a column is renamed in a migration, a table is
 * moved and moved back, a view is dropped and recreated. If metadata rows were
 * deleted whenever their column stopped being reported, the label somebody
 * typed would be lost by a deploy that renamed a column away and back within
 * the hour.
 *
 * So nothing is ever deleted here. A row whose table or column is no longer
 * reported gets `orphaned_at` STAMPED; a row that comes back gets it CLEARED
 * and resumes working exactly as before. Orphans are listed in the admin UI,
 * where a human can prune the ones that really are gone
 * ({@see MetadataWriter::pruneOrphans()}).
 *
 * COST. Metadata rows are sparse (only what an admin actually customised), so
 * the whole reconciliation is one SELECT of those rows plus at most two bulk
 * UPDATEs per table — never a query per column, and never a query per table of
 * the customer schema.
 */
class MetadataSync
{
    public function __construct(private readonly MetadataRepository $repository) {}

    /**
     * @param  array<string, list<string>>  $schema  table name → column names now reported
     * @return array{orphaned: int, restored: int}
     */
    public function reconcile(DataSource $dataSource, array $schema): array
    {
        $dataSourceId = (int) $dataSource->id;
        $now = now();

        $tableNames = [];
        $columnNames = [];

        foreach ($schema as $table => $columns) {
            $tableNames[(string) $table] = true;
            foreach ($columns as $column) {
                $columnNames[(string) $table.'.'.(string) $column] = true;
            }
        }

        $orphaned = 0;
        $restored = 0;

        $tables = TableMetadata::query()
            ->withoutGlobalScope('organization')
            ->where('data_source_id', $dataSourceId)
            ->get(['id', 'table_name', 'orphaned_at']);

        [$toOrphan, $toRestore] = $this->partition(
            $tables,
            fn ($row) => isset($tableNames[(string) $row->table_name]),
        );

        $orphaned += $this->stamp(TableMetadata::query(), $toOrphan, $now);
        $restored += $this->stamp(TableMetadata::query(), $toRestore, null);

        $columns = ColumnMetadata::query()
            ->withoutGlobalScope('organization')
            ->where('data_source_id', $dataSourceId)
            ->get(['id', 'table_name', 'column_name', 'orphaned_at']);

        [$toOrphan, $toRestore] = $this->partition(
            $columns,
            fn ($row) => isset($columnNames[(string) $row->table_name.'.'.(string) $row->column_name]),
        );

        $orphaned += $this->stamp(ColumnMetadata::query(), $toOrphan, $now);
        $restored += $this->stamp(ColumnMetadata::query(), $toRestore, null);

        if ($orphaned > 0 || $restored > 0) {
            $this->repository->forget($dataSourceId);
        }

        return ['orphaned' => $orphaned, 'restored' => $restored];
    }

    /**
     * Ids that must gain `orphaned_at` and ids that must lose it. Rows already
     * in the right state are skipped, so a sync over an unchanged schema writes
     * nothing at all.
     *
     * @param  iterable<object>  $rows
     * @param  callable(object): bool  $exists
     * @return array{0: list<int>, 1: list<int>}
     */
    private function partition(iterable $rows, callable $exists): array
    {
        $toOrphan = [];
        $toRestore = [];

        foreach ($rows as $row) {
            $present = $exists($row);
            $isOrphan = $row->orphaned_at !== null;

            if (! $present && ! $isOrphan) {
                $toOrphan[] = (int) $row->id;
            } elseif ($present && $isOrphan) {
                $toRestore[] = (int) $row->id;
            }
        }

        return [$toOrphan, $toRestore];
    }

    /**
     * @param  \Illuminate\Database\Eloquent\Builder<*>  $query
     * @param  list<int>  $ids
     */
    private function stamp($query, array $ids, mixed $value): int
    {
        if ($ids === []) {
            return 0;
        }

        // Chunked so a connection with a very large customised surface never
        // hits an engine's bound-parameter ceiling.
        $changed = 0;

        foreach (array_chunk($ids, 500) as $chunk) {
            $changed += (clone $query)
                ->withoutGlobalScope('organization')
                ->whereIn('id', $chunk)
                ->update(['orphaned_at' => $value, 'updated_at' => now()]);
        }

        return $changed;
    }
}
