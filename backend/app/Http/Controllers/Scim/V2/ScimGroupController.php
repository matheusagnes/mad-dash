<?php

namespace App\Http\Controllers\Scim\V2;

use App\Services\Auth\Scim\ScimGroupService;
use App\Services\Auth\Scim\ScimPatch;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

/**
 * `/scim/v2/Groups` — the directory groups the role mapping reads.
 *
 * Every write here re-derives the role of every member it touched (see
 * ScimGroupService), so "moved from BI-Viewers to BI-Admins in Okta" takes
 * effect on the next request, not on the next login.
 */
class ScimGroupController extends ScimController
{
    public function __construct(private readonly ScimGroupService $groups) {}

    public function index(Request $request): JsonResponse
    {
        $organization = $this->organization($request);
        $page = $this->pagination($request);

        $result = $this->groups->list(
            $organization,
            $request->query('filter') === null ? null : (string) $request->query('filter'),
            $page,
        );

        return $this->scim($page->listResponse($result['resources'], $result['total']));
    }

    public function show(Request $request, string $id): JsonResponse
    {
        $organization = $this->organization($request);
        $resource = $this->groups->toResource($this->groups->findOrFail($organization, $id));
        $version = (string) $resource['meta']['version'];

        if ($this->matchesIfNoneMatch($request, $version)) {
            return $this->scim(null, 304, ['ETag' => $version]);
        }

        return $this->scim($resource, 200, ['ETag' => $version]);
    }

    public function store(Request $request): JsonResponse
    {
        $organization = $this->organization($request);
        $resource = $this->groups->toResource($this->groups->create($organization, $this->payload($request)));

        return $this->scim($resource, 201, [
            'ETag' => (string) $resource['meta']['version'],
            'Location' => (string) $resource['meta']['location'],
        ]);
    }

    public function update(Request $request, string $id): JsonResponse
    {
        $organization = $this->organization($request);
        $group = $this->groups->findOrFail($organization, $id);

        $this->assertIfMatch($request, (string) $this->groups->toResource($group)['meta']['version']);

        $resource = $this->groups->toResource(
            $this->groups->replace($organization, $group, $this->payload($request)),
        );

        return $this->scim($resource, 200, ['ETag' => (string) $resource['meta']['version']]);
    }

    public function patch(Request $request, string $id): JsonResponse
    {
        $organization = $this->organization($request);
        $group = $this->groups->findOrFail($organization, $id);

        $this->assertIfMatch($request, (string) $this->groups->toResource($group)['meta']['version']);

        $resource = $this->groups->toResource(
            $this->groups->patch($organization, $group, ScimPatch::parse($this->payload($request))),
        );

        return $this->scim($resource, 200, ['ETag' => (string) $resource['meta']['version']]);
    }

    public function destroy(Request $request, string $id): JsonResponse
    {
        $organization = $this->organization($request);
        $group = $this->groups->findOrFail($organization, $id);

        $this->assertIfMatch($request, (string) $this->groups->toResource($group)['meta']['version']);

        $this->groups->delete($organization, $group);

        return $this->scim(null, 204);
    }
}
