<?php

namespace Tests\Feature;

use App\Models\Widget;
use App\Services\Observability\MetricsRecorder;
use App\Services\Observability\MetricsStore;
use Illuminate\Support\Facades\DB;
use Tests\ClientDatabaseTestCase;

/**
 * The metrics endpoint's three contracts: it does not exist until you turn it
 * on, it does not answer without authorization, and it does not cost the
 * render path anything.
 */
class MetricsEndpointTest extends ClientDatabaseTestCase
{
    protected function setUp(): void
    {
        parent::setUp();

        app(MetricsStore::class)->reset();
        app(MetricsRecorder::class)->forgetEnabled();
    }

    private function enableMetrics(?string $token = null): void
    {
        config()->set('mad-dash.observability.metrics.enabled', true);
        config()->set('mad-dash.observability.metrics.token', $token);
        app(MetricsRecorder::class)->forgetEnabled();
    }

    public function test_metrics_are_disabled_by_default_and_the_route_answers_404(): void
    {
        // 404, not 403: an install that never enabled metrics should be
        // indistinguishable from one that has no such endpoint.
        $this->getJson('/api/v1/metrics')
            ->assertStatus(404)
            ->assertJsonPath('error.code', 'resource.not_found');
    }

    public function test_nothing_is_recorded_while_metrics_are_disabled(): void
    {
        $this->getJson('/api/v1/health')->assertOk();

        $this->assertSame([], app(MetricsStore::class)->snapshot());
    }

    public function test_an_enabled_endpoint_serves_the_prometheus_exposition_format(): void
    {
        $this->enableMetrics();

        $this->getJson('/api/v1/health')->assertOk();

        $response = $this->get('/api/v1/metrics');

        $response->assertOk();
        $this->assertStringStartsWith('text/plain; version=0.0.4', (string) $response->headers->get('Content-Type'));

        $body = $response->getContent();

        $this->assertStringContainsString('# TYPE mad_dash_http_requests_total counter', $body);
        $this->assertStringContainsString('# TYPE mad_dash_http_request_duration_seconds histogram', $body);
        $this->assertStringContainsString('mad_dash_http_requests_total{group="health",method="GET",status="2xx"} 1', $body);
        $this->assertStringContainsString('mad_dash_http_request_duration_seconds_bucket{group="health",le="+Inf"} 1', $body);
        $this->assertStringContainsString('mad_dash_http_request_duration_seconds_count{group="health"} 1', $body);
        $this->assertStringContainsString('mad_dash_build_info{', $body);
        $this->assertStringContainsString('mad_dash_queue_pending_jobs{queue="default"}', $body);
    }

    public function test_a_configured_token_is_the_only_way_in(): void
    {
        $this->enableMetrics('scrape-me-please');
        // Loopback would otherwise be trusted; a configured token overrides
        // that, because "we are on a private network" is exactly the
        // assumption that stops being true first.
        config()->set('mad-dash.observability.trusted_ips', ['127.0.0.1']);

        $this->get('/api/v1/metrics')
            ->assertStatus(401)
            ->assertJsonPath('error.code', 'auth.unauthenticated');

        $this->withHeader('Authorization', 'Bearer wrong-token')
            ->get('/api/v1/metrics')
            ->assertStatus(401);

        $this->withHeader('Authorization', 'Bearer scrape-me-please')
            ->get('/api/v1/metrics')
            ->assertOk();
    }

    public function test_without_a_token_only_trusted_addresses_may_scrape(): void
    {
        $this->enableMetrics();

        config()->set('mad-dash.observability.trusted_ips', ['127.0.0.1', '::1']);
        $this->get('/api/v1/metrics')->assertOk();

        config()->set('mad-dash.observability.trusted_ips', ['10.4.0.0/16']);
        $this->get('/api/v1/metrics')->assertStatus(401);
    }

    public function test_the_payload_carries_no_tenant_identifiers(): void
    {
        $this->enableMetrics();
        $user = $this->actingAsOrgUser('owner');

        $this->getJson('/api/v1/dashboards')->assertOk();

        $body = (string) $this->get('/api/v1/metrics')->getContent();

        // Cardinality and tenant privacy want the same thing here: no
        // organization, user or resource id may ever become a label.
        $this->assertStringNotContainsString((string) $this->organization?->ulid, $body);
        $this->assertStringNotContainsString((string) $user->email, $body);
    }

    public function test_renders_are_counted_with_their_cache_outcome(): void
    {
        $this->enableMetrics();
        $this->actingAsOrgUser('owner');

        $widget = $this->seedRenderableWidget();

        $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertOk();
        $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertOk();

        $body = (string) $this->get('/api/v1/metrics')->getContent();

        $this->assertStringContainsString('# TYPE mad_dash_widget_renders_total counter', $body);
        $this->assertMatchesRegularExpression(
            '/mad_dash_widget_renders_total\{cache="miss",channel="render"\} 1/',
            $body,
        );
        // Second identical render is served from the result cache — which is
        // the whole point of exposing the hit ratio.
        $this->assertMatchesRegularExpression(
            '/mad_dash_widget_renders_total\{cache="hit",channel="render"\} 1/',
            $body,
        );
    }

    public function test_client_database_executions_are_counted_by_engine(): void
    {
        $this->enableMetrics();
        $this->actingAsOrgUser('owner');

        $widget = $this->seedRenderableWidget();

        $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertOk();

        $body = (string) $this->get('/api/v1/metrics')->getContent();

        $this->assertStringContainsString('mad_dash_query_executions_total{engine="sqlite",status="ok"} 1', $body);
        $this->assertStringContainsString('# TYPE mad_dash_query_duration_seconds histogram', $body);
    }

    /**
     * The load-bearing guarantee of the whole layer: instrumentation buffers
     * in memory and drains after the response, so a render request issues
     * exactly the same queries whether metrics are on or off.
     */
    public function test_recording_metrics_adds_no_queries_to_a_render_request(): void
    {
        $this->actingAsOrgUser('owner');
        $widget = $this->seedRenderableWidget();

        $baseline = $this->countQueries(function () use ($widget): void {
            $this->getJson("/api/v1/widgets/{$widget->ulid}/render?refresh=1")->assertOk();
        });

        $this->enableMetrics();

        $instrumented = $this->countQueries(function () use ($widget): void {
            $this->getJson("/api/v1/widgets/{$widget->ulid}/render?refresh=1")->assertOk();
        });

        $this->assertSame(
            $baseline,
            $instrumented,
            'enabling metrics changed the query count of a render request',
        );

        // …and the counters really were written, so this is not a green test
        // over a no-op.
        $this->assertNotSame([], app(MetricsStore::class)->snapshot());
    }

    private function countQueries(callable $body): int
    {
        $count = 0;

        DB::flushQueryLog();
        DB::listen(function () use (&$count): void {
            $count++;
        });

        $body();

        return $count;
    }

    /** A real sql widget over the fixture SQLite file, ready to render. */
    private function seedRenderableWidget(): Widget
    {
        $this->seedSales();

        return Widget::create([
            'data_source_id' => $this->dataSource()->id,
            'kind' => 'sql',
            'name' => 'Customers by country',
            'spec' => [
                'sql' => 'SELECT country AS country, COUNT(*) AS n FROM customers GROUP BY country',
                'map' => ['labelCol' => 'country', 'valueCol' => 'n'],
                'display' => ['type' => 'bar', 'style' => ['title' => 'Customers']],
            ],
        ]);
    }
}
