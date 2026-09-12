<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Models\DataSource;
use App\Services\Access\AccessPolicy;
use App\Services\DataSources\DataSourceWriter;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Validation\Rule;

/**
 * CRUD for data sources. Responses always go through toSafeArray() — secrets
 * are never serialized. Save paths run through DataSourceWriter, which maps
 * the camelCase payload onto model attributes and applies the
 * internal-database and sqlite-path guards before persisting (they throw
 * datasource.invalid on violation).
 *
 * Granular permissions: a RESTRICTED connector the caller was not granted is
 * absent from the list and 404s on every by-ulid route — exactly like a
 * cross-tenant ulid, because existence must not leak (AccessPolicy).
 */
class DataSourceController extends ApiController
{
    public function __construct(
        private readonly DataSourceWriter $writer,
        private readonly AccessPolicy $access,
    ) {}

    public function index(Request $request): JsonResponse
    {
        return $this->ok(
            $this->access->scopeDataSources(DataSource::query(), $request->user())
                ->orderBy('name')->get()
                ->map(fn (DataSource $dataSource) => $dataSource->toSafeArray())
                ->values()
        );
    }

    public function store(Request $request): JsonResponse
    {
        $dataSource = $this->writer->create(
            $this->validated($request, creating: true),
            $request->user()->id,
            $request->user(),
        );

        return $this->created($dataSource->toSafeArray());
    }

    public function show(Request $request, string $datasource): JsonResponse
    {
        return $this->ok($this->find($request, $datasource)->toSafeArray());
    }

    public function update(Request $request, string $datasource): JsonResponse
    {
        $dataSource = $this->writer->update(
            $this->find($request, $datasource),
            $this->validated($request, creating: false),
            $request->user(),
        );

        return $this->ok($dataSource->toSafeArray());
    }

    public function destroy(Request $request, string $datasource): JsonResponse
    {
        $this->find($request, $datasource)->delete();

        return $this->noContent();
    }

    /**
     * Tenant scope applies — a cross-tenant ulid is a 404, never a 403 — and
     * so does the access scope, for the same reason.
     */
    private function find(Request $request, string $ulid): DataSource
    {
        return $this->access
            ->scopeDataSources(DataSource::query(), $request->user())
            ->where('ulid', $ulid)
            ->firstOrFail();
    }

    /**
     * Validates the (camelCase) payload. On update, secret fields are only
     * touched when present in the payload (explicit null clears them).
     */
    private function validated(Request $request, bool $creating): array
    {
        $required = $creating ? 'required' : 'sometimes';

        return $request->validate([
            'name' => [$required, 'string', 'max:255'],
            'engine' => [$required, 'string', Rule::in(DataSourceWriter::ENGINES)],
            'mode' => ['sometimes', 'string', Rule::in(DataSourceWriter::MODES)],
            'host' => ['sometimes', 'nullable', 'string', 'max:255'],
            'port' => ['sometimes', 'nullable', 'integer', 'between:1,65535'],
            'database' => [$required, 'string', 'max:255'],
            'username' => ['sometimes', 'nullable', 'string', 'max:255'],
            'password' => ['sometimes', 'nullable', 'string'],
            // BigQuery service-account JSON / Snowflake RSA private key. Same
            // secret semantics as `password`: absent = keep, null = clear.
            'credentials' => ['sometimes', 'nullable', 'string', 'max:65535'],
            'sshHost' => ['sometimes', 'nullable', 'string', 'max:255'],
            'sshPort' => ['sometimes', 'nullable', 'integer', 'between:1,65535'],
            'sshUser' => ['sometimes', 'nullable', 'string', 'max:255'],
            'sshPassword' => ['sometimes', 'nullable', 'string'],
            'sshPrivateKey' => ['sometimes', 'nullable', 'string'],
            'sshUseKey' => ['sometimes', 'boolean'],
            'readOnly' => ['sometimes', 'boolean'],
            'options' => ['sometimes', 'nullable', 'array'],
        ]);
    }
}
