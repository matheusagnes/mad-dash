<?php

namespace App\Services\Observability;

use Illuminate\Contracts\Foundation\Application;
use Throwable;

/**
 * Distributed tracing, on the same terms as everything else in this folder:
 * **buffered in memory during the request, shipped after the response.**
 *
 * WHY NOT THE OPENTELEMETRY SDK. `open-telemetry/opentelemetry` pulls in the
 * API, SDK, exporter, `php-http/discovery`, a PSR-18 client, a PSR-17 factory
 * and Protobuf — a dozen packages and a C extension recommendation — to send
 * a JSON document over HTTP. For a self-hosted product where tracing is off
 * by default that is a poor trade, so this is a MINIMAL OTLP/HTTP exporter:
 * it speaks the documented `application/json` encoding of the trace service,
 * which every collector (the OTel Collector, Grafana Alloy, Jaeger, Tempo,
 * Honeycomb, Datadog's OTLP intake) accepts. What it does NOT implement:
 * metrics/logs signals, batch span processors, retry queues, baggage, or
 * context propagation to outbound HTTP calls. Say so out loud rather than
 * implying an SDK is present — see docs/self-hosting.md.
 *
 * CONTEXT PROPAGATION IN: a W3C `traceparent` header is honoured, including
 * its sampled flag, so a trace started at the proxy or in a calling service
 * continues here instead of forking a new one.
 *
 * SAMPLING is head-based and decided once per request. An unsampled request
 * allocates nothing at all: {@see span()} returns null and every call site is
 * a null check.
 */
class Tracer
{
    /** @var list<TraceSpan> */
    private array $spans = [];

    private ?string $traceId = null;

    private ?string $rootSpanId = null;

    private ?string $inboundParentId = null;

    private ?TraceSpan $rootSpan = null;

    private bool $sampled = false;

    private bool $started = false;

    private bool $hooked = false;

    private ?bool $enabled = null;

    public function __construct(
        private readonly Application $app,
        private readonly OtlpExporter $exporter,
    ) {}

    public function enabled(): bool
    {
        if ($this->enabled === null) {
            $this->enabled = (bool) config('mad-dash.observability.tracing.enabled', false)
                && (string) config('mad-dash.observability.tracing.endpoint', '') !== '';
        }

        return $this->enabled;
    }

    /**
     * Drop all per-request state. Called at the head of every request (the
     * tracer is a singleton so that its buffer survives into `terminating()`
     * — see RequestContext for why that is unavoidable) and by tests after a
     * config change.
     */
    public function reset(): void
    {
        $this->enabled = null;
        $this->started = false;
        $this->sampled = false;
        $this->spans = [];
        $this->traceId = null;
        $this->rootSpanId = null;
        $this->inboundParentId = null;
        $this->rootSpan = null;
    }

    /** Reset + start in one call: what an entry point actually wants. */
    public function begin(?string $traceparent = null): void
    {
        $this->reset();
        $this->startTrace($traceparent);
    }

    /** The request-level span, so a middleware can close it on the way out. */
    public function rootSpan(): ?TraceSpan
    {
        return $this->rootSpan;
    }

    /**
     * Begin (or continue) a trace. `$traceparent` is the inbound W3C header;
     * when it carries the sampled flag this request is sampled regardless of
     * the local ratio, which is what makes an end-to-end trace complete.
     */
    public function startTrace(?string $traceparent = null): void
    {
        if (! $this->enabled() || $this->started) {
            return;
        }

        $this->started = true;
        $parsed = self::parseTraceparent($traceparent);

        if ($parsed !== null) {
            [$this->traceId, $this->inboundParentId, $this->sampled] = $parsed;

            return;
        }

        $this->sampled = $this->sample();
        $this->traceId = $this->sampled ? bin2hex(random_bytes(16)) : null;
    }

    public function sampling(): bool
    {
        return $this->enabled() && $this->sampled && $this->traceId !== null;
    }

    public function traceId(): ?string
    {
        return $this->sampling() ? $this->traceId : null;
    }

    /**
     * Open a span. Returns null when tracing is off or this request was not
     * sampled — callers treat that as "do nothing".
     *
     * @param  array<string, scalar>  $attributes
     */
    public function span(string $name, int $kind = TraceSpan::KIND_INTERNAL, array $attributes = [], ?int $startUnixNano = null): ?TraceSpan
    {
        if (! $this->sampling()) {
            return null;
        }

        $span = new TraceSpan(
            traceId: (string) $this->traceId,
            spanId: bin2hex(random_bytes(8)),
            parentSpanId: $this->rootSpanId ?? $this->inboundParentId,
            name: $name,
            kind: $kind,
            startUnixNano: $startUnixNano ?? self::now(),
            attributes: $attributes,
        );

        if ($this->rootSpanId === null && $kind === TraceSpan::KIND_SERVER) {
            $this->rootSpanId = $span->spanId;
            $this->rootSpan = $span;
        }

        return $span;
    }

    /**
     * Close a span and queue it for export.
     *
     * @param  array<string, scalar|null>  $attributes
     */
    public function end(?TraceSpan $span, array $attributes = [], int $status = TraceSpan::STATUS_UNSET, ?int $endUnixNano = null): void
    {
        if ($span === null) {
            return;
        }

        $span->annotate($attributes);
        $span->endUnixNano = $endUnixNano ?? self::now();
        $span->status = $status;

        $this->spans[] = $span;
        $this->hook();
    }

    /**
     * Record work that has ALREADY finished and whose duration is known —
     * a widget render, a client-database execution. The start time is derived
     * from the duration, which is the only way to place a span for code this
     * package does not wrap (and is exactly how OTLP models it: explicit
     * start and end timestamps, no ambient clock).
     *
     * @param  array<string, scalar|null>  $attributes
     */
    public function recordCompleted(string $name, float $durationSeconds, array $attributes = [], int $kind = TraceSpan::KIND_INTERNAL, int $status = TraceSpan::STATUS_UNSET): void
    {
        if (! $this->sampling()) {
            return;
        }

        $end = self::now();
        $start = $end - (int) round(max(0.0, $durationSeconds) * 1_000_000_000);

        $span = $this->span($name, $kind, [], $start);
        $this->end($span, $attributes, $status, $end);
    }

    /** Ship every buffered span. Called after the response. */
    public function flush(): void
    {
        if ($this->spans === []) {
            return;
        }

        $spans = $this->spans;
        $this->spans = [];

        try {
            $this->exporter->export($spans);
        } catch (Throwable $exception) {
            MetricsRecorder::warn('tracing: export failed', $exception);
        }
    }

    private function hook(): void
    {
        if ($this->hooked) {
            return;
        }

        $this->hooked = true;
        $this->app->terminating(fn () => $this->flush());
    }

    private function sample(): bool
    {
        $ratio = (float) config('mad-dash.observability.tracing.sample_ratio', 0.05);

        if ($ratio >= 1.0) {
            return true;
        }

        if ($ratio <= 0.0) {
            return false;
        }

        return mt_rand(1, 1_000_000) <= (int) round($ratio * 1_000_000);
    }

    /**
     * `00-{32 hex trace id}-{16 hex span id}-{2 hex flags}`.
     *
     * @return array{0: string, 1: string, 2: bool}|null [traceId, parentSpanId, sampled]
     */
    private static function parseTraceparent(?string $header): ?array
    {
        if ($header === null || $header === '') {
            return null;
        }

        if (preg_match('/^00-([0-9a-f]{32})-([0-9a-f]{16})-([0-9a-f]{2})$/i', trim($header), $m) !== 1) {
            return null;
        }

        // All-zero ids are the specified "invalid" value.
        if ($m[1] === str_repeat('0', 32) || $m[2] === str_repeat('0', 16)) {
            return null;
        }

        return [strtolower($m[1]), strtolower($m[2]), (hexdec($m[3]) & 0x01) === 1];
    }

    private static function now(): int
    {
        return (int) round(microtime(true) * 1_000_000_000);
    }
}
