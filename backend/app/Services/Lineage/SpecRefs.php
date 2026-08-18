<?php

namespace App\Services\Lineage;

/**
 * Reads the field/metric NAMES a stored widget spec references.
 *
 * This is a passive reader of already-persisted JSON: it never validates,
 * compiles or rewrites a spec (App\Services\Semantic and
 * App\Services\Widgets\WidgetSpecValidator own that), and it tolerates every
 * shape those containers legitimately accept — a ref may be a bare string or
 * an object with `field` / `metric` / `ref`.
 *
 * It returns names only. Deciding whether a name is a field or a metric is the
 * caller's job (it holds the dataset definition); a name that matches neither
 * is dropped rather than guessed at, so a spec that drifted out of sync with
 * its dataset can never invent a lineage node.
 *
 *   model → spec.query.{dimensions, metrics, filters, orderBy}
 *   pivot → spec.pivot.{rows, cols, values, filters}  (+ spec.query is ignored)
 *   sql   → nothing (a sql widget has no semantic refs at all)
 */
final class SpecRefs
{
    /** Bound on how much of one spec is walked — specs are small by design. */
    private const MAX_REFS = 200;

    /**
     * @param  array<string, mixed>  $spec
     * @return list<string> distinct ref names, in first-seen order
     */
    public static function of(array $spec, string $kind): array
    {
        $container = match ($kind) {
            'model' => $spec['query'] ?? null,
            'pivot' => $spec['pivot'] ?? null,
            default => null,
        };

        if (! is_array($container)) {
            return [];
        }

        $refs = [];

        foreach (['dimensions', 'metrics', 'rows', 'cols', 'values', 'filters', 'orderBy'] as $key) {
            $entries = $container[$key] ?? null;
            if (! is_array($entries)) {
                continue;
            }

            foreach ($entries as $entry) {
                foreach (self::names($entry) as $name) {
                    if (count($refs) >= self::MAX_REFS) {
                        return array_keys($refs);
                    }
                    $refs[$name] = true;
                }
            }
        }

        return array_keys($refs);
    }

    /**
     * Every name one axis/filter/order entry can carry.
     *
     * @return list<string>
     */
    private static function names(mixed $entry): array
    {
        if (is_string($entry)) {
            return $entry === '' ? [] : [$entry];
        }

        if (! is_array($entry)) {
            return [];
        }

        $names = [];
        foreach (['field', 'metric', 'ref'] as $key) {
            $value = $entry[$key] ?? null;
            if (is_string($value) && $value !== '') {
                $names[] = $value;
            }
        }

        return $names;
    }
}
