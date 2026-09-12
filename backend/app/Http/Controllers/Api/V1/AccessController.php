<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Models\AccessGrant;
use App\Models\Collection;
use App\Models\DataSource;
use App\Services\Access\AccessGrantWriter;
use App\Services\Access\AccessPolicy;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\Auth;
use Illuminate\Validation\Rule;

/**
 * Administrator or delegated-manager access management for the two restrictable subjects:
 *   GET|PUT /datasources/{ulid}/access
 *   GET|PUT /collections/{ulid}/access
 *
 * Direct member grants and optional group grants share the same endpoint.
 * Omitting groupIds preserves them for clients predating group support.
 *
 * Each tenant-scoped lookup also verifies manage access. Administrators and
 * owners bypass resource grants, so delegation cannot lock them out.
 */
class AccessController extends ApiController
{
    public function __construct(private readonly AccessGrantWriter $writer) {}

    public function showDataSource(string $datasource): JsonResponse
    {
        return $this->ok($this->writer->state(
            $this->findDataSource($datasource),
            AccessGrant::SUBJECT_DATASOURCE,
        ));
    }

    public function updateDataSource(Request $request, string $datasource): JsonResponse
    {
        return $this->apply($request, $this->findDataSource($datasource), AccessGrant::SUBJECT_DATASOURCE);
    }

    public function showCollection(string $collection): JsonResponse
    {
        return $this->ok($this->writer->state(
            $this->findCollection($collection),
            AccessGrant::SUBJECT_COLLECTION,
        ));
    }

    public function updateCollection(Request $request, string $collection): JsonResponse
    {
        return $this->apply($request, $this->findCollection($collection), AccessGrant::SUBJECT_COLLECTION);
    }

    private function apply(Request $request, Model $subject, string $subjectType): JsonResponse
    {
        $data = $request->validate([
            'restricted' => ['required', 'boolean'],
            'userIds' => ['sometimes', 'array'],
            'userIds.*' => ['string', 'max:26'],
            'groupIds' => ['sometimes', 'array', 'max:1000'],
            'groupIds.*' => ['required', 'string', 'size:26', 'distinct'],
            'userPermissions' => ['sometimes', 'array', 'max:1000'],
            'userPermissions.*' => [Rule::in(AccessPolicy::PERMISSIONS)],
            'groupPermissions' => ['sometimes', 'array', 'max:1000'],
            'groupPermissions.*' => [Rule::in(AccessPolicy::PERMISSIONS)],
        ]);

        return $this->ok($this->writer->sync(
            $subject,
            $subjectType,
            (bool) $data['restricted'],
            $data['userIds'] ?? [],
            $request->user()?->id,
            $data['groupIds'] ?? null,
            $data['userPermissions'] ?? [],
            $data['groupPermissions'] ?? [],
        ));
    }

    /** Tenant scope applies — a cross-tenant ulid is a 404, never a 403. */
    private function findDataSource(string $ulid): DataSource
    {
        $resource = DataSource::query()->where('ulid', $ulid)->firstOrFail();
        app(AccessPolicy::class)->assertResourceManageable(Auth::user(), $resource);

        return $resource;
    }

    /** Tenant scope applies — a cross-tenant ulid is a 404, never a 403. */
    private function findCollection(string $ulid): Collection
    {
        $resource = Collection::query()->where('ulid', $ulid)->firstOrFail();
        app(AccessPolicy::class)->assertResourceManageable(Auth::user(), $resource);

        return $resource;
    }
}
