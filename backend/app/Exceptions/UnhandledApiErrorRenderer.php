<?php

namespace App\Exceptions;

use App\Services\Observability\ExceptionSummary;
use App\Services\Observability\LogRedactor;
use App\Support\ErrorCodes;
use App\Support\TenantContext;
use Illuminate\Http\Exceptions\HttpResponseException;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\Log;
use Symfony\Component\HttpKernel\Exception\HttpExceptionInterface;
use Throwable;

/**
 * The floor of the API error contract: NOTHING leaves an `/api/*` channel
 * outside `{error: {code, message, details?}}`.
 *
 * WHY IT EXISTS. `bootstrap/app.php` renders the failures the product knows
 * about — validation, auth, 404/405/429, ApiException. Everything else fell
 * through to Laravel's own renderer, and that is a different response in three
 * ways that all matter:
 *
 *  - SHAPE. The whole frontend parses `error.code` (which doubles as its i18n
 *    key) and an unhandled failure handed it `{message, exception, file, line,
 *    trace}` instead, so a bug surfaced as "unexpected error" with no code, no
 *    localization and nothing an operator could correlate.
 *  - DISCLOSURE. With `APP_DEBUG` on, that body carries the exception message,
 *    the file path and the stack trace. For the single most common unexpected
 *    failure in a BI tool — a `QueryException` — the message is the STATEMENT
 *    with its bindings interpolated, plus the connection name and (for SQLite)
 *    the absolute database path. That is exactly the disclosure the render
 *    pipeline is built to prevent, arriving through the one door nobody
 *    guarded.
 *  - STATUS. Debug rendering answers 500 with an HTML-ish payload for a JSON
 *    client that asked for JSON.
 *
 * Rendering here also means the answer no longer depends on `APP_DEBUG`: the
 * envelope is identical in every environment, and the detail an operator needs
 * goes to the LOG (through {@see ExceptionSummary}, which never carries a
 * message, plus a {@see LogRedactor}-scrubbed copy of the message itself),
 * correlated by the `X-Request-Id` the observability middleware already
 * stamped on the response.
 *
 * Raw driver text can still reach a human, behind the same TWO gates the rest
 * of the product uses — `security.expose_driver_errors` AND an owner/admin
 * caller — never for the embed and public-link channels, which have no studio
 * user at all.
 *
 * Registered LAST in `bootstrap/app.php`: render callbacks are evaluated in
 * registration order, so every specific renderer above it still wins.
 */
final class UnhandledApiErrorRenderer
{
    /** Every API channel: v1 (`api/v1/*`), embed and public links. */
    public const PREFIX = 'api/*';

    /**
     * HTTP statuses that already have a stable code in the catalog. An
     * `HttpException` thrown from somewhere without a dedicated renderer keeps
     * its status and borrows the code its status already means.
     */
    private const CODE_BY_STATUS = [
        400 => ErrorCodes::REQUEST_MALFORMED,
        401 => ErrorCodes::AUTH_UNAUTHENTICATED,
        403 => ErrorCodes::AUTH_FORBIDDEN,
        404 => ErrorCodes::RESOURCE_NOT_FOUND,
        405 => ErrorCodes::REQUEST_MALFORMED,
        429 => ErrorCodes::RATE_LIMIT_EXCEEDED,
        503 => ErrorCodes::SERVICE_NOT_READY,
    ];

    private const MESSAGE_BY_STATUS = [
        400 => 'The request could not be understood.',
        401 => 'Unauthenticated.',
        403 => 'Forbidden.',
        404 => 'Not found.',
        405 => 'Method not allowed.',
        429 => 'Too many requests.',
        503 => 'The service is not available right now.',
    ];

    public static function handles(Request $request): bool
    {
        return $request->is(self::PREFIX);
    }

    public static function render(Throwable $e, Request $request): ?JsonResponse
    {
        // Not our channel, or the exception already IS a response (a client
        // that threw one deliberately must get it back verbatim).
        if (! self::handles($request) || $e instanceof HttpResponseException) {
            return null;
        }

        $http = $e instanceof HttpExceptionInterface ? $e : null;
        $status = self::status($http);

        if ($status >= 500) {
            // Deliberately NEXT TO Laravel's own report (which writes the
            // message and the trace): this is the structured, queryable line —
            // sqlstate, driver code, route, status — and it is what makes an
            // unhandled failure findable in an aggregator. ExceptionSummary
            // carries the class and the driver codes and never a message; the
            // message is added separately, scrubbed at the call site as well
            // as by the channel processor.
            Log::error('api: unhandled failure', ExceptionSummary::context($e) + [
                'path' => $request->path(),
                'method' => $request->method(),
                'status' => $status,
                'message' => LogRedactor::text($e->getMessage()),
            ]);
        }

        $error = [
            'code' => self::CODE_BY_STATUS[$status] ?? ($status >= 500
                ? ErrorCodes::INTERNAL_UNEXPECTED
                : ErrorCodes::REQUEST_MALFORMED),
            'message' => self::MESSAGE_BY_STATUS[$status] ?? ($status >= 500
                ? 'An unexpected error occurred.'
                : 'The request could not be completed.'),
        ];

        // Only for a genuinely unhandled throwable: an `abort(500)` has no
        // driver text worth showing, and adding an empty detail would suggest
        // there is one.
        if ($http === null && self::mayExposeDriverErrors($request)) {
            $error['details'] = ['driverMessage' => $e->getMessage()];
        }

        return response()->json(['error' => $error], $status, $http?->getHeaders() ?? []);
    }

    /** 5xx by default; an HTTP exception keeps its own status when it is sane. */
    private static function status(?HttpExceptionInterface $http): int
    {
        $status = $http?->getStatusCode() ?? 500;

        return $status >= 400 && $status <= 599 ? $status : 500;
    }

    /**
     * The same two gates WidgetRenderer, ConnectionTester, SqlProbeRunner,
     * TableProbe and DatasetPreviewController apply. Both are wrapped: this
     * runs while an exception is already being rendered, and a second failure
     * here would replace a clean 500 with a blank one.
     */
    private static function mayExposeDriverErrors(Request $request): bool
    {
        try {
            if (! config('mad-dash.security.expose_driver_errors', true)) {
                return false;
            }

            $organization = app(TenantContext::class)->organization();
            $role = $organization !== null ? $request->user()?->roleIn($organization) : null;

            return in_array($role, ['owner', 'admin'], true);
        } catch (Throwable) {
            return false;
        }
    }
}
