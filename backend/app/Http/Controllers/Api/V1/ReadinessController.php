<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Services\Observability\ProbeAuthorizer;
use App\Services\Observability\ReadinessProbe;
use App\Support\ErrorCodes;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

/**
 * GET /api/v1/ready — "should this instance receive traffic?"
 *
 * Sibling of `/health`, whose contract is deliberately unchanged: health is
 * LIVENESS (the process answers, restart it if it does not), readiness is
 * DEPENDENCIES (the app database, the cache store and the queue broker). Wire
 * a Kubernetes livenessProbe to the first and a readinessProbe to the second;
 * pointing both at the same URL is how a slow database restart becomes a
 * restart loop.
 *
 * 200 when every required dependency answers, 503 otherwise — the status code
 * is the whole contract for an orchestrator, and it is identical for every
 * caller.
 *
 * WHAT DIFFERS BY CALLER IS THE DETAIL. An unauthenticated request from the
 * public internet gets `{"status":"error"}` and nothing else: the per-check
 * breakdown names the cache driver, the database driver, the queue connection
 * and, on failure, a scrubbed driver message — a free map of the deployment
 * for anyone probing it. Loopback callers (the container's own healthcheck)
 * and holders of `MD_PROBE_TOKEN` get the full breakdown.
 */
class ReadinessController extends ApiController
{
    public function __construct(
        private readonly ReadinessProbe $probe,
        private readonly ProbeAuthorizer $authorizer,
    ) {}

    public function show(Request $request): JsonResponse
    {
        $result = $this->probe->run();
        $detailed = $this->authorizer->maySeeDetail($request);

        if ($result['ready']) {
            return $this->ok(
                $detailed
                    ? ['status' => 'ok', 'checks' => $result['checks']]
                    : ['status' => 'ok'],
            );
        }

        return response()->json([
            'error' => [
                'code' => ErrorCodes::SERVICE_NOT_READY,
                'message' => 'One or more dependencies are unavailable.',
                'details' => $detailed ? ['checks' => $result['checks']] : [],
            ],
        ], 503);
    }
}
