<?php

namespace App\Models;

use App\Models\Concerns\BelongsToOrganization;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;

class GroupAccessGrant extends Model
{
    use BelongsToOrganization;

    protected $fillable = ['permission', 'subject_type', 'subject_id', 'access_group_id', 'created_by'];

    public function group(): BelongsTo
    {
        return $this->belongsTo(AccessGroup::class, 'access_group_id');
    }
}
