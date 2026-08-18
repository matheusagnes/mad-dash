<?php

namespace App\Services\Governance;

use App\Models\User;
use App\Models\VerificationEvent;
use Illuminate\Database\Eloquent\Model;

/**
 * Verified ("official") content, write side.
 *
 * THE RULE this class exists to enforce: A BADGE THAT CANNOT GO STALE IS THE
 * ONLY BADGE WORTH HAVING. Marking a dashboard official is easy; the value is
 * entirely in the guarantee that it stops claiming to be official the moment
 * somebody changes it. So {@see expire()} is wired to the two events that can
 * change what a reader actually sees — a new published dashboard version, and
 * an edited model definition (see GovernanceServiceProvider) — and it runs
 * WITHOUT an actor, because no human asked for it.
 *
 * Expiry does not erase the verification, it revokes it: `verified_at` stays so
 * the UI can say "verificado em 12/03, alterado desde então". Disappearing
 * silently would leave a reader with no idea the dashboard was ever reviewed.
 *
 * Every transition also appends to `verification_events` — the audit trail that
 * answers "who said this was official, and when did that stop being true".
 */
class VerificationService
{
    /** Audit rows the badge's popover shows. */
    public const HISTORY_LIMIT = 20;

    /** Marks a subject official. Re-verifying a stale one clears the staleness. */
    public function verify(string $type, Model $subject, User $actor, ?string $note = null): void
    {
        $subject->forceFill([
            'verified_at' => now(),
            'verified_by' => (int) $actor->getKey(),
            'verification_note' => $note,
            'verification_revoked_at' => null,
            'verification_revoked_reason' => null,
        ])->saveQuietly();

        // The relation is what renders "verificado por Ana"; the caller just
        // wrote a new verifier, so the cached one would be wrong.
        $subject->setRelation('verifier', $actor);

        $this->log($type, $subject, VerificationEvent::ACTION_VERIFIED, actor: $actor, note: $note);
    }

    /**
     * A human taking the badge back. Unlike an expiry this erases the state
     * entirely: the object is not "verified but changed", it was never
     * official in the first place.
     */
    public function unverify(string $type, Model $subject, User $actor): void
    {
        if ($subject->getAttribute('verified_at') === null) {
            return;
        }

        $subject->forceFill([
            'verified_at' => null,
            'verified_by' => null,
            'verification_note' => null,
            'verification_revoked_at' => null,
            'verification_revoked_reason' => null,
        ])->saveQuietly();

        $subject->setRelation('verifier', null);

        $this->log($type, $subject, VerificationEvent::ACTION_UNVERIFIED, actor: $actor);
    }

    /**
     * The automatic half: the content moved, so the badge stops asserting
     * anything. Idempotent — a dashboard published three times in a row expires
     * once and keeps the FIRST expiry's timestamp, which is the moment the
     * verified content actually stopped being what it was.
     *
     * Written with `saveQuietly()` on purpose: this runs from inside a model
     * event, and a loud save would re-enter the very hook that called it.
     */
    public function expire(string $type, Model $subject, string $reason): void
    {
        if ($subject->getAttribute('verified_at') === null
            || $subject->getAttribute('verification_revoked_at') !== null) {
            return;
        }

        $subject->forceFill([
            'verification_revoked_at' => now(),
            'verification_revoked_reason' => $reason,
        ])->saveQuietly();

        $this->log($type, $subject, VerificationEvent::ACTION_EXPIRED, reason: $reason);
    }

    /**
     * The audit trail, newest first.
     *
     * @return list<array<string, mixed>>
     */
    public function history(string $type, Model $subject, int $limit = self::HISTORY_LIMIT): array
    {
        return VerificationEvent::query()
            ->with('actor')
            ->where('subject_type', $type)
            ->where('subject_id', (int) $subject->getKey())
            ->orderByDesc('occurred_at')
            ->orderByDesc('id')
            ->limit($limit)
            ->get()
            ->map(fn (VerificationEvent $event) => $event->toApiArray())
            ->values()
            ->all();
    }

    private function log(
        string $type,
        Model $subject,
        string $action,
        ?User $actor = null,
        ?string $reason = null,
        ?string $note = null,
    ): void {
        VerificationEvent::query()->create([
            // From the ROW, never from the request: an expiry can fire inside a
            // queued job whose tenant context is not the subject's.
            'organization_id' => (int) $subject->getAttribute('organization_id'),
            'subject_type' => $type,
            'subject_id' => (int) $subject->getKey(),
            'action' => $action,
            'reason' => $reason,
            'note' => $note,
            'actor_id' => $actor === null ? null : (int) $actor->getKey(),
            'occurred_at' => now(),
        ]);
    }
}
