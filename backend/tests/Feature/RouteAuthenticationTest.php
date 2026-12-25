<?php

namespace Tests\Feature;

use App\Support\ErrorCodes;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Routing\Route;
use Illuminate\Support\Facades\Route as Routes;
use Tests\TestCase;

/**
 * Walks the route table instead of listing endpoints, so a route added without
 * protection fails here rather than in production. Every call also becomes a
 * recorded failure case for the contract (docs/api-contract.md).
 */
class RouteAuthenticationTest extends TestCase
{
    use RefreshDatabase;

    /** Reachable without a session, each guarded (or public) by its own design. */
    private const PUBLIC_ROUTES = [
        // Probes and scraping: own token or trusted network (docs/self-hosting.md).
        'GET api/v1/health',
        'GET api/v1/ready',
        'GET api/v1/metrics',
        'GET api/v1/metrics/processes',
        // Signing in.
        'POST api/v1/auth/login',
        'POST api/v1/auth/register',
        'GET api/v1/auth/sso-config',
        'GET api/v1/auth/oidc/redirect',
        'GET api/v1/auth/oidc/callback',
        'GET api/v1/auth/saml/{connection}/login',
        'GET api/v1/auth/saml/{connection}/metadata',
        'POST api/v1/auth/saml/{connection}/acs',
        // The invitation token is the credential.
        'GET api/v1/invitations/{token}',
        'POST api/v1/invitations/{token}/accept',
        // Public demo; refused unless demo mode is on.
        'GET api/v1/demo/config',
        'POST api/v1/demo/sessions',
    ];

    public function test_every_api_route_is_authenticated_or_deliberately_public(): void
    {
        $open = [];

        foreach ($this->apiRoutes() as $name => $route) {
            if (! in_array('auth:sanctum', $route->gatherMiddleware(), true)) {
                $open[] = $name;
            }
        }

        $this->assertEqualsCanonicalizing(self::PUBLIC_ROUTES, $open);
    }

    public function test_every_protected_route_rejects_a_call_without_a_session(): void
    {
        foreach ($this->apiRoutes() as $name => $route) {
            if (! in_array('auth:sanctum', $route->gatherMiddleware(), true)) {
                continue;
            }

            $response = $this->json(strtok($name, ' '), $this->urlFor($route));

            $this->assertSame(401, $response->status(), $name);
            $this->assertSame(ErrorCodes::AUTH_UNAUTHENTICATED, $response->json('error.code'), $name);
        }
    }

    public function test_every_role_restricted_route_rejects_a_viewer(): void
    {
        $this->actingAsOrgUser('viewer');
        $checked = 0;

        foreach ($this->apiRoutes() as $name => $route) {
            if (preg_grep('/^org\.role:|EnsureOrganizationRole:/', $route->gatherMiddleware()) === []) {
                continue;
            }

            $response = $this->json(strtok($name, ' '), $this->urlFor($route));

            $this->assertSame(403, $response->status(), $name.' '.$response->getContent());
            $checked++;
        }

        $this->assertGreaterThan(100, $checked);
    }

    public function test_every_scim_route_rejects_a_call_without_a_token(): void
    {
        foreach ($this->apiRoutes('scim/') as $name => $route) {
            $response = $this->json(strtok($name, ' '), $this->urlFor($route));

            $this->assertSame(401, $response->status(), $name);
            $this->assertSame(['urn:ietf:params:scim:api:messages:2.0:Error'], $response->json('schemas'), $name);
        }
    }

    /** @return array<string, Route> "METHOD uri" => route */
    private function apiRoutes(string $prefix = 'api/v1/'): array
    {
        $routes = [];

        foreach (Routes::getRoutes() as $route) {
            if (str_starts_with($route->uri(), $prefix)) {
                foreach (array_diff($route->methods(), ['HEAD', 'OPTIONS']) as $method) {
                    $routes[$method.' '.$route->uri()] = $route;
                }
            }
        }

        return $routes;
    }

    /** A route is only reached when its constrained parameters match. */
    private function urlFor(Route $route): string
    {
        return '/'.preg_replace_callback('/\{([^}?]+)\??\}/', function (array $match) use ($route): string {
            $constraint = $route->wheres[$match[1]] ?? '.*';

            foreach (['01hzzzzzzzzzzzzzzzzzzzzzzz', '1', 'x', strtok($constraint, '|')] as $candidate) {
                if (preg_match('#^(?:'.$constraint.')$#', $candidate) === 1) {
                    return $candidate;
                }
            }

            $this->fail("No sample value satisfies {$match[1]} ($constraint).");
        }, $route->uri());
    }
}
