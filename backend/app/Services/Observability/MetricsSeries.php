<?php

namespace App\Services\Observability;

/**
 * Series key encoding — the one string that identifies a metric + its labels
 * everywhere between the recorder and the exporter.
 *
 * Shape: `name|k1=v1,k2=v2` with labels sorted by name, so the same series
 * always produces the same key no matter what order the caller passed. Label
 * values are sanitized to `[A-Za-z0-9_.:+-]`, which keeps the key usable as a
 * cache key on every driver (memcached rejects spaces and control bytes) and
 * makes the Prometheus rendering a pure string join with no escaping to get
 * wrong.
 */
final class MetricsSeries
{
    /** @param array<string, string|int|float> $labels */
    public static function key(string $name, array $labels = []): string
    {
        if ($labels === []) {
            return $name.'|';
        }

        ksort($labels);

        $parts = [];

        foreach ($labels as $label => $value) {
            $parts[] = self::sanitize((string) $label).'='.self::sanitize((string) $value);
        }

        return $name.'|'.implode(',', $parts);
    }

    /**
     * Inverse of {@see key()}.
     *
     * @return array{0: string, 1: array<string, string>} [name, labels]
     */
    public static function parse(string $key): array
    {
        $pipe = strpos($key, '|');

        if ($pipe === false) {
            return [$key, []];
        }

        $name = substr($key, 0, $pipe);
        $tail = substr($key, $pipe + 1);

        if ($tail === '') {
            return [$name, []];
        }

        $labels = [];

        foreach (explode(',', $tail) as $pair) {
            $equals = strpos($pair, '=');

            if ($equals !== false) {
                $labels[substr($pair, 0, $equals)] = substr($pair, $equals + 1);
            }
        }

        return [$name, $labels];
    }

    /**
     * Bucket boundaries as Prometheus writes them: `0.005`, `1`, `10` — the
     * `le` label is compared as a STRING by some tooling, so the same float
     * must always render identically.
     */
    public static function bucketLabel(float $bucket): string
    {
        $formatted = rtrim(rtrim(number_format($bucket, 3, '.', ''), '0'), '.');

        return $formatted === '' ? '0' : $formatted;
    }

    private static function sanitize(string $value): string
    {
        $clean = preg_replace('/[^A-Za-z0-9_.:+-]/', '_', $value) ?? '';

        return $clean === '' ? 'unknown' : substr($clean, 0, 64);
    }
}
