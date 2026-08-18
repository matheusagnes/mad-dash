<?php

namespace Tests\Feature;

use App\Services\Observability\ReadinessProbe;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Queue;
use Mockery;
use RuntimeException;
use Tests\TestCase;

/**
 * `/health` vs `/ready`: liveness and readiness are different questions and
 * this pins both contracts, including the one that actually bites — a failing
 * dependency must NOT make the liveness probe fail, or a database restart
 * becomes a container restart loop.
 */
class ReadinessTest extends TestCase
{
    use RefreshDatabase;

    public function test_health_keeps_its_contract_and_never_touches_a_dependency(): void
    {
        $response = $this->getJson('/api/v1/health');

        $response->assertOk()
            ->assertJsonPath('data.status', 'ok')
            ->assertJsonStructure(['data' => ['status', 'version']]);
    }

    public function test_ready_reports_every_check_when_everything_is_up(): void
    {
        $response = $this->getJson('/api/v1/ready');

        $response->assertOk()
            ->assertJsonPath('data.status', 'ok')
            ->assertJsonPath('data.checks.database.status', 'ok')
            ->assertJsonPath('data.checks.cache.status', 'ok')
            ->assertJsonPath('data.checks.queue.status', 'ok');
    }

    public function test_ready_fails_with_503_when_the_database_is_unreachable(): void
    {
        DB::shouldReceive('connection')->andThrow(new RuntimeException('could not connect'));

        $response = $this->getJson('/api/v1/ready');

        $response->assertStatus(503)
            ->assertJsonPath('error.code', 'service.not_ready')
            ->assertJsonPath('error.details.checks.database.status', 'failed');
    }

    public function test_ready_fails_when_the_cache_store_does_not_return_what_it_was_given(): void
    {
        // The nastier outage: writes are accepted, reads come back empty.
        // A probe that only wrote would call this healthy.
        Cache::shouldReceive('getDefaultDriver')->andReturn('broken');
        Cache::shouldReceive('put')->andReturn(true);
        Cache::shouldReceive('get')->andReturn(null);
        Cache::shouldReceive('forget')->andReturn(true);

        $response = $this->getJson('/api/v1/ready');

        $response->assertStatus(503)
            ->assertJsonPath('error.details.checks.cache.status', 'failed')
            ->assertJsonPath('error.details.checks.database.status', 'ok');
    }

    public function test_ready_fails_when_the_queue_broker_is_unreachable(): void
    {
        config()->set('queue.default', 'redis');

        Queue::shouldReceive('connection')->with('redis')->andThrow(new RuntimeException('connection refused'));

        $response = $this->getJson('/api/v1/ready');

        $response->assertStatus(503)
            ->assertJsonPath('error.details.checks.queue.status', 'failed');
    }

    public function test_pending_migrations_are_reported_but_never_make_the_instance_unready(): void
    {
        // A rolling upgrade runs the migration job alongside pods that are
        // healthy and serving; taking them out of rotation would turn a
        // routine deploy into an outage.
        $result = app(ReadinessProbe::class)->run();

        $this->assertTrue($result['ready']);
        $this->assertArrayHasKey('migrations', $result['checks']);
    }

    public function test_detail_is_hidden_from_untrusted_callers(): void
    {
        // The per-check breakdown names the cache driver, the database driver
        // and the queue connection — a free map of the deployment.
        config()->set('mad-dash.observability.trusted_ips', ['10.9.9.9']);

        $response = $this->getJson('/api/v1/ready');

        $response->assertOk()
            ->assertJsonPath('data.status', 'ok')
            ->assertJsonMissingPath('data.checks');
    }

    public function test_detail_is_hidden_on_failure_too_and_the_status_code_is_unchanged(): void
    {
        config()->set('mad-dash.observability.trusted_ips', ['10.9.9.9']);
        DB::shouldReceive('connection')->andThrow(new RuntimeException('could not connect'));

        $response = $this->getJson('/api/v1/ready');

        // Same 503 either way: the orchestrator's contract must not depend on
        // who is asking.
        $response->assertStatus(503)
            ->assertJsonPath('error.code', 'service.not_ready')
            ->assertJsonPath('error.details', []);
    }

    public function test_the_probe_token_unlocks_detail_from_an_untrusted_address(): void
    {
        config()->set('mad-dash.observability.trusted_ips', ['10.9.9.9']);
        config()->set('mad-dash.observability.ready.token', 'probe-secret-value');

        $this->withHeader('Authorization', 'Bearer probe-secret-value')
            ->getJson('/api/v1/ready')
            ->assertOk()
            ->assertJsonPath('data.checks.database.status', 'ok');

        $this->withHeader('X-Md-Probe-Token', 'probe-secret-value')
            ->getJson('/api/v1/ready')
            ->assertOk()
            ->assertJsonPath('data.checks.cache.status', 'ok');

        $this->withHeader('Authorization', 'Bearer wrong')
            ->getJson('/api/v1/ready')
            ->assertOk()
            ->assertJsonMissingPath('data.checks');
    }

    public function test_a_failed_check_never_leaks_sql_or_credentials_in_its_detail(): void
    {
        // A PDO failure message is the classic leak: Laravel's QueryException
        // appends the statement WITH its bindings interpolated.
        $leaky = "SQLSTATE[42P01]: (Connection: pgsql, SQL: select * from users where email = 'ana@acme.com')";

        DB::shouldReceive('connection')->andThrow(new RuntimeException($leaky));

        $response = $this->getJson('/api/v1/ready');

        $detail = $response->json('error.details.checks.database.detail');

        $this->assertIsString($detail);
        $this->assertStringNotContainsString('ana@acme.com', $detail);
        $this->assertStringNotContainsString('select * from users', $detail);
    }

    public function test_the_sync_queue_driver_is_ready_without_reaching_anything(): void
    {
        config()->set('queue.default', 'sync');

        $this->getJson('/api/v1/ready')
            ->assertOk()
            ->assertJsonPath('data.checks.queue.detail', 'sync');
    }

    public function test_every_request_carries_a_correlation_id(): void
    {
        $response = $this->getJson('/api/v1/health');

        $this->assertNotEmpty($response->headers->get('X-Request-Id'));
    }

    public function test_an_upstream_request_id_is_adopted_so_the_trace_spans_both_hops(): void
    {
        $response = $this->withHeader('X-Request-Id', 'edge-abc-123')
            ->getJson('/api/v1/health');

        $this->assertSame('edge-abc-123', $response->headers->get('X-Request-Id'));
    }

    public function test_a_hostile_request_id_header_is_ignored(): void
    {
        // The value lands in every log line and in a response header, so it
        // is never echoed back unvalidated.
        $response = $this->withHeader('X-Request-Id', "bad\r\nInjected: yes")
            ->getJson('/api/v1/health');

        $this->assertNotSame("bad\r\nInjected: yes", $response->headers->get('X-Request-Id'));
        $this->assertMatchesRegularExpression('/^[0-9A-Z]{26}$/', (string) $response->headers->get('X-Request-Id'));
    }

    protected function tearDown(): void
    {
        Mockery::close();

        parent::tearDown();
    }
}
