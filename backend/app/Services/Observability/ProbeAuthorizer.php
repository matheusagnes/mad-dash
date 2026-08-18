<?php

namespace App\Services\Observability;

use Illuminate\Http\Request;
use Symfony\Component\HttpFoundation\IpUtils;

/**
 * Who may see operational detail: the readiness breakdown and the metrics
 * exposition.
 *
 * Two independent grants, because a self-hoster has two very different
 * topologies:
 *
 *  - LOOPBACK / TRUSTED CIDR. The container's own `HEALTHCHECK` and a
 *    sidecar scraper reach the app from `127.0.0.1` or from a pod network
 *    they control. Requiring a token there means baking a secret into a
 *    Dockerfile, which is worse than the exposure it prevents.
 *  - BEARER TOKEN. Anything crossing a network boundary — a central
 *    Prometheus, an uptime checker — presents `MD_METRICS_TOKEN` /
 *    `MD_PROBE_TOKEN`. Compared with `hash_equals`, so the check cannot be
 *    turned into a timing oracle.
 *
 * Neither grant is a login: these endpoints never see a user, never touch
 * tenant data, and never accept a session cookie (which would make them
 * CSRF-reachable from a dashboard a viewer has open).
 */
class ProbeAuthorizer
{
    /** Detail on `/ready`: loopback, a trusted CIDR, or the probe token. */
    public function maySeeDetail(Request $request): bool
    {
        return $this->trustedAddress($request)
            || $this->tokenMatches($request, (string) config('mad-dash.observability.ready.token', ''));
    }

    /**
     * Scrape authorization for `/metrics`. Stricter than the above: when a
     * token IS configured it is the ONLY way in, because a metrics scrape is
     * a standing, remote, unauthenticated-by-default request and "we are on a
     * private network" is exactly the assumption that stops being true first.
     */
    public function mayScrape(Request $request): bool
    {
        $token = (string) config('mad-dash.observability.metrics.token', '');

        if ($token !== '') {
            return $this->tokenMatches($request, $token);
        }

        return $this->trustedAddress($request);
    }

    private function trustedAddress(Request $request): bool
    {
        $ip = (string) $request->ip();

        if ($ip === '') {
            return false;
        }

        $ranges = config('mad-dash.observability.trusted_ips', ['127.0.0.1', '::1']);

        if (is_string($ranges)) {
            $ranges = array_map(trim(...), explode(',', $ranges));
        }

        $ranges = array_values(array_filter(array_map(strval(...), (array) $ranges)));

        return $ranges !== [] && IpUtils::checkIp($ip, $ranges);
    }

    /** Accepts `Authorization: Bearer …` or the `X-Md-Probe-Token` header. */
    private function tokenMatches(Request $request, string $expected): bool
    {
        if ($expected === '') {
            return false;
        }

        $presented = (string) ($request->bearerToken() ?? '');

        if ($presented === '') {
            $presented = (string) $request->header('X-Md-Probe-Token', '');
        }

        return $presented !== '' && hash_equals($expected, $presented);
    }
}
