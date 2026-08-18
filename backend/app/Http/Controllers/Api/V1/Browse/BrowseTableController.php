<?php

namespace App\Http\Controllers\Api\V1\Browse;

use App\Http\Controllers\ApiController;
use App\Models\BrowseTable;
use App\Models\DataSource;
use App\Services\Browse\BrowseCatalog;
use App\Services\Browse\TableProbe;
use App\Services\Metadata\MetadataMap;
use App\Services\Metadata\MetadataPresenter;
use App\Services\Metadata\MetadataRepository;
use App\Services\Widgets\WidgetRenderer;
use Illuminate\Database\Eloquent\ModelNotFoundException;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

/**
 * GET /browse/tables          — paginated table list + org-wide search
 * GET /browse/tables/preview  — first rows of one table
 * GET /browse/tables/profile  — per-column mini profile of one table
 *
 * The list is served from the `browse_tables` index (no client database is
 * touched); the two probes go through the ordinary read transport. A table is
 * addressed by the pair `?datasource={ulid}&table={name}` rather than a path
 * segment, because table names legitimately contain characters a path segment
 * does not survive.
 *
 * The preview response never contains SQL — asserted here the same way every
 * render path asserts it.
 *
 * TABLE METADATA rides along on all three: display names, hidden columns
 * dropped, semantic types attached, and FK columns showing their target's
 * label instead of a raw id. All of it is presentation — the SQL the preview
 * ran is unchanged, and so is what any saved widget over the same table
 * returns. The map costs ONE cached lookup per request, never one per column.
 */
class BrowseTableController extends ApiController
{
    /** Hard ceiling on `perPage`, whatever the client asks for. */
    private const MAX_PER_PAGE = 100;

    public function __construct(
        private readonly BrowseCatalog $catalog,
        private readonly TableProbe $probe,
        private readonly MetadataRepository $metadata,
        private readonly MetadataPresenter $presenter,
    ) {}

    public function index(Request $request): JsonResponse
    {
        $params = $request->validate([
            'datasource' => ['sometimes', 'nullable', 'string', 'max:64'],
            'q' => ['sometimes', 'nullable', 'string', 'max:120'],
            'page' => ['sometimes', 'integer', 'min:1'],
            'perPage' => ['sometimes', 'integer', 'min:1'],
        ]);

        $term = trim((string) ($params['q'] ?? ''));
        $perPage = min(
            (int) ($params['perPage'] ?? config('mad-dash.browse.page_size', 30)),
            self::MAX_PER_PAGE,
        );

        $paginator = $this->catalog->tables(
            $request->user(),
            $params['datasource'] ?? null,
            $term,
            max(1, (int) ($params['page'] ?? 1)),
            max(1, $perPage),
        );

        // One map per connection ON THE PAGE — a page spanning three
        // connections costs one query on a cold cache, not one per row.
        $maps = $this->metadata->maps(
            collect($paginator->items())->pluck('data_source_id')->map(intval(...))->unique()->values()->all(),
        );

        return $this->paginated($paginator, function (BrowseTable $table) use ($maps, $term): array {
            $map = $maps[(int) $table->data_source_id] ?? MetadataMap::empty();

            return $this->presenter->decorateTableRow($table, $map) + [
                'matchedColumns' => $this->catalog->matchedColumns($table, $term, $map),
            ];
        });
    }

    /** First rows + result column types of one table. */
    public function preview(Request $request): JsonResponse
    {
        [$table, $dataSource] = $this->resolve($request);

        $map = $this->metadata->forDataSource($dataSource);

        $result = $this->presenter->decoratePreview(
            $dataSource,
            $table,
            $this->probe->preview($dataSource, $table, $request->user()),
            $map,
            $request->user(),
        );

        $payload = [
            'data' => [
                'table' => $this->presenter->decorateTableRow($table, $map),
                'columns' => $result['columns'],
                'rows' => $result['rows'],
            ],
            'meta' => $result['meta'] + ['rowEstimate' => $table->row_estimate, 'estimated' => true],
        ];

        WidgetRenderer::assertNoSqlKey($payload);

        return $this->ok($payload['data'], $payload['meta']);
    }

    /** Sample-based, cached column profile. Never fails for a slow table. */
    public function profile(Request $request): JsonResponse
    {
        [$table, $dataSource] = $this->resolve($request);

        $map = $this->metadata->forDataSource($dataSource);

        $result = $this->presenter->decorateProfile((string) $table->table_name, $this->probe->profile(
            $dataSource,
            $table,
            $request->user(),
            $request->boolean('refresh'),
            $map,
        ), $map);

        return $this->ok(
            ['status' => $result['status'], 'columns' => $result['columns']],
            $result['meta'],
        );
    }

    /**
     * @return array{0: BrowseTable, 1: DataSource}
     */
    private function resolve(Request $request): array
    {
        $params = $request->validate([
            'datasource' => ['required', 'string', 'max:64'],
            'table' => ['required', 'string', 'max:191'],
        ]);

        $table = $this->catalog->table($request->user(), $params['datasource'], $params['table']);

        // The relation is eager-loaded by the catalog; a table row whose
        // connection vanished mid-request is a 404 like any other.
        $dataSource = $table->dataSource;

        if ($dataSource === null) {
            throw (new ModelNotFoundException)->setModel(DataSource::class);
        }

        return [$table, $dataSource];
    }
}
