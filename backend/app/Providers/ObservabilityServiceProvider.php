<?php

namespace App\Providers;

use App\Models\DataSource;
use App\Models\QueryRun;
use App\Services\Observability\ClientQueryWatcher;
use App\Services\Observability\MetricsRecorder;
use App\Services\Observability\MetricsStore;
use App\Services\Observability\RenderWatcher;
use App\Services\Observability\RequestContext;
use App\Services\Observability\Tracer;
use Illuminate\Console\Events\ScheduledBackgroundTaskFinished;
use Illuminate\Console\Events\ScheduledTaskFailed;
use Illuminate\Console\Events\ScheduledTaskFinished;
use Illuminate\Queue\Events\JobFailed;
use Illuminate\Queue\Events\JobProcessed;
use Illuminate\Queue\Events\JobProcessing;
use Illuminate\Support\Facades\Event;
use Illuminate\Support\ServiceProvider;
use Throwable;

/**
 * Wires the observability layer without any of it being reachable from a
 * business call site.
 *
 * EVERYTHING IS A SINGLETON, and for the same reason the usage and cache-stat
 * recorders are: their buffers must survive until `terminating()`, which runs
 * after scoped bindings have been torn down. The price is per-request state
 * on a long-lived worker, paid off by the explicit `begin()`/`reset()` that
 * every entry point calls.
 *
 * EVERYTHING ELSE HANGS OFF EVENTS the framework already fires — model
 * `retrieved`/`created`, queue job lifecycle, scheduled task lifecycle. No
 * service in `app/Services` had to learn about metrics for this to work,
 * which is what keeps the instrumentation removable and the domain code
 * readable. The single exception is one call in `WidgetRenderer`, because a
 * widget render is the product's defining unit of work and there is no event
 * that describes it.
 *
 * Registration is unconditional but the work is not: with
 * `MD_METRICS_ENABLED=false` (the default) every listener falls through a
 * boolean and nothing is allocated.
 */
class ObservabilityServiceProvider extends ServiceProvider
{
    public function register(): void
    {
        $this->app->singleton(MetricsStore::class);
        $this->app->singleton(MetricsRecorder::class);
        $this->app->singleton(RequestContext::class);
        $this->app->singleton(Tracer::class);
        $this->app->singleton(ClientQueryWatcher::class);
        // Resolved once per rendered cell — a singleton keeps that a hash
        // lookup instead of sixty reflection passes per dashboard page.
        $this->app->singleton(RenderWatcher::class);
    }

    public function boot(): void
    {
        $this->watchClientQueries();
        $this->watchQueue();
        $this->watchScheduler();
    }

    /**
     * Client-database executions, derived from the audit rows QueryRunner
     * already writes — see {@see ClientQueryWatcher} for why this is free.
     */
    private function watchClientQueries(): void
    {
        DataSource::retrieved(function (DataSource $dataSource): void {
            $this->guard(fn () => $this->app->make(ClientQueryWatcher::class)->rememberEngine($dataSource));
        });

        QueryRun::created(function (QueryRun $run): void {
            $this->guard(fn () => $this->app->make(ClientQueryWatcher::class)->record($run));
        });
    }

    private function watchQueue(): void
    {
        Event::listen(function (JobProcessing $event): void {
            $this->guard(function (): void {
                // A worker is a long-lived process: each job is its own unit
                // of work and needs its own correlation id, or an operator
                // reading the log cannot tell two jobs apart.
                $this->app->make(RequestContext::class)->begin(null, RequestContext::SOURCE_QUEUE);
                $this->app->make(Tracer::class)->reset();
            });
        });

        Event::listen(function (JobProcessed $event): void {
            $this->guard(fn () => $this->app->make(MetricsRecorder::class)->recordJob('processed'));
        });

        Event::listen(function (JobFailed $event): void {
            $this->guard(fn () => $this->app->make(MetricsRecorder::class)->recordJob('failed'));
        });
    }

    /**
     * Scheduler heartbeat. The gauges answer the question that actually bites
     * self-hosters: "are my digests going out?" A missing cron entry is
     * invisible in every other signal — nothing errors, work simply never
     * happens — so `time() - mad_dash_scheduler_last_run_timestamp_seconds`
     * is the alert that catches it.
     */
    private function watchScheduler(): void
    {
        // Foreground tasks report their real runtime here. Every mad-dash
        // schedule entry uses `runInBackground()`, for which this fires right
        // after the child is SPAWNED — so it is the "dispatched at" stamp.
        Event::listen(function (ScheduledTaskFinished $event): void {
            $this->stamp($event->task->command ?? '', (float) $event->runtime, failed: false);
        });

        // …and this is the one that fires when the background child actually
        // finished. No runtime is carried, so only the timestamp moves.
        Event::listen(function (ScheduledBackgroundTaskFinished $event): void {
            $this->stamp($event->task->command ?? '', null, failed: false);
        });

        Event::listen(function (ScheduledTaskFailed $event): void {
            $this->stamp($event->task->command ?? '', null, failed: true);
        });
    }

    /**
     * Stamp a scheduler gauge and drain immediately: a scheduler tick is a
     * short-lived process that may exit before anything else would flush the
     * buffer, and a gauge that never reaches the store is worse than none.
     */
    private function stamp(string $command, ?float $seconds, bool $failed): void
    {
        $this->guard(function () use ($command, $seconds, $failed): void {
            $recorder = $this->app->make(MetricsRecorder::class);
            $recorder->recordScheduledTask($command, $seconds, $failed);
            $recorder->flush();
        });
    }

    /** Instrumentation is never allowed to break the thing it observes. */
    private function guard(callable $callback): void
    {
        try {
            $callback();
        } catch (Throwable $exception) {
            MetricsRecorder::warn('observability: listener failed', $exception);
        }
    }
}
