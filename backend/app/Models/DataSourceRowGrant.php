<?php

namespace App\Models;

use App\Models\Concerns\BelongsToOrganization;
use Illuminate\Database\Eloquent\Model;

class DataSourceRowGrant extends Model
{
    use BelongsToOrganization;

    protected $fillable = ['row_rule_id', 'user_id', 'access_group_id', 'allowed_values'];

    protected function casts(): array
    {
        return ['allowed_values' => 'array'];
    }
}
