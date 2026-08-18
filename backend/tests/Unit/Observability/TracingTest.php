<?php

namespace Tests\Unit\Observability;

use App\Services\Observability\MetricsRecorder;
use App\Services\Observability\OtlpExporter;
use App\Services\Observability\Tracer;
use App\Services\Observability\TraceSpan;
use Illuminate\Support\Facades\Http;
use Tests\TestCase;

/**
 * The minimal OTLP exporter. What is worth pinning is the wire encoding (the
 * JSON protobuf mapping has three easy-to-get-wrong rules) and the sampling
 * contract, because an unsampled request must allocate nothing at all.
 */
class TracingTest extends TestCase
{
    private function tracer(array $config = []): Tracer
    {
        config()->set('mad-dash.observability.tracing', array_merge([
            'enabled' => true,
            'endpoint' => 'http://collector:4318',
            'headers' => '',
            'sample_ratio' => 1.0,
            'timeout' => 5,
        ], $config));

        $tracer = app(Tracer::class);
        $tracer->reset();

        return $tracer;
    }

    public function test_tracing_is_off_until_an_endpoint_is_configured(): void
    {
        $tracer = $this->tracer(['enabled' => true, 'endpoint' => '']);
        $tracer->begin();

        $this->assertFalse($tracer->sampling());
        $this->assertNull($tracer->span('x'));
        $this->assertNull($tracer->traceId());
    }

    public function test_an_unsampled_request_creates_no_spans(): void
    {
        $tracer = $this->tracer(['sample_ratio' => 0.0]);
        $tracer->begin();

        $this->assertFalse($tracer->sampling());
        $this->assertNull($tracer->span('http.server', TraceSpan::KIND_SERVER));
    }

    public function test_an_inbound_traceparent_continues_the_upstream_trace(): void
    {
        // Even with local sampling at zero: a trace started upstream must not
        // be truncated here, or the end-to-end view has a hole in it.
        $tracer = $this->tracer(['sample_ratio' => 0.0]);
        $tracer->begin('00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01');

        $this->assertTrue($tracer->sampling());
        $this->assertSame('4bf92f3577b34da6a3ce929d0e0e4736', $tracer->traceId());

        $span = $tracer->span('http.server', TraceSpan::KIND_SERVER);
        $this->assertSame('00f067aa0ba902b7', $span?->parentSpanId);
    }

    public function test_an_upstream_decision_not_to_sample_is_respected(): void
    {
        $tracer = $this->tracer(['sample_ratio' => 1.0]);
        $tracer->begin('00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-00');

        $this->assertFalse($tracer->sampling());
    }

    public function test_a_malformed_traceparent_is_ignored_rather_than_trusted(): void
    {
        $tracer = $this->tracer();
        $tracer->begin('garbage');

        $this->assertTrue($tracer->sampling());
        $this->assertNotSame('garbage', $tracer->traceId());
        $this->assertMatchesRegularExpression('/^[0-9a-f]{32}$/', (string) $tracer->traceId());
    }

    public function test_an_all_zero_trace_id_is_rejected(): void
    {
        $tracer = $this->tracer();
        $tracer->begin('00-00000000000000000000000000000000-00f067aa0ba902b7-01');

        $this->assertNotSame(str_repeat('0', 32), $tracer->traceId());
    }

    public function test_child_spans_hang_off_the_root_server_span(): void
    {
        $tracer = $this->tracer();
        $tracer->begin();

        $root = $tracer->span('http.server', TraceSpan::KIND_SERVER);
        $child = $tracer->span('widget.render');

        $this->assertSame($root?->spanId, $child?->parentSpanId);
        $this->assertSame($root?->traceId, $child?->traceId);
    }

    public function test_a_completed_span_is_placed_by_its_known_duration(): void
    {
        // Work this package does not wrap (a render, a client-db execution)
        // reports a duration after the fact; OTLP models that natively with
        // explicit start/end timestamps.
        $tracer = $this->tracer();
        $tracer->begin();
        $tracer->span('http.server', TraceSpan::KIND_SERVER);

        Http::fake();
        $tracer->recordCompleted('db.query', 0.25, ['db.system' => 'pgsql'], TraceSpan::KIND_CLIENT);
        $tracer->flush();

        Http::assertSent(function ($request) {
            $span = $request->data()['resourceSpans'][0]['scopeSpans'][0]['spans'][0];
            $elapsed = ((int) $span['endTimeUnixNano']) - ((int) $span['startTimeUnixNano']);

            return $span['name'] === 'db.query'
                && $span['kind'] === TraceSpan::KIND_CLIENT
                && abs($elapsed - 250_000_000) < 5_000_000;
        });
    }

    public function test_the_otlp_payload_follows_the_json_encoding_rules(): void
    {
        $span = new TraceSpan(
            traceId: '4bf92f3577b34da6a3ce929d0e0e4736',
            spanId: '00f067aa0ba902b7',
            parentSpanId: null,
            name: 'http.server',
            kind: TraceSpan::KIND_SERVER,
            startUnixNano: 1_700_000_000_000_000_000,
            attributes: ['http.response.status_code' => 200, 'mad_dash.cache' => 'hit', 'ok' => true, 'ratio' => 0.5],
        );
        $span->endUnixNano = 1_700_000_000_500_000_000;
        $span->status = TraceSpan::STATUS_OK;

        $payload = (new OtlpExporter)->payload([$span]);
        $encoded = $payload['resourceSpans'][0]['scopeSpans'][0]['spans'][0];

        // ids are lowercase hex STRINGS in the JSON encoding, not base64…
        $this->assertSame('4bf92f3577b34da6a3ce929d0e0e4736', $encoded['traceId']);
        // …timestamps are uint64 serialized as strings…
        $this->assertIsString($encoded['startTimeUnixNano']);
        // …and attribute values are tagged unions, with intValue a string.
        $byKey = collect($encoded['attributes'])->keyBy('key');
        $this->assertSame(['intValue' => '200'], $byKey['http.response.status_code']['value']);
        $this->assertSame(['stringValue' => 'hit'], $byKey['mad_dash.cache']['value']);
        $this->assertSame(['boolValue' => true], $byKey['ok']['value']);
        $this->assertSame(['doubleValue' => 0.5], $byKey['ratio']['value']);
        $this->assertArrayNotHasKey('parentSpanId', $encoded);

        $resource = collect($payload['resourceSpans'][0]['resource']['attributes'])->keyBy('key');
        $this->assertSame(['stringValue' => 'mad-dash'], $resource['service.name']['value']);
    }

    public function test_the_signal_path_is_appended_only_when_missing(): void
    {
        Http::fake();

        $tracer = $this->tracer(['endpoint' => 'http://collector:4318']);
        $tracer->begin();
        $tracer->end($tracer->span('x'));
        $tracer->flush();

        Http::assertSent(fn ($request) => $request->url() === 'http://collector:4318/v1/traces');

        Http::fake();
        $tracer = $this->tracer(['endpoint' => 'https://otlp.vendor.io/v1/traces']);
        $tracer->begin();
        $tracer->end($tracer->span('x'));
        $tracer->flush();

        Http::assertSent(fn ($request) => $request->url() === 'https://otlp.vendor.io/v1/traces');
    }

    public function test_configured_headers_are_sent(): void
    {
        Http::fake();

        $tracer = $this->tracer(['headers' => 'x-api-key=abc123, x-dataset=prod']);
        $tracer->begin();
        $tracer->end($tracer->span('x'));
        $tracer->flush();

        Http::assertSent(fn ($request) => $request->hasHeader('x-api-key', 'abc123')
            && $request->hasHeader('x-dataset', 'prod'));
    }

    public function test_an_unreachable_collector_never_reaches_the_caller(): void
    {
        Http::fake(fn () => throw new \RuntimeException('connection refused'));

        $tracer = $this->tracer();
        $tracer->begin();
        $tracer->end($tracer->span('x'));

        // Flushing happens after the response; a broken collector must
        // degrade to a log line, never to an exception.
        $tracer->flush();

        $this->assertTrue(true);
    }

    public function test_flushing_twice_does_not_resend(): void
    {
        Http::fake();

        $tracer = $this->tracer();
        $tracer->begin();
        $tracer->end($tracer->span('x'));
        $tracer->flush();
        $tracer->flush();

        Http::assertSentCount(1);
    }

    /** Keeps the recorder import meaningful: both share the warn() sink. */
    public function test_the_warn_helper_never_throws(): void
    {
        MetricsRecorder::warn('unit test', new \RuntimeException('boom'));

        $this->assertTrue(true);
    }
}
