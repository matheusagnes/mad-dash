<?php

namespace App\Http\Middleware;

use App\Exceptions\ApiException;
use App\Models\Mcp\McpAccessToken;
use App\Support\ErrorCodes;
use App\Support\TenantContext;
use Closure;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\Auth;
use Symfony\Component\HttpFoundation\Response;

/**
 * Authenticates the MCP Gateway from an `Authorization: Bearer mdmcp_…` token
 * and establishes everything downstream depends on.
 *
 * Three things happen here, in this order, and all three matter:
 *
 *  - The token resolves to its ORGANIZATION. The tenant comes from the
 *    credential, not from a header the client could vary, which is why one
 *    token is one project and no tool takes an organization argument.
 *  - The token's creator becomes the AUTHENTICATED USER. Every tool then runs
 *    as that human — the same AccessPolicy scoping, the same role gates — so a
 *    token can never outrank the person who issued it. Auth::setUser is also
 *    required by WidgetWriter, which reads the ambient guard.
 *  - TenantContext is PINNED, which arms the BelongsToOrganization global scope.
 *
 * Every failure is the same undifferentiated 401: a caller must not be able to
 * tell "no such token" from "revoked" from "expired", or the endpoint becomes
 * an oracle for probing token validity.
 */
class McpTokenAuth
{
    public function handle(Request $request, Closure $next): Response
    {
        $presented = $this->bearer($request);

        if ($presented === null) {
            $this->reject();
        }

        $token = McpAccessToken::verify($presented);

        if ($token === null) {
            $this->reject();
        }

        $organization = $token->organization;
        $user = $token->creator;

        // A token whose organization or owner was deleted is dead, not a 500.
        if ($organization === null || $user === null) {
            $this->reject();
        }

        // Membership can be revoked after the token was minted; the token must
        // die with it rather than outliving the person's access.
        if ($user->roleIn($organization) === null) {
            $this->reject();
        }

        Auth::setUser($user);
        app(TenantContext::class)->set($organization);

        // The tools read the token off the request to enforce the allowlist and
        // to write the audit row.
        $request->attributes->set('mcpToken', $token);

        // Cheap enough to write inline, and it is what makes a stale token
        // identifiable in the settings screen.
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

        return $value !== '' && str_starts_with($value, McpAccessToken::PREFIX) ? $value : null;
    }

    private function reject(): never
    {
        throw new ApiException(
            ErrorCodes::AUTH_UNAUTHENTICATED,
            'Invalid or expired MCP token.',
            401,
        );
    }
}
