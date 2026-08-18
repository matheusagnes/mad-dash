<?php

namespace App\Http\Controllers\Api\V1;

use App\Exceptions\ApiException;
use App\Http\Controllers\ApiController;
use App\Mail\OrganizationInvitationMail;
use App\Models\Organization;
use App\Models\OrganizationInvitation;
use App\Models\User;
use App\Support\ErrorCodes;
use App\Support\TenantContext;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\Mail;
use Illuminate\Support\Str;
use Illuminate\Validation\Rule;

/**
 * Admin-side of email invitations: list what is pending, invite, revoke,
 * resend. Every route sits behind `org` + `org.role:admin`, so the
 * BelongsToOrganization scope keeps all four inside the caller's tenant.
 *
 * The mail is QUEUED, never sent inline: an SMTP server that is slow (or
 * down) must not turn "invite a colleague" into a 30-second request or a 500.
 */
class OrganizationInvitationController extends ApiController
{
    /** Pending only — accepted rows are history, expired ones are noise. */
    public function index(): JsonResponse
    {
        $invitations = OrganizationInvitation::query()
            ->pending()
            ->with('inviter')
            ->orderByDesc('id')
            ->get();

        return $this->ok($invitations->map(fn (OrganizationInvitation $invitation) => $invitation->toApiArray())->values());
    }

    public function store(Request $request): JsonResponse
    {
        $data = $request->validate([
            'email' => ['required', 'email', 'max:255'],
            'role' => ['required', Rule::in(OrganizationInvitation::ROLES)],
        ]);

        $organization = app(TenantContext::class)->organization();
        $email = Str::lower(trim($data['email']));

        $this->assertNotAlreadyMember($organization, $email);
        $this->assertNotAlreadyInvited($email);

        $invitation = OrganizationInvitation::create([
            'organization_id' => $organization->id,
            'email' => $email,
            'role' => $data['role'],
            'token' => OrganizationInvitation::newToken(),
            'invited_by' => $request->user()?->id,
            'expires_at' => now()->addDays(OrganizationInvitation::TTL_DAYS),
        ]);

        $this->dispatchMail($invitation, $organization, $request->user());

        // toApiArray only reports `invitedBy` from a LOADED relation (so the
        // index cannot N+1 it into existence). A freshly created row has none,
        // which is why every single-row response loads it explicitly.
        return $this->created($invitation->load('inviter')->toApiArray());
    }

    /** Revoking DELETES the row, so the link stops resolving immediately. */
    public function destroy(string $ulid): JsonResponse
    {
        $this->findPending($ulid)->delete();

        return $this->noContent();
    }

    /**
     * Re-sends the SAME link and pushes the expiry back out by the full TTL.
     *
     * The token is deliberately NOT rotated: the usual reason to resend is
     * that the first mail was filed as spam or bounced through a relay, and
     * invalidating the copy the invitee may already be holding turns a
     * resend into a support ticket.
     */
    public function resend(Request $request, string $ulid): JsonResponse
    {
        $invitation = $this->findPending($ulid);

        $invitation->forceFill([
            'expires_at' => now()->addDays(OrganizationInvitation::TTL_DAYS),
        ])->save();

        $organization = app(TenantContext::class)->organization();
        $this->dispatchMail($invitation, $organization, $request->user());

        return $this->ok($invitation->toApiArray());
    }

    // ---- internals ---------------------------------------------------------

    private function dispatchMail(
        OrganizationInvitation $invitation,
        Organization $organization,
        ?User $inviter,
    ): void {
        Mail::to($invitation->email)->queue(new OrganizationInvitationMail(
            organizationName: (string) $organization->name,
            acceptUrl: self::acceptUrl((string) $invitation->token),
            role: (string) $invitation->role,
            inviterName: $inviter?->name,
            expiresAt: $invitation->expires_at->toDayDateTimeString().' UTC',
        ));
    }

    /** The studio route the email links to (SPA origin, not the API origin). */
    public static function acceptUrl(string $token): string
    {
        $base = rtrim((string) config('mad-dash.notifications.studio_url', config('app.url')), '/');

        return $base.'/convite/'.$token;
    }

    private function assertNotAlreadyMember(Organization $organization, string $email): void
    {
        $isMember = $organization->users()
            ->whereRaw('LOWER(users.email) = ?', [$email])
            ->exists();

        if ($isMember) {
            throw new ApiException(ErrorCodes::VALIDATION_FAILED, 'Already a member.', 422, [
                'email' => ['already_member'],
            ]);
        }
    }

    private function assertNotAlreadyInvited(string $email): void
    {
        $exists = OrganizationInvitation::query()
            ->pending()
            ->whereRaw('LOWER(email) = ?', [$email])
            ->exists();

        if ($exists) {
            throw new ApiException(ErrorCodes::VALIDATION_FAILED, 'Already invited.', 422, [
                'email' => ['already_invited'],
            ]);
        }
    }

    private function findPending(string $ulid): OrganizationInvitation
    {
        $invitation = OrganizationInvitation::query()
            ->pending()
            ->with('inviter')
            ->where('ulid', $ulid)
            ->first();

        if ($invitation === null) {
            throw new ApiException(ErrorCodes::RESOURCE_NOT_FOUND, 'Invitation not found.', 404);
        }

        return $invitation;
    }
}
