<?php

namespace App\Http\Middleware;

use App\Models\Organization;
use App\Models\ScimToken;
use App\Services\Auth\Scim\ScimException;
use App\Support\TenantContext;
use Closure;
use Illuminate\Http\Request;
use Symfony\Component\HttpFoundation\Response;

/**
 * Authenticates `/scim/v2/*` from an `Authorization: Bearer mdscim_…` token.
 *
 * Like the MCP gateway, the TENANT COMES FROM THE CREDENTIAL: a SCIM client
 * sends no organization header and has no way to name one, so a token can
 * only ever provision into the workspace it was minted for. That is the whole
 * isolation model for this channel.
 *
 * Unlike the MCP gateway it does NOT set an authenticated user. A SCIM write
 * is the DIRECTORY acting, not the admin who happened to mint the token —
 * attributing an offboarding to a person who is on holiday would be a lie,
 * and running provisioning "as" a human would let a token inherit that
 * human's role. Provisioning has its own rules (RoleMapper, Deprovisioner)
 * and needs no ambient identity to enforce them.
 *
 * Every failure is the same 401: "no such token", "revoked" and "expired"
 * must be indistinguishable, or the endpoint becomes an oracle.
 */
class ScimTokenAuth
{
    public function handle(Request $request, Closure $next): Response
    {
        $presented = $this->bearer($request);

        if ($presented === null) {
            throw ScimException::unauthorized();
        }

        $token = ScimToken::verify($presented);

        if ($token === null) {
            throw ScimException::unauthorized();
        }

        $organization = Organization::query()->find($token->organization_id);

        // A token whose organization was deleted is dead, not a 500.
        if (! $organization instanceof Organization) {
            throw ScimException::unauthorized();
        }

        app(TenantContext::class)->set($organization);
        $request->attributes->set('scimToken', $token);
        $request->attributes->set('scimOrganization', $organization);

        $token->forceFill(['last_used_at' => now()])->saveQuietly();

        return $next($request);
    }

    private function bearer(Request $request): ?string
    {
        $header = (string) $request->header('Authorization', '');

        if (! str_starts_with($header, 'Bearer ')) {
            return null;
        }

        $value = trim(substr($header, 7));

        return $value !== '' && str_starts_with($value, ScimToken::PREFIX) ? $value : null;
    }
}
