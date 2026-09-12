<?php

namespace App\Http\Middleware;

use App\Exceptions\ApiException;
use App\Services\Access\ResourceWriteAuthorization;
use App\Support\ErrorCodes;
use App\Support\TenantContext;
use Closure;
use Illuminate\Http\Request;
use Symfony\Component\HttpFoundation\Response;

/**
 * Role gate: `org.role:editor` allows editor and above.
 * Hierarchy: viewer < editor < admin < owner.
 */
class EnsureOrganizationRole
{
    private const HIERARCHY = ['viewer' => 0, 'editor' => 1, 'admin' => 2, 'owner' => 3];

    public function handle(Request $request, Closure $next, string $minimumRole): Response
    {
        $organization = app(TenantContext::class)->organization();
        $role = $organization !== null ? $request->user()?->roleIn($organization) : null;

        if ($role === null
            || (self::HIERARCHY[$role] ?? -1) < (self::HIERARCHY[$minimumRole] ?? PHP_INT_MAX)) {
            throw new ApiException(ErrorCodes::AUTH_FORBIDDEN, 'Insufficient role.', 403, [
                'requiredRole' => $minimumRole,
            ]);
        }

        app(ResourceWriteAuthorization::class)->request($request);

        return $next($request);
    }
}
