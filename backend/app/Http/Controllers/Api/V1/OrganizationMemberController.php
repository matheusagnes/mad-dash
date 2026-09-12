<?php

namespace App\Http\Controllers\Api\V1;

use App\Exceptions\ApiException;
use App\Http\Controllers\ApiController;
use App\Models\User;
use App\Services\Auth\Deprovisioner;
use App\Support\ErrorCodes;
use App\Support\TenantContext;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\DB;
use Illuminate\Validation\Rule;

class OrganizationMemberController extends ApiController
{
    public function index(): JsonResponse
    {
        $organization = app(TenantContext::class)->organization();

        // Deprovisioned memberships are excluded: they hold no access, so
        // listing them here — with a role, next to a role picker — would say
        // something untrue. Settings › SSO has the full roster, deactivated
        // rows included, because there the SOURCE column is the point.
        return $this->ok(
            $organization->activeUsers()->get()->map(fn (User $user) => [
                ...$user->toSafeArray(),
                'role' => $user->pivot->role,
                'joinedAt' => $user->pivot->joined_at,
                'operationalMonitoring' => (bool) $user->pivot->operational_monitoring,
            ])->values()
        );
    }

    // Adds a user who ALREADY has an account, by address. Somebody without
    // one is invited instead (OrganizationInvitationController), which mails
    // them a signup link rather than failing with "user not found".
    public function store(Request $request): JsonResponse
    {
        $data = $request->validate([
            'email' => ['required', 'email'],
            'role' => ['required', Rule::in(['admin', 'editor', 'viewer'])],
        ]);

        $organization = app(TenantContext::class)->organization();
        $user = User::where('email', $data['email'])->first();

        if ($user === null) {
            throw new ApiException(ErrorCodes::RESOURCE_NOT_FOUND, 'User not found.', 404);
        }

        $existing = $organization->users()->where('users.id', $user->id)->first();

        if ($existing !== null && $existing->pivot->deactivated_at === null) {
            throw new ApiException(ErrorCodes::VALIDATION_FAILED, 'Already a member.', 422, [
                'email' => ['already_member'],
            ]);
        }

        if ($existing !== null) {
            // A membership the directory (or an admin) deprovisioned. Adding
            // the person back has to REVIVE that row rather than fail with
            // "already a member" — otherwise a re-hire is a dead end in the
            // one screen an admin would look for it in. The revoked tokens
            // and sessions are NOT restored; they sign in again.
            app(Deprovisioner::class)->reactivate($organization, $user);
            $organization->users()->updateExistingPivot($user->id, ['role' => $data['role']]);
        } else {
            $organization->users()->attach($user->id, ['role' => $data['role'], 'joined_at' => now()]);
        }

        return $this->created([...$user->toSafeArray(), 'role' => $data['role']]);
    }

    public function update(Request $request, string $userUlid): JsonResponse
    {
        $data = $request->validate(['role' => ['required', Rule::in(['admin', 'editor', 'viewer'])]]);

        $organization = app(TenantContext::class)->organization();
        $member = $this->member($organization, $userUlid);

        if ($member->pivot->role === 'owner') {
            throw new ApiException(ErrorCodes::AUTH_FORBIDDEN, 'The owner role cannot be changed.', 403);
        }

        $organization->users()->updateExistingPivot($member->id, ['role' => $data['role']]);

        return $this->ok([...$member->toSafeArray(), 'role' => $data['role']]);
    }

    public function destroy(Request $request, string $userUlid): JsonResponse
    {
        $organization = app(TenantContext::class)->organization();
        $member = $this->member($organization, $userUlid);

        if ($member->pivot->role === 'owner') {
            throw new ApiException(ErrorCodes::AUTH_FORBIDDEN, 'The owner cannot be removed.', 403);
        }

        DB::transaction(function () use ($organization, $member): void {
            $organization->users()->detach($member->id);
            DB::table('access_grants')->where('organization_id', $organization->id)
                ->where('user_id', $member->id)->delete();
        });

        return $this->noContent();
    }

    private function member($organization, string $userUlid): User
    {
        $member = $organization->users()->where('users.ulid', $userUlid)->first();

        if ($member === null) {
            throw new ApiException(ErrorCodes::RESOURCE_NOT_FOUND, 'Member not found.', 404);
        }

        return $member;
    }
}
