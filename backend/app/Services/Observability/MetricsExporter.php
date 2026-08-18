<?php

namespace App\Services\Observability;

use Illuminate\Support\Facades\Queue;
use Throwable;

/**
 * Renders the store into the Prometheus text exposition format (0.0.4).
 *
 * WHY NO LIBRARY. The two mature PHP clients (promphp/prometheus_client_php,
 * the OpenTelemetry SDK) both bring a storage abstraction — APCu, Redis,
 * their own serialization — that duplicates what Laravel's cache already
 * gives us, and drag in five to fifteen transitive packages for a feature
 * that is off by default on most installs. The exposition format is a
 * documented, stable, line-oriented text format; producing it is ~100 lines
 * and one round of tests, and it keeps `composer.json` unchanged. That trade
 * is the whole reason this file exists — see docs/self-hosting.md.
 *
 * Two kinds of number end up here:
 *  - CUMULATIVE values, accumulated by {@see MetricsRecorder} after each
 *    response and read straight out of the cache;
 *  - LIVE gauges (queue depth, failed jobs), which have no meaningful
 *    "accumulate" semantics and are therefore read at scrape time. They are
 *    the only I/O this class performs, they run on the metrics endpoint (not
 *    on any user-facing path), and each one is wrapped so a broken queue
 *    connection costs a metric, not the scrape.
 */
class MetricsExporter
{
    public function __construct(private readonly MetricsStore $store) {}

    public function render(): string
    {
        $samples = $this->samples();
        $definitions = MetricsCatalog::definitions();

        $families = [];

        foreach ($samples as [$family, $name, $labels, $value]) {
            $families[$family][] = [$name, $labels, $value];
        }

        ksort($families);

        $lines = [];

        foreach ($families as $family => $rows) {
            $meta = $definitions[$family] ?? ['type' => 'untyped', 'help' => ''];

            if ($meta['help'] !== '') {
                $lines[] = '# HELP '.$family.' '.$meta['help'];
            }

            $lines[] = '# TYPE '.$family.' '.$meta['type'];

            usort($rows, fn (array $a, array $b): int => [$a[0], $this->bucketOrder($a[1])] <=> [$b[0], $this->bucketOrder($b[1])]);

            foreach ($rows as [$name, $labels, $value]) {
                $lines[] = $this->sample($name, $labels, $value);
            }
        }

        return implode("\n", $lines)."\n";
    }

    /**
     * @return list<array{0: string, 1: string, 2: array<string, string>, 3: float}>
     *                                                                               [family, sample name, labels, value]
     */
    private function samples(): array
    {
        $out = [];

        foreach ($this->store->snapshot() as $key => $value) {
            [$name, $labels] = MetricsSeries::parse($key);

            // Histogram sums are stored in microseconds so every driver's
            // integer `increment()` stays usable — convert back here.
            if (str_ends_with($name, '_sum_us')) {
                // `<family>_sum_us` → family `<family>`, sample `<family>_sum`.
                $out[] = [substr($name, 0, -7), substr($name, 0, -3), $labels, $value / 1_000_000];

                continue;
            }

            // Scheduler durations are stored in milliseconds for the same reason.
            if ($name === MetricsCatalog::SCHEDULER_DURATION) {
                $out[] = [$name, $name, $labels, $value / 1000];

                continue;
            }

            $out[] = [$this->family($name), $name, $labels, (float) $value];
        }

        foreach ($this->liveGauges() as [$name, $labels, $value]) {
            $out[] = [$name, $name, $labels, $value];
        }

        return $out;
    }

    /**
     * Gauges with no history: reading them is the only way to know them.
     *
     * @return list<array{0: string, 1: array<string, string>, 2: float}>
     */
    private function liveGauges(): array
    {
        $gauges = [[
            MetricsCatalog::BUILD_INFO,
            ['version' => (string) config('app.version', 'dev'), 'php' => PHP_VERSION],
            1.0,
        ]];

        foreach ($this->queues() as $queue) {
            try {
                $gauges[] = [MetricsCatalog::QUEUE_PENDING, ['queue' => $queue], (float) Queue::size($queue)];
            } catch (Throwable $exception) {
                MetricsRecorder::warn('metrics: queue depth unavailable', $exception);
            }
        }

        try {
            $failer = app('queue.failer');
            $gauges[] = [MetricsCatalog::QUEUE_FAILED, [], (float) count($failer->all())];
        } catch (Throwable $exception) {
            MetricsRecorder::warn('metrics: failed job count unavailable', $exception);
        }

        return $gauges;
    }

    /** @return list<string> */
    private function queues(): array
    {
        $configured = config('mad-dash.observability.metrics.queues', ['default']);

        if (is_string($configured)) {
            $configured = array_map(trim(...), explode(',', $configured));
        }

        $queues = array_values(array_filter(array_map(strval(...), (array) $configured)));

        return $queues === [] ? ['default'] : $queues;
    }

    /** Histogram/summary suffixes belong to the parent metric family. */
    private function family(string $name): string
    {
        foreach (['_bucket', '_count', '_sum'] as $suffix) {
            if (str_ends_with($name, $suffix)) {
                return substr($name, 0, -strlen($suffix));
            }
        }

        return $name;
    }

    /** Buckets read best ascending, with `+Inf` last. */
    private function bucketOrder(array $labels): float
    {
        $le = $labels['le'] ?? null;

        if ($le === null) {
            return -1.0;
        }

        return $le === '+Inf' ? PHP_FLOAT_MAX : (float) $le;
    }

    /** @param array<string, string> $labels */
    private function sample(string $name, array $labels, float $value): string
    {
        $rendered = '';

        if ($labels !== []) {
            $pairs = [];

            foreach ($labels as $label => $labelValue) {
                $pairs[] = $label.'="'.str_replace(['\\', '"', "\n"], ['\\\\', '\"', '\n'], $labelValue).'"';
            }

            $rendered = '{'.implode(',', $pairs).'}';
        }

        // Integers stay integers; fractions get six decimals and no
        // scientific notation, which some scrapers still mis-parse.
        $formatted = $value === floor($value) && abs($value) < 1e15
            ? (string) (int) $value
            : rtrim(rtrim(number_format($value, 6, '.', ''), '0'), '.');

        return $name.$rendered.' '.$formatted;
    }
}
