<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Http\Controllers\Concerns\HandlesCollections;
use App\Models\Collection as CollectionModel;
use App\Services\Governance\GovernanceSubjects;
use App\Services\Governance\PinService;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Validation\Rule;
use Illuminate\Validation\ValidationException;

/**
 * Pinning: cards promoted to the top of the home page or of a collection, in
 * an order the team drags.
 *
 * ROLE SPLIT, and it is the whole difference from a favorite: READING pins is
 * open to every member (the strip is part of the page), WRITING them needs
 * editor+ (the route group carries `org.role:editor`). A pin speaks for the
 * organization, so a viewer must not be able to change what their colleagues
 * see — while a star, which speaks for one person, needs no permission at all.
 *
 * The scope is `collectionUlid`: absent/null means the home page.
 */
class PinController extends ApiController
{
    use HandlesCollections;

    public function __construct(
        private readonly PinService $pins,
        private readonly GovernanceSubjects $subjects,
    ) {}

    public function index(Request $request): JsonResponse
    {
        $validated = $request->validate([
            'collection' => $this->collectionFilterRules(),
        ]);

        return $this->ok($this->pins->cards($request->user(), $this->scope($validated['collection'] ?? null)));
    }

    public function store(Request $request, string $type, string $ulid): JsonResponse
    {
        $validated = $request->validate([
            'collectionUlid' => $this->collectionAssignmentRules(),
        ]);

        if (! in_array($type, GovernanceSubjects::PINNABLE, true)) {
            throw ValidationException::withMessages(['type' => 'This kind of object cannot be pinned.']);
        }

        $subject = $this->subjects->resolve($type, $ulid, $request->user());
        $scope = $this->scope($validated['collectionUlid'] ?? null);

        if ($this->pins->wouldOverflow($scope, $type, $subject)) {
            // A wall of pins is the same as no pins: the cap is a product rule,
            // reported as a validation error so the client can name the limit.
            throw ValidationException::withMessages([
                'collectionUlid' => 'This page already has the maximum number of pinned items.',
            ]);
        }

        $this->pins->pin($request->user(), $type, $subject, $scope);
        $subject->setAttribute('is_pinned', true);

        return $this->ok($this->subjects->card($type, $subject));
    }

    public function destroy(Request $request, string $type, string $ulid): JsonResponse
    {
        $subject = $this->subjects->resolve($type, $ulid, $request->user());

        $this->pins->unpin($type, $subject);
        $subject->setAttribute('is_pinned', false);

        return $this->ok($this->subjects->card($type, $subject));
    }

    /**
     * Applies a dragged order and answers with the scope's new strip, so the
     * client reconciles against the server's truth instead of its own guess.
     */
    public function reorder(Request $request): JsonResponse
    {
        $validated = $request->validate([
            'collectionUlid' => $this->collectionAssignmentRules(),
            'items' => ['required', 'array', 'max:'.PinService::MAX_PER_SCOPE],
            'items.*.type' => ['required', 'string', Rule::in(GovernanceSubjects::PINNABLE)],
            'items.*.ulid' => ['required', 'string', 'max:26'],
        ]);

        $scope = $this->scope($validated['collectionUlid'] ?? null);

        $this->pins->reorder($scope, $validated['items'], $request->user());

        return $this->ok($this->pins->cards($request->user(), $scope));
    }

    /**
     * null (or the empty string) is the HOME scope; anything else is a
     * collection ulid, resolved through the access scope so a restricted
     * folder the caller was not granted 404s instead of leaking its existence.
     */
    private function scope(?string $ulid): ?CollectionModel
    {
        $ulid = trim((string) $ulid);

        return $ulid === '' ? null : $this->findCollection($ulid);
    }
}
