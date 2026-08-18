<?php

namespace Tests\Feature;

use App\Models\DataSource;
use App\Models\QueryRun;
use App\Services\DatabaseManager\QueryRunner;
use App\Services\DatabaseManager\Transport\ClickHouseHttpTransport;
use App\Services\DatabaseManager\Transport\DirectPdoTransport;
use App\Services\DatabaseManager\Transport\TransportFactory;
use App\Services\DataSources\DataSourceWriter;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Http\Client\Request;
use Illuminate\Support\Facades\Http;
use ReflectionMethod;
use Tests\TestCase;

/**
 * ClickHouse as a first-class engine at the HTTP + transport level. The only
 * thing faked is the ClickHouse server itself (Http::fake); the API, the
 * writer's whitelist, the transport factory and the audited QueryRunner funnel
 * are all the real ones.
 */
class ClickHouseDataSourceTest extends TestCase
{
    use RefreshDatabase;

    private function payload(array $overrides = []): array
    {
        return array_merge([
            'name' => 'Events ClickHouse',
            'engine' => 'clickhouse',
            'host' => 'ch.customer.example',
            'database' => 'analytics',
            'username' => 'reader',
            'password' => 'secret-pw',
        ], $overrides);
    }

    /** The private endpoint() of the transport the factory picked. */
    private function endpointOf(DataSource $dataSource): string
    {
        $transport = app(TransportFactory::class)->make($dataSource);
        $this->assertInstanceOf(ClickHouseHttpTransport::class, $transport);

        return (new ReflectionMethod($transport, 'endpoint'))->invoke($transport);
    }

    public function test_api_accepts_clickhouse_as_an_engine(): void
    {
        $this->actingAsOrgUser('owner');

        $create = $this->postJson('/api/v1/datasources', $this->payload([
            'port' => 8123,
            'options' => ['secure' => false],
        ]));

        $create->assertStatus(201)
            ->assertJsonPath('data.engine', 'clickhouse')
            ->assertJsonPath('data.port', 8123)
            ->assertJsonPath('data.options.secure', false)
            ->assertJsonPath('data.hasPassword', true);

        $this->assertStringNotContainsString('secret-pw', $create->getContent());

        $dataSource = DataSource::query()->firstOrFail();
        $this->assertSame('clickhouse', $dataSource->pdoDriver());
        $this->assertTrue($dataSource->usesHttpTransport());
    }

    public function test_unknown_engines_are_still_rejected(): void
    {
        $this->actingAsOrgUser('owner');

        $this->postJson('/api/v1/datasources', $this->payload(['engine' => 'druid']))
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'validation.failed');
    }

    public function test_the_engine_whitelist_is_the_single_source_of_truth(): void
    {
        // Writer, HTTP rules and the AI tool schema all read the same constant.
        $this->assertSame(
            ['mysql', 'pgsql', 'sqlite', 'sqlsrv', 'clickhouse', 'bigquery', 'snowflake'],
            DataSourceWriter::ENGINES,
        );
    }

    public function test_the_factory_routes_clickhouse_to_the_http_transport_in_both_modes(): void
    {
        $this->actingAsOrgUser('owner');

        $direct = DataSource::create($this->attributes($this->payload(['port' => 8123])));
        $this->assertInstanceOf(ClickHouseHttpTransport::class, app(TransportFactory::class)->make($direct));

        // Engine wins over mode: `ssh` still gets the HTTP transport, which
        // opens the tunnel itself.
        $tunnelled = DataSource::create($this->attributes($this->payload([
            'name' => 'Tunnelled',
            'mode' => 'ssh',
            'ssh_host' => 'bastion.customer.example',
            'ssh_user' => 'tunnel',
        ])));
        $this->assertInstanceOf(ClickHouseHttpTransport::class, app(TransportFactory::class)->make($tunnelled));

        // …and the PDO engines are untouched by the new branch.
        $mysql = DataSource::create($this->attributes([
            'name' => 'MySQL', 'engine' => 'mysql', 'host' => 'db', 'database' => 'shop', 'username' => 'u',
        ]));
        $this->assertInstanceOf(DirectPdoTransport::class, app(TransportFactory::class)->make($mysql));
    }

    public function test_the_endpoint_maps_host_port_and_the_secure_option(): void
    {
        $this->actingAsOrgUser('owner');

        $plain = DataSource::create($this->attributes($this->payload(['port' => 9000])));
        $this->assertSame('http://ch.customer.example:9000/', $this->endpointOf($plain));

        $secure = DataSource::create($this->attributes($this->payload([
            'name' => 'Secure', 'port' => null, 'options' => ['secure' => true],
        ])));
        $this->assertSame('https://ch.customer.example:8443/', $this->endpointOf($secure));

        $default = DataSource::create($this->attributes($this->payload(['name' => 'Default', 'port' => null])));
        $this->assertSame('http://ch.customer.example:8123/', $this->endpointOf($default));
    }

    public function test_a_query_runs_end_to_end_through_the_audited_funnel(): void
    {
        $this->actingAsOrgUser('owner');
        Http::fake(['*' => Http::response([
            'meta' => [['name' => 'country', 'type' => 'LowCardinality(String)'], ['name' => 'n', 'type' => 'UInt64']],
            'data' => [['BR', 12], ['PT', 3]],
            'rows' => 2,
        ])]);

        $dataSource = DataSource::create($this->attributes($this->payload(['port' => 8123])));

        $result = app(QueryRunner::class)->run(
            $dataSource,
            'select `country`, count(*) as `n` from `events` where `country` = ? group by `country`',
            ['BR'],
            ['source' => 'query'],
        );

        $this->assertSame([['BR', 12], ['PT', 3]], $result['rows']);
        $this->assertSame(2, $result['rowCount']);

        // The audit row the runner writes is engine-agnostic — it must exist
        // for an HTTP transport exactly as it does for a PDO one.
        $this->assertDatabaseHas('query_runs', [
            'data_source_id' => $dataSource->id,
            'source' => 'query',
            'status' => 'ok',
            'row_count' => 2,
            'bindings_count' => 1,
        ]);

        Http::assertSent(fn (Request $request) => str_contains($request->url(), 'param_md_p0=BR')
            && str_contains($request->body(), '{md_p0:String}'));
    }

    public function test_a_failed_query_is_audited_with_the_clickhouse_message(): void
    {
        $this->actingAsOrgUser('owner');
        Http::fake(['*' => Http::response(
            'Code: 60. DB::Exception: Table analytics.nope does not exist. (UNKNOWN_TABLE)',
            404,
        )]);

        $dataSource = DataSource::create($this->attributes($this->payload(['port' => 8123])));

        try {
            app(QueryRunner::class)->run($dataSource, 'select 1 from nope', [], ['source' => 'query']);
            $this->fail('the runner must rethrow');
        } catch (\Throwable) {
            // expected
        }

        $run = QueryRun::query()->firstOrFail();
        $this->assertSame('error', $run->status);
        $this->assertStringContainsString('UNKNOWN_TABLE', (string) $run->error);
    }

    public function test_test_connection_pings_version_and_then_select_one(): void
    {
        $this->actingAsOrgUser('owner');

        Http::fake([
            '*' => Http::sequence()
                ->push(['meta' => [['name' => 'version', 'type' => 'String']], 'data' => [['24.8.4.13']], 'rows' => 1])
                ->push(['meta' => [['name' => '1', 'type' => 'UInt8']], 'data' => [[1]], 'rows' => 1]),
        ]);

        $dataSource = DataSource::create($this->attributes($this->payload(['port' => 8123])));

        $result = $this->postJson("/api/v1/datasources/{$dataSource->ulid}/test");
        $result->assertOk()
            ->assertJsonPath('data.ok', true)
            ->assertJsonPath('data.version', '24.8.4.13');

        $this->assertSame('online', $dataSource->fresh()->status);
        $this->assertSame('24.8.4.13', $dataSource->fresh()->server_version);

        $bodies = [];
        Http::assertSent(function (Request $request) use (&$bodies) {
            $bodies[] = $request->body();

            return true;
        });
        $this->assertSame(['SELECT version() AS version', 'SELECT 1'], $bodies);
    }

    /** The model wants snake_case attributes; the payload above is API-shaped. */
    private function attributes(array $payload): array
    {
        $payload['read_only'] = true;

        return $payload;
    }
}
