<?php

namespace App\Services\Governance;

use App\Models\Favorite;
use App\Models\User;
use Illuminate\Database\Eloquent\Model;

/**
 * The per-user star. Private, idempotent and cheap on purpose: starring is the
 * lowest-commitment gesture in the product, so it must never fail loudly, and
 * the UI treats it as optimistic — the request is fire-and-forget while the
 * user keeps navigating.
 *
 * Idempotence is the UNIQUE key doing the work, not a read-then-write: a
 * double tap on a flaky connection inserts once.
 */
class FavoriteService
{
    /** How many favorites the home section and the palette group ever show. */
    public const SECTION_LIMIT = 12;

    public function __construct(private readonly GovernanceSubjects $subjects) {}

    /** Stars a subject for one user. Already starred → nothing happens. */
    public function star(User $user, string $type, Model $subject): void
    {
        Favorite::query()->firstOrCreate([
            'user_id' => (int) $user->getKey(),
            'subject_type' => $type,
            'subject_id' => (int) $subject->getKey(),
        ], [
            'organization_id' => (int) $subject->getAttribute('organization_id'),
            'created_at' => now(),
        ]);
    }

    /** Removes one user's star. Not starred → nothing happens. */
    public function unstar(User $user, string $type, Model $subject): void
    {
        Favorite::query()
            ->where('user_id', (int) $user->getKey())
            ->where('subject_type', $type)
            ->where('subject_id', (int) $subject->getKey())
            ->delete();
    }

    /**
     * This user's stars as cards, newest first, permission-filtered at READ
     * time: a star survives losing access to what it points at, and must not
     * leak the name back. `$type` narrows to one domain (the per-list filter).
     *
     * @return list<array<string, mixed>>
     */
    public function cards(User $user, ?string $type = null, int $limit = self::SECTION_LIMIT): array
    {
        $rows = Favorite::query()
            ->where('user_id', (int) $user->getKey())
            ->when($type !== null, fn ($query) => $query->where('subject_type', $type))
            ->orderByDesc('created_at')
            ->orderByDesc('id')
            // Over-fetch a little: some rows may point at something this user
            // can no longer see, and the section should still fill up.
            ->limit($limit * 2)
            ->get(['subject_type', 'subject_id']);

        $refs = $rows
            ->map(fn (Favorite $row) => ['type' => $row->subject_type, 'id' => (int) $row->subject_id])
            ->all();

        return array_slice($this->subjects->cards($refs, $user), 0, $limit);
    }
}
