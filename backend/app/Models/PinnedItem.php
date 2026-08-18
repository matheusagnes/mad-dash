<?php

namespace App\Models;

use App\Models\Concerns\BelongsToOrganization;
use App\Services\Governance\PinService;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;

/**
 * A pin: "this belongs at the top of that page, in that order", for everyone
 * in the organization. Editors write them, every member reads them.
 *
 * `collection_id` is the SCOPE (null = home page) and `position` the explicit
 * order the user drags. Written exclusively by {@see PinService}, which
 * renumbers a scope densely on every write so positions never drift apart.
 */
class PinnedItem extends Model
{
    use BelongsToOrganization;

    protected $fillable = [
        'organization_id', 'collection_id', 'subject_type', 'subject_id',
        'position', 'pinned_by',
    ];

    protected function casts(): array
    {
        return [
            'subject_id' => 'integer',
            'position' => 'integer',
        ];
    }

    public function collection(): BelongsTo
    {
        return $this->belongsTo(Collection::class);
    }

    public function pinner(): BelongsTo
    {
        return $this->belongsTo(User::class, 'pinned_by');
    }
}
