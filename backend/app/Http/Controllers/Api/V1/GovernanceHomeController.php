<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Http\Controllers\Concerns\HandlesCollections;
use App\Services\Governance\FavoriteService;
use App\Services\Governance\PinService;
use App\Services\Governance\RecentsService;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

/**
 * GET /api/v1/governance/home — the three navigation sections above a list
 * page, in ONE request.
 *
 * They are served together rather than as three endpoints because they are one
 * screen region: three parallel requests would make the page reflow three
 * times, and each of them is a small bounded read. The envelope always carries
 * all three keys — an empty section is an empty list, never a missing key — so
 * the client renders stable slots and its own empty states.
 *
 * `?collection=` scopes the PINNED strip to a folder (the home page uses the
 * null scope); favorites and recents are per-user and never scoped by folder.
 */
class GovernanceHomeController extends ApiController
{
    use HandlesCollections;

    public function __construct(
        private readonly FavoriteService $favorites,
        private readonly PinService $pins,
        private readonly RecentsService $recents,
    ) {}

    public function show(Request $request): JsonResponse
    {
        $validated = $request->validate([
            'collection' => $this->collectionFilterRules(),
        ]);

        $scope = trim((string) ($validated['collection'] ?? ''));
        $collection = ($scope === '' || $scope === 'none') ? null : $this->findCollection($scope);

        return $this->ok([
            'pinned' => $this->pins->cards($request->user(), $collection),
            'favorites' => $this->favorites->cards($request->user()),
            'recents' => $this->recents->cards($request->user()),
        ]);
    }
}
