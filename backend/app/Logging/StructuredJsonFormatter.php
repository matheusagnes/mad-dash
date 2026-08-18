<?php

namespace App\Logging;

use App\Http\Middleware\ObservabilityContext;
use Monolog\Formatter\NormalizerFormatter;
use Monolog\LogRecord;
use Throwable;

/**
 * One JSON object per line, with a documented, stable schema.
 *
 * WHY NOT Monolog's own JsonFormatter: it emits whatever happens to be in the
 * record, so the field set drifts with every call site and a log pipeline
 * cannot index on it. What an operator actually needs is a CONTRACT — the
 * same keys on every line, correlation ids promoted out of the context bag so
 * `request_id:…` is a field query rather than a substring search, and no
 * surprises when a caller passes an odd context key.
 *
 * The schema (also written down in docs/self-hosting.md):
 *
 *   ts          RFC 3339 with microseconds, always UTC
 *   level       lowercase PSR-3 name (debug…emergency)
 *   severity    Monolog numeric level, for range queries
 *   logger      Monolog channel name
 *   message     the log message, already scrubbed by RedactingProcessor
 *   service     "mad-dash"
 *   env         APP_ENV
 *   version     app.version
 *   request_id  per-request correlation id (see ObservabilityContext)
 *   trace_id    W3C trace id when tracing is on, so logs join traces
 *   org_id      organization ULID — the PUBLIC id, never the row id
 *   user_id     authenticated user id, null on the anonymous channels
 *   source      studio | embed | public | mcp | queue | console
 *   method/path/status/duration_ms   present on request-scoped lines
 *   context     everything else the caller passed
 *
 * Correlation fields are stamped by {@see RequestContextProcessor}, reading
 * state that {@see ObservabilityContext} installs — which is why they appear
 * on every line a request produces, including framework and vendor lines this
 * codebase never calls.
 */
class StructuredJsonFormatter extends NormalizerFormatter
{
    /**
     * Context keys lifted to the top level. Everything else stays nested
     * under `context`, so a caller can never collide with the schema.
     *
     * @var list<string>
     */
    private const PROMOTED = [
        'request_id', 'trace_id', 'span_id', 'org_id', 'user_id',
        'source', 'method', 'path', 'status', 'duration_ms',
    ];

    public function __construct()
    {
        parent::__construct('Y-m-d\TH:i:s.uP');
    }

    public function format(LogRecord $record): string
    {
        /** @var array<string, mixed> $normalized */
        $normalized = $this->normalizeRecord($record);

        $context = is_array($normalized['context'] ?? null) ? $normalized['context'] : [];
        $extra = is_array($normalized['extra'] ?? null) ? $normalized['extra'] : [];

        $line = [
            'ts' => $normalized['datetime'] ?? null,
            'level' => strtolower((string) ($normalized['level_name'] ?? 'info')),
            'severity' => (int) ($normalized['level'] ?? 0),
            'logger' => $normalized['channel'] ?? null,
            'message' => $normalized['message'] ?? '',
            'service' => (string) config('mad-dash.observability.service_name', 'mad-dash'),
            'env' => (string) config('app.env', 'production'),
            'version' => (string) config('app.version', 'dev'),
        ];

        foreach (self::PROMOTED as $key) {
            // `extra` wins: it is set by processors (machine-owned), while
            // `context` is whatever a call site passed in.
            $value = $extra[$key] ?? $context[$key] ?? null;

            if ($value !== null) {
                $line[$key] = $value;
            }

            unset($context[$key], $extra[$key]);
        }

        if ($context !== []) {
            $line['context'] = $context;
        }

        if ($extra !== []) {
            $line['extra'] = $extra;
        }

        return $this->encode($line)."\n";
    }

    /** @param array<mixed> $records */
    public function formatBatch(array $records): string
    {
        return implode('', array_map($this->format(...), $records));
    }

    /** @param array<string, mixed> $line */
    private function encode(array $line): string
    {
        $flags = JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE | JSON_INVALID_UTF8_SUBSTITUTE | JSON_PARTIAL_OUTPUT_ON_ERROR;

        try {
            return (string) json_encode($line, $flags);
        } catch (Throwable) {
            // A log line that cannot be encoded must still produce a line —
            // silence is the one outcome an operator can never debug.
            return (string) json_encode([
                'ts' => $line['ts'] ?? null,
                'level' => $line['level'] ?? 'error',
                'message' => 'log record could not be encoded',
                'service' => $line['service'] ?? 'mad-dash',
            ], $flags);
        }
    }
}
