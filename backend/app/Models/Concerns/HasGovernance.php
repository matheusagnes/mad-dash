<?php

namespace App\Models\Concerns;

use App\Models\Favorite;
use App\Models\PinnedItem;
use App\Models\User;
use Illuminate\Database\Eloquent\Builder;
use Illuminate\Database\Eloquent\Relations\HasMany;

/**
 * Navigation state a list page needs about every card it draws: is this
 * starred by me, is it pinned for everybody, is it verified.
 *
 * THE RULE this trait exists to enforce: that state ships WITH the list, never
 * as a request per card. {@see scopeWithGovernance()} adds two correlated
 * existence subqueries to the list query itself — one query in, one query out,
 * whatever the page size — and {@see governanceArray()} reads the columns they
 * produced. A controller that forgets the scope degrades to "nothing starred"
 * rather than to an N+1: the payload keys are always present, so the client
 * never has to branch on a missing key.
 *
 * Implementing models declare `GOVERNANCE_SUBJECT` (the short type token
 * shared with the favorites/pins tables and with the API paths).
 */
trait HasGovernance
{
    /** Every star on this object, across users. Reads always filter by user. */
    public function favorites(): HasMany
    {
        return $this->hasMany(Favorite::class, 'subject_id')
            ->where('favorites.subject_type', static::GOVERNANCE_SUBJECT);
    }

    /** The pin, if any. A subject is pinned in at most one scope (unique key). */
    public function pins(): HasMany
    {
        return $this->hasMany(PinnedItem::class, 'subject_id')
            ->where('pinned_items.subject_type', static::GOVERNANCE_SUBJECT);
    }

    /**
     * Decorates a list query with `is_favorite` / `is_pinned` (and, for a
     * verifiable model, the verifier needed by the badge). Two subqueries and
     * at most one extra select — never a query per row.
     */
    public function scopeWithGovernance(Builder $query, ?User $user): Builder
    {
        $userId = $user?->getKey();

        $query->withExists([
            'favorites as is_favorite' => fn (Builder $inner) => $userId === null
                // No user (console, token channels): nothing is starred, and
                // an always-false predicate keeps the shape of the query.
                ? $inner->whereRaw('1 = 0')
                : $inner->where('favorites.user_id', $userId),
            'pins as is_pinned' => fn (Builder $inner) => $inner,
        ]);

        if (in_array(HasVerification::class, class_uses_recursive(static::class), true)) {
            // One extra query for the whole page, not one per card.
            $query->with('verifier');
        }

        return $query;
    }

    /** Narrows a list to what this user starred (the "Favoritos" filter). */
    public function scopeOnlyFavorited(Builder $query, ?User $user): Builder
    {
        $userId = $user?->getKey();

        if ($userId === null) {
            return $query->whereRaw('1 = 0');
        }

        return $query->whereHas(
            'favorites',
            fn (Builder $inner) => $inner->where('favorites.user_id', $userId),
        );
    }

    /**
     * The governance block every card payload carries. Falls back to `false`
     * rather than querying: a missing key would make the client guess, and a
     * lazy query here would be exactly the N+1 the scope exists to prevent.
     */
    public function governanceArray(): array
    {
        return [
            'favorite' => (bool) $this->getAttribute('is_favorite'),
            'pinned' => (bool) $this->getAttribute('is_pinned'),
        ];
    }
}
