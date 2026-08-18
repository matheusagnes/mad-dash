<?php

namespace App\Services\Dashboards;

/**
 * Shape-tolerant accessors for the dashboard layout document.
 *
 * The document has TWO historical shapes and both must keep working forever:
 *
 *   legacy (pre-tabs)  a bare LIST of layout items: `[{widget, x, y, w, h}, …]`
 *   current            `{tabs: [{id, title}], items: [{kind, …, tabId?}, …]}`
 *
 * Rows written before tabs existed are NEVER rewritten by a migration — they
 * keep the legacy shape until the next draft save, which normalizes them
 * through LayoutSanitizer. Published version SNAPSHOTS are immutable, so the
 * legacy shape survives in history indefinitely; every reader therefore goes
 * through here instead of assuming a shape.
 *
 * `tabs: []` (the normalized form of a legacy document) means ONE implicit tab
 * and no tab bar — items carry no tabId and belong to it by definition.
 */
final class LayoutDoc
{
    /** True for the current `{tabs, items}` shape. */
    public static function isDoc(mixed $layout): bool
    {
        return is_array($layout) && ! array_is_list($layout) && (isset($layout['items']) || isset($layout['tabs']));
    }

    /**
     * Every layout item, whatever the stored shape.
     *
     * @return list<array<string, mixed>>
     */
    public static function items(mixed $layout): array
    {
        if (! is_array($layout)) {
            return [];
        }

        $items = self::isDoc($layout)
            ? (is_array($layout['items'] ?? null) ? $layout['items'] : [])
            : (array_is_list($layout) ? $layout : []);

        return array_values(array_filter($items, is_array(...)));
    }

    /**
     * Declared tabs (empty for a legacy document = one implicit tab).
     *
     * @return list<array{id: string, title: string, icon?: string}>
     */
    public static function tabs(mixed $layout): array
    {
        if (! self::isDoc($layout) || ! is_array($layout['tabs'] ?? null)) {
            return [];
        }

        return array_values(array_filter($layout['tabs'], is_array(...)));
    }

    /**
     * The ONE shape every client is served, whatever the row's age.
     *
     * Storage keeps both shapes forever (a legacy row is not rewritten until
     * its next draft save, and a published snapshot is immutable), but that is
     * a storage concern: an API that answers a bare list to one caller and a
     * document to the next makes every reader implement this function, and
     * every reader that forgets ships a bug. Normalizing on READ costs nothing
     * — a legacy list IS `{tabs: [], items: [...]}` by definition, so no
     * information is added, removed or reinterpreted — and it leaves the
     * stored bytes, the publish content hash and the rollback path untouched,
     * because all three read the column, never this.
     *
     * @return array{tabs: list<array{id: string, title: string, icon?: string}>, items: list<array<string, mixed>>}
     */
    public static function normalize(mixed $layout): array
    {
        return ['tabs' => self::tabs($layout), 'items' => self::items($layout)];
    }

    /**
     * Only the widget items — text/heading cards reference no widget and must
     * never reach widget existence checks, snapshots or render resolution.
     *
     * @return list<array<string, mixed>>
     */
    public static function widgetItems(mixed $layout): array
    {
        return array_values(array_filter(
            self::items($layout),
            fn (array $item): bool => ($item['kind'] ?? 'widget') === 'widget',
        ));
    }

    /**
     * Rebuild the document with new items, PRESERVING the input shape. Writers
     * that bypass the sanitizer (widget deletion pruning drafts) must not
     * silently upgrade a legacy document — that would change the content hash
     * of an untouched dashboard.
     *
     * @param  list<array<string, mixed>>  $items
     * @return array<string, mixed>|list<array<string, mixed>>
     */
    public static function withItems(mixed $layout, array $items): array
    {
        if (! self::isDoc($layout)) {
            return array_values($items);
        }

        $doc = $layout;
        $doc['items'] = array_values($items);

        return $doc;
    }
}
