<?php

namespace App\Services\Auth;

use App\Models\Organization;
use App\Models\ScimGroup;
use App\Models\SsoConnection;
use App\Models\User;
use Illuminate\Support\Str;

/**
 * Directory groups → mad-dash roles, decided the same way every time.
 *
 * THREE RULES, and they are the whole contract:
 *
 *  1. **`owner` is never assignable.** It is the one role that can delete the
 *     organization and transfer itself, and no group membership in an
 *     external directory should be able to grant it. An owner's membership is
 *     also never rewritten by a sync — otherwise a mis-mapped group would
 *     demote the only person who can fix the mapping.
 *  2. **Conflicts resolve upward, deterministically.** Somebody in both
 *     "BI-Viewers" and "BI-Admins" gets admin. The map is read case-
 *     insensitively and the winner is the highest rank present, so the answer
 *     does not depend on JSON key order or on which group synced first.
 *  3. **A `local` membership belongs to the human who granted it.** SSO can
 *     create and update memberships it owns (`saml`/`scim`); it never
 *     overwrites a role an admin set by hand in the members screen. This is
 *     what stops a broken group mapping from silently rewriting the team.
 *
 * And the escalation guard that follows from all three: a user provisioned by
 * SSO cannot raise their own role, because the role is computed from the
 * directory's groups on every login and re-applied — there is no request they
 * can make that feeds into this decision.
 */
class RoleMapper
{
    /** Ascending. `owner` is listed so it can be COMPARED, never so it can be assigned. */
    private const RANK = ['viewer' => 0, 'editor' => 1, 'admin' => 2, 'owner' => 3];

    /** Sources whose role the directory is allowed to manage. */
    public const MANAGED_SOURCES = ['saml', 'scim'];

    /**
     * The role a set of directory groups maps to.
     *
     * @param  list<string>  $groups
     */
    public function roleFor(?SsoConnection $connection, array $groups): string
    {
        $default = $connection?->defaultRole() ?? 'viewer';
        $map = $this->normalizedMap($connection);

        if ($map === []) {
            return $default;
        }

        $best = null;

        foreach ($groups as $group) {
            $role = $map[Str::lower(trim($group))] ?? null;

            if ($role === null) {
                continue;
            }

            if ($best === null || self::RANK[$role] > self::RANK[$best]) {
                $best = $role;
            }
        }

        return $best ?? $default;
    }

    /**
     * The role this user should have in this organization right now, from the
     * SCIM groups they belong to. Used after every SCIM group write and after
     * every SAML login that carries no group attribute.
     */
    public function roleFromScimGroups(Organization $organization, User $user): string
    {
        $connection = SsoConnection::forOrganization($organization->id);

        return $this->roleFor($connection, ScimGroup::namesFor($organization->id, $user->id));
    }

    /**
     * Applies a mapped role to a membership, honouring rules 1 and 3.
     *
     * @param  string  $source  the source claiming the membership: 'saml' or 'scim'
     * @return string the role in force afterwards
     */
    public function apply(Organization $organization, User $user, string $role, string $source): string
    {
        $membership = $organization->users()->where('users.id', $user->id)->first();

        if ($membership === null) {
            return $role;
        }

        $current = (string) $membership->pivot->role;
        $currentSource = (string) ($membership->pivot->provision_source ?? 'local');

        // Rule 1 — an owner is never re-roled by a directory.
        if ($current === 'owner') {
            return 'owner';
        }

        // Rule 3 — a hand-granted membership stays the admin's.
        if (! in_array($currentSource, self::MANAGED_SOURCES, true)) {
            return $current;
        }

        if ($current !== $role) {
            $organization->users()->updateExistingPivot($user->id, ['role' => $role]);
        }

        return $role;
    }

    /** Only roles that exist, keyed by lower-cased group name. @return array<string, string> */
    private function normalizedMap(?SsoConnection $connection): array
    {
        $out = [];

        foreach ((array) ($connection?->group_role_map ?? []) as $group => $role) {
            $group = Str::lower(trim((string) $group));
            $role = Str::lower(trim((string) $role));

            if ($group !== '' && in_array($role, SsoConnection::ASSIGNABLE_ROLES, true)) {
                $out[$group] = $role;
            }
        }

        return $out;
    }
}
