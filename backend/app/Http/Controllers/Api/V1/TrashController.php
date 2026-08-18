<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Services\Trash\TrashRegistry;
use App\Services\Trash\TrashService;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Validation\Rule;

/**
 * The trash — every soft-deleted object of the organization in one listing,
 * with restore and permanent delete.
 *
 *   GET    /api/v1/trash                     list (type filter + search)
 *   POST   /api/v1/trash/{type}/{ulid}/restore
 *   DELETE /api/v1/trash/{type}/{ulid}       permanent, admin only
 *
 * The listing is readable by any member and scoped to what that member could
 * have seen BEFORE the deletion (TrashService). Restoring needs the same role
 * the resource's own DELETE endpoint needs — the service enforces that per
 * type, because one route cannot carry eight different role gates.
 *
 * `meta.retentionDays` rides along on the listing so the studio can render the
 * "kept for N days" copy and the per-row expiry without a second endpoint or a
 * hardcoded number that drifts from the server's config.
 */
class TrashController extends ApiController
{
    public function __construct(private readonly TrashService $trash) {}

    public function index(Request $request): JsonResponse
    {
        $filters = $request->validate([
            'type' => ['sometimes', Rule::in(TrashRegistry::types())],
            'search' => ['sometimes', 'string', 'max:255'],
            'perPage' => ['sometimes', 'integer', 'between:1,100'],
        ]);

        $paginator = $this->trash->list($request->user(), $filters);

        return response()->json([
            'data' => $paginator->items(),
            'meta' => [
                'page' => $paginator->currentPage(),
                'perPage' => $paginator->perPage(),
                'total' => $paginator->total(),
                'retentionDays' => $this->trash->retentionDays(),
                'types' => TrashRegistry::types(),
            ],
        ]);
    }

    public function restore(Request $request, string $type, string $ulid): JsonResponse
    {
        return $this->ok($this->trash->restore($request->user(), $type, $ulid));
    }

    public function destroy(Request $request, string $type, string $ulid): JsonResponse
    {
        $this->trash->purge($request->user(), $type, $ulid);

        return $this->noContent();
    }
}
