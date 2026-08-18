<?php

namespace App\Services\Auth;

use App\Models\OrganizationInvitation;
use App\Models\User;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

/**
 * Turning a pending invitation into a membership.
 *
 * Shared by the two doors into an organization: the /convite/{token} accept
 * endpoints and the SSO callback (a first-time SSO user with a pending
 * invitation joins that organization instead of getting a workspace of their
 * own). Keeping it in one place is what makes those two paths agree on the
 * details that matter — the invited ROLE is what is granted, `accepted_at`
 * closes the invitation for good, and the remaining pending invitations for
 * the same organization are cleaned up so a second link cannot re-grant a
 * role that was meanwhile changed or revoked.
 *
 * NOTE — runs with no tenant context (the visitor may not have an account
 * yet), so every query here is written to be explicit about its organization
 * rather than leaning on the global scope.
 */
class InvitationAcceptor
{
    /**
     * The newest usable invitation for an address, across organizations.
     * Used by the SSO callback to decide "join them" vs "give them their own
     * workspace"; newest wins because that is the one the user just acted on.
     */
    public function pendingFor(string $email): ?OrganizationInvitation
    {
        return OrganizationInvitation::query()
            ->withoutGlobalScope('organization')
            ->whereRaw('LOWER(email) = ?', [Str::lower(trim($email))])
            ->pending()
            ->latest('id')
            ->first();
    }

    /** Resolve a link's token to its invitation, whatever its state. */
    public function findByToken(string $token): ?OrganizationInvitation
    {
        return OrganizationInvitation::query()
            ->withoutGlobalScope('organization')
            ->where('token', $token)
            ->first();
    }

    /**
     * Attaches the membership and closes the invitation. Idempotent on the
     * pivot: a user who is somehow already in the organization keeps the role
     * they have (an invitation must never silently DEMOTE an existing member,
     * which is what a blind updateExistingPivot would do).
     *
     * `current_organization_id` is only pointed at the new organization when
     * the user has none — an existing member accepting a second invitation
     * should not have their active workspace yanked out from under them.
     */
    public function accept(OrganizationInvitation $invitation, User $user): void
    {
        DB::transaction(function () use ($invitation, $user): void {
            $organization = $invitation->organization()->firstOrFail();

            $alreadyMember = $organization->users()->where('users.id', $user->id)->exists();

            if (! $alreadyMember) {
                $organization->users()->attach($user->id, [
                    'role' => $invitation->role,
                    'invited_at' => $invitation->created_at,
                    'joined_at' => now(),
                ]);
            }

            $invitation->forceFill(['accepted_at' => now()])->save();

            // Any other still-open invitation to the SAME organization for
            // this address is now moot — drop it so its link stops resolving.
            OrganizationInvitation::query()
                ->withoutGlobalScope('organization')
                ->where('organization_id', $invitation->organization_id)
                ->whereRaw('LOWER(email) = ?', [Str::lower((string) $invitation->email)])
                ->whereKeyNot($invitation->getKey())
                ->delete();

            if ($user->current_organization_id === null) {
                $user->forceFill(['current_organization_id' => $organization->id])->save();
            }
        });
    }
}
