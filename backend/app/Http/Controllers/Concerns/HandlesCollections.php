<?php

namespace App\Http\Controllers\Concerns;

use App\Models\Collection;
use App\Services\Access\AccessPolicy;
use Illuminate\Database\Eloquent\Builder;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Support\Facades\Auth;

/**
 * Shared collection plumbing for the three item controllers (dashboards,
 * widgets, datasets). Both helpers are strictly ADDITIVE: an index without a
 * `collection` param and an update without a `collectionUlid` key behave
 * exactly as they did before collections existed.
 */
trait HandlesCollections
{
    /** Validation rules for the optional `collection` list filter. */
    protected function collectionFilterRules(): array
    {
        return ['sometimes', 'nullable', 'string', 'max:26'];
    }

    /** Validation rules for the optional `collectionUlid` assignment. */
    protected function collectionAssignmentRules(): array
    {
        return ['sometimes', 'nullable', 'string', 'max:26'];
    }

    /**
     * Narrows a list query to one collection. The literal `none` selects the
     * UNCOLLECTED items; anything else is a collection ulid. An absent or
     * empty value keeps the default (every item, collected or not).
     */
    protected function applyCollectionFilter(Builder $query, ?string $filter): Builder
    {
        $filter = trim((string) $filter);

        if ($filter === '') {
            return $query;
        }

        if ($filter === 'none') {
            return $query->whereNull($query->qualifyColumn('collection_id'));
        }

        return $query->where($query->qualifyColumn('collection_id'), $this->findCollection($filter)->id);
    }

    /**
     * Applies `collectionUlid` from a validated update payload: the key must
     * be PRESENT to change anything (an explicit null uncollects the item).
     * Saved separately so the move never disturbs the item's own save path
     * (spec/definition validation, draft timestamps).
     */
    protected function assignCollection(Model $model, array $validated): void
    {
        if (! array_key_exists('collectionUlid', $validated)) {
            return;
        }

        app(AccessPolicy::class)->assertResourceEditable(Auth::user(), $model);
        $ulid = $validated['collectionUlid'];
        $model->collection_id = ($ulid === null || $ulid === '')
            ? null
            : $this->findCollection((string) $ulid)->id;

        app(AccessPolicy::class)->assertCollectionEditable(Auth::user(), $model->collection_id);

        if ($model->isDirty('collection_id')) {
            $model->save();
        }
    }

    /**
     * Tenant AND access scope — a cross-tenant ulid and a restricted folder
     * the caller was not granted are both a 404, never a 403. Filing into a
     * folder you cannot see is therefore impossible, and so is filtering by it.
     */
    protected function findCollection(string $ulid): Collection
    {
        return app(AccessPolicy::class)
            ->scopeCollections(Collection::query(), Auth::user())
            ->where('ulid', $ulid)
            ->firstOrFail();
    }
}
