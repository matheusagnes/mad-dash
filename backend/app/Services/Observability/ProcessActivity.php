<?php

namespace App\Services\Observability;

use Carbon\CarbonImmutable;

/** A read-only snapshot of recorded activity, not a dependency or delivery probe. */
final class ProcessActivity
{
    public function __construct(private readonly MetricsStore $store, private readonly RecoveryStatus $recovery) {}

    public function snapshot(): array
    {
        $now = CarbonImmutable::now();
        $series = $this->store->snapshot();
        $workersRequired = config('queue.default') !== 'sync';

        return [
            'observedAt' => $now->toIso8601String(),
            'recovery' => $this->recovery->snapshot($now),
            'scheduler' => $this->signal($series[MetricsSeries::key(MetricsCatalog::SCHEDULER_TICK)] ?? null, $now, 300),
            'workersRequired' => $workersRequired,
            'workers' => $workersRequired ? array_map(fn (string $queue): array => [
                'queue' => $queue,
                ...$this->signal($series[MetricsSeries::key(MetricsCatalog::WORKER_LOOP, ['queue' => $queue])] ?? null, $now, 600),
            ], MetricsCatalog::queues(config('mad-dash.observability.metrics.queues', 'default'))) : [],
        ];
    }

    private function signal(mixed $timestamp, CarbonImmutable $now, int $threshold): array
    {
        $valid = is_int($timestamp) && $timestamp > 0 && $timestamp <= $now->getTimestamp();

        return [
            'state' => ! $valid ? 'unknown' : ($now->getTimestamp() - $timestamp > $threshold ? 'stale' : 'recent'),
            'lastSeenAt' => $valid ? CarbonImmutable::createFromTimestampUTC($timestamp)->toIso8601String() : null,
            'thresholdSeconds' => $threshold,
        ];
    }
}
