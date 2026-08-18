<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Models\BrowseTable;
use App\Models\ColumnMetadata;
use App\Models\DataSource;
use App\Models\TableMetadata;
use App\Services\Access\AccessPolicy;
use App\Services\Browse\ColumnTypes;
use App\Services\Metadata\MetadataRepository;
use App\Services\Metadata\MetadataWriter;
use App\Services\Semantic\DatasetValidator;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

/**
 * Admin › Metadados de tabelas — display names, descriptions, hidden columns,
 * semantic types and FK display targets over a RAW connection.
 *
 * GET    /metadata/datasources/{ds}          the whole map (one request)
 * GET    /metadata/datasources/{ds}/tables   admin table list (search + filter)
 * GET    /metadata/datasources/{ds}/columns  admin column editor payload
 * GET    /metadata/datasources/{ds}/orphans  rows whose table/column vanished
 * PUT    /metadata/datasources/{ds}          apply a patch (bulk-capable)
 * DELETE /metadata/datasources/{ds}          "restaurar padrão"
 * DELETE /metadata/datasources/{ds}/orphans  prune orphans
 *
 * WHO SEES WHAT. The MAP is readable by any member who can see the connection:
 * it is what the browser, the model builder and the schema tree render names
 * from, so gating it would simply un-apply the feature for everyone but
 * admins. Everything else — the editor payloads and every write — is admin
 * only, enforced by `org.role:admin` on the route.
 *
 * A table is addressed by `?table=` rather than a path segment for the same
 * reason the browse endpoints do it: table names legitimately contain
 * characters a path segment does not survive.
 */
class TableMetadataController extends ApiController
{
    /** Hard ceiling on `perPage`, whatever the client asks for. */
    private const MAX_PER_PAGE = 200;

    /** Column patches accepted in one PUT (a bulk action over a selection). */
    private const MAX_COLUMN_PATCHES = 500;

    public function __construct(
        private readonly AccessPolicy $access,
        private readonly MetadataRepository $repository,
        private readonly MetadataWriter $writer,
    ) {}

    /** The whole connection's metadata in one request (cached server-side). */
    public function show(Request $request, string $datasource): JsonResponse
    {
        $dataSource = $this->resolve($request, $datasource);
        $map = $this->repository->forDataSource($dataSource);
        $orphans = $map->orphanCounts();

        return $this->ok(
            [
                'dataSource' => [
                    'ulid' => $dataSource->ulid,
                    'name' => $dataSource->name,
                    'engine' => $dataSource->engine,
                ],
            ] + $map->toApiArray(),
            [
                'orphanedTables' => $orphans['tables'],
                'orphanedColumns' => $orphans['columns'],
                'fingerprint' => $map->fingerprint(),
            ],
        );
    }

    /**
     * Table list for the editor: the physical tables of the connection merged
     * with their metadata, searchable and filterable by visibility.
     */
    public function tables(Request $request, string $datasource): JsonResponse
    {
        $dataSource = $this->resolve($request, $datasource);
        $map = $this->repository->forDataSource($dataSource);

        $params = $request->validate([
            'q' => ['sometimes', 'nullable', 'string', 'max:120'],
            'hidden' => ['sometimes', 'nullable', 'string', 'in:all,hidden,visible'],
            'page' => ['sometimes', 'integer', 'min:1'],
            'perPage' => ['sometimes', 'integer', 'min:1'],
        ]);

        $term = mb_strtolower(trim((string) ($params['q'] ?? '')));
        $filter = $params['hidden'] ?? 'all';

        $query = BrowseTable::query()
            ->where('data_source_id', $dataSource->id)
            ->orderBy('table_name');

        if ($term !== '') {
            $query->whereRaw('lower('.$query->qualifyColumn('table_name').') like ?', ['%'.$term.'%']);
        }

        $perPage = min(
            (int) ($params['perPage'] ?? 50),
            self::MAX_PER_PAGE,
        );

        // The visibility filter lives in a different table than the list, and
        // hidden tables are a handful even in a big schema — so it is applied
        // as a name filter derived from the already-loaded map rather than a
        // join that would have to be maintained on both sides.
        if ($filter !== 'all') {
            $hidden = $map->hiddenTables();

            if ($filter === 'hidden') {
                $query->whereIn('table_name', $hidden === [] ? [''] : $hidden);
            } elseif ($hidden !== []) {
                $query->whereNotIn('table_name', $hidden);
            }
        }

        $paginator = $query->paginate(perPage: max(1, $perPage), page: max(1, (int) ($params['page'] ?? 1)));

        return $this->paginated($paginator, function (BrowseTable $table) use ($map): array {
            $name = (string) $table->table_name;
            $entry = $map->table($name) ?? [];

            return [
                'name' => $name,
                'type' => $table->table_type,
                'columnsCount' => (int) $table->columns_count,
                'rowEstimate' => $table->row_estimate,
                'displayName' => $entry['displayName'] ?? null,
                'description' => $entry['description'] ?? null,
                'hidden' => (bool) ($entry['hidden'] ?? false),
                'labelColumn' => $entry['labelColumn'] ?? null,
                'customizedColumns' => count($map->columnsOf($name)),
                'hiddenColumns' => count($map->hiddenColumns($name)),
            ];
        });
    }

    /**
     * Column editor payload for ONE table: every physical column with its
     * inferred storage type, the semantic types that pair with it, and the
     * override currently stored.
     */
    public function columns(Request $request, string $datasource): JsonResponse
    {
        $dataSource = $this->resolve($request, $datasource);

        $params = $request->validate([
            'table' => ['required', 'string', 'max:191'],
        ]);

        $table = BrowseTable::query()
            ->where('data_source_id', $dataSource->id)
            ->where('table_name', $params['table'])
            ->firstOrFail();

        $map = $this->repository->forDataSource($dataSource);
        $name = (string) $table->table_name;
        $entry = $map->table($name) ?? [];

        $columns = [];

        foreach ($table->columns() as $column) {
            $columnName = (string) $column['name'];
            $native = (string) ($column['type'] ?? '');
            $storage = ColumnTypes::fieldType($native, $columnName);
            $stored = $map->column($name, $columnName) ?? [];

            $columns[] = [
                'name' => $columnName,
                'nativeType' => $native,
                'type' => $storage,
                'isPrimary' => (bool) ($column['isPrimary'] ?? false),
                'isForeign' => (bool) ($column['isForeign'] ?? false),
                'semanticTypeOptions' => $this->semanticTypeOptions($storage),
                'displayName' => $stored['displayName'] ?? null,
                'description' => $stored['description'] ?? null,
                'hidden' => (bool) ($stored['hidden'] ?? false),
                'semanticType' => $stored['semanticType'] ?? null,
                'formatOptions' => $stored['formatOptions'] ?? null,
                'fk' => ($stored['fkTable'] ?? null) === null ? null : [
                    'table' => $stored['fkTable'],
                    'keyColumn' => $stored['fkKeyColumn'] ?? null,
                    'labelColumn' => $stored['fkLabelColumn'] ?? null,
                ],
            ];
        }

        return $this->ok([
            'table' => [
                'name' => $name,
                'type' => $table->table_type,
                'columnsCount' => (int) $table->columns_count,
                'rowEstimate' => $table->row_estimate,
                'displayName' => $entry['displayName'] ?? null,
                'description' => $entry['description'] ?? null,
                'hidden' => (bool) ($entry['hidden'] ?? false),
                'labelColumn' => $entry['labelColumn'] ?? null,
            ],
            'columns' => $columns,
        ], ['total' => count($columns)]);
    }

    /** Metadata whose table or column stopped being reported by introspection. */
    public function orphans(Request $request, string $datasource): JsonResponse
    {
        $dataSource = $this->resolve($request, $datasource);

        $tables = TableMetadata::query()
            ->where('data_source_id', $dataSource->id)
            ->whereNotNull('orphaned_at')
            ->orderBy('table_name')
            ->limit(self::MAX_PER_PAGE)
            ->get()
            ->map(fn (TableMetadata $row) => $row->toApiArray())
            ->all();

        $columns = ColumnMetadata::query()
            ->where('data_source_id', $dataSource->id)
            ->whereNotNull('orphaned_at')
            ->orderBy('table_name')
            ->orderBy('column_name')
            ->limit(self::MAX_PER_PAGE)
            ->get()
            ->map(fn (ColumnMetadata $row) => $row->toApiArray())
            ->all();

        return $this->ok(
            ['tables' => $tables, 'columns' => $columns],
            ['tables' => count($tables), 'columns' => count($columns)],
        );
    }

    /**
     * Apply one table's patch. The `columns` list is what makes a bulk action
     * ("hide every `*_id`", "set currency on this selection") ONE request and
     * one transaction instead of a write per column.
     */
    public function update(Request $request, string $datasource): JsonResponse
    {
        $dataSource = $this->resolve($request, $datasource);

        $params = $request->validate([
            'table' => ['required', 'string', 'max:191'],
            'attributes' => ['sometimes', 'nullable', 'array'],
            'attributes.displayName' => ['sometimes', 'nullable', 'string', 'max:191'],
            'attributes.description' => ['sometimes', 'nullable', 'string', 'max:1000'],
            'attributes.hidden' => ['sometimes', 'boolean'],
            'attributes.labelColumn' => ['sometimes', 'nullable', 'string', 'max:191'],
            'columns' => ['sometimes', 'array', 'max:'.self::MAX_COLUMN_PATCHES],
            'columns.*.column' => ['required', 'string', 'max:191'],
            'columns.*.displayName' => ['sometimes', 'nullable', 'string', 'max:191'],
            'columns.*.description' => ['sometimes', 'nullable', 'string', 'max:1000'],
            'columns.*.hidden' => ['sometimes', 'boolean'],
            'columns.*.semanticType' => ['sometimes', 'nullable', 'string', 'max:32'],
            'columns.*.formatOptions' => ['sometimes', 'nullable', 'array'],
            'columns.*.fk' => ['sometimes', 'nullable', 'array'],
            'columns.*.fk.table' => ['sometimes', 'nullable', 'string', 'max:191'],
            'columns.*.fk.keyColumn' => ['sometimes', 'nullable', 'string', 'max:191'],
            'columns.*.fk.labelColumn' => ['sometimes', 'nullable', 'string', 'max:191'],
        ]);

        $result = $this->writer->apply(
            $dataSource,
            $params['table'],
            array_key_exists('attributes', $params) && is_array($params['attributes'])
                ? $params['attributes']
                : null,
            array_values($params['columns'] ?? []),
        );

        $map = $this->repository->forDataSource($dataSource);

        return $this->ok($result, ['fingerprint' => $map->fingerprint()]);
    }

    /**
     * "Restaurar padrão": `?table=` resets a whole table, `?table=&column=`
     * one field. Deleting the row is the reset — an override that happens to
     * equal the default would still shadow a later change upstream.
     */
    public function destroy(Request $request, string $datasource): JsonResponse
    {
        $dataSource = $this->resolve($request, $datasource);

        $params = $request->validate([
            'table' => ['required', 'string', 'max:191'],
            'column' => ['sometimes', 'nullable', 'string', 'max:191'],
        ]);

        $this->writer->reset($dataSource, $params['table'], $params['column'] ?? null);

        return $this->noContent();
    }

    /** Deliberate cleanup of rows the sync marked orphaned. */
    public function pruneOrphans(Request $request, string $datasource): JsonResponse
    {
        $dataSource = $this->resolve($request, $datasource);

        return $this->ok($this->writer->pruneOrphans($dataSource));
    }

    /**
     * Semantic types that pair with a storage type — the same rule
     * DatasetValidator enforces on save, offered up front so the editor cannot
     * build an invalid pair.
     *
     * @return list<string>
     */
    private function semanticTypeOptions(string $storage): array
    {
        return match ($storage) {
            'number' => DatasetValidator::NUMERIC_SEMANTIC_TYPES,
            'string' => DatasetValidator::TEXTUAL_SEMANTIC_TYPES,
            default => [],
        };
    }

    /** A connection the caller cannot see is a 404, never a 403. */
    private function resolve(Request $request, string $ulid): DataSource
    {
        return $this->access
            ->scopeDataSources(DataSource::query(), $request->user())
            ->where('ulid', $ulid)
            ->firstOrFail();
    }
}
