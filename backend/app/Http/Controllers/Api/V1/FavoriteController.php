<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Services\Governance\FavoriteService;
use App\Services\Governance\GovernanceSubjects;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Validation\Rule;

/**
 * The per-user star.
 *
 * `PUT` and `DELETE` on the same path rather than a POST toggle: the client
 * fires these optimistically while the user keeps navigating, so the verb has
 * to state the DESIRED state, not flip whatever the server currently holds. A
 * retried PUT is a no-op; a retried toggle would undo the user's action.
 *
 * Every member may star anything they can see — a favorite changes nothing for
 * anyone else, which is exactly what separates it from a pin.
 */
class FavoriteController extends ApiController
{
    public function __construct(
        private readonly FavoriteService $favorites,
        private readonly GovernanceSubjects $subjects,
    ) {}

    /** This user's stars as cards, optionally narrowed to one domain. */
    public function index(Request $request): JsonResponse
    {
        $validated = $request->validate([
            'type' => ['sometimes', 'string', Rule::in(GovernanceSubjects::ALL)],
            'limit' => ['sometimes', 'integer', 'between:1,50'],
        ]);

        return $this->ok($this->favorites->cards(
            $request->user(),
            $validated['type'] ?? null,
            (int) ($validated['limit'] ?? FavoriteService::SECTION_LIMIT),
        ));
    }

    public function store(Request $request, string $type, string $ulid): JsonResponse
    {
        // Resolves through the permission scope: starring something you cannot
        // see is a 404, exactly like reading it would be.
        $subject = $this->subjects->resolve($type, $ulid, $request->user());

        $this->favorites->star($request->user(), $type, $subject);
        $subject->setAttribute('is_favorite', true);

        return $this->ok($this->subjects->card($type, $subject));
    }

    public function destroy(Request $request, string $type, string $ulid): JsonResponse
    {
        $subject = $this->subjects->resolve($type, $ulid, $request->user());

        $this->favorites->unstar($request->user(), $type, $subject);
        $subject->setAttribute('is_favorite', false);

        return $this->ok($this->subjects->card($type, $subject));
    }
}
