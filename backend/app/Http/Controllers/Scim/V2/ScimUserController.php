<?php

namespace App\Http\Controllers\Scim\V2;

use App\Services\Auth\Scim\ScimPatch;
use App\Services\Auth\Scim\ScimUserService;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

/**
 * `/scim/v2/Users` — create, read, replace, patch and deprovision.
 *
 *   GET    /Users             list + `filter` + `startIndex`/`count`
 *   POST   /Users             create (201 + Location)
 *   GET    /Users/{id}        one resource (304 on If-None-Match)
 *   PUT    /Users/{id}        full replace
 *   PATCH  /Users/{id}        the operation every IdP uses to deactivate
 *   DELETE /Users/{id}        deprovision — access gone, content kept
 *
 * Thin by design: every rule about who may be created, who may be deactivated
 * and what a role ends up being lives in ScimUserService / RoleMapper /
 * Deprovisioner, so the HTTP layer cannot accidentally become a second place
 * where those decisions are made.
 */
class ScimUserController extends ScimController
{
    public function __construct(private readonly ScimUserService $users) {}

    public function index(Request $request): JsonResponse
    {
        $organization = $this->organization($request);
        $page = $this->pagination($request);

        $result = $this->users->list(
            $organization,
            $request->query('filter') === null ? null : (string) $request->query('filter'),
            $page,
        );

        return $this->scim($page->listResponse($result['resources'], $result['total']));
    }

    public function show(Request $request, string $id): JsonResponse
    {
        $organization = $this->organization($request);
        $resource = $this->users->toResource($organization, $this->users->findOrFail($organization, $id));
        $version = (string) $resource['meta']['version'];

        if ($this->matchesIfNoneMatch($request, $version)) {
            return $this->scim(null, 304, ['ETag' => $version]);
        }

        return $this->scim($resource, 200, ['ETag' => $version]);
    }

    public function store(Request $request): JsonResponse
    {
        $organization = $this->organization($request);
        $user = $this->users->create($organization, $this->payload($request));
        $resource = $this->users->toResource($organization, $user);

        return $this->scim($resource, 201, [
            'ETag' => (string) $resource['meta']['version'],
            'Location' => (string) $resource['meta']['location'],
        ]);
    }

    public function update(Request $request, string $id): JsonResponse
    {
        $organization = $this->organization($request);
        $user = $this->users->findOrFail($organization, $id);

        $this->assertIfMatch($request, (string) $this->users->toResource($organization, $user)['meta']['version']);

        $updated = $this->users->replace($organization, $user, $this->payload($request));
        $resource = $this->users->toResource($organization, $updated);

        return $this->scim($resource, 200, ['ETag' => (string) $resource['meta']['version']]);
    }

    public function patch(Request $request, string $id): JsonResponse
    {
        $organization = $this->organization($request);
        $user = $this->users->findOrFail($organization, $id);

        $this->assertIfMatch($request, (string) $this->users->toResource($organization, $user)['meta']['version']);

        $updated = $this->users->patch($organization, $user, ScimPatch::parse($this->payload($request)));
        $resource = $this->users->toResource($organization, $updated);

        return $this->scim($resource, 200, ['ETag' => (string) $resource['meta']['version']]);
    }

    public function destroy(Request $request, string $id): JsonResponse
    {
        $organization = $this->organization($request);
        $user = $this->users->findOrFail($organization, $id);

        $this->assertIfMatch($request, (string) $this->users->toResource($organization, $user)['meta']['version']);

        $this->users->delete($organization, $user);

        return $this->scim(null, 204);
    }
}
