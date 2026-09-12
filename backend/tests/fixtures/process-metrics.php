<?php

use App\Services\Observability\MetricsCatalog;
use App\Services\Observability\MetricsRecorder;
use App\Services\Observability\MetricsSeries;
use App\Services\Observability\MetricsStore;
use Illuminate\Console\Scheduling\Schedule;
use Illuminate\Contracts\Console\Kernel;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\DB;

// Run through stdin in the candidate image, against the isolated monitoring DB.
// Never dispatch product jobs, consume an existing queue or reset a metrics store.
if (getenv('APP_ENV') !== 'testing' || getenv('DB_DATABASE') !== '/data/mad-dash-monitoring-app.sqlite') {
    throw new RuntimeException('The isolated monitoring test database is required.');
}

require '/app/vendor/autoload.php';
$app = require '/app/bootstrap/app.php';
$kernel = $app->make(Kernel::class);
$kernel->bootstrap();
$queue = 'codex-heartbeat-'.bin2hex(random_bytes(6));
config(['mad-dash.observability.metrics.enabled' => true, 'mad-dash.observability.metrics.store' => 'database',
    'mad-dash.observability.metrics.queues' => $queue, 'queue.default' => 'database']);
$app->forgetInstance(MetricsStore::class);
$app->forgetInstance(MetricsRecorder::class);
$store = app(MetricsStore::class);
$cache = Cache::store('database');
$keys = [
    MetricsSeries::key(MetricsCatalog::SCHEDULER_TICK),
    MetricsSeries::key(MetricsCatalog::WORKER_LOOP, ['queue' => $queue]),
];
$before = $store->snapshot();
$started = time();
try {
    // Laravel omits this normal CLI event bridge while APP_ENV=testing.
    $kernel->rerouteSymfonyCommandEvents();
    $kernel->setArtisan(null);
    $app->instance(Schedule::class, new Schedule('UTC'));
    $schedulerExit = $kernel->call('schedule:run');
    $workerExit = $kernel->call('queue:work', ['connection' => 'database', '--queue' => $queue,
        '--stop-when-empty' => true, '--sleep' => 1, '--max-time' => 5]);
    $after = $store->snapshot();
    foreach ($keys as $key) {
        if (! isset($after[$key]) || $after[$key] < $started || $after[$key] > time()) {
            throw new RuntimeException('Missing fresh process signal.');
        }
    }
    $remaining = DB::table('jobs')->where('queue', $queue)->count();
    if ($schedulerExit !== 0 || $workerExit !== 0 || $remaining !== 0) {
        throw new RuntimeException('Process fixture did not finish cleanly.');
    }
    echo json_encode(['schedulerExit' => $schedulerExit, 'workerExit' => $workerExit,
        'emptySchedule' => true, 'emptyQueue' => true, 'schedulerTimestamp' => $after[$keys[0]],
        'workerTimestamp' => $after[$keys[1]], 'productJobsExecuted' => 0], JSON_PRETTY_PRINT).PHP_EOL;
} finally {
    // Restore only these two values; other counters and process signals are preserved.
    foreach ($keys as $key) {
        if (array_key_exists($key, $before)) {
            $cache->put('md:m:'.$key, $before[$key], 315360000);
        } else {
            $cache->forget('md:m:'.$key);
        }
    }
}
