<?php

namespace App\Services\Semantic\Code;

/**
 * Document vs document, described in the vocabulary a reviewer thinks in:
 * "3 fields added, 1 metric changed", not a JSON patch.
 *
 * Both sides are CANONICAL documents — the stored model rendered through
 * {@see ModelFormat::toDocument()} and the incoming file rendered the same way
 * after passing the validator. Normalizing both before comparing is what makes
 * "unchanged" trustworthy: a file that spells a default explicitly, or orders
 * its keys differently, is correctly reported as no change at all.
 *
 * Collections are keyed by the identity that survives a reorder (a field by
 * its name, a join by the aliases it connects) so moving a field up the file
 * is not reported as "removed then added".
 *
 * The base SELECT of a SQL model is compared but its text never leaves this
 * class — the section is called `statement` and carries no value.
 */
final class ModelDiff
{
    /** Scalar sections, in report order. */
    private const SCALARS = ['name', 'description', 'source', 'collection', 'status', 'base', 'primary'];

    /** Keyed collections: section => the key that identifies an entry. */
    private const COLLECTIONS = [
        'tables' => 'alias',
        'joins' => null,      // keyed by "left→right"
        'fields' => 'name',
        'metrics' => 'name',
        'params' => 'name',
    ];

    /**
     * @return list<array{section: string, added?: list<string>, removed?: list<string>, changed?: list<string>}>
     */
    public static function between(array $current, array $incoming): array
    {
        $changes = [];

        foreach (self::SCALARS as $section) {
            if (($current[$section] ?? null) !== ($incoming[$section] ?? null)) {
                $changes[] = ['section' => $section];
            }
        }

        // The statement itself is never echoed — only the fact that it moved.
        if (($current['sql'] ?? null) !== ($incoming['sql'] ?? null)) {
            $changes[] = ['section' => 'statement'];
        }

        foreach (self::COLLECTIONS as $section => $key) {
            $delta = self::collection(
                self::index($current[$section] ?? [], $key),
                self::index($incoming[$section] ?? [], $key),
            );
            if ($delta !== []) {
                $changes[] = ['section' => $section] + $delta;
            }
        }

        if (($current['materialization'] ?? null) !== ($incoming['materialization'] ?? null)) {
            $changes[] = ['section' => 'materialization'];
        }

        return $changes;
    }

    /**
     * @param  array<string, array>  $current
     * @param  array<string, array>  $incoming
     * @return array{added?: list<string>, removed?: list<string>, changed?: list<string>}
     */
    private static function collection(array $current, array $incoming): array
    {
        $added = array_values(array_diff(array_keys($incoming), array_keys($current)));
        $removed = array_values(array_diff(array_keys($current), array_keys($incoming)));

        $changed = [];
        foreach ($incoming as $name => $entry) {
            if (array_key_exists($name, $current) && $current[$name] !== $entry) {
                $changed[] = (string) $name;
            }
        }

        // Order matters too (it drives the column order of a preview), but it
        // is not attributable to one entry — report it against the section.
        $reordered = $added === [] && $removed === []
            && array_keys($current) !== array_keys($incoming);

        return array_filter([
            'added' => $added,
            'removed' => $removed,
            'changed' => $reordered && $changed === [] ? ['(order)'] : $changed,
        ], fn (array $list): bool => $list !== []);
    }

    /** @return array<string, array> */
    private static function index(mixed $entries, ?string $key): array
    {
        if (! is_array($entries)) {
            return [];
        }

        $indexed = [];
        foreach ($entries as $i => $entry) {
            if (! is_array($entry)) {
                continue;
            }
            $indexed[self::identity($entry, $key, $i)] = $entry;
        }

        return $indexed;
    }

    private static function identity(array $entry, ?string $key, int|string $position): string
    {
        if ($key !== null && is_string($entry[$key] ?? null)) {
            return $entry[$key];
        }

        if (is_string($entry['left'] ?? null) && is_string($entry['right'] ?? null)) {
            return $entry['left'].'→'.$entry['right'];
        }

        return '#'.$position;
    }
}
