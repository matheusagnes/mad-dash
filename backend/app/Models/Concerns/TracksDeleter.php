<?php

namespace App\Models\Concerns;

use App\Models\User;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;
use Illuminate\Database\Eloquent\SoftDeletes;
use Illuminate\Support\Facades\Auth;

/**
 * Attribution for the trash: remembers WHO soft-deleted a row, and forgets it
 * again the moment the row is restored.
 *
 * Pairs with `SoftDeletes` — every model using this trait must already use it,
 * because `isForceDeleting()` is what keeps a permanent delete from writing an
 * attribution nobody will ever read.
 *
 * The write is a direct UPDATE from the `deleted` hook rather than an
 * attribute set in `deleting`, and that is not a style choice:
 * `SoftDeletes::runSoftDelete()` persists ONLY the `deleted_at`/`updated_at`
 * pair, so an attribute staged before the delete is silently dropped. Clearing
 * on restore goes the other way — `restore()` is an ordinary `save()`, so
 * nulling the column in `restoring` is persisted normally.
 *
 * The actor comes from the ambient guard: deletions happen inside an
 * authenticated request, and the console/queue paths that delete without one
 * (retention sweeps, seeders) legitimately leave the column null.
 */
trait TracksDeleter
{
    public static function bootTracksDeleter(): void
    {
        static::deleted(function (Model $model): void {
            /** @var Model&SoftDeletes $model */
            if ($model->isForceDeleting()) {
                return;
            }

            $userId = Auth::id();

            if ($userId === null) {
                return;
            }

            // Scopes off: the row is soft-deleted by now, so the ordinary
            // query would not find it any more.
            $model->newQueryWithoutScopes()
                ->where($model->getKeyName(), $model->getKey())
                ->update(['deleted_by' => $userId]);

            $model->setAttribute('deleted_by', $userId);
            $model->syncOriginalAttribute('deleted_by');
        });

        static::restoring(function (Model $model): void {
            $model->setAttribute('deleted_by', null);
        });
    }

    /** The account that deleted this row — null once restored, or if gone. */
    public function deleter(): BelongsTo
    {
        return $this->belongsTo(User::class, 'deleted_by');
    }
}
