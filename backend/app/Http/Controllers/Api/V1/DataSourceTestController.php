<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Models\DataSource;
use App\Services\Access\AccessPolicy;
use App\Services\DatabaseManager\ConnectionTester;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

/**
 * POST /datasources/{ulid}/test — multi-step connectivity check.
 * A restricted connector the caller was not granted 404s (AccessPolicy).
 */
class DataSourceTestController extends ApiController
{
    public function __construct(private readonly AccessPolicy $access) {}

    public function test(Request $request, string $datasource, ConnectionTester $tester): JsonResponse
    {
        $dataSource = $this->access
            ->scopeDataSources(DataSource::query(), $request->user())
            ->where('ulid', $datasource)
            ->firstOrFail();

        // The caller is passed on so the tester can decide whether raw driver
        // text may ride along with the classified failure — owner/admin only,
        // and only while `security.expose_driver_errors` is on.
        return $this->ok($tester->test($dataSource, $request->user()));
    }
}
