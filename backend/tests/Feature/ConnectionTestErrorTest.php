<?php

namespace Tests\Feature;

use App\Models\DataSource;
use App\Services\DatabaseManager\ConnectionTester;
use App\Services\DatabaseManager\QueryRunner;
use App\Services\Widgets\QueryErrorTranslator;
use RuntimeException;
use Tests\ClientDatabaseTestCase;
use Throwable;

/**
 * The "test connection" payload used to be the one raw-driver egress in the
 * product: it returned `$e->getMessage()` from the handshake straight to the
 * client, with no role check and no `expose_driver_errors` gate — while every
 * other funnel (render, preview, SQL studio, query history) went through
 * {@see QueryErrorTranslator} first.
 *
 * That message is the worst one to leak. A refused MySQL handshake spells out
 * the login AND the address it was refused from; a QueryException adds the
 * statement with its bindings interpolated. And the test button is reachable
 * by any member who can see the connector.
 *
 * These tests pin the whole contract: nothing raw with the gates closed, the
 * failure still DIAGNOSABLE (wrong credentials, wrong host, refused port and
 * TLS stay four distinguishable answers), and the raw text still available to
 * an owner/admin while the config switch is on.
 */
class ConnectionTestErrorTest extends ClientDatabaseTestCase
{
    /**
     * A real Laravel QueryException tail on a real MySQL auth failure: every
     * substring an operator must never publish, in one string.
     */
    private const LEAKY = "SQLSTATE[HY000] [1045] Access denied for user 'bi_reader'@'10.4.7.19' "
        .'(using password: YES) (Connection: mysql, SQL: select "email" from "customers" '
        ."where \"email\" = 'ana@acme.example')";

    /** Every fragment of the message above that must not reach a client. */
    private const SECRETS = [
        'bi_reader',
        '10.4.7.19',
        'ana@acme.example',
        'using password',
        'select "email"',
        'Connection: mysql',
    ];

    /** Registers a tester whose handshake fails with `$message`. */
    private function failWith(string $message, ?Throwable $exception = null): void
    {
        $runner = new class($exception ?? new RuntimeException($message)) extends QueryRunner
        {
            public function __construct(private readonly Throwable $failure)
            {
                parent::__construct();
            }

            public function ping(DataSource $dataSource, array $context = []): array
            {
                throw $this->failure;
            }
        };

        $this->app->instance(ConnectionTester::class, new ConnectionTester($runner));
    }

    /** A sqlite connector skips the DNS/TCP probes — the steps under test are connect/query. */
    private function connector(): DataSource
    {
        return DataSource::create([
            'organization_id' => $this->organization->id,
            'name' => 'Sales DB',
            'engine' => 'sqlite',
            'database' => $this->clientDbPath,
        ]);
    }

    private function assertNoSecretsIn(string $body): void
    {
        foreach (self::SECRETS as $secret) {
            $this->assertStringNotContainsString($secret, $body, "leaked: {$secret}");
        }
    }

    public function test_a_failed_handshake_never_returns_driver_material_when_the_switch_is_off(): void
    {
        config(['mad-dash.security.expose_driver_errors' => false]);
        $this->actingAsOrgUser('owner');
        $this->failWith(self::LEAKY);

        $response = $this->postJson("/api/v1/datasources/{$this->connector()->ulid}/test");

        $response->assertOk()->assertJsonPath('data.ok', false);
        // Not even the owner — the switch is global and beats the role.
        $this->assertNoSecretsIn($response->getContent());

        $connect = collect($response->json('data.steps'))->firstWhere('step', 'connect');
        $this->assertArrayNotHasKey('driverMessage', $connect);
        // …and it still says what to fix.
        $this->assertSame('auth_failed', $connect['reason']);
        $this->assertSame('datasource.unreachable', $connect['code']);
        $this->assertStringContainsString('credentials', $connect['message']);
    }

    public function test_a_member_never_sees_driver_material_even_with_the_switch_on(): void
    {
        config(['mad-dash.security.expose_driver_errors' => true]);
        $this->actingAsOrgUser('editor');
        $this->failWith(self::LEAKY);

        $response = $this->postJson("/api/v1/datasources/{$this->connector()->ulid}/test");

        $response->assertOk()->assertJsonPath('data.ok', false);
        $this->assertNoSecretsIn($response->getContent());
        $this->assertSame(
            'auth_failed',
            collect($response->json('data.steps'))->firstWhere('step', 'connect')['reason'],
        );
    }

    public function test_an_owner_still_gets_the_raw_message_while_the_switch_is_on(): void
    {
        config(['mad-dash.security.expose_driver_errors' => true]);
        $this->actingAsOrgUser('owner');
        $this->failWith(self::LEAKY);

        $connect = collect(
            $this->postJson("/api/v1/datasources/{$this->connector()->ulid}/test")->json('data.steps')
        )->firstWhere('step', 'connect');

        // The classification is not replaced by the raw text — it is beside it,
        // so the panel reads identically for every role.
        $this->assertSame('auth_failed', $connect['reason']);
        $this->assertSame(self::LEAKY, $connect['driverMessage']);
    }

    /**
     * A failure the classifier does not recognize must still be safe. The
     * fallback is QueryErrorTranslator's own sentence — never the message.
     */
    public function test_an_unclassifiable_failure_falls_back_to_the_translated_sentence(): void
    {
        config(['mad-dash.security.expose_driver_errors' => false]);
        $this->actingAsOrgUser('owner');
        $this->failWith('Undefined property: stdClass::$secret_token_abc123');

        $connect = collect(
            $this->postJson("/api/v1/datasources/{$this->connector()->ulid}/test")->json('data.steps')
        )->firstWhere('step', 'connect');

        $this->assertArrayNotHasKey('reason', $connect);
        $this->assertArrayNotHasKey('driverMessage', $connect);
        $this->assertSame('The query failed to execute.', $connect['message']);
        $this->assertSame('query.failed', $connect['code']);
    }

    /**
     * The MCP and AI tools call the tester without a user. They must get the
     * safe shape whatever the config says — an LLM provider is not an admin.
     */
    public function test_a_caller_without_a_user_gets_no_driver_material(): void
    {
        config(['mad-dash.security.expose_driver_errors' => true]);
        $this->actingAsOrgUser('owner');
        $this->failWith(self::LEAKY);

        $result = app(ConnectionTester::class)->test($this->connector());

        $this->assertFalse($result['ok']);
        $this->assertNoSecretsIn(json_encode($result, JSON_THROW_ON_ERROR));
    }

    /**
     * The point of classifying rather than blanking: a useless error message
     * is its own support cost. The four failures a person actually hits while
     * setting a connector up must stay four different answers.
     */
    public function test_the_four_setup_failures_stay_distinguishable(): void
    {
        $translator = new QueryErrorTranslator;

        $cases = [
            'auth_failed' => "SQLSTATE[HY000] [1045] Access denied for user 'bi'@'10.0.0.9' (using password: YES)",
            'host_unresolved' => 'SQLSTATE[HY000] [2002] php_network_getaddresses: getaddrinfo for db.acme.example failed',
            'connection_refused' => 'SQLSTATE[HY000] [2002] Connection refused',
            'tls_failed' => 'SQLSTATE[HY000] [2002] SSL operation failed: certificate verify failed',
            'timed_out' => 'SQLSTATE[HY000] [2002] Connection timed out',
            'unknown_database' => 'SQLSTATE[HY000] [1049] Unknown database \'analytics\'',
            'permission_denied' => 'SQLSTATE[42000] SELECT command denied: permission denied for table orders',
        ];

        foreach ($cases as $expected => $message) {
            $this->assertSame($expected, $translator->connectReason(new RuntimeException($message)), $message);
        }

        // Postgres phrases the same failures differently — same verdicts.
        $this->assertSame(
            'auth_failed',
            $translator->connectReason(new RuntimeException('SQLSTATE[08006] FATAL: password authentication failed for user "bi"')),
        );
        $this->assertSame(
            'unknown_database',
            $translator->connectReason(new RuntimeException('SQLSTATE[08006] FATAL: database "analytics" does not exist')),
        );

        // And a query failure that is none of them classifies as nothing,
        // which is what makes the fallback above reachable.
        $this->assertNull($translator->connectReason(new RuntimeException('near "SELCT": syntax error')));
    }

    public function test_a_working_connector_is_unchanged(): void
    {
        $this->seedSales();
        $this->actingAsOrgUser('owner');

        $response = $this->postJson("/api/v1/datasources/{$this->connector()->ulid}/test");

        $response->assertOk()->assertJsonPath('data.ok', true);

        $steps = collect($response->json('data.steps'))->keyBy('step');
        $this->assertTrue($steps['connect']['ok']);
        $this->assertTrue($steps['query']['ok']);
        $this->assertArrayNotHasKey('reason', $steps['connect']);
    }
}
