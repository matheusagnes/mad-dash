<?php

namespace App\Models;

use App\Models\Concerns\BelongsToOrganization;
use App\Models\Concerns\HasUlid;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsToMany;

class AccessGroup extends Model
{
    use BelongsToOrganization;
    use HasUlid;

    protected $fillable = ['name', 'description'];

    public function members(): BelongsToMany
    {
        return $this->belongsToMany(User::class, 'access_group_members')->withPivot('organization_id');
    }

    public function toSafeArray(): array
    {
        return [
            'ulid' => $this->ulid,
            'name' => $this->name,
            'description' => $this->description,
            'members' => $this->members->sortBy('name')->map(fn (User $user) => [
                'ulid' => $user->ulid, 'name' => $user->name, 'email' => $user->email,
            ])->values()->all(),
        ];
    }
}
