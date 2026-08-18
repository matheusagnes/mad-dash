<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Models\DataSource;
use App\Services\Access\AccessPolicy;
use App\Services\DatabaseManager\SchemaCache;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

/**
 * GET /datasources/{ulid}/schema — serves the cached introspection while it is
 * fresh (see SchemaCache; the scheduled sweep normally keeps it so),
 * re-introspects once it has aged out, and `?refresh=1` forces a live read
 * regardless. A restricted connector the caller was not granted 404s
 * (AccessPolicy).
 *
 * meta carries `syncedAt` — when the schema was last read from the client
 * database — alongside `introspectedAt`, the legacy spelling of the same value.
 */
class DataSourceSchemaController extends ApiController
{
    public function __construct(private readonly AccessPolicy $access) {}

    public function show(Request $request, string $datasource, SchemaCache $cache): JsonResponse
    {
        $dataSource = $this->access
            ->scopeDataSources(DataSource::query(), $request->user())
            ->where('ulid', $datasource)
            ->firstOrFail();

        $result = $cache->get($dataSource, $request->boolean('refresh'), [
            'user_id' => $request->user()?->id,
        ]);

        return $this->ok($result['schema'], [
            'tablesCount' => $result['tablesCount'],
            'syncedAt' => $result['syncedAt'],
            'introspectedAt' => $result['introspectedAt'],
            'cached' => $result['cached'],
        ]);
    }
}
