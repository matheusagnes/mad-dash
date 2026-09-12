<?php

namespace App\Services\Observability;

/**
 * The metric vocabulary: names, help text, types, and — crucially — the
 * BOUNDED label space every recorder must funnel through.
 *
 * WHY A CATALOG AT ALL. A Prometheus counter is one time series per label
 * combination, and a self-hosted install cannot afford an unbounded one: a
 * label taken straight from a URL, a dashboard ulid or a driver error string
 * would mint a series per value and turn the scrape into a memory leak on
 * both sides. So every label this codebase emits passes through one of the
 * `…Label()` helpers below, which map an arbitrary input onto a fixed,
 * enumerable set (unknown values collapse to `other`). Cardinality is then a
 * compile-time property of this file, not a runtime accident.
 *
 * The catalog is pure — no state, no I/O — so it is safe to call from the
 * render hot path.
 */
final class MetricsCatalog
{
    public const PREFIX = 'mad_dash_';

    public const HTTP_REQUESTS = 'mad_dash_http_requests_total';

    public const HTTP_DURATION = 'mad_dash_http_request_duration_seconds';

    public const RENDERS = 'mad_dash_widget_renders_total';

    public const RENDER_DURATION = 'mad_dash_widget_render_duration_seconds';

    public const QUERIES = 'mad_dash_query_executions_total';

    public const QUERY_DURATION = 'mad_dash_query_duration_seconds';

    public const JOBS = 'mad_dash_queue_jobs_total';

    public const SCHEDULER_LAST_RUN = 'mad_dash_scheduler_last_run_timestamp_seconds';

    public const SCHEDULER_TICK = 'mad_dash_scheduler_tick_timestamp_seconds';

    public const SCHEDULER_DISPATCH = 'mad_dash_scheduler_last_dispatch_timestamp_seconds';

    public const WORKER_LOOP = 'mad_dash_queue_worker_loop_timestamp_seconds';

    public const SCHEDULER_DURATION = 'mad_dash_scheduler_last_duration_seconds';

    public const SCHEDULER_FAILURES = 'mad_dash_scheduler_failures_total';

    /** Live gauges — read from the queue at scrape time, never buffered. */
    public const QUEUE_PENDING = 'mad_dash_queue_pending_jobs';

    public const QUEUE_FAILED = 'mad_dash_queue_failed_jobs';

    public const BUILD_INFO = 'mad_dash_build_info';

    /**
     * Latency buckets, seconds. Tuned for an interactive BI read path: most
     * cached renders land under 100ms, an uncached one against a client
     * database sits in the 0.25–2.5s band, and anything past 10s is already
     * fighting `MD_STATEMENT_TIMEOUT_MS`.
     *
     * @var list<float>
     */
    public const BUCKETS = [0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1.0, 2.5, 5.0, 10.0];

    /**
     * Route families. One label value per API domain, mirroring the route
     * files under `routes/api/` plus the three non-studio channels.
     *
     * @var list<string>
     */
    private const ROUTE_GROUPS = [
        'ai', 'auth', 'cache', 'collections', 'dashboards', 'datasets', 'datasources',
        'embed', 'embed-tokens', 'health', 'invitations', 'mcp', 'me',
        'notification-channels', 'organizations', 'public', 'query-runs', 'render',
        'search', 'snippets', 'trash', 'uploads', 'usage', 'widgets',
    ];

    /** @var list<string> */
    private const METHODS = ['GET', 'POST', 'PUT', 'PATCH', 'DELETE'];

    /** Client database engines mad-dash can talk to. @var list<string> */
    private const ENGINES = ['mysql', 'pgsql', 'sqlite', 'sqlsrv', 'clickhouse'];

    /** Render channels. @var list<string> */
    private const CHANNELS = ['render', 'preview', 'embed', 'public'];

    /** Scheduled commands (the `mad-dash:` prefix is stripped). @var list<string> */
    private const COMMANDS = [
        'send-subscriptions', 'check-alerts', 'sync-schemas', 'prune-usage',
        'warm-cache', 'materialize-datasets', 'prune-query-runs', 'prune-trash',
    ];

    /**
     * Metric metadata for the exposition header lines.
     *
     * @return array<string, array{type: string, help: string}>
     */
    public static function definitions(): array
    {
        return [
            self::HTTP_REQUESTS => ['type' => 'counter', 'help' => 'HTTP requests handled, by route family, method and status class.'],
            self::HTTP_DURATION => ['type' => 'histogram', 'help' => 'HTTP request wall time in seconds, by route family.'],
            self::RENDERS => ['type' => 'counter', 'help' => 'Widget renders, by channel and result-cache outcome (hit ratio = hit / total).'],
            self::RENDER_DURATION => ['type' => 'histogram', 'help' => 'Widget render wall time in seconds, cache lookup included.'],
            self::QUERIES => ['type' => 'counter', 'help' => 'Executions against a client database, by engine and outcome (failures = status="error").'],
            self::QUERY_DURATION => ['type' => 'histogram', 'help' => 'Client database execution time in seconds, by engine.'],
            self::JOBS => ['type' => 'counter', 'help' => 'Queue jobs, by outcome.'],
            self::SCHEDULER_LAST_RUN => ['type' => 'gauge', 'help' => 'Unix timestamp of the last completed run of each scheduled command.'],
            self::SCHEDULER_TICK => ['type' => 'gauge', 'help' => 'Unix timestamp when schedule:run was last entered; not proof of task completion.'],
            self::SCHEDULER_DISPATCH => ['type' => 'gauge', 'help' => 'Unix timestamp of the last background dispatch of each scheduled command.'],
            self::WORKER_LOOP => ['type' => 'gauge', 'help' => 'Unix timestamp of an observed worker loop for each monitored queue; not proof of delivery.'],
            self::SCHEDULER_DURATION => ['type' => 'gauge', 'help' => 'Observed scheduler event duration in seconds; background tasks measure launch time only.'],
            self::SCHEDULER_FAILURES => ['type' => 'counter', 'help' => 'Scheduled command runs that exited non-zero.'],
            self::QUEUE_PENDING => ['type' => 'gauge', 'help' => 'Jobs waiting on each queue, read at scrape time.'],
            self::QUEUE_FAILED => ['type' => 'gauge', 'help' => 'Rows in the failed job table, read at scrape time.'],
            self::BUILD_INFO => ['type' => 'gauge', 'help' => 'Always 1; the labels carry the build identity.'],
        ];
    }

    /**
     * Route name → route family. `v1.widgets.render` is deliberately its own
     * family: a dashboard page fans out one request per visible cell, so
     * folding renders into `widgets` would bury the one latency curve that
     * describes what a viewer actually feels.
     */
    public static function routeGroup(?string $routeName, string $path): string
    {
        if ($routeName === 'v1.widgets.render') {
            return 'render';
        }

        $name = (string) $routeName;

        if ($name !== '') {
            $segments = explode('.', $name);
            // `v1.dashboards.index` → dashboards; `embed.dashboard` → embed.
            $candidate = $segments[0] === 'v1' ? ($segments[1] ?? '') : $segments[0];

            if (in_array($candidate, self::ROUTE_GROUPS, true)) {
                return $candidate;
            }
        }

        // Unnamed routes (and anything outside the API) fall back to the URL
        // prefix, still clamped to the known list.
        $first = explode('/', trim($path, '/'))[0] ?? '';

        return in_array($first, self::ROUTE_GROUPS, true) ? $first : 'other';
    }

    public static function methodLabel(string $method): string
    {
        $method = strtoupper($method);

        if ($method === 'HEAD') {
            return 'GET';
        }

        return in_array($method, self::METHODS, true) ? $method : 'other';
    }

    /** 2xx/3xx/4xx/5xx — four values instead of one per status code. */
    public static function statusClass(int $status): string
    {
        return match (true) {
            $status >= 500 => '5xx',
            $status >= 400 => '4xx',
            $status >= 300 => '3xx',
            $status >= 200 => '2xx',
            default => 'other',
        };
    }

    public static function engineLabel(?string $engine): string
    {
        return in_array((string) $engine, self::ENGINES, true) ? (string) $engine : 'other';
    }

    public static function channelLabel(?string $channel): string
    {
        return in_array((string) $channel, self::CHANNELS, true) ? (string) $channel : 'other';
    }

    /**
     * A scheduled entry stores its whole command LINE — something like
     * `'/usr/bin/php' 'artisan' mad-dash:prune-usage > /dev/null 2>&1 &` —
     * so the verb has to be dug out rather than split off the front.
     */
    public static function commandLabel(?string $command): string
    {
        if (preg_match('/mad-dash:([a-z0-9-]+)/i', (string) $command, $matches) !== 1) {
            return 'other';
        }

        $short = strtolower($matches[1]);

        return in_array($short, self::COMMANDS, true) ? $short : 'other';
    }

    /** Explicit operator allowlist shared by queue depth and worker-loop signals. */
    public static function queues(mixed $configured): array
    {
        if (is_string($configured)) {
            $configured = array_map(trim(...), explode(',', $configured));
        }
        $queues = array_values(array_unique(array_filter(array_map(strval(...), (array) $configured))));

        return $queues === [] ? ['default'] : $queues;
    }

    /** Cache outcome, straight from the render meta. */
    public static function cacheLabel(?string $cache): string
    {
        return $cache === 'hit' ? 'hit' : 'miss';
    }

    public static function queryStatusLabel(?string $status): string
    {
        return $status === 'ok' ? 'ok' : 'error';
    }
}
