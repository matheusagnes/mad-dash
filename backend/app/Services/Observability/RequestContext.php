<?php

namespace App\Services\Observability;

use App\Http\Middleware\ObservabilityContext;
use Illuminate\Support\Str;

/**
 * The correlation identity of whatever this process is currently doing.
 *
 * One id ties together every log line, every span and (through the response
 * header) the browser request a user is complaining about. It is set by
 * {@see ObservabilityContext} for HTTP and by the queue
 * listener for each job; an artisan command keeps the process-lifetime
 * default, where `source` is what carries the meaning instead.
 *
 * SINGLETON WITH AN EXPLICIT `begin()`, not a scoped binding. Scoped bindings
 * are torn down before `terminating()` callbacks run — which is precisely
 * when the metrics and trace buffers drain — so anything the after-response
 * phase reads has to be a singleton. The cost of that choice is that state
 * survives between requests on a long-lived worker (Octane) and between jobs
 * on a queue worker, so every entry point calls `begin()` to mint a fresh id.
 * Nothing here touches I/O, so reading it from a log processor is free.
 */
class RequestContext
{
    public const SOURCE_STUDIO = 'studio';

    public const SOURCE_EMBED = 'embed';

    public const SOURCE_PUBLIC = 'public';

    public const SOURCE_MCP = 'mcp';

    public const SOURCE_QUEUE = 'queue';

    public const SOURCE_CONSOLE = 'console';

    private ?string $requestId = null;

    private string $source = self::SOURCE_CONSOLE;

    private float $startedAt;

    public function __construct()
    {
        $this->startedAt = microtime(true);
    }

    /**
     * Start a new unit of work: a fresh id (or the proxy's, when it gave us
     * one), a fresh clock, a known source. Idempotence between requests is
     * the whole job — see the class docblock.
     */
    public function begin(?string $incomingId, string $source): void
    {
        $this->requestId = null;
        $this->startedAt = microtime(true);
        $this->source = $source;
        $this->adopt($incomingId);
    }

    /** Lazily minted so a console command still correlates its own lines. */
    public function requestId(): string
    {
        return $this->requestId ??= (string) Str::ulid();
    }

    /**
     * Adopt an inbound id when the proxy already assigned one, so the trace
     * spans both hops. Anything that is not a short, printable token is
     * ignored: a header is attacker-controlled and this value ends up in
     * every log line and in a response header.
     */
    public function adopt(?string $incoming): void
    {
        if (is_string($incoming) && preg_match('/^[A-Za-z0-9._-]{8,64}$/', $incoming) === 1) {
            $this->requestId = $incoming;
        }
    }

    public function source(): string
    {
        return $this->source;
    }

    public function setSource(string $source): void
    {
        $this->source = $source;
    }

    public function startedAt(): float
    {
        return $this->startedAt;
    }

    public function elapsedSeconds(): float
    {
        return max(0.0, microtime(true) - $this->startedAt);
    }

    /** Which channel a path belongs to — the label used by logs and spans. */
    public static function sourceForPath(string $path): string
    {
        $path = '/'.ltrim($path, '/');

        return match (true) {
            str_starts_with($path, '/api/embed/') => self::SOURCE_EMBED,
            str_starts_with($path, '/api/public/') => self::SOURCE_PUBLIC,
            str_starts_with($path, '/mcp/') => self::SOURCE_MCP,
            default => self::SOURCE_STUDIO,
        };
    }
}
