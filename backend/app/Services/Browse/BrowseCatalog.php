<?php

namespace App\Services\Browse;

use App\Models\BrowseTable;
use App\Models\DataSource;
use App\Models\DataSourceSchema;
use App\Models\User;
use App\Services\Access\AccessPolicy;
use App\Services\Access\RowConnectionPolicy;
use App\Services\Metadata\MetadataMap;
use App\Services\Metadata\MetadataRepository;
use Illuminate\Contracts\Pagination\LengthAwarePaginator;
use Illuminate\Database\Eloquent\Builder;

/**
 * Read side of "Explorar dados": which connections a member may browse, and
 * the paginated / searchable table list under them.
 *
 * Everything is answered from the APP database (`browse_tables`, kept current
 * by {@see SchemaIndexer}) — listing tables never touches a customer database,
 * which is what lets this screen open instantly on a workspace with thousands
 * of tables and a connection that happens to be down.
 *
 * PERMISSIONS. Every query is filtered through {@see AccessPolicy}: a
 * restricted connection the member was not granted contributes no connection
 * entry and no table rows, exactly as if it did not exist.
 *
 * SEARCH. One `LIKE` over `search_text` (the lowercased "table name + column
 * names" haystack) finds both a table and a column match in a single pass; the
 * ordering promotes a table-name PREFIX hit above a table-name substring hit
 * above a column-only hit, so typing `ped` puts `pedidos` first and
 * `clientes(pedido_id)` last. The prefix half is index-eligible on
 * (organization_id, table_name); the substring half is a scan bounded by the
 * organization's own table count, and the page cap bounds what is materialized.
 *
 * TABLE METADATA. A table an admin marked hidden is filtered out of this
 * listing and out of the per-connection count, so the browser shows a curated
 * schema instead of a dump. That is PRESENTATION and nothing more: the filter
 * applies to the LISTING only — a widget, a model or a direct preview link
 * naming a hidden table keeps working exactly as before.
 */
class BrowseCatalog
{
    /** Shortest term worth searching (mirrors the global palette). */
    public const MIN_TERM = 2;

    public function __construct(
        private readonly AccessPolicy $access,
        private readonly MetadataRepository $metadata,
    ) {}

    /**
     * Connections this member may browse, each with its index state.
     *
     * `cold` is the signal the UI turns into "sincronizando": the connection
     * exists but nothing has been indexed for it yet, so the browser offers to
     * introspect it live instead of rendering an empty page.
     *
     * @return list<array<string, mixed>>
     */
    public function dataSources(?User $user): array
    {
        $sources = $this->access
            ->scopeDataSources(DataSource::query(), $user)
            ->orderBy('name')
            ->get();

        if ($sources->isEmpty()) {
            return [];
        }

        $ids = $sources->pluck('id')->all();

        $counts = BrowseTable::query()
            ->selectRaw('data_source_id, count(*) as aggregate')
            ->whereIn('data_source_id', $ids)
            ->groupBy('data_source_id')
            ->pluck('aggregate', 'data_source_id');

        $syncedAt = DataSourceSchema::query()
            ->whereIn('data_source_id', $ids)
            ->pluck('introspected_at', 'data_source_id');

        // One map per connection, all of them from a single query on a cold
        // cache — the count below must not become a query per connection.
        $maps = $this->metadata->maps($ids);

        return $sources->map(function (DataSource $source) use ($counts, $syncedAt, $maps): array {
            $tables = (int) ($counts[$source->id] ?? 0);
            $hidden = count($maps[(int) $source->id]?->hiddenTables() ?? []);
            $tables = max(0, $tables - $hidden);
            $stamp = $syncedAt[$source->id] ?? null;

            return [
                'ulid' => $source->ulid,
                'name' => $source->name,
                'engine' => $source->engine,
                'status' => $source->status,
                'tablesCount' => $tables,
                'syncedAt' => $stamp instanceof \DateTimeInterface
                    ? $stamp->format(\DateTimeInterface::ATOM)
                    : ($stamp === null ? null : (string) $stamp),
                'cold' => $tables === 0,
            ];
        })->values()->all();
    }

    /**
     * Paginated table list, optionally narrowed to one connection and/or a
     * search term.
     *
     * @param  string|null  $dataSourceUlid  restrict to one connection
     * @param  string  $term  free text over table and column names
     */
    public function tables(?User $user, ?string $dataSourceUlid, string $term, int $page, int $perPage): LengthAwarePaginator
    {
        $query = BrowseTable::query()->with('dataSource');

        // The index is keyed on connections it does not own: a connection that
        // was hidden by a grant, or moved to the trash, must take its tables
        // with it. Listing the VISIBLE ids (rather than excluding the hidden
        // ones) is what makes the soft-delete case fall out for free.
        $visible = $this->access
            ->scopeDataSources(DataSource::query(), $user)
            ->pluck('id')
            ->all();

        if ($dataSourceUlid !== null && $dataSourceUlid !== '') {
            $source = $this->access
                ->scopeDataSources(DataSource::query(), $user)
                ->where('ulid', $dataSourceUlid)
                ->firstOrFail();

            $visible = array_values(array_intersect($visible, [$source->id]));
        }

        $query->whereIn('data_source_id', $visible);
        $this->excludeHiddenTables($query, $visible);

        $term = trim($term);

        if (mb_strlen($term) >= self::MIN_TERM) {
            $this->applySearch($query, $term);
        } else {
            $query->orderBy('table_name');
        }

        $pageResult = $query->paginate(perPage: $perPage, page: $page);
        $masked = app(RowConnectionPolicy::class)->maskedEstimateSources(
            $pageResult->getCollection()->pluck('dataSource')->filter()->unique('id')->all(), $user,
        );
        if ($masked !== []) {
            foreach ($pageResult->items() as $table) {
                if (in_array((int) $table->data_source_id, $masked, true)) {
                    $table->row_estimate = null;
                }
            }
        }

        return $pageResult;
    }

    /**
     * Resolve one table by (connection ulid, table name), applying the access
     * policy. A hidden connection and an unknown table are the same 404.
     */
    public function table(?User $user, string $dataSourceUlid, string $tableName): BrowseTable
    {
        $source = $this->access
            ->scopeDataSources(DataSource::query(), $user)
            ->where('ulid', $dataSourceUlid)
            ->firstOrFail();

        $table = BrowseTable::query()
            ->with('dataSource')
            ->where('data_source_id', $source->id)
            ->where('table_name', $tableName)
            ->firstOrFail();
        if (app(RowConnectionPolicy::class)->maskedEstimateSources([$source], $user) !== []) {
            $table->row_estimate = null;
        }

        return $table;
    }

    /**
     * Column names of `$table` that contain `$term` — what the search result
     * row shows as "matched in: …". Computed in PHP from the row already
     * fetched; a second query per hit would be the N+1 this design exists to
     * avoid.
     *
     * @return list<string>
     */
    public function matchedColumns(BrowseTable $table, string $term, ?MetadataMap $map = null): array
    {
        $term = mb_strtolower(trim($term));

        if (mb_strlen($term) < self::MIN_TERM) {
            return [];
        }

        $tableName = (string) $table->table_name;
        $matched = [];

        foreach ($table->columns() as $column) {
            $name = (string) $column['name'];

            // A hidden column must not surface as "matched in: …" either —
            // the whole point of hiding it is that nobody has to read it.
            if ($map !== null && $map->isColumnHidden($tableName, $name)) {
                continue;
            }

            if (str_contains(mb_strtolower($name), $term)) {
                $matched[] = $map !== null ? $map->columnLabel($tableName, $name) : $name;
            }

            if (count($matched) >= 5) {
                break;
            }
        }

        return $matched;
    }

    /**
     * Drops tables an admin marked hidden, per connection.
     *
     * The exclusion is expressed IN SQL rather than by filtering the page
     * afterwards, because a post-filter would make `meta.total` (and therefore
     * the pager) lie. Hidden tables are a curated handful even in a large
     * schema, so the name list stays small; connections with none contribute no
     * clause at all.
     *
     * @param  list<int>  $dataSourceIds
     */
    private function excludeHiddenTables(Builder $query, array $dataSourceIds): void
    {
        if ($dataSourceIds === []) {
            return;
        }

        foreach ($this->metadata->maps($dataSourceIds) as $id => $map) {
            $hidden = $map->hiddenTables();

            if ($hidden === []) {
                continue;
            }

            $query->where(fn (Builder $inner) => $inner
                ->where($query->qualifyColumn('data_source_id'), '!=', $id)
                ->orWhereNotIn($query->qualifyColumn('table_name'), $hidden));
        }
    }

    /**
     * Filter + ranking. The bound pattern is injection-safe; LIKE wildcards a
     * user types stay wildcards, exactly as in the global search (escaping them
     * portably needs an ESCAPE clause whose literal differs per engine).
     */
    private function applySearch(Builder $query, string $term): void
    {
        $lower = mb_strtolower($term);
        $prefix = $lower.'%';
        $contains = '%'.$lower.'%';

        $name = $query->qualifyColumn('table_name');

        $query
            ->whereRaw($query->qualifyColumn('search_text').' like ?', [$contains])
            ->orderByRaw(
                'case when lower('.$name.') like ? then 0 when lower('.$name.') like ? then 1 else 2 end',
                [$prefix, $contains],
            )
            ->orderBy('table_name');
    }
}
