<?php

namespace App\Services\Governance;

use App\Models\Collection as CollectionModel;
use App\Models\PinnedItem;
use App\Models\User;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Support\Facades\DB;

/**
 * Pinning: the shared, org-visible sibling of a favorite. A star says "I look
 * at this"; a pin says "everybody should look at this FIRST", so it is written
 * by editors and read by everybody, and it carries an explicit order the team
 * can drag.
 *
 * SCOPE is a collection, or null for the home page. A subject is pinned in
 * exactly one scope (the table's unique key): re-pinning it somewhere else
 * MOVES it, which is what a user means by dragging a card between folders and
 * what stops the same dashboard shouting from three pages at once.
 *
 * Positions are renumbered densely on every write, inside a transaction, so a
 * scope's order can never drift into ties after a few moves.
 */
class PinService
{
    /** Hard ceiling per scope — a wall of pins is the same as no pins. */
    public const MAX_PER_SCOPE = 12;

    public function __construct(private readonly GovernanceSubjects $subjects) {}

    /**
     * Pins a subject at the END of a scope (or moves it there when it was
     * pinned elsewhere). Already pinned in this scope → position untouched, so
     * a double click never reshuffles the row the user was aiming at.
     */
    public function pin(User $actor, string $type, Model $subject, ?CollectionModel $scope): PinnedItem
    {
        return DB::transaction(function () use ($actor, $type, $subject, $scope): PinnedItem {
            $collectionId = $scope?->id === null ? null : (int) $scope->id;

            $existing = PinnedItem::query()
                ->where('subject_type', $type)
                ->where('subject_id', (int) $subject->getKey())
                ->first();

            if ($existing !== null && (int) $existing->collection_id === (int) $collectionId) {
                return $existing;
            }

            $pin = $existing ?? new PinnedItem([
                'subject_type' => $type,
                'subject_id' => (int) $subject->getKey(),
            ]);

            $pin->organization_id = (int) $subject->getAttribute('organization_id');
            $pin->collection_id = $collectionId;
            $pin->pinned_by = (int) $actor->getKey();
            $pin->position = $this->nextPosition($collectionId);
            $pin->save();

            $this->renumber($collectionId);

            return $pin;
        });
    }

    /** Unpins a subject wherever it was pinned. Not pinned → nothing happens. */
    public function unpin(string $type, Model $subject): void
    {
        $pin = PinnedItem::query()
            ->where('subject_type', $type)
            ->where('subject_id', (int) $subject->getKey())
            ->first();

        if ($pin === null) {
            return;
        }

        $collectionId = $pin->collection_id === null ? null : (int) $pin->collection_id;
        $pin->delete();
        $this->renumber($collectionId);
    }

    /**
     * Applies a dragged order. The payload lists the subjects in their new
     * order; anything pinned in the scope but absent from the payload keeps its
     * relative place AFTER them, so a stale client (someone else pinned a card
     * a second ago) cannot silently drop it.
     *
     * @param  list<array{type: string, ulid: string}>  $order
     */
    public function reorder(?CollectionModel $scope, array $order, ?User $user): void
    {
        $collectionId = $scope?->id === null ? null : (int) $scope->id;

        DB::transaction(function () use ($collectionId, $order, $user): void {
            $pins = $this->scopeQuery($collectionId)->orderBy('position')->orderBy('id')->get();

            // (type, ulid) → the pinned row, resolved through the permission
            // scope so a payload cannot address something the caller cannot see.
            $wanted = [];
            foreach ($order as $entry) {
                if (! $this->subjects->isKnown($entry['type'])) {
                    continue;
                }

                $subject = $this->subjects->query($entry['type'], $user)
                    ->where('ulid', $entry['ulid'])
                    ->first();

                if ($subject === null) {
                    continue;
                }

                $wanted[$entry['type'].':'.(int) $subject->getKey()] = true;
            }

            $ordered = [];
            foreach (array_keys($wanted) as $key) {
                $pin = $pins->first(
                    fn (PinnedItem $row) => $row->subject_type.':'.(int) $row->subject_id === $key,
                );
                if ($pin !== null) {
                    $ordered[] = $pin;
                }
            }

            foreach ($pins as $pin) {
                if (! in_array($pin, $ordered, true)) {
                    $ordered[] = $pin;
                }
            }

            foreach ($ordered as $index => $pin) {
                if ((int) $pin->position !== $index) {
                    $pin->position = $index;
                    $pin->save();
                }
            }
        });
    }

    /**
     * The scope's pins as cards, in position order, permission-filtered at
     * READ time (a restricted folder's dashboard disappears from the pinned
     * strip for the members who lost the grant, not just from the list below).
     *
     * @return list<array<string, mixed>>
     */
    public function cards(?User $user, ?CollectionModel $scope): array
    {
        $collectionId = $scope?->id === null ? null : (int) $scope->id;

        $refs = $this->scopeQuery($collectionId)
            ->orderBy('position')
            ->orderBy('id')
            ->limit(self::MAX_PER_SCOPE)
            ->get(['subject_type', 'subject_id'])
            ->map(fn (PinnedItem $pin) => ['type' => $pin->subject_type, 'id' => (int) $pin->subject_id])
            ->all();

        return $this->subjects->cards($refs, $user);
    }

    /**
     * True when pinning this subject here would exceed the cap. A subject
     * already pinned IN THIS SCOPE never overflows it — re-pinning it is a
     * no-op, not a thirteenth pin — and neither does MOVING one in from
     * another scope, which is why the check is per (scope, subject) rather
     * than a bare count.
     */
    public function wouldOverflow(?CollectionModel $scope, string $type, Model $subject): bool
    {
        $collectionId = $scope?->id === null ? null : (int) $scope->id;

        $alreadyHere = $this->scopeQuery($collectionId)
            ->where('subject_type', $type)
            ->where('subject_id', (int) $subject->getKey())
            ->exists();

        return ! $alreadyHere
            && $this->scopeQuery($collectionId)->count() >= self::MAX_PER_SCOPE;
    }

    private function scopeQuery(?int $collectionId)
    {
        return PinnedItem::query()->when(
            $collectionId === null,
            fn ($query) => $query->whereNull('collection_id'),
            fn ($query) => $query->where('collection_id', $collectionId),
        );
    }

    private function nextPosition(?int $collectionId): int
    {
        return (int) $this->scopeQuery($collectionId)->max('position') + 1;
    }

    /** Collapses a scope's positions to 0..n-1 after an insert or a delete. */
    private function renumber(?int $collectionId): void
    {
        $pins = $this->scopeQuery($collectionId)->orderBy('position')->orderBy('id')->get();

        foreach ($pins as $index => $pin) {
            if ((int) $pin->position !== $index) {
                $pin->position = $index;
                $pin->save();
            }
        }
    }
}
