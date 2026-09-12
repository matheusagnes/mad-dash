<?php

use App\Services\Observability\MetricsCatalog;
use App\Services\Observability\MetricsSeries;
use App\Services\Observability\MetricsStore;
use Illuminate\Contracts\Console\Kernel;
use Illuminate\Support\Facades\Cache;

// Explicitly opt into the disposable review instance. This stamps only two
// synthetic metrics, restores their prior values, and never runs product tasks.
if (getenv('APP_ENV') !== 'testing' || getenv('DB_DATABASE') !== '/data/mad-dash-monitoring-app.sqlite'
    || getenv('MD_PROCESS_ACTIVITY_REVIEW') !== '1') {
    throw new RuntimeException('Isolated process activity review required.');
}
require '/app/vendor/autoload.php';
$app = require '/app/bootstrap/app.php';
$app->make(Kernel::class)->bootstrap();
$backup = '/tmp/process-activity-review.json';
$store = app(MetricsStore::class);
$keys = [MetricsSeries::key(MetricsCatalog::SCHEDULER_TICK), MetricsSeries::key(MetricsCatalog::WORKER_LOOP, ['queue' => 'default'])];
if (($argv[1] ?? '') === 'prepare') {
    $before = $store->snapshot();
    $handle = fopen($backup, 'x');
    if ($handle === false) {
        throw new RuntimeException('Restore the previous review first.');
    }
    fwrite($handle, json_encode(array_intersect_key($before, array_flip($keys)), JSON_THROW_ON_ERROR));
    fclose($handle);
    $store->set([$keys[0] => time(), $keys[1] => time() - 1200]);
    echo json_encode(['synthetic' => true, 'productJobsExecuted' => 0]).PHP_EOL;
} elseif (($argv[1] ?? '') === 'restore') {
    $before = json_decode(file_get_contents($backup), true, flags: JSON_THROW_ON_ERROR);
    $cache = Cache::store(config('mad-dash.observability.metrics.store') ?: config('cache.default'));
    foreach ($keys as $key) {
        if (array_key_exists($key, $before)) {
            $cache->put('md:m:'.$key, $before[$key], 315360000);
        } else {
            $cache->forget('md:m:'.$key);
        }
    }
    foreach ($keys as $key) {
        if (($store->snapshot()[$key] ?? null) !== ($before[$key] ?? null)) {
            throw new RuntimeException('Metric restoration failed.');
        }
    }
    unlink($backup);
    echo json_encode(['restored' => true]).PHP_EOL;
} else {
    throw new RuntimeException('Expected prepare or restore.');
}
