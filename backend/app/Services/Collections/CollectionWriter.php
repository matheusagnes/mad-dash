<?php

namespace App\Services\Collections;

use App\Exceptions\ApiException;
use App\Models\Collection;
use App\Services\Access\AccessPolicy;
use App\Support\ErrorCodes;
use Illuminate\Support\Facades\Auth;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

/**
 * Save path for collections. Owns slug generation (unique per organization,
 * numeric suffix on collision) and the DELETE rule that makes collections
 * safe to remove: a collection is a LABEL, never an owner.
 */
class CollectionWriter
{
    /** Tables carrying a `collection_id` pointer. */
    private const ITEM_TABLES = ['dashboards', 'widgets', 'datasets'];

    /**
     * @param  array{name: string, description?: ?string, color?: ?string}  $data
     */
    public function create(array $data, ?int $createdBy = null): Collection
    {
        return Collection::create([
            'name' => $data['name'],
            'slug' => $this->uniqueSlug($data['name']),
            'description' => $data['description'] ?? null,
            'color' => $data['color'] ?? null,
            'created_by' => $createdBy,
        ]);
    }

    /**
     * Partial update — only keys present in $data are touched. The slug is a
     * stable identifier: renaming never re-slugs.
     *
     * @param  array{name?: string, description?: ?string, color?: ?string}  $data
     */
    public function update(Collection $collection, array $data): Collection
    {
        if ($actor = Auth::user()) {
            app(AccessPolicy::class)->assertResourceEditable($actor, $collection);
        }

        foreach (['name', 'description', 'color'] as $key) {
            if (array_key_exists($key, $data)) {
                $collection->{$key} = $data[$key];
            }
        }

        $collection->save();

        return $collection;
    }

    /**
     * Soft-deletes the collection and UNCOLLECTS everything that pointed at
     * it. Items are never deleted with their folder — they simply move back to
     * "uncollected".
     *
     * The FK is nullOnDelete, but that only fires on a HARD delete, so the
     * pointers are cleared explicitly. The raw query builder is used on
     * purpose: a mass Eloquent update would bump every item's `updated_at`
     * (which several lists order by) for what is a filing change, not an edit.
     */
    public function delete(Collection $collection): void
    {
        if ($actor = Auth::user()) {
            app(AccessPolicy::class)->assertResourceEditable($actor, $collection);
        }

        DB::transaction(function () use ($collection): void {
            foreach (self::ITEM_TABLES as $table) {
                DB::table($table)
                    ->where('collection_id', $collection->id)
                    ->update(['collection_id' => null]);
            }

            $collection->delete();
        });
    }

    /**
     * Slug from the name, unique per organization (the tenant scope is active
     * on the query). Soft-deleted rows count — the unique index spans them.
     */
    public function uniqueSlug(string $name): string
    {
        $base = Str::slug($name) ?: 'collection';
        $slug = $base;

        for ($i = 2; Collection::withTrashed()->where('slug', $slug)->exists(); $i++) {
            if ($i > 200) {
                throw new ApiException(
                    ErrorCodes::VALIDATION_FAILED,
                    'Could not derive a unique slug from the name.',
                    422,
                    ['field' => 'name'],
                );
            }
            $slug = $base.'-'.$i;
        }

        return $slug;
    }
}
