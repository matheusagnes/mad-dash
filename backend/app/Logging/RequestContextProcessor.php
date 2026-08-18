<?php

namespace App\Logging;

use App\Services\Observability\RequestContext;
use App\Services\Observability\Tracer;
use App\Support\TenantContext;
use Illuminate\Contracts\Auth\Guard;
use Monolog\LogRecord;
use Monolog\Processor\ProcessorInterface;
use Throwable;

/**
 * Stamps request_id / trace_id / org_id / user_id / source onto every record.
 *
 * WHY A PROCESSOR AND NOT `Log::shareContext()`. The shared-context API takes
 * a snapshot, and the two fields that matter most for support — who, and
 * which workspace — are only known AFTER the auth and tenant middleware have
 * run, which is long after a global middleware could have shared them. A
 * processor is evaluated when the record is written, so it sees the resolved
 * state and covers framework and vendor log lines this codebase never calls.
 *
 * IT MUST NOT RESOLVE ANYTHING. Asking `$request->user()` inside a log
 * processor can hit the database (and, on an auth failure path, recurse
 * straight back into logging), so the user is read only when the guard has
 * ALREADY resolved one. Same for the tenant: the container is asked whether
 * the binding exists, never to build it.
 */
class RequestContextProcessor implements ProcessorInterface
{
    public function __invoke(LogRecord $record): LogRecord
    {
        try {
            return $record->with(extra: $record->extra + array_filter([
                'request_id' => $this->requestId(),
                'trace_id' => $this->traceId(),
                'org_id' => $this->organizationUlid(),
                'user_id' => $this->userId(),
                'source' => $this->source(),
            ], fn ($value) => $value !== null));
        } catch (Throwable) {
            // Correlation is a nicety; the log line is not.
            return $record;
        }
    }

    private function requestId(): ?string
    {
        return app()->resolved(RequestContext::class)
            ? app(RequestContext::class)->requestId()
            : null;
    }

    private function source(): ?string
    {
        if (app()->runningInConsole() && ! app()->resolved(RequestContext::class)) {
            return RequestContext::SOURCE_CONSOLE;
        }

        return app()->resolved(RequestContext::class)
            ? app(RequestContext::class)->source()
            : null;
    }

    private function traceId(): ?string
    {
        return app()->resolved(Tracer::class) ? app(Tracer::class)->traceId() : null;
    }

    /** The PUBLIC id: an internal row id means nothing in a log aggregator. */
    private function organizationUlid(): ?string
    {
        if (! app()->resolved(TenantContext::class)) {
            return null;
        }

        return app(TenantContext::class)->organization()?->ulid;
    }

    private function userId(): int|string|null
    {
        if (! app()->resolved('auth')) {
            return null;
        }

        $guard = app('auth')->guard();

        // `hasUser()` answers without touching the database — the point of
        // this whole method. A guard that does not offer it is skipped.
        if (! $guard instanceof Guard || ! method_exists($guard, 'hasUser') || ! $guard->hasUser()) {
            return null;
        }

        return $guard->id();
    }
}
