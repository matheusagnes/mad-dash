<?php

namespace App\Models;

use App\Models\Concerns\BelongsToOrganization;
use Illuminate\Database\Eloquent\Model;

/** Stable package identities and baselines, scoped to one destination organization. */
class SolutionInstallation extends Model
{
    use BelongsToOrganization;

    protected $fillable = ['key', 'resources'];

    protected function casts(): array
    {
        return ['resources' => 'array'];
    }
}
