<?php

namespace App\Http\Middleware;

use App\Services\Observability\MetricsCatalog;
use App\Services\Observability\MetricsRecorder;
use App\Services\Observability\RequestContext;
use App\Services\Observability\Tracer;
use App\Services\Observability\TraceSpan;
use Closure;
use Illuminate\Http\Request;
use Symfony\Component\HttpFoundation\Response;
use Throwable;

/**
 * The single entry point of the observability layer, registered as GLOBAL
 * middleware so it wraps every channel — studio, embed, public links, the MCP
 * gateway and the SPA itself — with no per-route wiring to forget.
 *
 * On the way in it mints (or adopts) the correlation id, decides the trace
 * sampling for this request and opens the root span. On the way out it stamps
 * `X-Request-Id` on the response so a user can quote one string in a support
 * ticket and an operator can find every line it produced.
 *
 * The measurement itself happens in `terminate()`, AFTER the response has
 * been sent, and it does no I/O: it hands numbers to
 * {@see MetricsRecorder}, which buffers them and drains from its own
 * terminating callback. That is the rule this whole layer is built on — the
 * render hot path must not pay for being watched.
 *
 * Every step is individually wrapped: instrumentation that can 500 a request
 * is worse than no instrumentation at all.
 */
class ObservabilityContext
{
    public function __construct(
        private readonly RequestContext $context,
        private readonly MetricsRecorder $metrics,
        private readonly Tracer $tracer,
    ) {}

    public function handle(Request $request, Closure $next): Response
    {
        try {
            $this->context->begin(
                $request->headers->get('X-Request-Id'),
                RequestContext::sourceForPath($request->path()),
            );

            $this->tracer->begin($request->headers->get('traceparent'));
            $this->tracer->span('http.server', TraceSpan::KIND_SERVER, [
                'http.request.method' => $request->method(),
                // The ROUTE PATTERN, never the resolved URL: a span name (and
                // a metric label) must not carry a ulid.
                'url.path' => $this->pattern($request),
                'mad_dash.source' => $this->context->source(),
            ]);
        } catch (Throwable) {
            // A broken tracer must never cost a request.
        }

        $response = $next($request);

        try {
            $response->headers->set('X-Request-Id', $this->context->requestId());

            $traceId = $this->tracer->traceId();

            if ($traceId !== null) {
                $response->headers->set('X-Trace-Id', $traceId);
            }
        } catch (Throwable) {
            // As above.
        }

        return $response;
    }

    public function terminate(Request $request, Response $response): void
    {
        try {
            $seconds = $this->context->elapsedSeconds();
            $status = $response->getStatusCode();

            $this->metrics->recordHttpRequest(
                MetricsCatalog::routeGroup($request->route()?->getName(), $request->path()),
                MetricsCatalog::methodLabel($request->method()),
                $status,
                $seconds,
            );

            $this->tracer->end(
                $this->tracer->rootSpan(),
                ['http.response.status_code' => $status],
                $status >= 500 ? TraceSpan::STATUS_ERROR : TraceSpan::STATUS_OK,
            );
        } catch (Throwable) {
            // The response has already shipped; there is nothing to save.
        }
    }

    /** Route pattern when there is one, else the raw path. */
    private function pattern(Request $request): string
    {
        $route = $request->route();

        return $route !== null ? '/'.ltrim((string) $route->uri(), '/') : '/'.ltrim($request->path(), '/');
    }
}
