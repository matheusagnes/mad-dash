<?php

namespace App\Services\Browse;

use App\Models\BrowseTable;
use App\Models\DataSource;
use App\Models\DataSourceSchema;
use App\Services\DatabaseManager\SchemaCache;
use App\Services\Metadata\MetadataSync;
use Illuminate\Support\Facades\DB;
use Throwable;

/**
 * Keeps `browse_tables` in step with `data_source_schemas`.
 *
 * The indexer is driven by the DataSourceSchema model hook, which means every
 * path that refreshes a schema — the six-hourly `mad-dash:sync-schemas` sweep,
 * the read-through miss in {@see SchemaCache},
 * the "refresh" button — feeds the browse index for free. There is deliberately
 * no second scheduler entry and no second introspection: this class only
 * reshapes bytes that are already in the app database.
 *
 * TENANCY. It runs from a queue worker as often as from a request, so it never
 * relies on the ambient TenantContext: the organization is derived from the
 * data source row and both the read and the write drop the global scope.
 *
 * The write is a full replace inside one transaction (delete the source's rows,
 * insert the new ones). Diffing would save writes on a schema that did not
 * change, but a replace is the only shape that cannot leave a dropped table
 * lingering in search results, and it runs once every six hours per connection.
 */
class SchemaIndexer
{
    /** Chunk size for the bulk insert — small enough for sqlite's 999 vars. */
    private const INSERT_CHUNK = 100;

    /** Columns indexed per table into `search_text` (a haystack, not a list). */
    private const MAX_INDEXED_COLUMNS = 500;

    /**
     * Rebuild the index for one data source from an introspection payload.
     *
     * @param  array<string, mixed>  $schema  the ClientDbIntrospector shape
     * @return int number of tables indexed
     */
    public function index(DataSource $dataSource, array $schema): int
    {
        $tables = is_array($schema['tables'] ?? null) ? $schema['tables'] : [];
        $now = now();
        $rows = [];
        $seen = [];

        foreach ($tables as $table) {
            if (! is_array($table) || ! is_string($table['name'] ?? null) || $table['name'] === '') {
                continue;
            }

            // The unique index is (data_source_id, table_name); an engine that
            // somehow reports a name twice must not fail the whole rebuild.
            if (isset($seen[$table['name']])) {
                continue;
            }
            $seen[$table['name']] = true;

            $columns = $this->columns($table);

            $rows[] = [
                'organization_id' => $dataSource->organization_id,
                'data_source_id' => $dataSource->id,
                'schema_name' => $this->schemaLabel($dataSource),
                'table_name' => mb_substr($table['name'], 0, 191),
                'table_type' => ($table['type'] ?? 'table') === 'view' ? 'view' : 'table',
                'row_estimate' => is_numeric($table['rowCount'] ?? null) ? (int) $table['rowCount'] : null,
                'columns_count' => count($columns),
                'columns_json' => json_encode($columns, JSON_UNESCAPED_UNICODE | JSON_UNESCAPED_SLASHES),
                'search_text' => $this->haystack($table['name'], $columns),
                'synced_at' => $now,
                'created_at' => $now,
                'updated_at' => $now,
            ];
        }

        DB::transaction(function () use ($dataSource, $rows): void {
            BrowseTable::query()
                ->withoutGlobalScope('organization')
                ->where('data_source_id', $dataSource->id)
                ->delete();

            foreach (array_chunk($rows, self::INSERT_CHUNK) as $chunk) {
                BrowseTable::query()->withoutGlobalScope('organization')->insert($chunk);
            }
        });

        $this->reconcileMetadata($dataSource, $rows);

        return count($rows);
    }

    /**
     * Hand the freshly indexed surface to {@see MetadataSync}, which marks the
     * presentation metadata of a vanished table/column as ORPHANED instead of
     * deleting it — a column renamed away and back must not lose its label.
     *
     * Metadata is advisory, so a failure here can never fail the sync that
     * produced the source of truth: a stale orphan flag self-heals on the next
     * sweep, exactly like the index itself.
     *
     * @param  list<array<string, mixed>>  $rows  the rows just written
     */
    private function reconcileMetadata(DataSource $dataSource, array $rows): void
    {
        try {
            $schema = [];

            foreach ($rows as $row) {
                $columns = json_decode((string) $row['columns_json'], true);
                $schema[(string) $row['table_name']] = array_values(array_map(
                    fn (array $column) => (string) $column['name'],
                    array_filter(is_array($columns) ? $columns : [], is_array(...)),
                ));
            }

            app(MetadataSync::class)->reconcile($dataSource, $schema);
        } catch (Throwable) {
            // Intentionally swallowed — see above.
        }
    }

    /** Re-index from the cached row (used by the model hook). */
    public function indexFromCache(DataSourceSchema $row): void
    {
        $dataSource = DataSource::query()
            ->withoutGlobalScope('organization')
            ->withTrashed()
            ->whereKey($row->data_source_id)
            ->first();

        if ($dataSource === null || $dataSource->organization_id === null) {
            return;
        }

        $schema = json_decode((string) $row->schema_json, true);

        $this->index($dataSource, is_array($schema) ? $schema : []);
    }

    /** Drops one connection's rows (a purged data source). */
    public function forget(int $dataSourceId): void
    {
        BrowseTable::query()
            ->withoutGlobalScope('organization')
            ->where('data_source_id', $dataSourceId)
            ->delete();
    }

    /**
     * Normalized column descriptors, capped. Only the keys the browser and the
     * X-ray heuristics read are kept — the index is not a second schema store.
     *
     * @param  array<string, mixed>  $table
     * @return list<array<string, mixed>>
     */
    private function columns(array $table): array
    {
        $columns = is_array($table['columns'] ?? null) ? $table['columns'] : [];
        $out = [];

        foreach ($columns as $column) {
            if (! is_array($column) || ! is_string($column['name'] ?? null)) {
                continue;
            }

            $out[] = [
                'name' => $column['name'],
                'type' => is_string($column['type'] ?? null) ? $column['type'] : '',
                'isPrimary' => (bool) ($column['isPrimary'] ?? false),
                'isForeign' => (bool) ($column['isForeign'] ?? false),
                'allowNull' => (bool) ($column['allowNull'] ?? true),
            ];

            if (count($out) >= self::MAX_INDEXED_COLUMNS) {
                break;
            }
        }

        return $out;
    }

    /**
     * The lowercased haystack a search LIKEs against: the table name followed
     * by every column name, space separated. Types are excluded on purpose —
     * "int" would match half the workspace.
     *
     * @param  list<array<string, mixed>>  $columns
     */
    private function haystack(string $table, array $columns): string
    {
        $parts = [$table, ...array_map(fn (array $c) => (string) $c['name'], $columns)];

        return mb_strtolower(implode(' ', $parts));
    }

    /**
     * The grouping label above the table list. Introspection only ever reads
     * the connection's DEFAULT schema, so the honest label is the database the
     * connection points at (the file name for sqlite).
     */
    private function schemaLabel(DataSource $dataSource): ?string
    {
        $database = $dataSource->database;

        if (! is_string($database) || $database === '') {
            return null;
        }

        if ($dataSource->engine === 'sqlite') {
            $database = basename($database);
        }

        return mb_substr($database, 0, 191);
    }
}
