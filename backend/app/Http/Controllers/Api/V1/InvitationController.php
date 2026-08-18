<?php

namespace App\Http\Controllers\Api\V1;

use App\Exceptions\ApiException;
use App\Http\Controllers\ApiController;
use App\Models\Organization;
use App\Models\OrganizationInvitation;
use App\Models\User;
use App\Services\Auth\InvitationAcceptor;
use App\Support\ErrorCodes;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

/**
 * The PUBLIC side of an invitation — the two endpoints behind the
 * /convite/{token} studio page.
 *
 * These run outside `auth:sanctum` and outside `org` on purpose: the visitor
 * may have no account and certainly has no organization yet. The token IS the
 * authorization, so both routes are throttled with `md-auth` (the same bucket
 * as login/register) and every unusable token — unknown, revoked, expired,
 * already accepted — answers with the SAME 404 `invitation.invalid`, so the
 * endpoint cannot be used to probe which tokens once existed.
 *
 * `accept` takes two shapes:
 *   • signed OUT, `{name, password}` — creates the account bound to the
 *     INVITED address (never one supplied by the caller) and returns a
 *     session exactly like /auth/register;
 *   • signed IN, empty body — the bearer's email must match the invited
 *     address, otherwise 422 `invitation.email_mismatch`. Invitations are not
 *     transferable: accepting one on behalf of another account would let a
 *     forwarded email hand a stranger a role.
 */
class InvitationController extends ApiController
{
    public function __construct(private readonly InvitationAcceptor $acceptor) {}

    /** Preflight for the accept page: who is inviting, to what, and is it still good. */
    public function show(Request $request, string $token): JsonResponse
    {
        $invitation = $this->acceptor->findByToken($token);

        if ($invitation === null) {
            throw $this->invalid();
        }

        $organization = $invitation->organization()->first();

        if (! $organization instanceof Organization) {
            // Organization soft-deleted since the invite went out.
            throw $this->invalid();
        }

        $existing = $this->userForInvitation($invitation);

        return $this->ok([
            'organizationName' => $organization->name,
            'email' => $invitation->email,
            'role' => $invitation->role,
            // One flag for "this link can no longer be used", whatever the
            // reason — the page renders the same dead end for both.
            'expired' => $invitation->isExpired() || $invitation->isAccepted(),
            'alreadyMember' => $existing !== null
                && $organization->users()->where('users.id', $existing->id)->exists(),
            // Drives the form: create an account, or sign in and accept.
            'hasAccount' => $existing !== null,
        ]);
    }

    public function accept(Request $request, string $token): JsonResponse
    {
        $invitation = $this->acceptor->findByToken($token);

        if ($invitation === null || $invitation->isAccepted() || $invitation->isExpired()) {
            throw $this->invalid();
        }

        // Organization soft-deleted since the invite went out — same dead end
        // as any other unusable link, never a stray 404 from deeper down.
        if (! $invitation->organization()->exists()) {
            throw $this->invalid();
        }

        // Sanctum is named explicitly: this route is NOT inside the
        // `auth:sanctum` middleware, so the default (session) guard would
        // never see the bearer token.
        $authenticated = $request->user('sanctum');

        return $authenticated instanceof User
            ? $this->acceptAsExistingUser($invitation, $authenticated)
            : $this->acceptAsNewUser($request, $invitation);
    }

    // ---- shapes ------------------------------------------------------------

    private function acceptAsExistingUser(OrganizationInvitation $invitation, User $user): JsonResponse
    {
        if (! $invitation->matchesEmail((string) $user->email)) {
            throw new ApiException(
                ErrorCodes::INVITATION_EMAIL_MISMATCH,
                'This invitation was issued to a different email address.',
                422,
                ['email' => $invitation->email],
            );
        }

        $this->acceptor->accept($invitation, $user);

        $organization = $invitation->organization()->first();

        return $this->ok([
            'user' => $user->fresh()->toSafeArray(),
            'organization' => $organization?->toSafeArray(),
            'role' => $invitation->role,
        ]);
    }

    private function acceptAsNewUser(Request $request, OrganizationInvitation $invitation): JsonResponse
    {
        $data = $request->validate([
            'name' => ['required', 'string', 'max:255'],
            'password' => ['required', 'string', 'min:8'],
            'locale' => ['sometimes', 'string', 'max:8'],
        ]);

        if ($this->userForInvitation($invitation) !== null) {
            // The invited address already has an account — signing in is the
            // only honest way through, and silently logging them in from a
            // forwarded link would be an account takeover.
            throw new ApiException(ErrorCodes::VALIDATION_FAILED, 'This email already has an account.', 422, [
                'email' => ['already_registered'],
            ]);
        }

        [$user, $token] = DB::transaction(function () use ($data, $invitation): array {
            $user = User::create([
                'name' => $data['name'],
                // The INVITED address, never a caller-supplied one: the token
                // only vouches for this mailbox.
                'email' => $invitation->email,
                'password' => $data['password'],
                'locale' => $data['locale'] ?? 'en',
            ]);

            $this->acceptor->accept($invitation, $user);

            return [$user->fresh(), $user->createToken('studio')->plainTextToken];
        });

        $organization = $invitation->organization()->first();

        return $this->created([
            'token' => $token,
            'tokenType' => 'Bearer',
            'user' => $user->toSafeArray(),
            'organization' => $organization?->toSafeArray(),
            'role' => $invitation->role,
        ]);
    }

    // ---- internals ---------------------------------------------------------

    private function userForInvitation(OrganizationInvitation $invitation): ?User
    {
        return User::query()
            ->whereRaw('LOWER(email) = ?', [Str::lower((string) $invitation->email)])
            ->first();
    }

    private function invalid(): ApiException
    {
        return new ApiException(
            ErrorCodes::INVITATION_INVALID,
            'This invitation link is no longer valid.',
            404,
        );
    }
}
