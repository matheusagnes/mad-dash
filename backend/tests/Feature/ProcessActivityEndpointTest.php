<?php

namespace Tests\Feature;

use App\Services\Observability\MetricsCatalog;
use App\Services\Observability\MetricsSeries;
use App\Services\Observability\MetricsStore;
use Illuminate\Contracts\Cache\Repository;
use Illuminate\Support\Facades\Bus;
use Mockery;
use Tests\ClientDatabaseTestCase;

class ProcessActivityEndpointTest extends ClientDatabaseTestCase
{
    private const URL = '/api/v1/metrics/processes';

    protected function setUp(): void
    {
        parent::setUp();
        config()->set('mad-dash.observability.metrics.enabled', true);
        config()->set('mad-dash.observability.metrics.token', 'operator-test-key');
        config()->set('queue.default', 'database');
        config()->set('mad-dash.observability.metrics.queues', 'default,reports');
        app(MetricsStore::class)->reset();
    }

    public function test_disabled_and_unauthorized_responses_are_private_and_uncacheable(): void
    {
        config()->set('mad-dash.observability.metrics.enabled', false);
        $response = $this->getJson(self::URL)->assertNotFound();
        $this->assertStringContainsString('no-store', $response->headers->get('Cache-Control'));
        config()->set('mad-dash.observability.metrics.enabled', true);
        $response = $this->getJson(self::URL)->assertUnauthorized()->assertJsonMissingPath('data');
        $this->assertStringContainsString('no-store', $response->headers->get('Cache-Control'));
        $this->withToken('ordinary-studio-or-wrong-key')->getJson(self::URL)->assertUnauthorized();
    }

    public function test_only_known_process_series_are_returned_without_dispatching_work(): void
    {
        Bus::fake();
        $this->freezeTime();
        $now = now()->getTimestamp();
        app(MetricsStore::class)->set([
            MetricsSeries::key(MetricsCatalog::SCHEDULER_TICK) => $now - 300,
            MetricsSeries::key(MetricsCatalog::WORKER_LOOP, ['queue' => 'default']) => $now - 601,
            MetricsSeries::key(MetricsCatalog::WORKER_LOOP, ['queue' => 'private-customer']) => $now,
            'unrelated|organization=private-customer' => 123,
        ]);
        $response = $this->withToken('operator-test-key')->getJson(self::URL)->assertOk()
            ->assertJsonPath('data.scheduler.state', 'recent')
            ->assertJsonPath('data.scheduler.thresholdSeconds', 300)
            ->assertJsonCount(2, 'data.workers')
            ->assertJsonPath('data.workers.0.queue', 'default')
            ->assertJsonPath('data.workers.0.state', 'stale')
            ->assertJsonPath('data.workers.1.state', 'unknown')
            ->assertJsonPath('data.workers.1.lastSeenAt', null);
        $this->assertStringNotContainsString('private-customer', $response->getContent());
        $this->assertStringContainsString('no-store', $response->headers->get('Cache-Control'));
        Bus::assertNothingDispatched();
    }

    public function test_a_real_organization_owner_token_does_not_grant_installation_access(): void
    {
        $owner = $this->actingAsOrgUser('owner');
        $token = $owner->createToken('studio-test')->plainTextToken;
        $this->withToken($token)->getJson(self::URL)->assertUnauthorized()->assertJsonMissingPath('data');
        $this->assertDatabaseCount('personal_access_tokens', 1);
    }

    public function test_future_invalid_and_missing_timestamps_are_unknown_and_threshold_boundaries_are_exact(): void
    {
        $this->freezeTime();
        $now = now()->getTimestamp();
        foreach ([null, 0, -1, $now + 1, 'malformed'] as $invalid) {
            $store = Mockery::mock(MetricsStore::class)->makePartial();
            $store->shouldReceive('snapshot')->once()->andReturn([MetricsSeries::key(MetricsCatalog::SCHEDULER_TICK) => $invalid]);
            $this->app->instance(MetricsStore::class, $store);
            $this->withToken('operator-test-key')->getJson(self::URL)->assertOk()
                ->assertJsonPath('data.scheduler.state', 'unknown')
                ->assertJsonPath('data.scheduler.lastSeenAt', null);
        }
        $store = Mockery::mock(MetricsStore::class)->makePartial();
        $store->shouldReceive('snapshot')->once()->andReturn([
            MetricsSeries::key(MetricsCatalog::SCHEDULER_TICK) => $now - 301,
            MetricsSeries::key(MetricsCatalog::WORKER_LOOP, ['queue' => 'default']) => $now - 600,
        ]);
        $this->app->instance(MetricsStore::class, $store);
        $this->withToken('operator-test-key')->getJson(self::URL)->assertOk()
            ->assertJsonPath('data.scheduler.state', 'stale')
            ->assertJsonPath('data.workers.0.state', 'recent');
    }

    public function test_sync_driver_has_no_worker_claim_even_with_old_worker_samples(): void
    {
        config()->set('queue.default', 'sync');
        app(MetricsStore::class)->set([MetricsSeries::key(MetricsCatalog::WORKER_LOOP, ['queue' => 'default']) => time()]);
        $this->withToken('operator-test-key')->getJson(self::URL)->assertOk()
            ->assertJsonPath('data.workersRequired', false)
            ->assertJsonPath('data.workers', []);
    }

    public function test_tokenless_mode_obeys_trusted_addresses_and_supports_the_probe_header(): void
    {
        $this->withHeader('X-Md-Probe-Token', 'operator-test-key')->getJson(self::URL)->assertOk();
        config()->set('mad-dash.observability.metrics.token', null);
        config()->set('mad-dash.observability.trusted_ips', ['192.0.2.1']);
        $this->getJson(self::URL)->assertUnauthorized();
        config()->set('mad-dash.observability.trusted_ips', ['127.0.0.1']);
        $this->getJson(self::URL)->assertOk();
    }

    public function test_metrics_store_failure_is_unknown_not_recent(): void
    {
        $repository = Mockery::mock(Repository::class);
        $repository->shouldReceive('get')->andThrow(new \RuntimeException('cache offline'));
        $store = new MetricsStore;
        $property = new \ReflectionProperty(MetricsStore::class, 'repository');
        $property->setValue($store, $repository);
        $this->app->instance(MetricsStore::class, $store);
        $this->withToken('operator-test-key')->getJson(self::URL)->assertOk()
            ->assertJsonPath('data.scheduler.state', 'unknown')
            ->assertJsonPath('data.workers.0.state', 'unknown');
    }
}
