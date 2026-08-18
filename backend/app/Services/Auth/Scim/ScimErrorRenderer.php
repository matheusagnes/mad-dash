<?php

namespace App\Services\Auth\Scim;

use App\Services\Observability\ExceptionSummary;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\Log;
use Symfony\Component\HttpKernel\Exception\HttpExceptionInterface;
use Symfony\Component\HttpKernel\Exception\MethodNotAllowedHttpException;
use Symfony\Component\HttpKernel\Exception\NotFoundHttpException;
use Symfony\Component\HttpKernel\Exception\TooManyRequestsHttpException;
use Throwable;

/**
 * Turns anything thrown on the `/scim/v2` channel into SCIM's own error
 * envelope (RFC 7644 §3.12).
 *
 * WHY A RENDERER AND NOT A TRY/CATCH IN MIDDLEWARE — `Illuminate\Routing\
 * Pipeline` catches at the point of throw and hands the exception straight to
 * the framework's handler, so an outer middleware's `catch` never sees an
 * exception raised by an inner one (token auth, the throttle) or by the
 * controller. The only place that reliably observes all of them is a render
 * callback, which is what `bootstrap/app.php` registers this as — FIRST, so it
 * wins over the `{error:{code,…}}` renderers the rest of the API uses.
 *
 * The distinction matters to the operator on the other side: an identity
 * provider that receives a mad-dash error envelope reports "sync failed" with
 * no usable detail, while a SCIM envelope surfaces `scimType` and `detail` in
 * the IdP's own admin console.
 */
class ScimErrorRenderer
{
    /** Path prefix the channel is mounted at. */
    public const PREFIX = 'scim/*';

    public static function handles(Request $request): bool
    {
        return $request->is(self::PREFIX);
    }

    public static function render(Throwable $e, Request $request): ?JsonResponse
    {
        if (! self::handles($request)) {
            return null;
        }

        return self::toScim($e, $request);
    }

    private static function toScim(Throwable $e, Request $request): JsonResponse
    {
        if ($e instanceof ScimException) {
            return $e->toResponse();
        }

        if ($e instanceof NotFoundHttpException) {
            return ScimException::notFound()->toResponse();
        }

        if ($e instanceof MethodNotAllowedHttpException) {
            return (new ScimException(405, 'Method not allowed on this endpoint.'))
                ->toResponse()
                ->withHeaders($e->getHeaders());
        }

        if ($e instanceof TooManyRequestsHttpException) {
            // `Retry-After` is what a provisioning client backs off on;
            // dropping it turns a throttle into a failed sync.
            return (new ScimException(429, 'Too many provisioning requests — retry later.'))
                ->toResponse()
                ->withHeaders($e->getHeaders());
        }

        if ($e instanceof HttpExceptionInterface) {
            return (new ScimException($e->getStatusCode(), 'The provisioning request could not be completed.'))
                ->toResponse()
                ->withHeaders($e->getHeaders());
        }

        // Anything genuinely unexpected: logged with the correlation id the
        // observability middleware already stamped, reported as a bare 500. A
        // provisioning client must never receive a stack trace.
        Log::error('scim: unhandled failure', ExceptionSummary::context($e) + [
            'path' => $request->path(),
            'method' => $request->method(),
        ]);

        return (new ScimException(500, 'The provisioning request could not be completed.'))->toResponse();
    }
}
