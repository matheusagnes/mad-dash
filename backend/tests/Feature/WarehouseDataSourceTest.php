<?php

namespace Tests\Feature;

use App\Models\DataSource;
use App\Models\QueryRun;
use App\Services\DatabaseManager\QueryRunner;
use App\Services\DatabaseManager\Transport\BigQueryHttpTransport;
use App\Services\DatabaseManager\Transport\SnowflakeHttpTransport;
use App\Services\DatabaseManager\Transport\TransportFactory;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Http\Client\Request;
use Illuminate\Support\Facades\Http;
use Tests\Support\TestRsaKey;
use Tests\TestCase;

/**
 * BigQuery and Snowflake as first-class engines at the HTTP + transport level.
 * The only thing faked is the warehouse itself (Http::fake); the API, the
 * writer's whitelist, the transport factory and the audited QueryRunner funnel
 * are all the real ones.
 */
class WarehouseDataSourceTest extends TestCase
{
    use RefreshDatabase;

    private function bigQueryPayload(array $overrides = []): array
    {
        return array_merge([
            'name' => 'Warehouse BigQuery',
            'engine' => 'bigquery',
            'database' => 'analytics',
            'credentials' => TestRsaKey::serviceAccountJson(),
            'options' => ['project_id' => 'acme-analytics', 'location' => 'US'],
        ], $overrides);
    }

    private function snowflakePayload(array $overrides = []): array
    {
        return array_merge([
            'name' => 'Warehouse Snowflake',
            'engine' => 'snowflake',
            'host' => 'acme-analytics',
            'database' => 'analytics',
            'username' => 'mad_dash',
            'credentials' => TestRsaKey::privateKey(),
            'options' => ['schema' => 'public', 'warehouse' => 'bi_wh', 'role' => 'mad_dash_reader'],
        ], $overrides);
    }

    private function attributes(array $payload): array
    {
        $payload['read_only'] = true;

        return $payload;
    }

    // ── CRUD ──────────────────────────────────────────────────────────────

    public function test_api_accepts_bigquery_and_never_serializes_the_key_file(): void
    {
        $this->actingAsOrgUser('owner');

        $create = $this->postJson('/api/v1/datasources', $this->bigQueryPayload());

        $create->assertCreated()
            ->assertJsonPath('data.engine', 'bigquery')
            ->assertJsonPath('data.database', 'analytics')
            ->assertJsonPath('data.options.project_id', 'acme-analytics')
            ->assertJsonPath('data.options.location', 'US')
            // The frontend learns THAT a credential exists, never what it is.
            ->assertJsonPath('data.hasCredentials', true)
            ->assertJsonPath('data.hasPassword', false);

        $body = $create->getContent();
        $this->assertStringNotContainsString('PRIVATE KEY', $body);
        $this->assertStringNotContainsString('credentials', $body);

        $dataSource = DataSource::query()->firstOrFail();
        $this->assertSame('bigquery', $dataSource->pdoDriver());
        $this->assertTrue($dataSource->usesHttpTransport());
        // Ciphertext at rest — the `encrypted` cast, like every other secret.
        $this->assertStringNotContainsString('PRIVATE KEY', (string) $dataSource->getRawOriginal('credentials'));
        $this->assertStringContainsString('PRIVATE KEY', (string) $dataSource->credentials);
    }

    public function test_api_accepts_snowflake_and_never_serializes_the_private_key(): void
    {
        $this->actingAsOrgUser('owner');

        $create = $this->postJson('/api/v1/datasources', $this->snowflakePayload(['password' => 'key-passphrase']));

        $create->assertCreated()
            ->assertJsonPath('data.engine', 'snowflake')
            ->assertJsonPath('data.host', 'acme-analytics')
            ->assertJsonPath('data.options.warehouse', 'bi_wh')
            ->assertJsonPath('data.hasCredentials', true)
            // The passphrase of an encrypted key rides the ordinary password
            // field, so both booleans are true here.
            ->assertJsonPath('data.hasPassword', true);

        $this->assertStringNotContainsString('PRIVATE KEY', $create->getContent());
        $this->assertStringNotContainsString('key-passphrase', $create->getContent());
    }

    public function test_a_blank_credential_on_update_keeps_the_stored_one(): void
    {
        $this->actingAsOrgUser('owner');

        $ulid = $this->postJson('/api/v1/datasources', $this->bigQueryPayload())->json('data.ulid');
        $stored = DataSource::query()->firstOrFail()->credentials;

        // Same secret semantics as `password`: a key absent from the payload is
        // never touched.
        $this->patchJson("/api/v1/datasources/{$ulid}", ['name' => 'Renamed'])
            ->assertOk()
            ->assertJsonPath('data.hasCredentials', true);

        $this->assertSame($stored, DataSource::query()->firstOrFail()->credentials);
    }

    public function test_the_factory_routes_each_warehouse_to_its_own_transport(): void
    {
        $this->actingAsOrgUser('owner');

        $bigquery = DataSource::create($this->attributes($this->bigQueryPayload()));
        $this->assertInstanceOf(BigQueryHttpTransport::class, app(TransportFactory::class)->make($bigquery));

        $snowflake = DataSource::create($this->attributes($this->snowflakePayload()));
        $this->assertInstanceOf(SnowflakeHttpTransport::class, app(TransportFactory::class)->make($snowflake));
    }

    // ── the audited funnel ────────────────────────────────────────────────

    public function test_a_bigquery_query_runs_end_to_end_through_the_audited_funnel(): void
    {
        $this->actingAsOrgUser('owner');

        Http::fake([
            'https://oauth2.googleapis.com/token' => Http::response(['access_token' => 't', 'expires_in' => 3599]),
            'bigquery.googleapis.com/*' => Http::response([
                'schema' => ['fields' => [
                    ['name' => 'country', 'type' => 'STRING', 'mode' => 'NULLABLE'],
                    ['name' => 'n', 'type' => 'INTEGER', 'mode' => 'NULLABLE'],
                ]],
                'jobReference' => ['jobId' => 'j1', 'location' => 'US'],
                'rows' => [
                    ['f' => [['v' => 'BR'], ['v' => '12']]],
                    ['f' => [['v' => 'PT'], ['v' => '3']]],
                ],
                'jobComplete' => true,
            ]),
        ]);

        $dataSource = DataSource::create($this->attributes($this->bigQueryPayload()));

        $result = app(QueryRunner::class)->run(
            $dataSource,
            'select `country`, count(*) as `n` from `events` where `country` = ? group by `country`',
            ['BR'],
            ['source' => 'query'],
        );

        $this->assertSame([['BR', '12'], ['PT', '3']], $result['rows']);

        // The audit row the runner writes is engine-agnostic — it must exist
        // for an HTTP transport exactly as it does for a PDO one.
        $this->assertDatabaseHas('query_runs', [
            'data_source_id' => $dataSource->id,
            'source' => 'query',
            'status' => 'ok',
            'row_count' => 2,
            'bindings_count' => 1,
        ]);

        Http::assertSent(fn (Request $request) => ! str_contains($request->url(), 'bigquery.googleapis.com')
            || str_contains((string) $request->data()['query'], '@md_p0'));
    }

    public function test_a_failed_snowflake_query_is_audited_with_the_warehouse_message(): void
    {
        $this->actingAsOrgUser('owner');

        Http::fake(['*.snowflakecomputing.com/*' => Http::response([
            'code' => '002003',
            'message' => "SQL compilation error:\nObject 'ANALYTICS.PUBLIC.NOPE' does not exist or not authorized.",
        ], 422)]);

        $dataSource = DataSource::create($this->attributes($this->snowflakePayload()));

        try {
            app(QueryRunner::class)->run($dataSource, 'select 1 from "NOPE"', [], ['source' => 'query']);
            $this->fail('the runner must rethrow');
        } catch (\Throwable) {
            // expected
        }

        $run = QueryRun::query()->firstOrFail();
        $this->assertSame('error', $run->status);
        $this->assertStringContainsString('does not exist or not authorized', (string) $run->error);
        // …plus the sentence that says what to fix.
        $this->assertStringContainsString('check the database, schema and role', (string) $run->error);
    }

    // ── test connection ───────────────────────────────────────────────────

    public function test_test_connection_probes_the_derived_warehouse_host(): void
    {
        $this->actingAsOrgUser('owner');

        Http::fake(['*.snowflakecomputing.com/*' => Http::response([
            'resultSetMetaData' => ['rowType' => [['name' => 'VERSION', 'type' => 'text']], 'partitionInfo' => [[]]],
            'data' => [['9.4.2']],
            'statementHandle' => 'h1',
        ])]);

        $dataSource = DataSource::create($this->attributes($this->snowflakePayload()));

        $response = $this->postJson("/api/v1/datasources/{$dataSource->ulid}/test");

        $response->assertOk()->assertJsonPath('data.version', '9.4.2');

        // The DNS step resolves the endpoint the transport actually opens, not
        // the raw account identifier — a mistyped account is THE most common
        // Snowflake setup failure and this is where it surfaces.
        $steps = collect($response->json('data.steps'))->keyBy('step');
        $this->assertStringContainsString('acme-analytics.snowflakecomputing.com', (string) $steps['dns']['message']);
    }

    public function test_a_missing_bigquery_credential_fails_before_google_is_called(): void
    {
        // Straight through the runner rather than the connection tester: the
        // tester's first steps are a real DNS lookup and a real TCP probe, and
        // bigquery.googleapis.com is a host that actually answers — the test
        // suite must not open a socket to Google to prove this.
        $this->actingAsOrgUser('owner');
        Http::fake();

        $dataSource = DataSource::create($this->attributes($this->bigQueryPayload(['credentials' => null])));

        try {
            app(QueryRunner::class)->ping($dataSource);
            $this->fail('a connector with no credential must throw');
        } catch (\Throwable $e) {
            $this->assertStringContainsString('no service-account credentials', $e->getMessage());
        }

        Http::assertNothingSent();

        // …and the failure is audited like any other client-database touch.
        $this->assertDatabaseHas('query_runs', [
            'data_source_id' => $dataSource->id,
            'source' => 'test',
            'status' => 'error',
        ]);
    }
}
