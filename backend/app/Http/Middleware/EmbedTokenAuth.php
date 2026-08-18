<?php

namespace App\Http\Middleware;

use App\Exceptions\ApiException;
use App\Models\Dashboard;
use App\Models\EmbedToken;
use App\Models\Organization;
use App\Services\Embed\EmbedTokenService;
use App\Support\EmbedContext;
use App\Support\ErrorCodes;
use App\Support\TenantContext;
use Closure;
use Illuminate\Http\Request;
use Symfony\Component\HttpFoundation\Response;

/**
 * Authentication for /api/embed/v1: Bearer JWT only (a Sanctum PAT is not a
 * JWT and dies in verify — the bidirectional isolation the `embed:` sub
 * prefix guarantees). On success it primes TenantContext from the token's
 * org, binds an EmbedContext into the container AND onto request attributes
 * (`embedContext`; `embedJti` keys the md-embed rate limiter), and touches
 * the ledger's last_used_at at most once per minute.
 *
 * EVERY failure is the same 401 embed.invalid_token — missing header, forged
 * signature, expiry, revocation, org/dashboard gone, route/claim mismatch.
 * No detail differentiation, nothing to enumerate.
 */
class EmbedTokenAuth
{
    public function __construct(private readonly EmbedTokenService $tokens) {}

    public function handle(Request $request, Closure $next): Response
    {
        $bearer = (string) ($request->bearerToken() ?? '');
        if ($bearer === '') {
            throw $this->invalid();
        }

        $claims = $this->tokens->verify($bearer); // sub prefix enforced inside

        $dashboardUlid = strtolower((string) ($claims['dash'] ?? ''));
        if ($dashboardUlid === '') {
            throw $this->invalid();
        }

        // The token is scoped to ONE dashboard: a dashboard route param that
        // differs from the claim is a cross-dashboard replay attempt.
        $routeDashboard = $request->route('dashboard');
        if (is_string($routeDashboard) && strtolower($routeDashboard) !== $dashboardUlid) {
            throw $this->invalid();
        }

        $organization = Organization::query()
            ->where('ulid', (string) ($claims['org'] ?? ''))
            ->first();
        if ($organization === null) {
            throw $this->invalid();
        }

        app(TenantContext::class)->set($organization);

        $dashboard = Dashboard::query()->where('ulid', $dashboardUlid)->first();
        if ($dashboard === null) {
            throw $this->invalid();
        }

        $ver = $claims['ver'] ?? null;
        $params = is_array($claims['params'] ?? null) ? $claims['params'] : [];
        $allow = is_array($claims['allow'] ?? null)
            ? array_values(array_filter($claims['allow'], is_string(...)))
            : [];

        $context = new EmbedContext(
            jti: (string) $claims['jti'],
            organizationId: $organization->id,
            dashboardId: $dashboard->id,
            dashboardUlid: $dashboardUlid,
            versionId: is_int($ver) ? $ver : null,
            lockedParams: $params,
            allowedParams: $allow,
            subject: is_string($claims['eu'] ?? null) ? $claims['eu'] : null,
            // The assistant switch travels IN the signed token: the ledger row
            // is a copy for the studio to display, never the authority. A
            // token minted without the claim can never gain the capability.
            aiEnabled: ($claims['ai'] ?? false) === true,
        );

        app()->instance(EmbedContext::class, $context);
        $request->attributes->set('embedContext', $context);
        $request->attributes->set('embedJti', $context->jti);

        $this->touchLastUsed($context->jti);

        return $next($request);
    }

    /** Usage heartbeat, throttled to one write per jti per minute. */
    private function touchLastUsed(string $jti): void
    {
        EmbedToken::query()
            ->where('jti', $jti)
            ->where(function ($query): void {
                $query->whereNull('last_used_at')
                    ->orWhere('last_used_at', '<', now()->subMinute());
            })
            ->update(['last_used_at' => now()]);
    }

    private function invalid(): ApiException
    {
        return new ApiException(ErrorCodes::EMBED_INVALID_TOKEN, 'Invalid embed token.', 401);
    }
}
