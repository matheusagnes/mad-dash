<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Services\Governance\GovernanceSubjects;
use App\Services\Governance\VerificationService;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Validation\ValidationException;

/**
 * Verified ("official") content.
 *
 * WHY ADMIN+ AND NOT EDITOR: an editor is anybody who can build a dashboard,
 * and in a workspace where everyone can build, a badge everyone can grant means
 * nothing. Verification is the assertion "this is the number the company
 * stands behind", so it sits with the roles that already own access grants and
 * billing. Reading the trail stays open to every member — a badge you cannot
 * interrogate is a badge you cannot trust.
 *
 * There is no "renew" verb: re-verifying a stale badge is the same PUT, which
 * clears the staleness and appends a fresh audit row.
 */
class VerificationController extends ApiController
{
    public function __construct(
        private readonly VerificationService $verification,
        private readonly GovernanceSubjects $subjects,
    ) {}

    /** The badge's state plus its audit trail — any member may read it. */
    public function show(Request $request, string $type, string $ulid): JsonResponse
    {
        $subject = $this->verifiable($request, $type, $ulid);

        return $this->ok([
            'verification' => $subject->verificationArray(),
            'events' => $this->verification->history($type, $subject),
        ]);
    }

    public function store(Request $request, string $type, string $ulid): JsonResponse
    {
        $validated = $request->validate([
            'note' => ['sometimes', 'nullable', 'string', 'max:500'],
        ]);

        $subject = $this->verifiable($request, $type, $ulid);

        $this->verification->verify($type, $subject, $request->user(), $validated['note'] ?? null);

        return $this->ok($this->subjects->card($type, $subject));
    }

    public function destroy(Request $request, string $type, string $ulid): JsonResponse
    {
        $subject = $this->verifiable($request, $type, $ulid);

        $this->verification->unverify($type, $subject, $request->user());

        return $this->ok($this->subjects->card($type, $subject));
    }

    /**
     * Only dashboards and models carry a badge — a widget is a cell of one and
     * a folder is not a claim about numbers. Tenant and permission scopes apply
     * through the registry, so an invisible object is a 404.
     */
    private function verifiable(Request $request, string $type, string $ulid)
    {
        if (! $this->subjects->isVerifiable($type)) {
            throw ValidationException::withMessages(['type' => 'This kind of object cannot be verified.']);
        }

        return $this->subjects->resolve($type, $ulid, $request->user());
    }
}
