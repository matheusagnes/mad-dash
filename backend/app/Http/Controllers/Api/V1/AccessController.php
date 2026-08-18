<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Models\AccessGrant;
use App\Models\Collection;
use App\Models\DataSource;
use App\Services\Access\AccessGrantWriter;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

/**
 * Admin-only access management for the two restrictable subjects:
 *   GET|PUT /datasources/{ulid}/access
 *   GET|PUT /collections/{ulid}/access
 *
 * Both halves speak the same payload — `{restricted, members: [{ulid, name,
 * email}]}` on the way out, `{restricted, userIds: [ulid…]}` on the way in —
 * because the UI is one toggle plus one member multi-select.
 *
 * No AccessPolicy scoping here on purpose: the routes are admin+, and admins
 * always see every resource of their organization (they are the ones who
 * manage the grants, so they can never lock themselves out).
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
        ]);

        return $this->ok($this->writer->sync(
            $subject,
            $subjectType,
            (bool) $data['restricted'],
            $data['userIds'] ?? [],
            $request->user()?->id,
        ));
    }

    /** Tenant scope applies — a cross-tenant ulid is a 404, never a 403. */
    private function findDataSource(string $ulid): DataSource
    {
        return DataSource::query()->where('ulid', $ulid)->firstOrFail();
    }

    /** Tenant scope applies — a cross-tenant ulid is a 404, never a 403. */
    private function findCollection(string $ulid): Collection
    {
        return Collection::query()->where('ulid', $ulid)->firstOrFail();
    }
}
