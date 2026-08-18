<?php

namespace App\Http\Middleware;

use App\Exceptions\ApiException;
use App\Models\Dashboard;
use App\Models\Organization;
use App\Models\PublicLink;
use App\Support\ErrorCodes;
use App\Support\PublicLinkContext;
use App\Support\TenantContext;
use Closure;
use Illuminate\Http\Request;
use Symfony\Component\HttpFoundation\Response;

/**
 * Authentication for /api/public/v1: the URL token, and nothing else. No
 * Authorization header is read here, so neither a Sanctum PAT nor an embed
 * JWT can widen what this channel serves — the isolation is structural, the
 * same way EmbedTokenAuth refuses a PAT.
 *
 * EVERY failure is the same bare 404 `resource.not_found` — malformed token,
 * unknown token, disabled link, revoked link, deleted dashboard or deleted
 * organization. A public URL must not tell a stranger whether it ever
 * existed, so there is nothing to enumerate and nothing to distinguish.
 *
 * On success it primes TenantContext from the LINK's organization (the public
 * channel has no user to resolve one from) and binds a PublicLinkContext into
 * the container and onto request attributes; `publicLinkToken` keys the
 * md-public rate limiter.
 */
class PublicLinkAuth
{
    public function handle(Request $request, Closure $next): Response
    {
        $token = PublicLink::normalizeToken($request->route('token'));
        if ($token === '') {
            throw $this->notFound();
        }

        $link = PublicLink::query()->active()->where('token', $token)->first();
        if ($link === null) {
            throw $this->notFound();
        }

        $organization = Organization::query()->whereKey($link->organization_id)->first();
        if ($organization === null) {
            throw $this->notFound();
        }

        app(TenantContext::class)->set($organization);

        // Scoped by the context just set — a link whose dashboard was deleted
        // (or moved) resolves to nothing and dies here like an unknown token.
        $dashboard = Dashboard::query()->whereKey($link->dashboard_id)->first();
        if ($dashboard === null) {
            app(TenantContext::class)->clear();

            throw $this->notFound();
        }

        $context = new PublicLinkContext(
            linkId: $link->id,
            token: $token,
            organizationId: $organization->id,
            dashboardId: $dashboard->id,
            aiEnabled: (bool) $link->ai_enabled,
        );

        app()->instance(PublicLinkContext::class, $context);
        $request->attributes->set('publicLinkContext', $context);
        $request->attributes->set('publicLinkToken', $token);

        return $next($request);
    }

    private function notFound(): ApiException
    {
        return new ApiException(ErrorCodes::RESOURCE_NOT_FOUND, 'Not found.', 404);
    }
}
