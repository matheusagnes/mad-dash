<?php

namespace App\Services\Widgets;

use App\Support\CssColor;

/**
 * BlockValidator — PHP mirror of the frontend runtime validator
 * (frontend/src/shared/blocks/contract/validate.ts). Ported from the
 * reference Mad\Ai\BlockValidator, scoped to the block types the M1
 * BlockBuilder can emit (11 data types + `callout` for empty states) plus
 * `pivot` (M4, emitted by PivotBuilder — mirror of validate.ts::validatePivot:
 * the dense matrix is all-or-nothing, optional totals degrade individually).
 *
 * Validates/normalizes a built block, or returns null when unusable.
 * Invalid items inside arrays are dropped; a block left with no usable item
 * becomes null. The semantics MUST stay identical to the frontend validator
 * (which re-validates every incoming block) — never diverge.
 *
 * Defense in depth: the renderer runs every block through build() before it
 * goes on the wire, so a builder bug yields a clean 422 instead of a block
 * the client silently drops.
 */
final class BlockValidator
{
    private const TONES = ['pos', 'warn', 'neg', 'neutral'];

    /**
     * Presentation descriptor kinds (mirror of the frontend BlockFormat).
     * `url`/`email` are LINK intents rather than number formats — a column
     * carries exactly one presentation hint, so they share the channel and
     * the renderer switches on `kind`.
     */
    private const FORMAT_KINDS = ['number', 'currency', 'percent', 'url', 'email'];

    private const MAX_FORMAT_DECIMALS = 6;

    /** Same default series palette as the frontend (CSS custom properties). */
    private const SERIES_PALETTE = ['var(--c-1)', 'var(--c-2)', 'var(--c-3)', 'var(--c-4)', 'var(--c-5)'];

    /**
     * @param  array<string, mixed>  $input  block input (without 'type')
     * @return array<string, mixed>|null
     */
    public static function build(string $type, array $input): ?array
    {
        switch ($type) {
            case 'kpis':
                $items = [];
                foreach (self::arr($input['items'] ?? null) as $it) {
                    if (! self::isObj($it)) {
                        continue;
                    }
                    $label = self::str($it['label'] ?? null);
                    $value = self::str($it['value'] ?? null);
                    if ($label === null || $value === null) {
                        continue;
                    }
                    $kpi = ['label' => $label, 'value' => $value];
                    self::opt($kpi, 'sub', self::str($it['sub'] ?? null));
                    self::opt($kpi, 'delta', self::str($it['delta'] ?? null));
                    $dir = $it['dir'] ?? null;
                    if ($dir === 'up' || $dir === 'down') {
                        $kpi['dir'] = $dir;
                    }
                    self::opt($kpi, 'tone', self::tone($it['tone'] ?? null));
                    self::opt($kpi, 'format', self::format($it['format'] ?? null));
                    self::opt($kpi, 'info', self::str($it['info'] ?? null));
                    self::opt($kpi, 'color', self::cssColor($it['color'] ?? null));
                    $items[] = $kpi;
                }

                if ($items === []) {
                    return null;
                }

                $block = ['type' => 'kpis', 'items' => $items];
                self::opt($block, 'variant', self::enum($input['variant'] ?? null, ['plain', 'boxed']));
                self::opt($block, 'emptyText', self::str($input['emptyText'] ?? null));
                $cols = self::num($input['columns'] ?? null);
                if ($cols !== null) {
                    $block['columns'] = max(1, min(6, (int) $cols));
                }

                return $block;

            case 'bar':
                $data = self::labelValueList($input['data'] ?? null);
                if (! $data) {
                    return null;
                }
                $block = ['type' => 'bar', 'horizontal' => (($input['horizontal'] ?? null) === true), 'data' => $data];
                self::opt($block, 'title', self::str($input['title'] ?? null));
                self::opt($block, 'unit', self::str($input['unit'] ?? null));
                self::opt($block, 'format', self::format($input['format'] ?? null));

                return $block;

            case 'line':
            case 'area':
                $xLabels = self::strList($input['xLabels'] ?? null);
                $series = [];
                $i = 0;
                foreach (self::arr($input['series'] ?? null) as $s) {
                    if (! self::isObj($s)) {
                        $i++;

                        continue;
                    }
                    $name = self::str($s['name'] ?? null);
                    $points = [];
                    foreach (self::arr($s['points'] ?? null) as $p) {
                        $n = self::num($p);
                        if ($n !== null) {
                            $points[] = $n;
                        }
                    }
                    if ($name === null || ! $points) {
                        $i++;

                        continue;
                    }
                    $serie = [
                        'name' => $name,
                        'color' => self::str($s['color'] ?? null) ?? self::SERIES_PALETTE[$i % count(self::SERIES_PALETTE)],
                        'points' => $points,
                    ];
                    if ($type === 'line') {
                        $serie['dashed'] = (($s['dashed'] ?? null) === true);
                        $serie['area'] = (($s['area'] ?? null) === true);
                    }
                    self::opt($serie, 'format', self::format($s['format'] ?? null));
                    $series[] = $serie;
                    $i++;
                }
                if (! $xLabels || ! $series) {
                    return null;
                }
                $block = ['type' => $type, 'xLabels' => $xLabels, 'series' => $series];
                self::opt($block, 'title', self::str($input['title'] ?? null));
                self::opt($block, 'unit', self::str($input['unit'] ?? null));
                self::opt($block, 'k', self::drillKeyList($input['k'] ?? null, count($xLabels)));

                return $block;

            case 'bars':
                $categories = self::strList($input['categories'] ?? null);
                $series = self::multiSeries($input['series'] ?? null);
                if (! $categories || ! $series) {
                    return null;
                }
                $block = ['type' => 'bars', 'categories' => $categories, 'series' => $series];
                if (($input['stacked'] ?? null) === true) {
                    $block['stacked'] = true;
                }
                if (($input['horizontal'] ?? null) === true) {
                    $block['horizontal'] = true;
                }
                self::opt($block, 'title', self::str($input['title'] ?? null));
                self::opt($block, 'unit', self::str($input['unit'] ?? null));
                self::opt($block, 'k', self::drillKeyList($input['k'] ?? null, count($categories)));

                return $block;

            case 'donut':
                $data = self::labelValueList($input['data'] ?? null);
                if (! $data) {
                    return null;
                }
                $block = ['type' => 'donut', 'data' => $data];
                self::opt($block, 'title', self::str($input['title'] ?? null));
                self::opt($block, 'format', self::format($input['format'] ?? null));
                self::opt($block, 'centerValue', self::str($input['centerValue'] ?? null));
                self::opt($block, 'centerLabel', self::str($input['centerLabel'] ?? null));

                return $block;

            case 'gauge':
                $value = self::num($input['value'] ?? null);
                $max = self::num($input['max'] ?? null);
                if ($value === null || $max === null) {
                    return null;
                }
                $zones = [];
                foreach (self::arr($input['zones'] ?? null) as $z) {
                    if (! self::isObj($z)) {
                        continue;
                    }
                    $upTo = self::num($z['upTo'] ?? null);
                    $t = self::tone($z['tone'] ?? null);
                    if ($upTo === null || $t === null) {
                        continue;
                    }
                    $zones[] = ['upTo' => $upTo, 'tone' => $t];
                }
                $block = ['type' => 'gauge', 'value' => $value, 'max' => $max];
                self::opt($block, 'title', self::str($input['title'] ?? null));
                self::opt($block, 'min', self::num($input['min'] ?? null));
                self::opt($block, 'unit', self::str($input['unit'] ?? null));
                self::opt($block, 'label', self::str($input['label'] ?? null));
                self::opt($block, 'format', self::format($input['format'] ?? null));
                if ($zones) {
                    $block['zones'] = $zones;
                }

                return $block;

            case 'funnel':
                $steps = self::labelValueList($input['steps'] ?? null);
                if (! $steps) {
                    return null;
                }
                $block = ['type' => 'funnel', 'steps' => $steps];
                self::opt($block, 'title', self::str($input['title'] ?? null));
                self::opt($block, 'unit', self::str($input['unit'] ?? null));
                self::opt($block, 'format', self::format($input['format'] ?? null));

                return $block;

            case 'stages':
                $steps = self::stageSteps($input['steps'] ?? null);
                if (! $steps) {
                    return null;
                }
                $block = ['type' => 'stages', 'steps' => $steps];
                self::opt($block, 'title', self::str($input['title'] ?? null));
                self::opt($block, 'unit', self::str($input['unit'] ?? null));
                self::opt($block, 'format', self::format($input['format'] ?? null));
                self::opt($block, 'widthMode', self::enum($input['widthMode'] ?? null, ['ladder', 'value']));

                $indent = self::num($input['indentPct'] ?? null);
                if ($indent !== null) {
                    $block['indentPct'] = max(0, min(20, (int) $indent));
                }

                $annotations = [];
                foreach (self::arr($input['annotations'] ?? null) as $a) {
                    if (! self::isObj($a)) {
                        continue;
                    }
                    $after = self::num($a['after'] ?? null);
                    $kind = self::enum($a['kind'] ?? null, ['ratio', 'pct', 'delta']);
                    $value = self::num($a['value'] ?? null);
                    if ($after === null || $kind === null || $value === null) {
                        continue;
                    }
                    // A dangling annotation would render between the WRONG
                    // bars, so it is dropped — the block still renders.
                    $at = (int) $after;
                    if ($at < 0 || $at > count($steps) - 2) {
                        continue;
                    }
                    $entry = ['after' => $at, 'kind' => $kind, 'value' => $value];
                    self::opt($entry, 'note', self::str($a['note'] ?? null));
                    $dir = $a['dir'] ?? null;
                    if ($dir === 'up' || $dir === 'down') {
                        $entry['dir'] = $dir;
                    }
                    self::opt($entry, 'tone', self::tone($a['tone'] ?? null));
                    self::opt($entry, 'format', self::format($a['format'] ?? null));
                    $annotations[] = $entry;
                }
                if ($annotations !== []) {
                    $block['annotations'] = $annotations;
                }

                return $block;

            case 'table':
                $columns = [];
                foreach (self::arr($input['columns'] ?? null) as $c) {
                    if (! self::isObj($c)) {
                        continue;
                    }
                    $key = self::str($c['key'] ?? null);
                    $label = self::str($c['label'] ?? null);
                    if ($key === null || $label === null) {
                        continue;
                    }
                    $col = ['key' => $key, 'label' => $label];
                    $align = $c['align'] ?? null;
                    if ($align === 'right' || $align === 'left') {
                        $col['align'] = $align;
                    }
                    if (($c['mono'] ?? null) === true) {
                        $col['mono'] = true;
                    }
                    if (($c['strong'] ?? null) === true) {
                        $col['strong'] = true;
                    }
                    if (($c['type'] ?? null) === 'badge') {
                        $col['type'] = 'badge';
                    }
                    // Presentation descriptor: number formats AND the url/email
                    // link intents (one hint per column — see self::format()).
                    self::opt($col, 'format', self::format($c['format'] ?? null));
                    $columns[] = $col;
                }
                if (! $columns) {
                    return null;
                }
                $rows = [];
                foreach (self::arr($input['rows'] ?? null) as $r) {
                    // Mirror of the frontend's isObj filter: an empty PHP array
                    // would encode as JSON `[]` and be dropped there too.
                    if (self::isObj($r)) {
                        $rows[] = $r;
                    }
                }
                $block = ['type' => 'table', 'columns' => $columns, 'rows' => $rows];
                self::opt($block, 'title', self::str($input['title'] ?? null));
                self::opt($block, 'note', self::str($input['note'] ?? null));
                // Drill keys are block-level, aligned with rows (a per-row `k`
                // would collide with a result column of that name).
                self::opt($block, 'k', self::drillKeyList($input['k'] ?? null, count($rows)));

                // Grouping/totals only pass when they reference real columns
                // (the renderer sums and formats client-side).
                $keys = array_column($columns, 'key');
                $groupBy = self::str($input['groupBy'] ?? null);
                if ($groupBy !== null && in_array($groupBy, $keys, true)) {
                    $block['groupBy'] = $groupBy;
                }
                $totals = [];
                foreach (self::arr($input['totals'] ?? null) as $tk) {
                    $tk = self::str($tk);
                    if ($tk !== null && in_array($tk, $keys, true)) {
                        $totals[] = $tk;
                    }
                }
                if ($totals !== []) {
                    $block['totals'] = $totals;
                    // Coercion: a summable cell that arrived as a numeric
                    // string becomes a number, mirroring the frontend.
                    foreach ($block['rows'] as $ri => $row) {
                        foreach ($totals as $tk) {
                            $v = $row[$tk] ?? null;
                            if (is_string($v) && is_numeric($v)) {
                                $block['rows'][$ri][$tk] = $v + 0;
                            }
                        }
                    }
                }
                if (($input['grandTotal'] ?? null) === false) {
                    $block['grandTotal'] = false;
                }

                return $block;

            case 'list':
                $items = [];
                foreach (self::arr($input['items'] ?? null) as $it) {
                    if (! self::isObj($it)) {
                        continue;
                    }
                    $title = self::str($it['title'] ?? null);
                    if ($title === null) {
                        continue;
                    }
                    $item = ['title' => $title];
                    self::opt($item, 'sub', self::str($it['sub'] ?? null));
                    self::opt($item, 'right', self::str($it['right'] ?? null));
                    $badge = self::badge($it['badge'] ?? null);
                    if ($badge !== null) {
                        $item['badge'] = $badge;
                    }
                    $items[] = $item;
                }
                if (! $items) {
                    return null;
                }
                $block = ['type' => 'list', 'items' => $items];
                self::opt($block, 'title', self::str($input['title'] ?? null));

                return $block;

            case 'progress':
                $items = [];
                foreach (self::arr($input['items'] ?? null) as $it) {
                    if (! self::isObj($it)) {
                        continue;
                    }
                    $label = self::str($it['label'] ?? null);
                    $value = self::num($it['value'] ?? null);
                    if ($label === null || $value === null) {
                        continue;
                    }
                    $item = ['label' => $label, 'value' => $value];
                    self::opt($item, 'max', self::num($it['max'] ?? null));
                    self::opt($item, 'sub', self::str($it['sub'] ?? null));
                    self::opt($item, 'tone', self::tone($it['tone'] ?? null));
                    $items[] = $item;
                }
                if (! $items) {
                    return null;
                }
                $block = ['type' => 'progress', 'items' => $items];
                self::opt($block, 'title', self::str($input['title'] ?? null));
                self::opt($block, 'format', self::format($input['format'] ?? null));

                return $block;

            case 'scatter':
                $points = [];
                foreach (self::arr($input['points'] ?? null) as $p) {
                    if (! self::isObj($p)) {
                        continue;
                    }
                    $x = self::num($p['x'] ?? null);
                    $y = self::num($p['y'] ?? null);
                    if ($x === null || $y === null) {
                        continue;
                    }
                    $point = ['x' => $x, 'y' => $y];
                    self::opt($point, 'label', self::str($p['label'] ?? null));
                    self::opt($point, 'size', self::num($p['size'] ?? null));
                    self::opt($point, 'color', self::str($p['color'] ?? null));
                    $points[] = $point;
                }
                if (! $points) {
                    return null;
                }
                $block = ['type' => 'scatter', 'points' => $points];
                self::opt($block, 'title', self::str($input['title'] ?? null));
                self::opt($block, 'xLabel', self::str($input['xLabel'] ?? null));
                self::opt($block, 'yLabel', self::str($input['yLabel'] ?? null));
                self::opt($block, 'pointSize', self::num($input['pointSize'] ?? null));

                return $block;

            case 'combo':
                $categories = self::strList($input['categories'] ?? null);
                $bars = self::multiSeries($input['bars'] ?? null);
                // Lines continue the palette AFTER the bars (mirror of
                // validate.ts) — otherwise the first line would repeat the
                // first bar's color.
                $lines = self::multiSeries($input['lines'] ?? null, 'points', count($bars));
                if (! $categories || ! $bars || ! $lines) {
                    return null;
                }
                $block = [
                    'type' => 'combo',
                    'categories' => $categories,
                    'bars' => $bars,
                    'lines' => $lines,
                    'dualAxis' => (($input['dualAxis'] ?? null) === true),
                ];
                self::opt($block, 'title', self::str($input['title'] ?? null));
                self::opt($block, 'unit', self::str($input['unit'] ?? null));

                return $block;

            case 'trend':
                $value = self::num($input['value'] ?? null);
                if ($value === null) {
                    return null;
                }
                $points = [];
                foreach (self::arr($input['points'] ?? null) as $p) {
                    $n = self::num($p);
                    if ($n !== null) {
                        $points[] = $n;
                    }
                }
                $block = [
                    'type' => 'trend',
                    'value' => $value,
                    'points' => $points,
                    'invert' => (($input['invert'] ?? null) === true),
                ];
                self::opt($block, 'title', self::str($input['title'] ?? null));
                self::opt($block, 'label', self::str($input['label'] ?? null));
                self::opt($block, 'unit', self::str($input['unit'] ?? null));
                self::opt($block, 'format', self::format($input['format'] ?? null));
                self::opt($block, 'previousValue', self::num($input['previousValue'] ?? null));
                self::opt($block, 'deltaPct', self::num($input['deltaPct'] ?? null));
                // Bucket labels only ride along when they align 1:1 with the
                // sparkline points (a shifted label would mislabel a peak).
                $xLabels = self::strList($input['xLabels'] ?? null);
                if ($xLabels !== [] && count($xLabels) === count($points)) {
                    $block['xLabels'] = $xLabels;
                }
                // KPI-card presentation — each degrades on its own, so a bogus
                // accent never costs you the caption.
                self::opt($block, 'info', self::str($input['info'] ?? null));
                self::opt($block, 'caption', self::str($input['caption'] ?? null));
                self::opt($block, 'accent', self::cssColor($input['accent'] ?? null));
                self::opt($block, 'variant', self::enum($input['variant'] ?? null, ['plain', 'kpi']));
                self::opt($block, 'spark', self::enum($input['spark'] ?? null, ['line', 'area', 'none']));

                return $block;

            case 'pivot':
                // Mirror of validate.ts::validatePivot — a misaligned axis or
                // cells shape drops the WHOLE block (partial pivots would
                // render lies); each optional total degrades on its own.
                $rowFields = self::strList($input['rowFields'] ?? null);
                $colFields = self::strList($input['colFields'] ?? null);

                $measures = [];
                foreach (self::arr($input['measures'] ?? null) as $m) {
                    if (! self::isObj($m)) {
                        continue;
                    }
                    $key = self::str($m['key'] ?? null);
                    if ($key === null) {
                        continue;
                    }
                    $measure = ['key' => $key, 'label' => self::str($m['label'] ?? null) ?? $key];
                    self::opt($measure, 'format', self::format($m['format'] ?? null));
                    $measures[] = $measure;
                }
                if (! $measures) {
                    return null;
                }

                $rowHeaders = [];
                foreach (self::arr($input['rowHeaders'] ?? null) as $t) {
                    $tuple = self::strTuple($t, count($rowFields));
                    if ($tuple === null) {
                        return null;
                    }
                    $rowHeaders[] = $tuple;
                }
                if (! $rowHeaders) {
                    return null;
                }

                $colHeaders = [];
                foreach (self::arr($input['colHeaders'] ?? null) as $t) {
                    $tuple = self::strTuple($t, count($colFields));
                    if ($tuple === null) {
                        return null;
                    }
                    $colHeaders[] = $tuple;
                }
                if ($colFields === []) {
                    // Degenerate 0-col pivot: exactly one empty column group.
                    $colHeaders = [[]];
                } elseif (! $colHeaders) {
                    return null;
                }

                $width = count($colHeaders) * count($measures);
                $cells = [];
                foreach (self::arr($input['cells'] ?? null) as $r) {
                    $row = self::cellRow($r, $width);
                    if ($row === null) {
                        return null;
                    }
                    $cells[] = $row;
                }
                if (count($cells) !== count($rowHeaders)) {
                    return null;
                }

                $block = [
                    'type' => 'pivot',
                    'rowFields' => $rowFields,
                    'colFields' => $colFields,
                    'rowHeaders' => $rowHeaders,
                    'colHeaders' => $colHeaders,
                    'measures' => $measures,
                    'cells' => $cells,
                ];
                self::opt($block, 'title', self::str($input['title'] ?? null));

                // Drill key names per axis depth (`as` name, or null for a
                // dimension outside the emit plan) — the header tuples already
                // carry the stringified raw values, so paths + these names are
                // all a click needs. Misaligned tuples are dropped, never fatal.
                self::opt($block, 'kRowKeys', self::keyTuple($input['kRowKeys'] ?? null, count($rowFields)));
                self::opt($block, 'kColKeys', self::keyTuple($input['kColKeys'] ?? null, count($colFields)));

                if (is_array($input['rowTotals'] ?? null) && array_is_list($input['rowTotals'])) {
                    $rowTotals = array_map(
                        fn ($r) => self::cellRow($r, count($measures)),
                        $input['rowTotals'],
                    );
                    if (count($rowTotals) === count($rowHeaders)
                        && ! in_array(null, $rowTotals, true)) {
                        $block['rowTotals'] = $rowTotals;
                    }
                }

                self::opt($block, 'colTotals', self::cellRow($input['colTotals'] ?? null, $width));
                self::opt($block, 'grandTotal', self::cellRow($input['grandTotal'] ?? null, count($measures)));

                $rowSubtotals = [];
                foreach (self::arr($input['rowSubtotals'] ?? null) as $s) {
                    if (! self::isObj($s)) {
                        continue;
                    }
                    $path = self::strList($s['path'] ?? null);
                    if (count($path) < 1 || count($path) >= count($rowFields)) {
                        continue;
                    }
                    $sc = self::cellRow($s['cells'] ?? null, $width);
                    if ($sc === null) {
                        continue;
                    }
                    $subtotal = ['path' => $path, 'cells' => $sc];
                    self::opt($subtotal, 'total', self::cellRow($s['total'] ?? null, count($measures)));
                    $rowSubtotals[] = $subtotal;
                }
                if ($rowSubtotals !== []) {
                    $block['rowSubtotals'] = $rowSubtotals;
                }

                return $block;

            case 'callout':
                $text = self::str($input['text'] ?? null);
                if ($text === null) {
                    return null;
                }
                $block = ['type' => 'callout', 'text' => $text];
                $intent = $input['intent'] ?? null;
                if (in_array($intent, ['info', 'pos', 'warn', 'neg'], true)) {
                    $block['intent'] = $intent;
                }
                self::opt($block, 'title', self::str($input['title'] ?? null));

                return $block;

            default:
                return null;
        }
    }

    /**
     * {label, value, color?, k?} item list (bar.data / donut.data /
     * funnel.steps). Drill keys ride per item so dropping an invalid item
     * never misaligns them.
     *
     * @return list<array{label: string, value: int|float, color?: string, k?: array<string, mixed>}>
     */
    /**
     * stages: {label, value, color?, tone?, format?, k?}.
     *
     * A SEPARATE reader from labelValueList on purpose — steps carry tone and a
     * per-step format, and bar/donut/funnel depend on that helper's exact drop
     * semantics. Mirror of validate.ts's `case 'stages'`.
     *
     * @return list<array<string, mixed>>
     */
    private static function stageSteps(mixed $raw): array
    {
        $out = [];
        foreach (self::arr($raw) as $s) {
            if (! self::isObj($s)) {
                continue;
            }
            $label = self::str($s['label'] ?? null);
            $value = self::num($s['value'] ?? null);
            if ($label === null || $value === null) {
                continue;
            }
            $step = ['label' => $label, 'value' => $value];
            self::opt($step, 'color', self::cssColor($s['color'] ?? null));
            self::opt($step, 'tone', self::tone($s['tone'] ?? null));
            self::opt($step, 'format', self::format($s['format'] ?? null));
            $k = self::drillKeyRecord($s['k'] ?? null);
            if ($k !== []) {
                $step['k'] = $k;
            }
            $out[] = $step;
        }

        return $out;
    }

    private static function labelValueList(mixed $raw): array
    {
        $out = [];
        foreach (self::arr($raw) as $d) {
            if (! self::isObj($d)) {
                continue;
            }
            $label = self::str($d['label'] ?? null);
            $value = self::num($d['value'] ?? null);
            if ($label === null || $value === null) {
                continue;
            }
            $datum = ['label' => $label, 'value' => $value];
            self::opt($datum, 'color', self::str($d['color'] ?? null));
            $k = self::drillKeyRecord($d['k'] ?? null);
            if ($k !== []) {
                $datum['k'] = $k;
            }
            $out[] = $datum;
        }

        return $out;
    }

    /**
     * Multi-value series: [{name, color, values|points: number[]}].
     *
     * @param  string  $key  the value-list key ('values' for bars, 'points' for
     *                       combo lines) — mirrors the contract field names.
     * @param  int  $offset  palette offset, so combo's lines continue AFTER its
     *                       bars instead of repeating their colors.
     * @return list<array<string, mixed>>
     */
    private static function multiSeries(mixed $raw, string $key = 'values', int $offset = 0): array
    {
        $out = [];
        $i = 0;
        foreach (self::arr($raw) as $s) {
            if (! self::isObj($s)) {
                $i++;

                continue;
            }
            $name = self::str($s['name'] ?? null);
            $values = [];
            foreach (self::arr($s[$key] ?? null) as $v) {
                $n = self::num($v);
                if ($n !== null) {
                    $values[] = $n;
                }
            }
            if ($name === null || ! $values) {
                $i++;

                continue;
            }
            $serie = [
                'name' => $name,
                'color' => self::str($s['color'] ?? null)
                    ?? self::SERIES_PALETTE[($offset + $i) % count(self::SERIES_PALETTE)],
                $key => $values,
            ];
            if ($key === 'points') {
                $serie['dashed'] = (($s['dashed'] ?? null) === true);
            }
            self::opt($serie, 'format', self::format($s['format'] ?? null));
            $out[] = $serie;
            $i++;
        }

        return $out;
    }

    private static function isObj(mixed $x): bool
    {
        return is_array($x) && ! array_is_list($x);
    }

    private static function str(mixed $x): ?string
    {
        return is_string($x) ? $x : null;
    }

    private static function num(mixed $x): int|float|null
    {
        if ((is_int($x) || is_float($x)) && is_finite((float) $x)) {
            return $x;
        }
        if (is_string($x) && trim($x) !== '' && is_numeric($x)) {
            return $x + 0;
        }

        return null;
    }

    private static function tone(mixed $x): ?string
    {
        return is_string($x) && in_array($x, self::TONES, true) ? $x : null;
    }

    /**
     * One of a closed set, or null. Mirror of validate.ts::oneOf.
     *
     * @param  list<string>  $allowed
     */
    private static function enum(mixed $x, array $allowed): ?string
    {
        return is_string($x) && in_array($x, $allowed, true) ? $x : null;
    }

    /**
     * A CSS color a block may carry — mirror of validate.ts::cssColor. The
     * allowlist exists because these values land in a `style` attribute and in
     * ECharts options: `url(...)`, `expression(...)` and anything else exotic
     * must never survive. `var(--token)` is the PREFERRED form (it re-themes
     * with dark mode); a literal hex / rgb() / hsl() / bare CSS name is the
     * escape hatch.
     */
    private static function cssColor(mixed $x): ?string
    {
        return CssColor::sanitize($x);
    }

    /**
     * Presentation descriptor {kind, currency?, decimals?, compact?} — mirror
     * of validate.ts::blockFormat. An unknown/absent kind drops the whole
     * descriptor (a hint no renderer understands is worse than none); each
     * option degrades on its own, so a bad `decimals` still leaves the kind.
     *
     * @return array<string, mixed>|null
     */
    private static function format(mixed $x): ?array
    {
        if (! self::isObj($x)) {
            return null;
        }

        $kind = self::str($x['kind'] ?? null);
        if ($kind === null || ! in_array($kind, self::FORMAT_KINDS, true)) {
            return null;
        }

        $out = ['kind' => $kind];

        $currency = self::str($x['currency'] ?? null);
        if ($currency !== null && preg_match('/^[A-Za-z]{3}$/', $currency)) {
            $out['currency'] = strtoupper($currency);
        }

        $decimals = $x['decimals'] ?? null;
        if (is_int($decimals) && $decimals >= 0 && $decimals <= self::MAX_FORMAT_DECIMALS) {
            $out['decimals'] = $decimals;
        }

        if (($x['compact'] ?? null) === true) {
            $out['compact'] = true;
        }

        return $out;
    }

    /** @return list<mixed> */
    private static function arr(mixed $x): array
    {
        return is_array($x) && array_is_list($x) ? $x : [];
    }

    /**
     * A dense STRING tuple of exactly $len entries, or null if misaligned —
     * mirror of validate.ts::strTuple (axis header tuples).
     *
     * @return list<string>|null
     */
    private static function strTuple(mixed $x, int $len): ?array
    {
        if (! is_array($x) || ! array_is_list($x) || count($x) !== $len) {
            return null;
        }
        $out = [];
        foreach ($x as $v) {
            $s = self::str($v);
            if ($s === null) {
                return null;
            }
            $out[] = $s;
        }

        return $out;
    }

    /**
     * A dense numeric-or-null row of exactly $len entries, or null if
     * misaligned — mirror of validate.ts::cellRow. Non-numeric garbage inside
     * becomes an empty cell (null), not a drop.
     *
     * @return list<int|float|null>|null
     */
    private static function cellRow(mixed $x, int $len): ?array
    {
        if (! is_array($x) || ! array_is_list($x) || count($x) !== $len) {
            return null;
        }

        return array_map(fn ($v) => $v === null ? null : self::num($v), $x);
    }

    /** Keeps only string entries (xLabels/categories). @return list<string> */
    private static function strList(mixed $x): array
    {
        $out = [];
        foreach (self::arr($x) as $v) {
            if (is_string($v)) {
                $out[] = $v;
            }
        }

        return $out;
    }

    /** @return array{label: string, tone?: string}|null */
    private static function badge(mixed $x): ?array
    {
        if (! self::isObj($x)) {
            return null;
        }
        $label = self::str($x['label'] ?? null);
        if ($label === null) {
            return null;
        }
        $badge = ['label' => $label];
        $tone = self::tone($x['tone'] ?? null);
        if ($tone !== null) {
            $badge['tone'] = $tone;
        }

        return $badge;
    }

    /** Sets the key only when the value is not null (keeps 0/false/''). */
    private static function opt(array &$target, string $key, mixed $value): void
    {
        if ($value !== null) {
            $target[$key] = $value;
        }
    }

    /**
     * One drill-key record: string keys → scalar values, everything else
     * dropped — mirror of validate.ts::drillKeyRecord.
     *
     * @return array<string, string|int|float|bool>
     */
    private static function drillKeyRecord(mixed $x): array
    {
        if (! is_array($x)) {
            return [];
        }
        $out = [];
        foreach ($x as $key => $value) {
            if (is_string($key) && is_scalar($value)) {
                $out[$key] = $value;
            }
        }

        return $out;
    }

    /**
     * Block-level drill-key list: must align 1:1 with the block's data axis
     * or it is dropped entirely (a shifted key would filter the wrong value —
     * worse than no drill). Invalid entries normalize to an empty record so
     * alignment survives. Mirror of validate.ts::drillKeyList.
     *
     * @return list<array<string, string|int|float|bool>>|null
     */
    private static function drillKeyList(mixed $x, int $len): ?array
    {
        if (! is_array($x) || ! array_is_list($x) || count($x) !== $len || $len === 0) {
            return null;
        }

        return array_map(self::drillKeyRecord(...), $x);
    }

    /**
     * Pivot axis key names: exactly $len entries, each a string or null
     * (dimension not in the emit plan). Mirror of validate.ts::keyTuple.
     *
     * @return list<string|null>|null
     */
    private static function keyTuple(mixed $x, int $len): ?array
    {
        if (! is_array($x) || ! array_is_list($x) || count($x) !== $len || $len === 0) {
            return null;
        }
        $out = [];
        foreach ($x as $v) {
            if ($v !== null && ! is_string($v)) {
                return null;
            }
            $out[] = $v;
        }

        return $out;
    }
}
