<?php

namespace App\Services\Auth;

use App\Models\Organization;
use App\Models\User;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;

/**
 * Offboarding. The half of provisioning that actually has to work.
 *
 * WHAT "DEPROVISIONED" MEANS HERE, precisely:
 *  - the MEMBERSHIP is stamped `deactivated_at`, so `User::roleIn()` returns
 *    null and every org-scoped route stops resolving for them;
 *  - every API token they hold is DELETED, so the studio tab they left open
 *    stops working on its next request rather than at the end of some TTL;
 *  - their server-side sessions are deleted for the same reason;
 *  - when no live membership is left anywhere, `users.deactivated_at` is set,
 *    which is what stops `/auth/login` and any SSO callback from handing them
 *    a fresh token.
 *
 * WHAT IT DELIBERATELY DOES NOT DO — and this is the important half — is
 * touch a single thing the person created. Dashboards, models, collections,
 * saved questions and subscriptions belong to the ORGANIZATION; they were
 * built on company time for company use, and HR closing a payroll record is
 * not a reason for a quarterly report to disappear. `SsoProvisioningTest`
 * pins that: after a full deprovision the dashboards are still there, still
 * owned by the org, still readable by everyone else.
 *
 * THE ONE REFUSAL: the last live owner. A directory that deactivates every
 * account would otherwise leave an organization nobody can administer — no
 * one to fix the mapping, rotate the token or turn SSO off. That is the
 * lockout the escape hatch exists to prevent, so it is refused at the source.
 */
class Deprovisioner
{
    /**
     * Deactivate one membership and revoke the access that came with it.
     *
     * @throws ProvisioningException when this would remove the last live owner
     */
    public function deactivate(Organization $organization, User $user): void
    {
        $membership = $organization->users()->where('users.id', $user->id)->first();

        if ($membership === null || $membership->pivot->deactivated_at !== null) {
            return;
        }

        $this->assertNotLastOwner($organization, $user, (string) $membership->pivot->role);

        DB::transaction(function () use ($organization, $user): void {
            $organization->users()->updateExistingPivot($user->id, ['deactivated_at' => now(),
                'operational_monitoring' => false, 'monitoring_granted_at' => null, 'monitoring_granted_by' => null]);
            // Reactivation restores membership, never the old resource groups.
            DB::table('access_group_members')->where('organization_id', $organization->id)
                ->where('user_id', $user->id)->delete();
            DB::table('access_grants')->where('organization_id', $organization->id)
                ->where('user_id', $user->id)->delete();
            DB::table('data_source_row_grants')->where('organization_id', $organization->id)
                ->where('user_id', $user->id)->delete();

            $this->revokeAccess($user);

            // Global lock only once nothing is left: a contractor removed from
            // one workspace keeps working in the other one.
            if (! $this->hasLiveMembership($user)) {
                $user->forceFill(['deactivated_at' => now()])->save();
            }
        });
    }

    /** Puts a membership back, exactly as it was minus the revoked credentials. */
    public function reactivate(Organization $organization, User $user): void
    {
        DB::transaction(function () use ($organization, $user): void {
            $organization->users()->updateExistingPivot($user->id, ['deactivated_at' => null]);
            $user->forceFill(['deactivated_at' => null])->save();
        });
    }

    /**
     * Removes the membership entirely (SCIM DELETE of the last link, or an
     * admin removing a provisioned member) — still without touching content.
     *
     * @throws ProvisioningException
     */
    public function remove(Organization $organization, User $user): void
    {
        $membership = $organization->users()->where('users.id', $user->id)->first();

        if ($membership === null) {
            return;
        }

        $this->assertNotLastOwner($organization, $user, (string) $membership->pivot->role);

        DB::transaction(function () use ($organization, $user): void {
            $organization->users()->detach($user->id);
            DB::table('access_grants')->where('organization_id', $organization->id)
                ->where('user_id', $user->id)->delete();
            $this->revokeAccess($user);

            if (! $this->hasLiveMembership($user)) {
                $user->forceFill(['deactivated_at' => now()])->save();
            }
        });
    }

    /**
     * Kills every credential the user holds, right now.
     *
     * Sanctum tokens are deleted rather than expired: "revoked in an hour" is
     * not a revocation. Sessions go too, because a self-hosted install using
     * the database session driver would otherwise keep a cookie alive.
     */
    public function revokeAccess(User $user): void
    {
        $user->tokens()->delete();

        if (Schema::hasTable('sessions')) {
            DB::table('sessions')->where('user_id', $user->id)->delete();
        }
    }

    private function hasLiveMembership(User $user): bool
    {
        return $user->organizations()->wherePivotNull('deactivated_at')->exists();
    }

    /** @throws ProvisioningException */
    private function assertNotLastOwner(Organization $organization, User $user, string $role): void
    {
        if ($role !== 'owner') {
            return;
        }

        $otherOwners = $organization->users()
            ->wherePivot('role', 'owner')
            ->wherePivotNull('deactivated_at')
            ->where('users.id', '!=', $user->id)
            ->exists();

        if (! $otherOwners) {
            throw new ProvisioningException(
                'Refusing to deprovision the last owner of this organization — '
                .'transfer ownership first, or the workspace would be left with nobody able to administer it.'
            );
        }
    }
}
