<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Models\DataSource;
use App\Services\Access\AccessPolicy;
use App\Services\Query\SqlProbeRunner;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

/**
 * POST /datasets/probe {dataSourceUlid, sql, params?} — the SQL-dataset
 * editor's "Detect fields" helper. The pipeline lives in SqlProbeRunner
 * (shared with the AI assistant's probe_dataset_sql tool). Editor+, audited as
 * source 'preview'. Nothing persists; the response never echoes the SQL.
 */
class DatasetProbeController extends ApiController
{
    public function __construct(
        private readonly SqlProbeRunner $prober,
        private readonly AccessPolicy $access,
    ) {}

    public function probe(Request $request): JsonResponse
    {
        $data = $request->validate([
            'dataSourceUlid' => ['required', 'string', 'max:26'],
            'sql' => ['required', 'string', 'max:20000'],
            'params' => ['sometimes', 'array'],
        ]);

        // Tenant AND access scope — a restricted connector the caller was not
        // granted is a 404, exactly like a cross-tenant ulid.
        $dataSource = $this->access
            ->scopeDataSources(DataSource::query(), $request->user())
            ->where('ulid', $data['dataSourceUlid'])
            ->firstOrFail();

        $result = $this->prober->probe(
            $dataSource,
            $data['sql'],
            $data['params'] ?? [],
            $request->user(),
        );

        return $this->ok(
            ['columns' => $result['columns'], 'rows' => $result['rows']],
            $result['meta'],
        );
    }
}
