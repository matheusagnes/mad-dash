<?php

namespace App\Services\Dashboards;

use App\Services\Semantic\FilterCompiler;
use App\Support\CssColor;

/**
 * Defensive normalization of the two client-authored dashboard documents.
 * Both methods are pure and total: any input array comes out well-formed,
 * malformed entries are silently dropped (drafts must never 500 on garbage),
 * numeric fields are clamped, and hard caps bound the payload. Persisted json
 * therefore always has a trusted shape.
 *
 * `sanitize()` additionally MIGRATES: the legacy tab-less layout (a bare list
 * of items) is accepted and returned in the current `{tabs, items}` shape —
 * see LayoutDoc for why both shapes stay readable forever.
 */
class LayoutSanitizer
{
    public const MAX_LAYOUT_ITEMS = 60;

    public const MAX_FILTERS = 20;

    public const MAX_OPTIONS = 100;

    public const MAX_OPTIONS_SOURCE_LIMIT = 200;

    public const MAX_TABS = 10;

    public const MAX_TAB_TITLE = 60;

    public const MAX_TEXT_LENGTH = 4000;

    public const MAX_TEXT_TITLE = 120;

    public const FILTER_TYPES = ['text', 'number', 'date', 'date_range', 'select', 'boolean'];

    public const BINDING_TARGETS = ['field', 'param', 'ignore'];

    public const ITEM_KINDS = ['widget', 'text'];

    /**
     * The only icons a tab may carry. MIRROR of
     * frontend/src/shared/icons/tab-icons.ts::TAB_ICONS — same names, same
     * order; a parity test fails the build if the two drift.
     *
     * Curated, not open: each name needs hand-copied SVG path data on the
     * client, and bounding the set here keeps a hostile layout_json from
     * smuggling an arbitrary string into an <svg> name lookup.
     */
    public const TAB_ICONS = [
        'layout-dashboard', 'trending-up', 'shopping-cart', 'store',
        'users', 'user-check', 'handshake', 'wallet', 'banknote', 'percent',
        'target', 'package', 'truck', 'map-pin', 'building', 'briefcase',
        'calendar', 'clock', 'chart-pie', 'chart-bar', 'chart-line',
        'table', 'star', 'flag',
    ];

    public const TEXT_VARIANTS = ['text', 'heading', 'callout'];

    /**
     * Tones a `callout` text card may carry. Deliberately the SAME vocabulary
     * as the block contract's CalloutIntent (shared/blocks/types.ts) — one tone
     * language spans blocks and layout, so the renderer is literally the same
     * component in both cases.
     */
    public const TEXT_TONES = ['info', 'pos', 'warn', 'neg'];

    /** Lowercase Crockford-ish ulid as produced by HasUlid. */
    private const ULID_REGEX = '/^[0-9a-z]{26}$/';

    /** Filter keys, binding keys, field/param identifiers. */
    private const IDENTIFIER_REGEX = '/^[A-Za-z_][A-Za-z0-9_]*$/';

    /** Client-minted ids for tabs and text cards (never a ulid — the client owns them). */
    private const CLIENT_ID_REGEX = '/^[A-Za-z0-9_-]{1,64}$/';

    /**
     * The layout DOCUMENT. Accepts both shapes and always returns the current
     * one (see LayoutDoc): a bare list of items is read as a legacy, tab-less
     * document and normalized to `{tabs: [], items: [...]}` — `tabs: []` means
     * one implicit tab, so nothing about the drawing changes.
     *
     * Items:
     *  - `kind: 'widget'` (the default when absent — backward compatibility)
     *    `{widget: ulid, x: 0-11, y: >=0, w: 1-12, h: 1-40, tabId?,
     *      bindings?: {filterKey: {target: field|param|ignore, field?, op?, param?}},
     *      style?: {accent?, variant?, spark?, columns?, hideTitle?}}`.
     *    Duplicate widget entries keep the FIRST occurrence. `style` is the
     *    per-PLACEMENT presentation override (see sanitizeCardStyle); it is
     *    applied client-side and is emitted only when non-empty.
     *  - `kind: 'text'`
     *    `{id, x, y, w, h, tabId?, text: markdown (<= MAX_TEXT_LENGTH),
     *      variant: text|heading|callout}`, plus `tone` (defaulted to `info`)
     *    and an optional `title` when — and ONLY when — the variant is
     *    `callout`. Duplicate ids keep the FIRST occurrence; text cards carry
     *    NO widget.
     *
     * A `tabId` that names no declared tab is dropped (the item falls back to
     * the first tab) — an unknown tab must never make an item invisible.
     *
     * @param  array<int|string, mixed>  $layout
     * @return array{tabs: list<array{id: string, title: string, icon?: string}>, items: list<array<string, mixed>>}
     */
    public function sanitize(array $layout): array
    {
        $tabs = $this->sanitizeTabs(LayoutDoc::tabs($layout));
        $tabIds = array_column($tabs, 'id');

        $out = [];
        $seenWidgets = [];
        $seenIds = [];

        foreach (LayoutDoc::items($layout) as $item) {
            $kind = $item['kind'] ?? 'widget';
            if (! in_array($kind, self::ITEM_KINDS, true)) {
                continue;
            }

            $clean = $kind === 'text'
                ? $this->sanitizeTextItem($item, $seenIds)
                : $this->sanitizeWidgetItem($item, $seenWidgets);

            if ($clean === null) {
                continue;
            }

            $tabId = $item['tabId'] ?? null;
            if (is_string($tabId) && in_array($tabId, $tabIds, true)) {
                $clean['tabId'] = $tabId;
            }

            $out[] = $clean;

            if (count($out) >= self::MAX_LAYOUT_ITEMS) {
                break;
            }
        }

        return ['tabs' => $tabs, 'items' => $out];
    }

    /**
     * @param  array<string, mixed>  $item
     * @param  array<string, true>  $seen
     * @return array<string, mixed>|null
     */
    private function sanitizeWidgetItem(array $item, array &$seen): ?array
    {
        $widget = $item['widget'] ?? null;
        if (! is_string($widget) || preg_match(self::ULID_REGEX, strtolower($widget)) !== 1) {
            return null;
        }

        $widget = strtolower($widget);
        if (isset($seen[$widget])) {
            return null;
        }
        $seen[$widget] = true;

        $clean = ['widget' => $widget] + $this->geometry($item);

        $bindings = $this->sanitizeBindings($item['bindings'] ?? null);
        if ($bindings !== []) {
            $clean['bindings'] = $bindings;
        }

        $style = $this->sanitizeCardStyle($item['style'] ?? null);
        if ($style !== []) {
            $clean['style'] = $style;
        }

        return $clean;
    }

    /**
     * Per-PLACEMENT presentation override — a CLOSED whitelist of
     * presentation-only keys (mirror of shared/blocks/card-style.ts). It lets
     * one widget appear in five colors across a KPI row without cloning the
     * widget five times, while everything that belongs to the METRIC
     * (format/invert/unit/…) stays in spec.display.style, where alerts and CSV
     * can see it.
     *
     * Returning [] when nothing survives is LOAD-BEARING: the caller only
     * writes the key when non-empty, and Json::canonical feeds the version
     * content hash — a `style: {}` on every item would move the hash of every
     * dashboard on its next save and light up a false "unpublished changes".
     *
     * @return array<string, mixed>
     */
    private function sanitizeCardStyle(mixed $style): array
    {
        if (! is_array($style) || array_is_list($style)) {
            return [];
        }

        $clean = [];

        if (($accent = CssColor::sanitize($style['accent'] ?? null)) !== null) {
            $clean['accent'] = $accent;
        }
        // The block contract owns the variant/spark enums; here we only bound
        // the shape so nothing arbitrary reaches a class name.
        if (in_array($style['variant'] ?? null, ['kpi', 'boxed'], true)) {
            $clean['variant'] = $style['variant'];
        }
        if (in_array($style['spark'] ?? null, ['line', 'area', 'none'], true)) {
            $clean['spark'] = $style['spark'];
        }
        if (is_numeric($style['columns'] ?? null)) {
            $clean['columns'] = max(1, min(6, (int) $style['columns']));
        }
        if (array_key_exists('hideTitle', $style)) {
            // Only when PRESENT: writing a default false would move the hash of
            // every dashboard that has any other override.
            $clean['hideTitle'] = $style['hideTitle'] === true;
        }

        return $clean;
    }

    /**
     * @param  array<string, mixed>  $item
     * @param  array<string, true>  $seen
     * @return array<string, mixed>|null
     */
    private function sanitizeTextItem(array $item, array &$seen): ?array
    {
        $id = $item['id'] ?? null;
        if (! is_string($id) || preg_match(self::CLIENT_ID_REGEX, $id) !== 1) {
            return null;
        }
        if (isset($seen[$id])) {
            return null;
        }

        $text = $item['text'] ?? '';
        if (! is_string($text)) {
            return null;
        }

        $seen[$id] = true;

        $variant = $item['variant'] ?? 'text';
        if (! in_array($variant, self::TEXT_VARIANTS, true)) {
            $variant = 'text';
        }

        $clean = [
            'kind' => 'text',
            'id' => $id,
            'text' => mb_substr($text, 0, self::MAX_TEXT_LENGTH),
            'variant' => $variant,
        ];

        // `tone`/`title` are callout-only: keeping them out of the array for
        // the other variants keeps documents minimal and, more importantly,
        // keeps the canonical content hash of existing dashboards still.
        if ($variant === 'callout') {
            $tone = $item['tone'] ?? null;
            $clean['tone'] = in_array($tone, self::TEXT_TONES, true) ? $tone : 'info';

            $title = $item['title'] ?? null;
            if (is_string($title) && trim($title) !== '') {
                $clean['title'] = mb_substr($title, 0, self::MAX_TEXT_TITLE);
            }
        }

        return $clean + $this->geometry($item);
    }

    /**
     * @param  array<string, mixed>  $item
     * @return array{x: int, y: int, w: int, h: int}
     */
    private function geometry(array $item): array
    {
        return [
            'x' => max(0, min(11, (int) ($item['x'] ?? 0))),
            'y' => max(0, (int) ($item['y'] ?? 0)),
            'w' => max(1, min(12, (int) ($item['w'] ?? 4))),
            'h' => max(1, min(40, (int) ($item['h'] ?? 4))),
        ];
    }

    /**
     * Tab definitions: `{id, title}`. Invalid or duplicate ids are dropped
     * (first occurrence wins); titles are trimmed and capped.
     *
     * @param  list<array<string, mixed>>  $tabs
     * @return list<array{id: string, title: string, icon?: string}>
     */
    private function sanitizeTabs(array $tabs): array
    {
        $out = [];
        $seen = [];

        foreach ($tabs as $tab) {
            $id = $tab['id'] ?? null;
            if (! is_string($id) || preg_match(self::CLIENT_ID_REGEX, $id) !== 1 || isset($seen[$id])) {
                continue;
            }
            $seen[$id] = true;

            $title = is_string($tab['title'] ?? null) ? trim($tab['title']) : '';

            $clean = ['id' => $id, 'title' => mb_substr($title, 0, self::MAX_TAB_TITLE)];

            // Off the allowlist → the key is OMITTED, never defaulted, so a
            // pre-icon tab round-trips byte-identical and its dashboard's
            // content hash does not move.
            if (in_array($tab['icon'] ?? null, self::TAB_ICONS, true)) {
                $clean['icon'] = $tab['icon'];
            }

            $out[] = $clean;

            if (count($out) >= self::MAX_TABS) {
                break;
            }
        }

        return $out;
    }

    /**
     * Filter definition: {key, label, type, multiple?, options?, optionsSource?,
     * default?, required?}. Items with an invalid key or type are dropped;
     * duplicate keys keep the FIRST occurrence.
     *
     * @param  array<int|string, mixed>  $filters
     * @return list<array<string, mixed>>
     */
    public function sanitizeFilters(array $filters): array
    {
        $out = [];
        $seen = [];

        foreach ($filters as $filter) {
            if (! is_array($filter)) {
                continue;
            }

            $key = $filter['key'] ?? null;
            if (! is_string($key) || preg_match(self::IDENTIFIER_REGEX, $key) !== 1) {
                continue;
            }
            if (isset($seen[$key])) {
                continue;
            }

            // Missing type defaults to text; an explicitly bad type is malformed.
            $type = $filter['type'] ?? 'text';
            if (! in_array($type, self::FILTER_TYPES, true)) {
                continue;
            }

            $seen[$key] = true;

            $label = is_string($filter['label'] ?? null) ? trim($filter['label']) : '';

            $clean = [
                'key' => $key,
                'label' => $label !== '' ? $label : $key,
                'type' => $type,
            ];

            if (array_key_exists('multiple', $filter)) {
                $clean['multiple'] = (bool) $filter['multiple'];
            }

            $options = $this->sanitizeOptions($filter['options'] ?? null);
            if ($options !== []) {
                $clean['options'] = $options;
            }

            $optionsSource = $this->sanitizeOptionsSource($filter['optionsSource'] ?? null);
            if ($optionsSource !== null) {
                $clean['optionsSource'] = $optionsSource;
            }

            if ($this->isValidDefault($filter['default'] ?? null)) {
                $clean['default'] = $filter['default'];
            }

            if (array_key_exists('required', $filter)) {
                $clean['required'] = (bool) $filter['required'];
            }

            $out[] = $clean;

            if (count($out) >= self::MAX_FILTERS) {
                break;
            }
        }

        return $out;
    }

    /**
     * @return array<string, array<string, string>> filterKey => binding
     */
    private function sanitizeBindings(mixed $bindings): array
    {
        if (! is_array($bindings)) {
            return [];
        }

        $out = [];
        foreach ($bindings as $key => $binding) {
            if (! is_string($key) || preg_match(self::IDENTIFIER_REGEX, $key) !== 1) {
                continue;
            }
            if (! is_array($binding)) {
                continue;
            }

            $target = $binding['target'] ?? null;
            if (! in_array($target, self::BINDING_TARGETS, true)) {
                continue;
            }

            $clean = ['target' => $target];

            if (is_string($binding['field'] ?? null) && preg_match(self::IDENTIFIER_REGEX, $binding['field']) === 1) {
                $clean['field'] = $binding['field'];
            }
            if (is_string($binding['op'] ?? null) && (preg_match('/^[a-z_]{1,32}$/', $binding['op']) === 1 || in_array($binding['op'], FilterCompiler::OPS, true))) {
                $clean['op'] = $binding['op'];
            }
            if (is_string($binding['param'] ?? null) && preg_match(self::IDENTIFIER_REGEX, $binding['param']) === 1) {
                $clean['param'] = $binding['param'];
            }

            $out[$key] = $clean;
        }

        return $out;
    }

    /**
     * Options normalize to {value, label} objects; bare scalars become both.
     * Duplicate values keep the first occurrence.
     *
     * @return list<array{value: string, label: string}>
     */
    private function sanitizeOptions(mixed $options): array
    {
        if (! is_array($options)) {
            return [];
        }

        $out = [];
        $seen = [];
        foreach ($options as $option) {
            if (is_scalar($option)) {
                $value = (string) $option;
                $label = $value;
            } elseif (is_array($option) && is_scalar($option['value'] ?? null)) {
                $value = (string) $option['value'];
                $label = is_scalar($option['label'] ?? null) && (string) $option['label'] !== ''
                    ? (string) $option['label']
                    : $value;
            } else {
                continue;
            }

            if ($value === '' || isset($seen[$value])) {
                continue;
            }
            $seen[$value] = true;

            $out[] = ['value' => $value, 'label' => $label];

            if (count($out) >= self::MAX_OPTIONS) {
                break;
            }
        }

        return $out;
    }

    /**
     * @return array{dataset: string, field: string, limit: int}|null
     */
    private function sanitizeOptionsSource(mixed $source): ?array
    {
        if (! is_array($source)) {
            return null;
        }

        $dataset = $source['dataset'] ?? null;
        $field = $source['field'] ?? null;

        if (! is_string($dataset) || preg_match(self::ULID_REGEX, strtolower($dataset)) !== 1) {
            return null;
        }
        if (! is_string($field) || preg_match(self::IDENTIFIER_REGEX, $field) !== 1) {
            return null;
        }

        $limit = (int) ($source['limit'] ?? self::MAX_OPTIONS_SOURCE_LIMIT);

        return [
            'dataset' => strtolower($dataset),
            'field' => $field,
            'limit' => max(1, min(self::MAX_OPTIONS_SOURCE_LIMIT, $limit)),
        ];
    }

    /** Defaults may be a scalar or a flat list of scalars (multi-select). */
    private function isValidDefault(mixed $default): bool
    {
        if (is_scalar($default)) {
            return true;
        }

        if (is_array($default) && array_is_list($default) && $default !== []) {
            foreach ($default as $value) {
                if (! is_scalar($value)) {
                    return false;
                }
            }

            return true;
        }

        return false;
    }
}
