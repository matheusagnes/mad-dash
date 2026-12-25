<?php

/*
 * 1. Replays every recorded engine case from its JSON alone and compares.
 * 2. Compiles every recorded query for all seven engines, not just the one its
 *    test used, into SqlBuilder.engines.jsonl.
 *
 *   php tests/Contract/engine-check.php <MD_ENGINE_DIR>
 *
 * Exits 1 when a case does not reproduce.
 */

use App\Services\Semantic\SqlBuilder;
use Illuminate\Contracts\Console\Kernel;
use Tests\Support\EngineCodec;
use Tests\Support\EngineRecorder;

require __DIR__.'/../../vendor/autoload.php';
$app = require __DIR__.'/../../bootstrap/app.php';
$app->make(Kernel::class)->bootstrap();

const ENGINES = ['mysql', 'pgsql', 'sqlite', 'sqlsrv', 'clickhouse', 'bigquery', 'snowflake'];

$directory = ($argv[1] ?? exit("usage: engine-check.php <directory>\n")).'/engine';
$defaults = config('mad-dash');

/** Runs one call under the case's settings; returns what the recorder would have written. */
$run = static function (Closure $call, array $config) use ($defaults): array {
    config(['mad-dash' => $defaults]);
    foreach ($config as $key => $value) {
        config(["mad-dash.$key" => $value]);
    }

    try {
        return ['out' => EngineCodec::encode($call())];
    } catch (Throwable $e) {
        return ['error' => EngineCodec::error($e)];
    }
};

$read = static function (string $file): iterable {
    foreach (new SplFileObject($file) as $line) {
        if (trim($line) !== '') {
            yield json_decode($line, true, flags: JSON_THROW_ON_ERROR);
        }
    }
};
$json = static fn (mixed $value): string => json_encode($value, EngineCodec::JSON);

$cases = 0;
$failures = [];

foreach (EngineRecorder::RECORDED as $class => $methods) {
    foreach ($methods as $method) {
        $file = $directory.'/'.class_basename($class).'.'.$method.'.jsonl';

        if (! is_file($file)) {
            $failures[] = class_basename($class).".$method was never called";

            continue;
        }

        foreach ($read($file) as $number => $case) {
            $cases++;
            $actual = $run(static function () use ($class, $method, $case) {
                $target = (new ReflectionMethod($class, $method))->isStatic() ? $class
                    : new $class(...(isset($case['engine']) ? [$case['engine']] : []));

                $arguments = $case['in'];

                // Raw SQL is only valid under the engine it was written for.
                if (isset($arguments['dataset']['$dataset'], $arguments['engine'])) {
                    $dataset = EngineCodec::dataset($arguments['dataset'], $arguments['engine']);
                }

                return [$target, $method](...array_replace(
                    array_map(EngineCodec::decode(...), $arguments),
                    isset($dataset) ? ['dataset' => $dataset] : [],
                ));
            }, $case['config'] ?? []);
            // Through JSON once more, so both sides carry the same precision.
            $actual = json_decode($json($actual), true);

            $expected = array_intersect_key($case, ['out' => 1, 'error' => 1]);

            if ($json($actual) !== $json($expected)) {
                $failures[] = sprintf("%s.%s #%d\n  - %s\n  + %s", class_basename($class), $method, $number + 1,
                    substr($json($expected), 0, 300), substr($json($actual), 0, 300));
            }
        }
    }
}

$queries = [];

foreach ($read($directory.'/SqlBuilder.build.jsonl') as $case) {
    unset($case['in']['engine'], $case['in']['serverVersion'], $case['out'], $case['error'], $case['now']);
    $queries[sha1($json($case))] = $case;
}

$output = fopen($directory.'/SqlBuilder.engines.jsonl', 'w');
$compiled = array_fill_keys(ENGINES, 0);

foreach ($queries as $case) {
    if (isset($case['in']['timezone'])) {
        $case['now'] = gmdate('Y-m-d\TH:i:s\Z');
    }

    foreach (ENGINES as $engine) {
        $case['engines'][$engine] = $run(static function () use ($case, $engine) {
            $arguments = $case['in'];
            $dataset = EngineCodec::dataset($arguments['dataset'], $engine);
            unset($arguments['dataset']);

            return (new SqlBuilder)->build($dataset, ...array_map(EngineCodec::decode(...), $arguments), engine: $engine);
        }, $case['config'] ?? []);
        $compiled[$engine] += isset($case['engines'][$engine]['out']) ? 1 : 0;
    }
    fwrite($output, $json($case)."\n");
}

echo implode("\n", array_slice($failures, 0, 40)), $failures === [] ? '' : "\n";
printf("%d of %d engine cases reproduce\n", $cases - count($failures), $cases);
printf("%d queries for %d engines; compiled: %s\n", count($queries), count(ENGINES), http_build_query($compiled, '', ', '));
exit($failures === [] ? 0 : 1);
