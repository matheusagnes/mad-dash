<?php

namespace App\Models;

use App\Models\Concerns\BelongsToOrganization;
use App\Services\Governance\FavoriteService;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;

/**
 * One user's star on one object. PRIVATE by construction: every read filters
 * by `user_id`, and nothing in the API ever reports another member's stars.
 *
 * Written exclusively by {@see FavoriteService}. There is no ulid and no
 * `updated_at` — see the migration's docblock.
 */
class Favorite extends Model
{
    use BelongsToOrganization;

    public const UPDATED_AT = null;

    protected $fillable = [
        'organization_id', 'user_id', 'subject_type', 'subject_id', 'created_at',
    ];

    protected function casts(): array
    {
        return [
            'subject_id' => 'integer',
            'created_at' => 'datetime',
        ];
    }

    public function user(): BelongsTo
    {
        return $this->belongsTo(User::class);
    }
}
