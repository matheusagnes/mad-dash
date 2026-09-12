<?php

namespace App\Http\Controllers\Api\V1;

use App\Exceptions\ApiException;
use App\Http\Controllers\ApiController;
use App\Models\Organization;
use App\Models\User;
use App\Support\ErrorCodes;
use App\Support\OrganizationSlug;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Hash;

class AuthController extends ApiController
{
    public function register(Request $request): JsonResponse
    {
        if (! config('mad-dash.auth.registration_enabled', true)) {
            throw new ApiException(ErrorCodes::AUTH_REGISTRATION_CLOSED, 'New workspaces are disabled. Ask an administrator for an invitation.', 403);
        }

        $data = $request->validate([
            'name' => ['required', 'string', 'max:255'],
            'email' => ['required', 'email', 'max:255', 'unique:users,email'],
            'password' => ['required', 'string', 'min:8'],
            'organizationName' => ['required', 'string', 'max:255'],
            'locale' => ['sometimes', 'string', 'max:8'],
        ]);

        [$user, $token] = DB::transaction(function () use ($data): array {
            $organization = Organization::create([
                'name' => $data['organizationName'],
                'slug' => OrganizationSlug::unique($data['organizationName']),
            ]);

            $user = User::create([
                'name' => $data['name'],
                'email' => $data['email'],
                'password' => $data['password'],
                'locale' => $data['locale'] ?? 'en',
                'current_organization_id' => $organization->id,
            ]);

            $organization->users()->attach($user->id, ['role' => 'owner', 'joined_at' => now()]);

            return [$user, $user->createToken('studio')->plainTextToken];
        });

        return $this->created([
            'token' => $token,
            'tokenType' => 'Bearer',
            'user' => $user->toSafeArray(),
        ]);
    }

    public function login(Request $request): JsonResponse
    {
        $data = $request->validate([
            'email' => ['required', 'email'],
            'password' => ['required', 'string'],
        ]);

        $user = User::where('email', $data['email'])->first();

        if ($user === null || ! Hash::check($data['password'], $user->password)) {
            throw new ApiException(ErrorCodes::AUTH_UNAUTHENTICATED, 'Invalid credentials.', 401);
        }

        // Deprovisioned by the directory (SCIM `active: false`, or a DELETE).
        // Reported identically to a wrong password: whether an address still
        // works here is not something an unauthenticated caller should learn.
        if (! $user->isActive()) {
            throw new ApiException(ErrorCodes::AUTH_UNAUTHENTICATED, 'Invalid credentials.', 401);
        }

        return $this->ok([
            'token' => $user->createToken('studio')->plainTextToken,
            'tokenType' => 'Bearer',
            'user' => $user->toSafeArray(),
        ]);
    }

    public function logout(Request $request): JsonResponse
    {
        $request->user()->currentAccessToken()->delete();

        return $this->noContent();
    }

    public function me(Request $request): JsonResponse
    {
        $user = $request->user();
        $organizations = $user->organizations()->wherePivotNull('deactivated_at')->get();
        $selected = $request->header('X-Organization');
        if ($selected !== null && ! $organizations->contains('ulid', $selected)) {
            throw new ApiException(ErrorCodes::RESOURCE_NOT_FOUND, 'Organization not found.', 404);
        }
        $current = $selected ?? ($organizations->firstWhere('id', $user->current_organization_id) ?? $organizations->first())?->ulid;

        return $this->ok([
            'user' => $user->toSafeArray() + ($request->attributes->has('demoSession')
                ? ['demo' => $request->attributes->get('demoSession')->toSafeArray()] : []),
            // Deprovisioned memberships are not workspaces the user can open,
            // so they must not appear in the switcher either.
            'organizations' => $organizations->map(fn (Organization $org) => [
                ...$org->toSafeArray(),
                'role' => $org->pivot->role,
                'current' => $org->ulid === $current,
            ])->values(),
        ]);
    }
}
