<?php

namespace Tests\Feature;

use App\Models\DataSource;
use App\Services\DatabaseManager\Transport\DirectPdoTransport;
use App\Services\DatabaseManager\Transport\SshTunnelTransport;
use App\Services\DatabaseManager\Transport\TransportFactory;
use Illuminate\Foundation\Testing\RefreshDatabase;
use ReflectionMethod;
use Tests\TestCase;

/**
 * SQL Server as a first-class engine at the HTTP + transport level. Nothing
 * connects: the DSN a saved data source produces is asserted directly, which
 * is the whole configuration mapping (host,port / database / TLS flags).
 */
class SqlSrvDataSourceTest extends TestCase
{
    use RefreshDatabase;

    private function payload(array $overrides = []): array
    {
        return array_merge([
            'name' => 'Reporting SQL Server',
            'engine' => 'sqlsrv',
            'host' => 'sql.customer.example',
            'database' => 'Reporting',
            'username' => 'reader',
            'password' => 'secret-pw',
        ], $overrides);
    }

    /** The private dsn() of whichever transport the factory picked. */
    private function dsnOf(DataSource $dataSource): string
    {
        $transport = app(TransportFactory::class)->make($dataSource);

        $this->assertInstanceOf(
            $dataSource->mode === 'ssh' ? SshTunnelTransport::class : DirectPdoTransport::class,
            $transport,
        );

        $method = new ReflectionMethod($transport, 'dsn');

        return $method->invoke($transport);
    }

    public function test_api_accepts_sqlsrv_as_an_engine(): void
    {
        $this->actingAsOrgUser('owner');

        $create = $this->postJson('/api/v1/datasources', $this->payload([
            'port' => 1433,
            'options' => ['encrypt' => true, 'trust_server_certificate' => false],
        ]));

        $create->assertStatus(201)
            ->assertJsonPath('data.engine', 'sqlsrv')
            ->assertJsonPath('data.port', 1433)
            ->assertJsonPath('data.options.encrypt', true)
            ->assertJsonPath('data.options.trust_server_certificate', false)
            ->assertJsonPath('data.hasPassword', true);

        $this->assertStringNotContainsString('secret-pw', $create->getContent());
        $this->assertSame('sqlsrv', DataSource::query()->firstOrFail()->pdoDriver());
    }

    public function test_unknown_engines_are_still_rejected(): void
    {
        $this->actingAsOrgUser('owner');

        $this->postJson('/api/v1/datasources', $this->payload(['engine' => 'oracle']))
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'validation.failed');
    }

    public function test_direct_dsn_maps_host_port_database_and_tls_options(): void
    {
        $this->actingAsOrgUser('owner');

        $dataSource = DataSource::create($this->camel($this->payload([
            'port' => 1435,
            'options' => ['encrypt' => true, 'trust_server_certificate' => true],
        ])));

        $this->assertSame(
            'sqlsrv:Server=sql.customer.example,1435;Database=Reporting;Encrypt=yes;TrustServerCertificate=yes',
            $this->dsnOf($dataSource),
        );
    }

    public function test_direct_dsn_falls_back_to_encrypted_untrusting_defaults(): void
    {
        $this->actingAsOrgUser('owner');

        $dataSource = DataSource::create($this->camel($this->payload(['port' => 1433])));

        $this->assertSame(
            'sqlsrv:Server=sql.customer.example,1433;Database=Reporting;Encrypt=yes;TrustServerCertificate=no',
            $this->dsnOf($dataSource),
        );
    }

    public function test_ssh_tunnel_is_engine_agnostic_and_forwards_the_sqlsrv_default_port(): void
    {
        $this->actingAsOrgUser('owner');

        $dataSource = DataSource::create($this->camel($this->payload([
            'mode' => 'ssh',
            'port' => null, // → the tunnel forwards to 1433 on the far side
            'ssh_host' => 'bastion.customer.example',
            'ssh_user' => 'tunnel',
            'options' => ['trust_server_certificate' => true],
        ])));

        $transport = app(TransportFactory::class)->make($dataSource);
        $this->assertInstanceOf(SshTunnelTransport::class, $transport);

        $args = SshTunnelTransport::buildSshArgs(
            54321,
            'sql.customer.example',
            1433,
            'bastion.customer.example',
            22,
            'tunnel',
            null,
            false,
        );
        $this->assertContains('54321:sql.customer.example:1433', $args);

        // The tunnel-side DSN always points at the local forward.
        $this->assertStringContainsString('Server=127.0.0.1', $this->dsnOf($dataSource));
        $this->assertStringContainsString('TrustServerCertificate=yes', $this->dsnOf($dataSource));
    }

    /** The model wants snake_case attributes; the payload above is API-shaped. */
    private function camel(array $payload): array
    {
        $payload['read_only'] = true;

        return $payload;
    }
}
