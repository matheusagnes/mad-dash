<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Services\Observability\MetricsExporter;
use App\Services\Observability\ProbeAuthorizer;
use App\Services\Observability\ProcessActivity;
use App\Support\ErrorCodes;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Symfony\Component\HttpFoundation\Response;

/**
 * GET /api/v1/metrics — Prometheus exposition, OFF BY DEFAULT.
 *
 * Three deliberate decisions:
 *
 * 1. DISABLED ANSWERS 404, NOT 403. An install that never turns metrics on
 *    should be indistinguishable from one that has no such endpoint, so a
 *    scanner learns nothing about what this deployment is running.
 * 2. ENABLED BUT UNAUTHORIZED ANSWERS 401. See {@see ProbeAuthorizer}: a
 *    token when one is configured, loopback/trusted CIDR otherwise.
 * 3. THE BODY IS TEXT, NOT THE JSON ENVELOPE. This is the one endpoint that
 *    does not answer `{data}` — the consumer is Prometheus, and the
 *    exposition format is the contract. Everything a human calls still goes
 *    through {@see ApiController}.
 *
 * The payload carries only aggregate counters: route families, engines,
 * cache hit/miss, queue depth. No organization, dashboard or user ever
 * appears as a label — cardinality and tenant privacy happen to want exactly
 * the same thing here.
 */
class MetricsController extends ApiController
{
    public function __construct(
        private readonly MetricsExporter $exporter,
        private readonly ProbeAuthorizer $authorizer,
    ) {}

    public function processes(Request $request, ProcessActivity $activity): JsonResponse
    {
        if (! config('mad-dash.observability.metrics.enabled', false)) {
            return response()->json(['error' => ['code' => ErrorCodes::RESOURCE_NOT_FOUND, 'message' => 'Not found.']], 404, ['Cache-Control' => 'no-store']);
        }

        if (! $this->authorizer->mayScrape($request)) {
            return response()->json(['error' => ['code' => ErrorCodes::AUTH_UNAUTHENTICATED, 'message' => 'Unauthenticated.']], 401, ['Cache-Control' => 'no-store']);
        }

        return response()->json(['data' => $activity->snapshot()], 200, ['Cache-Control' => 'no-store']);
    }

    public function show(Request $request): Response|JsonResponse
    {
        if (! config('mad-dash.observability.metrics.enabled', false)) {
            return response()->json([
                'error' => ['code' => ErrorCodes::RESOURCE_NOT_FOUND, 'message' => 'Not found.'],
            ], 404);
        }

        if (! $this->authorizer->mayScrape($request)) {
            return response()->json([
                'error' => ['code' => ErrorCodes::AUTH_UNAUTHENTICATED, 'message' => 'Unauthenticated.'],
            ], 401);
        }

        return response($this->exporter->render(), 200, [
            'Content-Type' => 'text/plain; version=0.0.4; charset=utf-8',
            'Cache-Control' => 'no-store',
        ]);
    }
}
