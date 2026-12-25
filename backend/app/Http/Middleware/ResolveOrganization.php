<?php

namespace App\Http\Middleware;

use App\Exceptions\ApiException;
use App\Models\Organization;
use App\Support\ErrorCodes;
use App\Support\TenantContext;
use Closure;
use Illuminate\Http\Request;
use Symfony\Component\HttpFoundation\Response;

/**
 * Resolves the active organization for the authenticated user and stores it in
 * TenantContext (which drives the BelongsToOrganization global scope).
 * Selection: X-Organization header (ulid) > user's current_organization_id.
 * Membership is mandatory — a ulid the user does not belong to is a 404.
 */
class ResolveOrganization
{
    public function handle(Request $request, Closure $next): Response
    {
        $user = $request->user();

        if ($user === null) {
            throw new ApiException(ErrorCodes::AUTH_UNAUTHENTICATED, 'Unauthenticated.', 401);
        }

        // A deprovisioned account has had its tokens deleted, so it normally
        // never reaches here — but a token minted in the same request cycle,
        // or a session store that lags, must not become a way back in.
        if (! $user->isActive()) {
            throw new ApiException(ErrorCodes::AUTH_UNAUTHENTICATED, 'This account is deactivated.', 401);
        }

        // Deprovisioned MEMBERSHIPS are invisible here: the organization
        // simply stops resolving, which is a 404 rather than a 403 — the same
        // rule tenancy uses everywhere else.
        $query = $user->organizations()->wherePivotNull('deactivated_at');

        if ($ulid = $request->header('X-Organization')) {
            $organization = $query->where('organizations.ulid', $ulid)->first();
        } else {
            $organization = (clone $query)->where('organizations.id', $user->current_organization_id)->first()
                ?? $query->first();
        }

        if (! $organization instanceof Organization) {
            throw new ApiException(ErrorCodes::RESOURCE_NOT_FOUND, 'Organization not found.', 404);
        }

        app(TenantContext::class)->set($organization);

        return $next($request);
    }
}
