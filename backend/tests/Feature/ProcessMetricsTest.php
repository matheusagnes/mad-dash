<?php

namespace Tests\Feature;

use App\Services\Observability\MetricsCatalog;
use App\Services\Observability\MetricsExporter;
use App\Services\Observability\MetricsRecorder;
use App\Services\Observability\MetricsSeries;
use App\Services\Observability\MetricsStore;
use Illuminate\Console\Events\ScheduledBackgroundTaskFinished;
use Illuminate\Console\Events\ScheduledTaskFinished;
use Illuminate\Console\Scheduling\Schedule;
use Illuminate\Contracts\Console\Kernel;
use Illuminate\Queue\Events\Looping;
use Illuminate\Support\Facades\Artisan;
use Illuminate\Support\Facades\Event;
use Tests\ClientDatabaseTestCase;

class ProcessMetricsTest extends ClientDatabaseTestCase
{
    protected function setUp(): void
    {
        parent::setUp();
        config(['mad-dash.observability.metrics.enabled' => true, 'mad-dash.observability.metrics.queues' => 'default,reports', 'queue.default' => 'database']);
        app(MetricsRecorder::class)->forgetEnabled();
        app(MetricsStore::class)->reset();
    }

    public function test_a_real_empty_scheduler_tick_records_activity_without_claiming_task_completion(): void
    {
        // Replace this test application's schedule, never execute the product's jobs.
        $this->app->instance(Schedule::class, new Schedule('UTC'));
        // Laravel skips the Symfony event bridge in APP_ENV=testing.
        $kernel = app(Kernel::class);
        $kernel->rerouteSymfonyCommandEvents();
        $kernel->setArtisan(null);
        $this->assertSame(0, Artisan::call('schedule:run'));
        $snapshot = app(MetricsStore::class)->snapshot();
        $this->assertArrayHasKey(MetricsSeries::key(MetricsCatalog::SCHEDULER_TICK), $snapshot);
        $this->assertSame([], array_filter(array_keys($snapshot), fn ($key) => str_starts_with($key, MetricsCatalog::SCHEDULER_LAST_RUN)));
        $this->assertStringContainsString('# TYPE '.MetricsCatalog::SCHEDULER_TICK.' gauge', app(MetricsExporter::class)->render());
    }

    public function test_background_dispatch_is_not_completion_and_a_failed_exit_is_counted(): void
    {
        $task = (new Schedule('UTC'))->command('mad-dash:check-alerts')->runInBackground();
        Event::dispatch(new ScheduledTaskFinished($task, 0.02));
        $labels = ['command' => 'check-alerts'];
        $snapshot = app(MetricsStore::class)->snapshot();
        $this->assertArrayHasKey(MetricsSeries::key(MetricsCatalog::SCHEDULER_DISPATCH, $labels), $snapshot);
        $this->assertArrayNotHasKey(MetricsSeries::key(MetricsCatalog::SCHEDULER_LAST_RUN, $labels), $snapshot);
        $this->assertArrayNotHasKey(MetricsSeries::key(MetricsCatalog::SCHEDULER_FAILURES, $labels), $snapshot);
        $task->exitCode = 1;
        Event::dispatch(new ScheduledBackgroundTaskFinished($task));
        $snapshot = app(MetricsStore::class)->snapshot();
        $this->assertArrayHasKey(MetricsSeries::key(MetricsCatalog::SCHEDULER_LAST_RUN, $labels), $snapshot);
        $this->assertSame(1, $snapshot[MetricsSeries::key(MetricsCatalog::SCHEDULER_FAILURES, $labels)]);
        $task->exitCode = 0;
        Event::dispatch(new ScheduledBackgroundTaskFinished($task));
        $this->assertSame(1, app(MetricsStore::class)->snapshot()[MetricsSeries::key(MetricsCatalog::SCHEDULER_FAILURES, $labels)]);
    }

    public function test_foreground_completion_preserves_duration_and_terminal_timestamp(): void
    {
        $task = (new Schedule('UTC'))->command('mad-dash:check-alerts');
        $task->exitCode = 0;
        Event::dispatch(new ScheduledTaskFinished($task, 1.25));
        $snapshot = app(MetricsStore::class)->snapshot();
        $labels = ['command' => 'check-alerts'];
        $this->assertArrayHasKey(MetricsSeries::key(MetricsCatalog::SCHEDULER_LAST_RUN, $labels), $snapshot);
        $this->assertSame(1250, $snapshot[MetricsSeries::key(MetricsCatalog::SCHEDULER_DURATION, $labels)]);
    }

    public function test_idle_worker_loops_use_only_configured_queues_and_default_connection(): void
    {
        Event::dispatch(new Looping('other-connection', 'default'));
        Event::dispatch(new Looping('database', 'private-customer-queue'));
        $this->assertSame([], app(MetricsStore::class)->snapshot());
        Event::dispatch(new Looping('database', 'default,reports,private-customer-queue'));
        $snapshot = app(MetricsStore::class)->snapshot();
        foreach (['default', 'reports'] as $queue) {
            $this->assertArrayHasKey(MetricsSeries::key(MetricsCatalog::WORKER_LOOP, ['queue' => $queue]), $snapshot);
        }
        $this->assertCount(2, $snapshot);
        $this->assertFalse(app(MetricsRecorder::class)->recordWorkerLoop('database', 'default,reports'));
        $this->assertStringNotContainsString('private-customer-queue', app(MetricsExporter::class)->render());
    }

    public function test_disabled_metrics_and_inline_queue_do_not_invent_worker_activity(): void
    {
        config(['queue.default' => 'sync']);
        Event::dispatch(new Looping('sync', 'default'));
        $this->assertSame([], app(MetricsStore::class)->snapshot());
        config(['mad-dash.observability.metrics.enabled' => false, 'queue.default' => 'database']);
        app(MetricsRecorder::class)->forgetEnabled();
        Event::dispatch(new Looping('database', 'default'));
        app(MetricsRecorder::class)->recordSchedulerTick();
        app(MetricsRecorder::class)->flush();
        $this->assertSame([], app(MetricsStore::class)->snapshot());
    }

    public function test_metrics_store_failure_does_not_interrupt_the_worker_event_chain(): void
    {
        $this->mock(MetricsStore::class, function ($mock): void {
            $mock->shouldReceive('add')->once()->with([]);
            $mock->shouldReceive('set')->once()->andThrow(new \RuntimeException('test cache unavailable'));
        });
        $this->app->forgetInstance(MetricsRecorder::class);
        $continued = false;
        Event::listen(Looping::class, function () use (&$continued): void {
            $continued = true;
        });
        Event::dispatch(new Looping('database', 'default'));
        $this->assertTrue($continued);
    }
}
