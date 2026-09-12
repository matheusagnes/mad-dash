<?php

use Illuminate\Foundation\Inspiring;
use Illuminate\Support\Facades\Artisan;
use Illuminate\Support\Facades\Schedule;

Artisan::command('inspire', function () {
    $this->comment(Inspiring::quote());
})->purpose('Display an inspiring quote');

/*
 * Notifications (M4). Both commands only DISPATCH queued jobs, so the tick is
 * cheap and the delivery work happens on the queue.
 *
 * Every 15 minutes is the resolution of the product: schedules are expressed
 * to the hour, and a quarter-hour tick leaves room for a late worker without
 * ever skipping an occurrence (ScheduleWindow compares against a watermark,
 * not against the tick itself — a missed tick is caught up, never lost).
 *
 * `withoutOverlapping` matters on both: a slow sweep must not stack.
 *
 * Delivery in development needs BOTH processes running:
 *   php artisan schedule:work    php artisan queue:work
 */
Schedule::command('mad-dash:send-subscriptions')
    ->everyFifteenMinutes()
    ->withoutOverlapping()
    ->runInBackground();

Schedule::command('mad-dash:check-alerts')
    ->everyFifteenMinutes()
    ->withoutOverlapping()
    ->runInBackground();

/*
 * Schema freshness (M5). Also a pure dispatcher — introspecting a customer
 * database belongs on the queue, never in the scheduler process.
 *
 * Every six hours, against a 24h cache TTL (mad-dash.schema.ttl_hours): the
 * sweep refills rows well before they expire, so the interactive read path
 * almost never has to introspect and the model builder opens instantly. The
 * expiry remains the correctness backstop if the scheduler is not running at
 * all — a self-hoster without `schedule:work` still gets day-fresh schemas.
 */
Schedule::command('mad-dash:sync-schemas')
    ->everySixHours()
    ->withoutOverlapping()
    ->runInBackground();

/*
 * Usage retention (M6). `usage_events` is the one table that grows with
 * traffic rather than with content, so it needs a sweeper or a busy install
 * accumulates rows forever.
 *
 * Daily is the right cadence: the window is measured in days
 * (mad-dash.usage.retention_days, 90 by default), so running more often would
 * only re-scan an index to delete nothing. The command chunks its deletes, so
 * a first run against a year of backlog stays interruptible — and
 * `withoutOverlapping` makes sure tomorrow's tick cannot start on top of it.
 */
Schedule::command('mad-dash:prune-usage')
    ->daily()
    ->withoutOverlapping()
    ->runInBackground();

/*
 * Cache warm-up (M7). Pure dispatcher, like the notification sweeps: it finds
 * the published dashboards whose cache policy is `scheduled` and whose
 * occurrence has passed, and queues one job each. Rendering every cell of a
 * dashboard belongs on the queue, never in the scheduler process.
 *
 * Every 15 minutes for the same reason subscriptions run at that cadence:
 * schedules are expressed to the hour, and a quarter-hour tick leaves room for
 * a late worker without ever skipping an occurrence (the watermark is
 * `dashboards.cache_warmed_at`, compared by ScheduleWindow — a missed tick is
 * caught up, never lost).
 */
Schedule::command('mad-dash:warm-cache')
    ->everyFifteenMinutes()
    ->withoutOverlapping()
    ->runInBackground();

/*
 * Dataset materialization (M7). This one WORKS IN PROCESS rather than
 * dispatching, because a refresh is a single query plus a single bulk write —
 * one unit of work per dataset, no fan-out — and the documented default stack
 * has no queue worker running. Its bounds (materialize.max_datasets,
 * materialize.budget_s) are what keep that safe; `withoutOverlapping` makes
 * sure a long run is never started on top of itself.
 *
 * Hourly, against schedules expressed to the hour: anything finer would only
 * re-evaluate watermarks that cannot have moved.
 */
Schedule::command('mad-dash:materialize-datasets')
    ->hourly()
    ->withoutOverlapping()
    ->runInBackground();

/*
 * Pre-aggregations (rollups). Same cadence, same in-process reasoning and the
 * same kind of bounds (materialize.rollup_max, materialize.rollup_budget_s) as
 * the materialization sweep above — a rollup is one aggregate query plus one
 * small bulk write. Separate command and separate lock so a long
 * materialization never delays the (much cheaper) rollup refreshes, which are
 * what most dashboards actually read.
 */
Schedule::command('mad-dash:refresh-rollups')
    ->hourly()
    ->withoutOverlapping()
    ->runInBackground();

/*
 * Query-audit retention. `query_runs` is the OTHER traffic-shaped table — one
 * row per execution against a client database — and it went unswept for as
 * long as nothing read it. Same cadence and same reasoning as the usage sweep
 * above (mad-dash.query_runs.retention_days, 90 by default).
 */
Schedule::command('mad-dash:prune-query-runs')
    ->daily()
    ->withoutOverlapping()
    ->runInBackground();

/*
 * Trash retention. This is the command that makes a soft delete eventually
 * mean a real one: everything deleted longer ago than
 * mad-dash.trash.retention_days (30 by default) is force-deleted, together
 * with the managed CSV-upload file behind a removed connection.
 *
 * Daily, at a quiet hour: unlike the two sweeps above it CASCADES (destroying
 * a connection destroys its models and widgets), so it is the one retention
 * job worth keeping away from the working day. Chunked and interruptible all
 * the same.
 */
Schedule::command('mad-dash:prune-trash')
    ->dailyAt('03:20')
    ->withoutOverlapping()
    ->runInBackground();

// Demo authorization expires immediately; this removes retained objects and files.
Schedule::command('mad-dash:prune-demos')->everyFiveMinutes()->withoutOverlapping()->runInBackground();
