<?php

namespace App\Services\Query;

use App\Models\DashboardCacheStat;
use App\Services\Observability\ExceptionSummary;
use App\Services\Usage\UsageRecorder;
use Carbon\CarbonImmutable;
use Illuminate\Contracts\Foundation\Application;
use Illuminate\Database\Eloquent\Builder;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Log;
use Throwable;

/**
 * Cache health capture: hit / miss / wall time per dashboard, per day.
 *
 * Same contract as {@see UsageRecorder}, for the same
 * reason: this sits on the RENDER HOT PATH, so `record()` does no I/O at all.
 * It adds into an in-memory bucket keyed by (organization, dashboard, day) and
 * registers ONE terminating callback; every database touch happens in
 * {@see flush()}, after the response has already gone out, wrapped so a
 * failure degrades to a log line instead of a 500 on a page the user already
 * received.
 *
 * The in-request aggregation is the point, not an optimization: opening a
 * dashboard fires one render per visible cell, so a single page view would
 * otherwise be sixty writes. Buffered, it is ONE upsert — and the same
 * flush-then-clear discipline makes the callback idempotent on a long-lived
 * worker, which is why the binding is a SINGLETON (see AppServiceProvider).
 *
 * Sampling is deliberately absent. `usage.sample_renders` exists because a
 * usage event is a ROW per render; here a million renders still write one row
 * per dashboard per day, and a sampled hit rate would be a worse number for no
 * saving.
 */
class CacheStatsRecorder
{
    /** @var array<string, array{organization_id: int, dashboard_id: int, day: string, hits: int, misses: int, render_ms: int}> */
    private array $pending = [];

    private bool $hooked = false;

    public function __construct(private readonly Application $app) {}

    /**
     * Queue one cell render. Never throws, never blocks.
     *
     * Renders with no dashboard (a standalone widget, a preview) are dropped:
     * the metric this feeds is per dashboard, and a bucket with nothing to
     * attribute the work to would only dilute it.
     *
     * @param  string  $cache  'hit' | 'miss', straight from the render meta
     * @param  int  $renderMs  pipeline wall time, cache lookup included
     */
    public function record(?int $organizationId, ?int $dashboardId, string $cache, int $renderMs): void
    {
        try {
            if (! self::enabled() || $organizationId === null || $dashboardId === null) {
                return;
            }

            $day = CarbonImmutable::now()->toDateString();
            $key = $organizationId.':'.$dashboardId.':'.$day;

            $bucket = $this->pending[$key] ?? [
                'organization_id' => $organizationId,
                'dashboard_id' => $dashboardId,
                'day' => $day,
                'hits' => 0,
                'misses' => 0,
                'render_ms' => 0,
            ];

            $bucket[$cache === 'hit' ? 'hits' : 'misses']++;
            $bucket['render_ms'] += max(0, $renderMs);

            $this->pending[$key] = $bucket;
            $this->hook();
        } catch (Throwable $exception) {
            // Belt and braces: instrumentation must never reach the response.
            self::warn('cache stats: could not queue counter', $exception);
        }
    }

    /**
     * Write every buffered bucket. Called after the response; public so a test
     * (or a console tick) can drain deterministically.
     */
    public function flush(): void
    {
        if ($this->pending === []) {
            return;
        }

        // Take the buffer BEFORE writing: a throw mid-loop must not leave
        // counters queued for a re-run that would double-count them.
        $buckets = $this->pending;
        $this->pending = [];

        foreach ($buckets as $bucket) {
            try {
                $this->increment($bucket);
            } catch (Throwable $exception) {
                self::warn('cache stats: could not record counter', $exception, [
                    'dashboard_id' => $bucket['dashboard_id'],
                ]);
            }
        }
    }

    /** Capture rides the usage master switch — one knob, not two. */
    public static function enabled(): bool
    {
        return (bool) config('mad-dash.usage.enabled', true);
    }

    /**
     * Add into the day bucket, creating it if this is the day's first render.
     *
     * An UPDATE-then-INSERT rather than an upsert with raw increments: the
     * four engines mad-dash runs its own schema on spell "add to the existing
     * value" differently in an upsert clause, while `increment()` on a matched
     * row is portable. The INSERT is guarded by a unique index, so two workers
     * racing on a dashboard's first render of the day end with one row and no
     * lost count — the loser's insert fails, it retries the update, and the
     * counter lands.
     *
     * @param  array{organization_id: int, dashboard_id: int, day: string, hits: int, misses: int, render_ms: int}  $bucket
     */
    private function increment(array $bucket): void
    {
        $matched = $this->query($bucket)->update([
            'hits' => DB::raw('hits + '.(int) $bucket['hits']),
            'misses' => DB::raw('misses + '.(int) $bucket['misses']),
            'render_ms' => DB::raw('render_ms + '.(int) $bucket['render_ms']),
            'updated_at' => now(),
        ]);

        if ($matched > 0) {
            return;
        }

        try {
            DashboardCacheStat::query()->withoutGlobalScope('organization')->create($bucket);
        } catch (Throwable) {
            // Lost the insert race — the row exists now, so add into it.
            $this->query($bucket)->update([
                'hits' => DB::raw('hits + '.(int) $bucket['hits']),
                'misses' => DB::raw('misses + '.(int) $bucket['misses']),
                'render_ms' => DB::raw('render_ms + '.(int) $bucket['render_ms']),
                'updated_at' => now(),
            ]);
        }
    }

    /** @param array<string, mixed> $bucket */
    private function query(array $bucket): Builder
    {
        return DashboardCacheStat::query()
            ->withoutGlobalScope('organization')
            ->where('organization_id', $bucket['organization_id'])
            ->where('dashboard_id', $bucket['dashboard_id'])
            ->where('day', $bucket['day']);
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

    /** @param array<string, mixed> $context */
    private static function warn(string $message, Throwable $exception, array $context = []): void
    {
        try {
            // The exception CLASS and its SQLSTATE, never the message: the
            // failure here is an upsert, and a QueryException's message is the
            // statement WITH its bindings interpolated. The class separates
            // "database down" from "bad payload" and the SQLSTATE names the
            // driver error — everything this warning has ever needed.
            Log::warning($message, $context + ExceptionSummary::context($exception));
        } catch (Throwable) {
            // If even logging is broken the response has already shipped.
        }
    }
}
