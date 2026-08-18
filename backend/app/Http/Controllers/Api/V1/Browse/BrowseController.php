<?php

namespace App\Http\Controllers\Api\V1\Browse;

use App\Http\Controllers\ApiController;
use App\Models\DataSource;
use App\Services\Access\AccessPolicy;
use App\Services\Browse\BrowseCatalog;
use App\Services\DatabaseManager\SchemaCache;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

/**
 * GET  /browse/datasources               — connections the member may browse
 * POST /browse/datasources/{ulid}/sync   — introspect one connection NOW
 *
 * The list is answered entirely from the app database, so it opens instantly
 * even when every customer database is unreachable. A connection with nothing
 * indexed yet reports `cold: true`, which is what the studio renders as
 * "sincronizando" — and the sync endpoint is the live-introspection fallback it
 * calls for exactly those, instead of showing an empty page. Sync shares the
 * `md-introspect` bucket with the schema endpoint: it is the same work.
 */
class BrowseController extends ApiController
{
    public function __construct(
        private readonly BrowseCatalog $catalog,
        private readonly AccessPolicy $access,
    ) {}

    public function index(Request $request): JsonResponse
    {
        $sources = $this->catalog->dataSources($request->user());

        return $this->ok($sources, [
            'total' => count($sources),
            'cold' => count(array_filter($sources, fn (array $source) => $source['cold'])),
        ]);
    }

    /**
     * Force a live introspection and rebuild this connection's browse index
     * (the model hook on the cached schema row does the indexing).
     */
    public function sync(Request $request, string $datasource, SchemaCache $cache): JsonResponse
    {
        $dataSource = $this->access
            ->scopeDataSources(DataSource::query(), $request->user())
            ->where('ulid', $datasource)
            ->firstOrFail();

        $result = $cache->get($dataSource, $request->boolean('refresh'), [
            'user_id' => $request->user()?->id,
        ]);

        $entry = collect($this->catalog->dataSources($request->user()))
            ->firstWhere('ulid', $dataSource->ulid);

        return $this->ok($entry, [
            'tablesCount' => $result['tablesCount'],
            'syncedAt' => $result['syncedAt'],
            'cached' => $result['cached'],
        ]);
    }
}
