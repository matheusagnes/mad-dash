<?php

namespace App\Models;

use App\Models\Concerns\BelongsToOrganization;
use App\Models\Concerns\HasUlid;
use App\Models\Concerns\TracksDeleter;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;
use Illuminate\Database\Eloquent\SoftDeletes;

/**
 * A reusable SQL fragment shared across the organization.
 *
 * A snippet is INERT: it is never parsed, validated or executed by the
 * backend — it is text the editor pastes at the cursor, and whatever the user
 * ends up running goes through the normal query endpoints (which enforce the
 * read-only guard). That is why there is no `data_source_id` here either: the
 * same fragment is reusable across connectors.
 */
class SqlSnippet extends Model
{
    use BelongsToOrganization;
    use HasUlid;
    use SoftDeletes;
    use TracksDeleter;

    /** Hard caps, mirrored by the controller's validation rules. */
    public const NAME_MAX = 80;

    public const SQL_MAX = 20000;

    protected $fillable = [
        'organization_id', 'name', 'description', 'sql', 'created_by',
    ];

    public function creator(): BelongsTo
    {
        return $this->belongsTo(User::class, 'created_by');
    }

    public function toApiArray(): array
    {
        return [
            'ulid' => $this->ulid,
            'name' => $this->name,
            'description' => $this->description,
            'sql' => $this->sql,
            'createdAt' => $this->created_at?->toIso8601String(),
            'updatedAt' => $this->updated_at?->toIso8601String(),
        ];
    }
}
