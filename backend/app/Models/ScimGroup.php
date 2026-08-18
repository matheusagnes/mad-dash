<?php

namespace App\Models;

use App\Models\Concerns\BelongsToOrganization;
use App\Models\Concerns\HasUlid;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsToMany;

/**
 * A directory group as SCIM sees it: `/scim/v2/Groups`.
 *
 * It stores membership and nothing else. The ROLE a group confers lives in
 * `sso_connections.group_role_map`, so an admin who re-points "BI-Editors"
 * from editor to viewer changes every member's role immediately, without the
 * IdP re-sending a single request.
 */
class ScimGroup extends Model
{
    use BelongsToOrganization;
    use HasUlid;

    protected $table = 'scim_groups';

    protected $fillable = ['display_name', 'external_id'];

    public function members(): BelongsToMany
    {
        return $this->belongsToMany(User::class, 'scim_group_user', 'scim_group_id', 'user_id')
            ->withTimestamps();
    }

    /**
     * Group display names this user belongs to, in the given organization.
     * Ordered so the role decision is reproducible run after run.
     *
     * @return list<string>
     */
    public static function namesFor(int $organizationId, int $userId): array
    {
        return self::query()
            ->withoutGlobalScopes()
            ->where('organization_id', $organizationId)
            ->whereHas('members', fn ($q) => $q->where('users.id', $userId))
            ->orderBy('display_name')
            ->pluck('display_name')
            ->map(strval(...))
            ->all();
    }
}
