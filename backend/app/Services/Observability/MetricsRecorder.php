<?php

namespace App\Services\Observability;

use App\Services\Usage\UsageRecorder;
use Illuminate\Contracts\Foundation\Application;
use Illuminate\Support\Facades\Log;
use Throwable;

/**
 * The write side of the metrics pipeline, built to the same contract as
 * {@see UsageRecorder}: **observing costs the request
 * nothing and can never break it.**
 *
 * Every `record*()` method does arithmetic on a private array and nothing
 * else — no cache call, no query, no allocation beyond a few ints. One
 * terminating callback is registered the first time anything is recorded, and
 * ALL persistence happens in {@see flush()}, after the response has gone out,
 * wrapped so a broken cache degrades to a log line instead of a 500 on a page
 * the user already received.
 *
 * The buffer is also what makes the whole thing cheap: a dashboard page fires
 * one render per visible cell, so a single request would otherwise be sixty
 * cache round-trips; aggregated in memory it is one batch. Draining before
 * writing keeps the callback idempotent, which matters on a long-lived worker
 * (Octane) and inside a test that issues several requests — hence the
 * SINGLETON binding in ObservabilityServiceProvider.
 *
 * DISABLED IS FREE. `config('mad-dash.observability.metrics.enabled')` is
 * read once per instance; when it is off every method returns on a boolean
 * and no callback is ever registered.
 */
class MetricsRecorder
{
    /** @var array<string, int> series key => integer delta */
    private array $counters = [];

    /** @var array<string, int> series key => gauge value */
    private array $gauges = [];

    private bool $hooked = false;

    private ?bool $enabled = null;

    /** Per-process throttle; idle workers need at most one cache write per queue/minute. */
    private array $workerLoops = [];

    public function __construct(
        private readonly Application $app,
        private readonly MetricsStore $store,
    ) {}

    /** Master switch — `MD_METRICS_ENABLED=false` (the default) is a no-op. */
    public function enabled(): bool
    {
        return $this->enabled ??= (bool) config('mad-dash.observability.metrics.enabled', false);
    }

    /** Test seam: re-read the flag after a config change. */
    public function forgetEnabled(): void
    {
        $this->enabled = null;
    }

    public function recordHttpRequest(string $group, string $method, int $status, float $seconds): void
    {
        if (! $this->enabled()) {
            return;
        }

        $this->counter(MetricsCatalog::HTTP_REQUESTS, [
            'group' => $group,
            'method' => $method,
            'status' => MetricsCatalog::statusClass($status),
        ]);

        $this->histogram(MetricsCatalog::HTTP_DURATION, ['group' => $group], $seconds);
    }

    /** One widget cell rendered. `$cache` is the render meta's hit/miss. */
    public function recordRender(string $channel, string $cache, float $seconds): void
    {
        if (! $this->enabled()) {
            return;
        }

        $channel = MetricsCatalog::channelLabel($channel);

        $this->counter(MetricsCatalog::RENDERS, [
            'channel' => $channel,
            'cache' => MetricsCatalog::cacheLabel($cache),
        ]);

        $this->histogram(MetricsCatalog::RENDER_DURATION, ['channel' => $channel], $seconds);
    }

    /** One execution against a CLIENT database (not our own). */
    public function recordQuery(?string $engine, ?string $status, ?int $execMs): void
    {
        if (! $this->enabled()) {
            return;
        }

        $engine = MetricsCatalog::engineLabel($engine);

        $this->counter(MetricsCatalog::QUERIES, [
            'engine' => $engine,
            'status' => MetricsCatalog::queryStatusLabel($status),
        ]);

        if ($execMs !== null) {
            $this->histogram(MetricsCatalog::QUERY_DURATION, ['engine' => $engine], $execMs / 1000);
        }
    }

    /** @param  'processed'|'failed'  $outcome */
    public function recordJob(string $outcome): void
    {
        if (! $this->enabled()) {
            return;
        }

        $this->counter(MetricsCatalog::JOBS, ['status' => $outcome === 'failed' ? 'failed' : 'processed']);
    }

    /**
     * `$seconds` is null when the event carries no runtime — a background
     * task's completion notice. The timestamp still moves; the duration
     * gauge keeps whatever it had rather than being zeroed.
     */
    public function recordScheduledTask(string $command, ?float $seconds, bool $failed, bool $dispatched = false): void
    {
        if (! $this->enabled()) {
            return;
        }

        $labels = ['command' => MetricsCatalog::commandLabel($command)];

        $this->gauge($dispatched ? MetricsCatalog::SCHEDULER_DISPATCH : MetricsCatalog::SCHEDULER_LAST_RUN, $labels, time());

        if ($seconds !== null) {
            // Seconds are stored as milliseconds; the exporter divides back.
            $this->gauge(MetricsCatalog::SCHEDULER_DURATION, $labels, (int) round($seconds * 1000));
        }

        if ($failed) {
            $this->counter(MetricsCatalog::SCHEDULER_FAILURES, $labels);
        }
    }

    public function recordSchedulerTick(): void
    {
        if ($this->enabled()) {
            $this->gauge(MetricsCatalog::SCHEDULER_TICK, [], time());
        }
    }

    /** Observe an idle or busy worker without sending a synthetic job. */
    public function recordWorkerLoop(string $connection, ?string $queues): bool
    {
        if (! $this->enabled() || $connection !== config('queue.default') || $connection === 'sync') {
            return false;
        }
        $configured = MetricsCatalog::queues(config('mad-dash.observability.metrics.queues', 'default'));
        $listening = $queues === null ? ['default'] : array_map(trim(...), explode(',', $queues));
        $now = microtime(true);
        $recorded = false;
        foreach (array_intersect($configured, $listening) as $queue) {
            if ($now - ($this->workerLoops[$queue] ?? 0) < 60) {
                continue;
            }
            $this->workerLoops[$queue] = $now;
            $this->gauge(MetricsCatalog::WORKER_LOOP, ['queue' => $queue], time());
            $recorded = true;
        }

        return $recorded;
    }

    /**
     * Persist everything this request buffered. Called after the response;
     * public so a test (or an artisan tick) can drain deterministically.
     */
    public function flush(): void
    {
        if ($this->counters === [] && $this->gauges === []) {
            return;
        }

        // Take the buffers BEFORE writing: a throw mid-batch must not leave
        // deltas queued for a re-run that would double-count them.
        $counters = $this->counters;
        $gauges = $this->gauges;
        $this->counters = [];
        $this->gauges = [];

        try {
            $this->store->add($counters);
            $this->store->set($gauges);
        } catch (Throwable $exception) {
            self::warn('metrics: could not flush', $exception);
        }
    }

    /** @param array<string, string> $labels */
    private function counter(string $name, array $labels, int $by = 1): void
    {
        try {
            $key = MetricsSeries::key($name, $labels);
            $this->counters[$key] = ($this->counters[$key] ?? 0) + $by;
            $this->hook();
        } catch (Throwable $exception) {
            self::warn('metrics: could not buffer counter', $exception);
        }
    }

    /** @param array<string, string> $labels */
    private function gauge(string $name, array $labels, int $value): void
    {
        try {
            $this->gauges[MetricsSeries::key($name, $labels)] = $value;
            $this->hook();
        } catch (Throwable $exception) {
            self::warn('metrics: could not buffer gauge', $exception);
        }
    }

    /**
     * A Prometheus histogram is three families of counters: one per bucket
     * (cumulative), one sum, one count. Sums are kept in MICROSECONDS so the
     * whole store stays integral and every driver's atomic `increment()`
     * remains usable; the exporter divides back at scrape time.
     *
     * @param  array<string, string>  $labels
     */
    private function histogram(string $name, array $labels, float $seconds): void
    {
        $seconds = max(0.0, $seconds);

        foreach (MetricsCatalog::BUCKETS as $bucket) {
            if ($seconds <= $bucket) {
                $this->counter($name.'_bucket', $labels + ['le' => MetricsSeries::bucketLabel($bucket)]);
            }
        }

        $this->counter($name.'_bucket', $labels + ['le' => '+Inf']);
        $this->counter($name.'_sum_us', $labels, (int) round($seconds * 1_000_000));
        $this->counter($name.'_count', $labels);
    }

    /** Registers the after-response drain exactly once per instance. */
    private function hook(): void
    {
        if ($this->hooked) {
            return;
        }

        $this->hooked = true;
        $this->app->terminating(fn () => $this->flush());
    }

    /** @internal shared by the store; logging must never cascade. */
    public static function warn(string $message, Throwable $exception): void
    {
        try {
            // The exception CLASS, never its message: a driver exception
            // carries the failing statement and its bindings.
            Log::warning($message, ['exception' => $exception::class]);
        } catch (Throwable) {
            // If even logging is broken the response has already shipped.
        }
    }
}
