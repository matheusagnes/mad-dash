<?php

namespace App\Services\Observability;

use Illuminate\Contracts\Cache\LockProvider;
use Illuminate\Contracts\Cache\Repository;
use Illuminate\Support\Facades\Cache;
use Throwable;

/**
 * Where the counters actually live: the CACHE store, not the database.
 *
 * WHY THE CACHE. A Prometheus scrape has to see the work done by every PHP
 * process on the box — php-fpm children, the queue worker, the scheduler —
 * so the aggregate cannot live in process memory, and it must not live in the
 * app database either (a counter bumped on every render would put a write on
 * the hot path of the one endpoint that must stay cheap). The cache store is
 * the shared, atomic, already-configured place: `increment()` is a single
 * INCRBY on Redis and an atomic UPDATE on the database store, and the whole
 * of it is disposable — losing it resets counters, which `rate()` handles.
 *
 * SERIES REGISTRY. Prometheus needs to enumerate what exists, and no cache
 * driver can list its keys. So one extra entry holds the set of live series
 * names. It is read-modify-written ONLY when a series is seen for the first
 * time by this process (tracked by an in-memory memo, refreshed every
 * `REGISTRY_MEMO_TTL` seconds), which means the steady state costs zero
 * registry operations — a busy install writes counters and nothing else.
 *
 * ACCURACY. Increments are atomic; the registry union is guarded by a cache
 * lock when the store offers one. If the lock is unavailable the union is
 * written anyway, so the worst case is a brand-new series missing from ONE
 * scrape and appearing in the next. Metrics are allowed to be approximate;
 * they are never allowed to be expensive.
 */
class MetricsStore
{
    private const KEY_PREFIX = 'md:m:';

    private const REGISTRY_KEY = 'md:m:__series';

    private const REGISTRY_MEMO_TTL = 60;

    /**
     * Ten years — the same number Laravel's own `forever()` uses on the
     * database store. It has to be an EXPLICIT ttl rather than null: on the
     * database driver `add($key, $value, null)` computes `now() + null`, i.e.
     * an entry that is already expired, so the counter would increment
     * happily and read back as nothing.
     */
    private const COUNTER_TTL = 315_360_000;

    /** @var array<string, true> series this process has already registered */
    private array $known = [];

    private float $knownRefreshedAt = 0.0;

    private ?Repository $repository = null;

    /**
     * Apply a batch of counter deltas. One call per request, from the
     * terminating callback — never from the code being measured.
     *
     * @param  array<string, int|float>  $deltas  series key => delta
     */
    public function add(array $deltas): void
    {
        if ($deltas === []) {
            return;
        }

        try {
            $cache = $this->repository();
            $this->register(array_keys($deltas));

            foreach ($deltas as $series => $delta) {
                $key = self::KEY_PREFIX.$series;

                // Histogram sums are fractional; `increment()` is integer-only
                // on every driver, so seconds are stored as MICROSECONDS and
                // divided back at export.
                $amount = (int) round($delta);

                if ($amount === 0) {
                    continue;
                }

                // `add` is set-if-absent: it creates the counter exactly once,
                // with no read-then-write race, and makes the following
                // `increment` valid on drivers (database) that refuse to
                // increment a missing key.
                $cache->add($key, 0, self::COUNTER_TTL);

                if ($cache->increment($key, $amount) === false) {
                    $cache->put($key, $amount, self::COUNTER_TTL);
                }
            }
        } catch (Throwable $exception) {
            MetricsRecorder::warn('metrics: could not persist counters', $exception);
        }
    }

    /**
     * Set gauge values (last-write-wins), e.g. "when did the scheduler last
     * finish". Same batching contract as {@see add()}.
     *
     * @param  array<string, int|float>  $values  series key => value
     */
    public function set(array $values): void
    {
        if ($values === []) {
            return;
        }

        try {
            $cache = $this->repository();
            $this->register(array_keys($values));

            foreach ($values as $series => $value) {
                $cache->put(self::KEY_PREFIX.$series, (int) round($value), self::COUNTER_TTL);
            }
        } catch (Throwable $exception) {
            MetricsRecorder::warn('metrics: could not persist gauges', $exception);
        }
    }

    /**
     * Everything recorded so far.
     *
     * @return array<string, int> series key => value
     */
    public function snapshot(): array
    {
        try {
            $series = $this->series();

            if ($series === []) {
                return [];
            }

            $cache = $this->repository();
            $out = [];

            // Chunked: `many()` becomes one `WHERE key IN (…)` on the database
            // store, and SQLite caps a statement at 999 bound parameters.
            foreach (array_chunk($series, 250) as $chunk) {
                $keys = array_map(fn (string $s): string => self::KEY_PREFIX.$s, $chunk);

                foreach ($cache->many($keys) as $key => $value) {
                    if ($value !== null) {
                        $out[substr((string) $key, strlen(self::KEY_PREFIX))] = (int) $value;
                    }
                }
            }

            return $out;
        } catch (Throwable $exception) {
            MetricsRecorder::warn('metrics: could not read counters', $exception);

            return [];
        }
    }

    /** Drops every counter and the registry. Used by tests and by operators. */
    public function reset(): void
    {
        try {
            $cache = $this->repository();

            foreach ($this->series() as $series) {
                $cache->forget(self::KEY_PREFIX.$series);
            }

            $cache->forget(self::REGISTRY_KEY);
        } catch (Throwable) {
            // Nothing to do — a reset that fails leaves stale counters, which
            // is strictly better than an exception out of an admin action.
        }

        $this->known = [];
        $this->knownRefreshedAt = 0.0;
    }

    /** @return list<string> */
    public function series(): array
    {
        $raw = $this->repository()->get(self::REGISTRY_KEY);

        return is_array($raw) ? array_values(array_filter($raw, 'is_string')) : [];
    }

    /**
     * Adds unseen series to the registry. Costs nothing once the process has
     * warmed up: `$this->known` short-circuits every subsequent call.
     *
     * @param  list<string>  $series
     */
    private function register(array $series): void
    {
        if (microtime(true) - $this->knownRefreshedAt > self::REGISTRY_MEMO_TTL) {
            $this->known = array_fill_keys($this->series(), true);
            $this->knownRefreshedAt = microtime(true);
        }

        $missing = array_values(array_diff($series, array_keys($this->known)));

        if ($missing === []) {
            return;
        }

        $write = function () use ($missing): void {
            $merged = array_values(array_unique([...$this->series(), ...$missing]));
            $this->repository()->put(self::REGISTRY_KEY, $merged, self::COUNTER_TTL);
            $this->known = array_fill_keys($merged, true);
        };

        if ($this->repository()->getStore() instanceof LockProvider) {
            // `get()` answers false when the lock was NOT acquired — another
            // process is registering right now, so this one simply retries on
            // its next flush rather than racing it.
            $this->repository()->lock('md:m:__series.lock', 5)->get($write);

            return;
        }

        $write();
    }

    private function repository(): Repository
    {
        if ($this->repository === null) {
            $store = config('mad-dash.observability.metrics.store');
            $this->repository = $store === null || $store === ''
                ? Cache::store()
                : Cache::store((string) $store);
        }

        return $this->repository;
    }
}
