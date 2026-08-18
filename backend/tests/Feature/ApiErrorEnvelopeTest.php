<?php

namespace Tests\Feature;

use App\Services\Observability\LogRedactor;
use Illuminate\Database\QueryException;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Support\Facades\Log;
use Illuminate\Support\Facades\Route;
use PDOException;
use RuntimeException;
use Symfony\Component\HttpKernel\Exception\ServiceUnavailableHttpException;
use Tests\TestCase;

/**
 * The catch-all half of the error contract: an exception NOBODY anticipated
 * still leaves an `/api/*` channel as `{error: {code, message}}`.
 *
 * The failure this pins is not hypothetical. Before
 * App\Exceptions\UnhandledApiErrorRenderer existed, an unexpected throwable
 * fell through to Laravel's own renderer, which — with the `APP_DEBUG=true`
 * that `.env.example` shipped — answered with the exception MESSAGE. For the
 * most likely unexpected failure in a BI tool, a QueryException, that message
 * is the statement with its bindings interpolated plus the database path: the
 * exact disclosure the whole render pipeline exists to prevent, arriving
 * through the one door nobody guarded.
 *
 * Every case here runs with debug ON, because that is the configuration the
 * envelope has to survive.
 */
class ApiErrorEnvelopeTest extends TestCase
{
    use RefreshDatabase;

    /** A statement with a bind value interpolated into it, exactly as PDO reports it. */
    private const LEAKY_SQL = 'select * from "orders" where "email" = ana@acme.com';

    protected function setUp(): void
    {
        parent::setUp();

        // The configuration the leak was reported under.
        config(['app.debug' => true]);
    }

    /** Registers a route that throws whatever the test wants to throw. */
    private function routeThrowing(\Throwable $e, string $path = 'api/v1/__throws'): string
    {
        Route::get($path, function () use ($e): void {
            throw $e;
        });

        return '/'.$path;
    }

    private function queryException(): QueryException
    {
        return new QueryException(
            'sqlite',
            'select * from "orders" where "email" = ?',
            ['ana@acme.com'],
            new PDOException('SQLSTATE[HY000]: General error: 1 no such column: totl'),
        );
    }

    public function test_an_unhandled_exception_answers_the_error_envelope(): void
    {
        // An ordinary member: the payload every caller but an owner/admin gets.
        $this->actingAsOrgUser('editor');

        $response = $this->getJson($this->routeThrowing(new RuntimeException('the disk caught fire')));

        $response->assertStatus(500)
            ->assertJsonPath('error.code', 'internal.unexpected')
            ->assertJsonStructure(['error' => ['code', 'message']]);

        // Laravel's debug body — none of it may be on the wire.
        $this->assertArrayNotHasKey('exception', $response->json());
        $this->assertArrayNotHasKey('trace', $response->json());
        $this->assertArrayNotHasKey('file', $response->json());
        $this->assertStringNotContainsString('the disk caught fire', $response->getContent());
    }

    public function test_a_query_exception_never_puts_the_statement_on_the_wire(): void
    {
        // A member, i.e. the common case: no driver detail at all.
        $this->actingAsOrgUser('editor');

        $response = $this->getJson($this->routeThrowing($this->queryException()));

        $response->assertStatus(500)->assertJsonPath('error.code', 'internal.unexpected');

        $body = $response->getContent();
        foreach (['select *', 'orders', 'ana@acme.com', 'no such column', 'Connection: sqlite'] as $secret) {
            $this->assertStringNotContainsString($secret, $body);
        }

        $this->assertNoSqlKeyAnywhere($response->json());
        $this->assertArrayNotHasKey('details', $response->json('error'));
    }

    /**
     * Raw driver text stays reachable for the person who can act on it, behind
     * the two gates the rest of the product uses.
     */
    public function test_driver_text_needs_both_the_admin_role_and_the_switch(): void
    {
        config(['mad-dash.security.expose_driver_errors' => true]);
        $this->actingAsOrgUser('owner');

        $this->getJson($this->routeThrowing($this->queryException(), 'api/v1/__throws-owner'))
            ->assertStatus(500)
            ->assertJsonPath('error.code', 'internal.unexpected')
            ->assertJsonPath('error.details.driverMessage', fn (?string $m) => is_string($m)
                && str_contains($m, 'no such column'));

        // Same caller, switch off.
        config(['mad-dash.security.expose_driver_errors' => false]);
        $off = $this->getJson($this->routeThrowing($this->queryException(), 'api/v1/__throws-owner-off'));
        $off->assertStatus(500);
        $this->assertNull($off->json('error.details'));

        // Switch on, but a viewer: still nothing.
        config(['mad-dash.security.expose_driver_errors' => true]);
        $this->actingAsOrgUser('viewer', $this->organization);
        $viewer = $this->getJson($this->routeThrowing($this->queryException(), 'api/v1/__throws-viewer'));
        $viewer->assertStatus(500);
        $this->assertNull($viewer->json('error.details'));
    }

    /**
     * The embed and public channels have no studio user at all, so the role
     * gate can never open — whatever the switch says.
     */
    public function test_the_anonymous_channels_never_receive_driver_text(): void
    {
        config(['mad-dash.security.expose_driver_errors' => true]);

        foreach (['api/embed/v1/__throws', 'api/public/v1/__throws'] as $path) {
            $response = $this->getJson($this->routeThrowing($this->queryException(), $path));

            $response->assertStatus(500)->assertJsonPath('error.code', 'internal.unexpected');
            $this->assertNull($response->json('error.details'));
            $this->assertStringNotContainsString('ana@acme.com', $response->getContent());
        }
    }

    /** An HTTP exception keeps its status and borrows the code that status means. */
    public function test_an_http_exception_keeps_its_status(): void
    {
        $this->actingAsOrgUser('owner');

        $this->getJson($this->routeThrowing(new ServiceUnavailableHttpException(30, 'down for maintenance')))
            ->assertStatus(503)
            ->assertJsonPath('error.code', 'service.not_ready')
            // The Retry-After the exception carried survives.
            ->assertHeader('Retry-After', '30');
    }

    /** The detail an operator needs goes to the LOG — scrubbed on the way. */
    public function test_the_real_exception_is_logged_without_the_statement(): void
    {
        $this->actingAsOrgUser('owner');
        Log::spy();

        $this->getJson($this->routeThrowing($this->queryException()))->assertStatus(500);

        // Laravel's own reporter logs the trace on the same request; this is
        // the structured line NEXT to it, so match on our own message.
        $captured = null;
        Log::shouldHaveReceived('error')
            ->withArgs(function (string $message, array $context = []) use (&$captured): bool {
                if ($message !== 'api: unhandled failure') {
                    return false;
                }
                $captured = $context;

                return true;
            })
            ->once();

        $this->assertIsArray($captured);
        $this->assertSame(QueryException::class, $captured['exception']);
        $this->assertSame(500, $captured['status']);
        $this->assertSame('api/v1/__throws', $captured['path']);
        // The statement and the bind value are gone…
        $this->assertStringNotContainsString(self::LEAKY_SQL, $captured['message']);
        $this->assertStringNotContainsString('ana@acme.com', $captured['message']);
        $this->assertStringContainsString(LogRedactor::MASK, $captured['message']);
        // …and the diagnosable part survives the scrub.
        $this->assertStringContainsString('no such column', $captured['message']);
    }

    /** Client errors are not incidents: a 4xx must not fill the log. */
    public function test_a_client_error_is_not_logged_as_a_failure(): void
    {
        $this->actingAsOrgUser('owner');
        Log::spy();

        $this->getJson('/api/v1/dashboards/does-not-exist')->assertStatus(404);

        Log::shouldNotHaveReceived('error');
    }

    /** The renderers registered ABOVE the catch-all still win. */
    public function test_the_specific_renderers_are_untouched(): void
    {
        $this->actingAsOrgUser('owner');

        $this->getJson('/api/v1/dashboards/does-not-exist')
            ->assertStatus(404)
            ->assertJsonPath('error.code', 'resource.not_found');

        $this->postJson('/api/v1/dashboards', ['name' => ''])
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'validation.failed');

        $this->actingAsOrgUser('viewer', $this->organization);
        $this->postJson('/api/v1/dashboards', ['name' => 'Nope'])
            ->assertStatus(403)
            ->assertJsonPath('error.code', 'auth.forbidden');
    }

    /** Recursive: no `sql` key at any depth. */
    private function assertNoSqlKeyAnywhere(mixed $payload, string $path = 'response'): void
    {
        if (! is_array($payload)) {
            return;
        }

        foreach ($payload as $key => $value) {
            if (is_string($key)) {
                $this->assertNotSame('sql', strtolower($key), "Key `sql` leaked into the response at {$path}.{$key}");
            }
            $this->assertNoSqlKeyAnywhere($value, $path.'.'.$key);
        }
    }
}
