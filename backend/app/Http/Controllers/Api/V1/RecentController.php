<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Services\Governance\RecentsService;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

/**
 * GET /api/v1/governance/recents — "Vistos recentemente", for the caller only.
 *
 * READ-ONLY BY DESIGN: there is no companion write endpoint. Recents are
 * derived from the `usage_events` instrumentation the render and view paths
 * already produce (see RecentsService), so nothing a client posts can shape
 * this list, and no second write lands on the hot path.
 */
class RecentController extends ApiController
{
    public function __construct(private readonly RecentsService $recents) {}

    public function index(Request $request): JsonResponse
    {
        $validated = $request->validate([
            'limit' => ['sometimes', 'integer', 'between:1,16'],
        ]);

        return $this->ok($this->recents->cards(
            $request->user(),
            (int) ($validated['limit'] ?? RecentsService::LIMIT),
        ));
    }
}
