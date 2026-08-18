<?php

namespace App\Http\Middleware;

use App\Exceptions\ApiException;
use App\Support\EmbedContext;
use App\Support\ErrorCodes;
use Closure;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\DB;
use Symfony\Component\HttpFoundation\Response;

/**
 * CORS for the embed channel — allowlist-only, GET/OPTIONS-only.
 *
 * The allowlist for an authenticated request comes from the dashboard's
 * embed share rows (dashboard_shares.allowed_origins, mode=embed); when the
 * dashboard has none configured, config mad-dash.embed.allowed_origins is the
 * fallback. `Access-Control-Allow-Origin` echoes the request Origin ONLY when
 * allowed — otherwise the header is simply absent and the browser blocks the
 * read. `Vary: Origin` is always set. A literal `*` entry allows any origin
 * (still echoed, never wildcarded — Authorization is in play).
 *
 * Preflights (OPTIONS) carry no Authorization, so they are answered BEFORE
 * auth from the union of the route dashboard's share origins (when the URL
 * names one) and the config list. That only reveals "some dashboard allows
 * this origin" — the data-carrying GET still enforces the exact dashboard's
 * list after authentication. Because exceptions render inside the pipeline,
 * error responses (401 etc.) also pass back through here and get CORS
 * headers — embedding pages must be able to READ their failures.
 */
class EmbedCors
{
    public function handle(Request $request, Closure $next): Response
    {
        $origin = $this->normalize((string) $request->headers->get('Origin', ''));

        if ($request->isMethod('OPTIONS')) {
            return $this->preflight($request, $origin);
        }

        if (! $request->isMethod('GET') && ! $request->isMethod('HEAD')) {
            throw new ApiException(
                ErrorCodes::REQUEST_MALFORMED,
                'Embed endpoints are read-only (GET only).',
                405,
            );
        }

        $response = $next($request);
        $response->headers->set('Vary', 'Origin');

        if ($origin !== '' && $this->originAllowed($origin, $request)) {
            $response->headers->set('Access-Control-Allow-Origin', $origin);
        }

        return $response;
    }

    private function preflight(Request $request, string $origin): Response
    {
        $response = response()->noContent();
        $response->headers->set('Vary', 'Origin');

        if ($origin !== '' && $this->inList($origin, $this->preflightOrigins($request))) {
            $response->headers->set('Access-Control-Allow-Origin', $origin);
            $response->headers->set('Access-Control-Allow-Methods', 'GET, OPTIONS');
            $response->headers->set('Access-Control-Allow-Headers', 'Authorization, Content-Type');
            $response->headers->set('Access-Control-Max-Age', '600');
        }

        return $response;
    }

    /**
     * Post-auth check: the authenticated dashboard's own allowlist. When auth
     * failed (no EmbedContext), fall back to the preflight union so error
     * responses stay readable from legitimately allowed hosts.
     */
    private function originAllowed(string $origin, Request $request): bool
    {
        $context = $request->attributes->get('embedContext');

        if ($context instanceof EmbedContext) {
            $origins = $this->shareOrigins(dashboardId: $context->dashboardId);

            if ($origins === []) {
                $origins = $this->configOrigins();
            }

            return $this->inList($origin, $origins);
        }

        return $this->inList($origin, $this->preflightOrigins($request));
    }

    /** @return list<string> */
    private function preflightOrigins(Request $request): array
    {
        $dashboardUlid = $request->route('dashboard');

        return array_merge(
            $this->configOrigins(),
            $this->shareOrigins(dashboardUlid: is_string($dashboardUlid) ? $dashboardUlid : null),
        );
    }

    /**
     * Origins from embed-mode share rows. Query builder (not Eloquent): this
     * runs pre-auth with no tenant context, and only reads origin strings.
     *
     * @return list<string>
     */
    private function shareOrigins(?int $dashboardId = null, ?string $dashboardUlid = null): array
    {
        $query = DB::table('dashboard_shares')->where('mode', 'embed');

        if ($dashboardId !== null) {
            $query->where('dashboard_id', $dashboardId);
        } elseif ($dashboardUlid !== null) {
            $query->join('dashboards', 'dashboards.id', '=', 'dashboard_shares.dashboard_id')
                ->where('dashboards.ulid', strtolower($dashboardUlid));
        }

        $origins = [];
        foreach ($query->pluck('dashboard_shares.allowed_origins') as $json) {
            $list = is_string($json) ? json_decode($json, true) : null;
            foreach (is_array($list) ? $list : [] as $entry) {
                if (is_string($entry) && $entry !== '') {
                    $origins[] = $this->normalize($entry);
                }
            }
        }

        return $origins;
    }

    /** @return list<string> */
    private function configOrigins(): array
    {
        return array_map(
            $this->normalize(...),
            array_values(array_filter((array) config('mad-dash.embed.allowed_origins', []), is_string(...))),
        );
    }

    /** @param  list<string>  $allowed */
    private function inList(string $origin, array $allowed): bool
    {
        return in_array('*', $allowed, true) || in_array($origin, $allowed, true);
    }

    private function normalize(string $origin): string
    {
        return rtrim(strtolower(trim($origin)), '/');
    }
}
