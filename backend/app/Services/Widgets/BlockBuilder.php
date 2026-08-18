<?php

namespace App\Services\Widgets;

use App\Exceptions\ApiException;
use App\Support\ErrorCodes;

/**
 * BlockBuilder — materializes a widget spec + query result into a Block of
 * the frontend contract (frontend/src/shared/blocks/types.ts). Port of the
 * reference Mad\Ai\WidgetBlockBuilder, adapted for mad-dash:
 *
 *  - Input is the NORMALIZED result from ResultNormalizer
 *    ({columns: [{name, type}], rows: [[…]]}) instead of assoc PDO rows —
 *    the column types drive the auto-map heuristics.
 *  - NO locale formatting (the reference formatted KPI numbers as pt-BR).
 *    Values stay raw/typed; fields the contract types as string (kpis.value,
 *    list.right, xLabels) get a canonical, locale-free stringification.
 *    Formatting descriptors ride in spec.display.style for the client.
 *
 * FORMAT DESCRIPTORS. Blocks are flat — `unit` and friends sit at the top
 * level, not under a `style` object — so format hints follow the same shape:
 * a `format` key {kind, currency?, decimals?, compact?} placed at the ONE
 * level where a value is rendered. Single-value blocks (bar/donut/funnel/
 * gauge/progress/trend) carry it block-level next to `unit`; multi-series
 * blocks (bars/line/area/combo) carry it PER SERIES; tables per COLUMN; kpis
 * per ITEM; pivots per MEASURE (PivotBuilder). Two sources feed it, in
 * priority order: the widget's own `spec.display.style.format` (an explicit
 * user choice in the preferences panel) and, failing that, the dataset field's
 * `semanticType` inherited through the compiled columns (SemanticFormat).
 *  - `timeline` is dropped and `bars` (multi-series categories) is added —
 *    the supported types are the TYPES constant below.
 *  - Zero rows for a non-table type produces a `callout` block ("no results")
 *    instead of an error — with params applied, an empty result is legitimate.
 *  - When spec.map is absent, an auto-map is derived from the column types
 *    (first string-ish column = label/x, numeric columns = values/series).
 *
 * Per-type mapping (spec.map) — style = spec.display.style:
 *   bar|donut|funnel  labelCol, valueCol, colorCol?    style: title, unit,
 *                     (style.colors[] cycles per item)  horizontal (bar),
 *                                                       centerValue/centerLabel (donut)
 *   bars              labelCol (category), series[{name, col, color?}]
 *                                                      style: title, unit, stacked, horizontal
 *   line|area         xCol, series[{name, col, color?, dashed?, area?}]
 *                                                      style: title, unit
 *   kpis              items[{label, col, subCol?|sub?, deltaCol?|delta?, dir?, tone?,
 *                            info?, color?}] (first row)     style: variant (plain|boxed),
 *                     (style.colors[] cycles per item)        columns (1-6), emptyText
 *   gauge             valueCol, maxCol? (first row)     style: max, min, unit, label, zones[], title
 *   table             columns[{key, label, align?, mono?, strong?}]
 *                     (fallback: every result column)   style: title, note, groupBy, totals[],
 *                                                       grandTotal, align{colKey: left|right}
 *   list              titleCol, subCol?, rightCol?      style: title
 *   progress          labelCol, valueCol, maxCol?, targetCol?, subCol?
 *                                                      style: title, max, target, showPercent
 *   scatter           xCol, yCol, sizeCol?, labelCol?, colorCol?
 *                                                      style: title, xLabel, yLabel, pointSize
 *   combo             labelCol (category), series[{name, col, role?: bar|line, color?}]
 *                                                      style: title, unit, dualAxis
 *   stages            labelCol, valueCol, colorCol?     style: title, unit, annotate
 *                     (style.colors[] cycles per step)   ('ratio'|'pct'|'delta'|'off', or a
 *                                                        list aligned with the GAPS),
 *                                                        stageNotes[], widthMode, indentPct, invert
 *   trend             xCol (temporal), valueCol         style: title, unit, label, invert,
 *                                                       info, caption, accent,
 *                                                       variant (plain|kpi), spark (line|area|none)
 */
final class BlockBuilder
{
    public const TYPES = [
        'kpis', 'bar', 'bars', 'line', 'area', 'donut', 'gauge', 'funnel',
        'table', 'list', 'progress', 'scatter', 'combo', 'trend', 'stages',
    ];

    /** Display types whose block is drawn by an ECharts renderer (PNG-exportable). */
    public const CHART_TYPES = ['bar', 'bars', 'line', 'area', 'donut', 'gauge', 'funnel', 'scatter', 'combo'];

    /** combo: a metric renders either as a bar or as an overlaid line. */
    public const COMBO_ROLES = ['bar', 'line'];

    /**
     * Palette for scatter's category coloring — the SAME CSS custom properties
     * BlockValidator uses for series, so a colored cloud matches the rest of
     * the dashboard in both themes.
     */
    private const CATEGORY_PALETTE = ['var(--c-1)', 'var(--c-2)', 'var(--c-3)', 'var(--c-4)', 'var(--c-5)'];

    /**
     * @param  string  $type  block type (validated against TYPES at save time)
     * @param  list<array{name: string, type: string}>  $columns  normalized columns
     * @param  list<list<mixed>>  $rows  normalized row tuples
     * @param  array<string, mixed>  $map  spec.map ([] → auto-map)
     * @param  array<string, mixed>  $style  spec.display.style
     * @param  list<array{from: string, as: string}>  $drill  drill emit plan
     *                                                        (DrillDownResolver::emitPlan) — non-empty attaches RAW dimension
     *                                                        values as drill keys: per-item `k` on bar/donut/funnel data
     *                                                        items, a block-level `k` list aligned with categories/xLabels/
     *                                                        rows on bars/line/area/table. Values are the pre-format raw
     *                                                        cells; null/non-scalar values are omitted from the key object.
     * @return array<string, mixed> a block passing BlockValidator/validate.ts
     */
    public function build(string $type, array $columns, array $rows, array $map, array $style, array $drill = []): array
    {
        if (! in_array($type, self::TYPES, true)) {
            $this->fail("Unsupported block type \"{$type}\".", ['type' => $type]);
        }

        $assoc = $this->assocRows($columns, $rows);

        if ($map === []) {
            $map = $this->autoMap($type, $columns);
        }

        // Zero rows is a legitimate outcome (filters without a match); a chart
        // over nothing renders as an informative callout. Tables keep their
        // (known) columns and render empty.
        if ($assoc === [] && $type !== 'table') {
            return [
                'type' => 'callout',
                'intent' => 'info',
                'text' => 'No results for the current filters.',
            ];
        }

        $input = $this->inputFor($type, $columns, $assoc, $map, $style, $drill);

        $block = BlockValidator::build($type, $input);
        if ($block === null) {
            $this->fail(
                'The mapping did not produce a valid block — check that map/display reference columns present in the result.',
            );
        }

        return $block;
    }

    /**
     * Default map when the spec carries none: first string-ish column becomes
     * the label/x axis, numeric columns become values/series. Ported from the
     * reference's suggestion heuristics, driven by normalized column types.
     *
     * @param  list<array{name: string, type: string}>  $columns
     * @return array<string, mixed>
     */
    public function autoMap(string $type, array $columns): array
    {
        $names = array_column($columns, 'name');
        $numberCols = $this->columnsOfType($columns, ['number']);
        $stringCols = $this->columnsOfType($columns, ['string', 'boolean', 'json']);
        $dateCols = $this->columnsOfType($columns, ['date', 'datetime']);

        $label = $stringCols[0] ?? $dateCols[0] ?? ($names[0] ?? null);
        $value = $this->firstNot($numberCols, $label) ?? $this->firstNot($names, $label);

        return match ($type) {
            'bar', 'donut', 'funnel', 'progress', 'stages' => ['labelCol' => $label, 'valueCol' => $value],
            'bars' => [
                'labelCol' => $label,
                'series' => array_map(
                    fn (string $col) => ['name' => $col, 'col' => $col],
                    $this->allNot($numberCols, $label) ?: (array) $value,
                ),
            ],
            'line', 'area' => [
                'xCol' => $x = ($dateCols[0] ?? $label),
                'series' => array_map(
                    fn (string $col) => ['name' => $col, 'col' => $col],
                    $this->allNot($numberCols, $x) ?: (array) $this->firstNot($names, $x),
                ),
            ],
            'kpis' => [
                'items' => array_map(
                    fn (string $col) => ['label' => $col, 'col' => $col],
                    $numberCols ?: $names,
                ),
            ],
            'gauge' => ['valueCol' => $numberCols[0] ?? ($names[0] ?? null)],
            // Two numeric axes; a string column (when present) names the point.
            'scatter' => array_filter([
                'xCol' => $numberCols[0] ?? null,
                'yCol' => $numberCols[1] ?? null,
                'labelCol' => $stringCols[0] ?? null,
            ]),
            // No role here — inputFor() resolves it (style.comboRoles, then
            // positionally: first metric bars, the rest overlaid as lines).
            'combo' => [
                'labelCol' => $label,
                'series' => array_map(
                    fn (string $col) => ['name' => $col, 'col' => $col],
                    $this->allNot($numberCols, $label) ?: (array) $value,
                ),
            ],
            // A trend is a metric over time: the temporal column drives the buckets.
            'trend' => [
                'xCol' => $t = ($dateCols[0] ?? $label),
                'valueCol' => $this->firstNot($numberCols, $t) ?? $this->firstNot($names, $t),
            ],
            'list' => array_filter([
                'titleCol' => $label,
                'subCol' => $stringCols[1] ?? null,
                'rightCol' => $this->firstNot($numberCols, $label),
            ]),
            default => [], // table falls back to every result column
        };
    }

    /**
     * @param  list<array{name: string, type: string}>  $columns
     * @param  list<array<string, mixed>>  $rows  assoc rows
     * @param  array<string, mixed>  $map
     * @param  array<string, mixed>  $style
     * @param  list<array{from: string, as: string}>  $drill
     * @return array<string, mixed> input for BlockValidator::build()
     */
    private function inputFor(string $type, array $columns, array $rows, array $map, array $style, array $drill = []): array
    {
        // Presentation descriptors inherited from the dataset's semantic types
        // (SemanticFormat), keyed by the column name spec.map addresses. An
        // explicit spec.display.style.format always wins over the inherited
        // one: the user chose it in the widget's preferences panel.
        $formats = $this->formatsOf($columns);
        $styleFormat = is_array($style['format'] ?? null) ? $style['format'] : null;

        switch ($type) {
            case 'bar':
            case 'donut':
            case 'funnel':
                $labelCol = $this->col($map, 'labelCol');
                $valueCol = $this->col($map, 'valueCol');
                if ($labelCol === null || $valueCol === null) {
                    $this->fail("map.labelCol and map.valueCol are required for {$type}.");
                }
                $data = $this->labelValueItems($rows, $labelCol, $valueCol, $this->col($map, 'colorCol'), $style, $drill);
                $input = [
                    $type === 'funnel' ? 'steps' : 'data' => $data,
                    'title' => $this->s($style['title'] ?? null),
                    'unit' => $this->s($style['unit'] ?? null),
                    'format' => $styleFormat ?? ($formats[$valueCol] ?? null),
                ];
                if ($type === 'bar') {
                    $input['horizontal'] = ($style['horizontal'] ?? null) === true;
                }
                if ($type === 'donut') {
                    $input['centerValue'] = $this->s($style['centerValue'] ?? null);
                    $input['centerLabel'] = $this->s($style['centerLabel'] ?? null);
                }

                return $input;

            case 'bars':
                $labelCol = $this->col($map, 'labelCol');
                $seriesDefs = is_array($map['series'] ?? null) ? $map['series'] : [];
                if ($labelCol === null || $seriesDefs === []) {
                    $this->fail('map.labelCol and map.series[{name, col}] are required for bars.');
                }
                $categories = [];
                foreach ($rows as $r) {
                    $categories[] = $this->s($r[$labelCol] ?? null) ?? '';
                }

                return [
                    'categories' => $categories,
                    'series' => $this->seriesFromDefs($seriesDefs, $rows, withKey: 'values', formats: $formats, override: $styleFormat, colors: $this->styleColors($style)),
                    'stacked' => ($style['stacked'] ?? null) === true,
                    'horizontal' => ($style['horizontal'] ?? null) === true,
                    'title' => $this->s($style['title'] ?? null),
                    'unit' => $this->s($style['unit'] ?? null),
                    'k' => $this->drillList($rows, $drill),
                ];

            case 'line':
            case 'area':
                $xCol = $this->col($map, 'xCol');
                $seriesDefs = is_array($map['series'] ?? null) ? $map['series'] : [];
                if ($xCol === null || $seriesDefs === []) {
                    $this->fail("map.xCol and map.series[{name, col}] are required for {$type}.");
                }
                $xLabels = [];
                foreach ($rows as $r) {
                    $xLabels[] = $this->s($r[$xCol] ?? null) ?? '';
                }

                return [
                    'xLabels' => $xLabels,
                    'series' => $this->seriesFromDefs($seriesDefs, $rows, withKey: 'points', formats: $formats, override: $styleFormat, colors: $this->styleColors($style)),
                    'title' => $this->s($style['title'] ?? null),
                    'unit' => $this->s($style['unit'] ?? null),
                    'k' => $this->drillList($rows, $drill),
                ];

            case 'kpis':
                $defs = is_array($map['items'] ?? null) ? $map['items'] : [];
                if ($defs === []) {
                    $this->fail('map.items[{label, col}] is required for kpis.');
                }
                $row = $rows[0] ?? [];
                $colors = $this->styleColors($style);
                $items = [];
                $n = 0;
                foreach ($defs as $d) {
                    if (! is_array($d)) {
                        continue;
                    }
                    $col = $this->col($d, 'col');
                    $val = $col !== null ? ($row[$col] ?? null) : ($d['value'] ?? null);
                    $item = [
                        'label' => $this->s($d['label'] ?? null) ?? ($col ?? ''),
                        // Canonical stringification — NO locale formatting; the
                        // client formats using display.style descriptors.
                        //
                        // '' (not null) for a missing metric: BlockValidator
                        // drops a value-less item, which would silently DELETE
                        // the box. An empty string keeps it and lets the
                        // renderer draw its placeholder dash instead.
                        'value' => $this->s($val) ?? '',
                    ];
                    $item['info'] = $this->s($d['info'] ?? null);
                    $color = $this->s($d['color'] ?? null);
                    if ($color === null && $colors !== []) {
                        $color = $colors[$n % count($colors)];
                    }
                    if ($color !== null) {
                        $item['color'] = $color;
                    }
                    $n++;
                    $subCol = $this->col($d, 'subCol');
                    $item['sub'] = $subCol !== null ? $this->s($row[$subCol] ?? null) : $this->s($d['sub'] ?? null);
                    $deltaCol = $this->col($d, 'deltaCol');
                    $item['delta'] = $deltaCol !== null ? $this->s($row[$deltaCol] ?? null) : $this->s($d['delta'] ?? null);
                    foreach (['dir', 'tone'] as $k) {
                        if (isset($d[$k]) && is_string($d[$k])) {
                            $item[$k] = $d[$k];
                        }
                    }
                    // The value is a canonical string; the descriptor tells the
                    // client how to re-render it in the viewer's locale.
                    $format = $styleFormat ?? ($col !== null ? ($formats[$col] ?? null) : null);
                    if ($format !== null) {
                        $item['format'] = $format;
                    }
                    $items[] = $item;
                }

                return [
                    'items' => $items,
                    'variant' => $this->s($style['variant'] ?? null),
                    'columns' => is_numeric($style['columns'] ?? null) ? (int) $style['columns'] : null,
                    'emptyText' => $this->s($style['emptyText'] ?? null),
                ];

            case 'gauge':
                $valueCol = $this->col($map, 'valueCol');
                if ($valueCol === null) {
                    $this->fail('map.valueCol is required for gauge.');
                }
                $row = $rows[0] ?? [];
                $input = [
                    'value' => $row[$valueCol] ?? null,
                    'max' => $style['max'] ?? null,
                    'min' => $style['min'] ?? null,
                    'title' => $this->s($style['title'] ?? null),
                    'unit' => $this->s($style['unit'] ?? null),
                    'label' => $this->s($style['label'] ?? null),
                    'format' => $styleFormat ?? ($formats[$valueCol] ?? null),
                ];
                $maxCol = $this->col($map, 'maxCol');
                if ($maxCol !== null && isset($row[$maxCol])) {
                    $input['max'] = $row[$maxCol];
                }
                if ($input['max'] === null) {
                    $this->fail('gauge requires a maximum: set style.max or map.maxCol.');
                }
                if (is_array($style['zones'] ?? null)) {
                    $input['zones'] = $style['zones'];
                }

                return $input;

            case 'stages':
                $labelCol = $this->col($map, 'labelCol');
                $valueCol = $this->col($map, 'valueCol');
                if ($labelCol === null || $valueCol === null) {
                    $this->fail('map.labelCol and map.valueCol are required for stages.');
                }
                $steps = $this->labelValueItems($rows, $labelCol, $valueCol, $this->col($map, 'colorCol'), $style, $drill);

                $input = [
                    'steps' => $steps,
                    'annotations' => $this->stageAnnotations($steps, $style, $styleFormat ?? ($formats[$valueCol] ?? null)),
                    'title' => $this->s($style['title'] ?? null),
                    'unit' => $this->s($style['unit'] ?? null),
                    'format' => $styleFormat ?? ($formats[$valueCol] ?? null),
                    'widthMode' => $this->s($style['widthMode'] ?? null),
                ];
                if (is_numeric($style['indentPct'] ?? null)) {
                    $input['indentPct'] = (int) $style['indentPct'];
                }

                return $input;

            case 'table':
                $cols = is_array($map['columns'] ?? null) ? $map['columns'] : [];
                if ($cols === []) {
                    // Fallback: every result column (numbers right-aligned).
                    foreach ($columns as $c) {
                        $col = ['key' => $c['name'], 'label' => $c['name']];
                        if ($c['type'] === 'number') {
                            $col['align'] = 'right';
                        }
                        $cols[] = $col;
                    }
                }
                // One descriptor per column — the only shape that survives a
                // table of mixed intents (a BRL total next to an e-mail).
                // A column that already declares its own format keeps it.
                // style.align overrides the per-column alignment on BOTH paths
                // (explicit map.columns and the auto fallback). It lives in
                // `style`, not in `map`, because `map` is part of the query
                // hash — an alignment toggle must never trigger a refetch, and
                // kind=model specs carry no map at all.
                $align = is_array($style['align'] ?? null) ? $style['align'] : [];
                foreach ($cols as $i => $c) {
                    $key = is_array($c) ? $this->col($c, 'key') : null;
                    if ($key === null) {
                        continue;
                    }
                    if (! isset($c['format']) && isset($formats[$key])) {
                        $cols[$i]['format'] = $formats[$key];
                    }
                    if (in_array($align[$key] ?? null, ['left', 'right'], true)) {
                        $cols[$i]['align'] = $align[$key];
                    }
                }
                $outRows = [];
                foreach ($rows as $r) {
                    $row = [];
                    foreach ($cols as $c) {
                        $key = is_array($c) ? $this->col($c, 'key') : null;
                        if ($key !== null) {
                            $row[$key] = $this->cell($r[$key] ?? null);
                        }
                    }
                    $outRows[] = $row;
                }

                return [
                    'columns' => $cols,
                    'rows' => $outRows,
                    'title' => $this->s($style['title'] ?? null),
                    'note' => $this->s($style['note'] ?? null),
                    'groupBy' => $this->s($style['groupBy'] ?? null),
                    'totals' => is_array($style['totals'] ?? null) ? $style['totals'] : null,
                    'grandTotal' => ($style['grandTotal'] ?? null) === false ? false : null,
                    // Block-level (not per row): a `k` key inside a row would
                    // collide with a result column named "k".
                    'k' => $this->drillList($rows, $drill),
                ];

            case 'list':
                $titleCol = $this->col($map, 'titleCol');
                if ($titleCol === null) {
                    $this->fail('map.titleCol is required for list.');
                }
                $subCol = $this->col($map, 'subCol');
                $rightCol = $this->col($map, 'rightCol');
                $items = [];
                foreach ($rows as $r) {
                    $item = ['title' => $this->s($r[$titleCol] ?? null) ?? ''];
                    if ($subCol !== null) {
                        $item['sub'] = $this->s($r[$subCol] ?? null);
                    }
                    if ($rightCol !== null) {
                        $item['right'] = $this->s($r[$rightCol] ?? null);
                    }
                    $items[] = $item;
                }

                return ['items' => $items, 'title' => $this->s($style['title'] ?? null)];

            case 'progress':
                $labelCol = $this->col($map, 'labelCol');
                $valueCol = $this->col($map, 'valueCol');
                if ($labelCol === null || $valueCol === null) {
                    $this->fail('map.labelCol and map.valueCol are required for progress.');
                }
                // `targetCol`/`style.target` are the goal-oriented aliases of
                // maxCol/style.max — a progress bar against a target IS a bar
                // against its max, so both spellings land on the same field.
                $maxCol = $this->col($map, 'maxCol') ?? $this->col($map, 'targetCol');
                $subCol = $this->col($map, 'subCol');
                $styleMax = $style['max'] ?? $style['target'] ?? null;
                $showPercent = ($style['showPercent'] ?? null) === true;
                $items = [];
                foreach ($rows as $r) {
                    $item = [
                        'label' => $this->s($r[$labelCol] ?? null) ?? '',
                        'value' => $r[$valueCol] ?? null,
                    ];
                    if ($maxCol !== null && isset($r[$maxCol])) {
                        $item['max'] = $r[$maxCol];
                    } elseif ($styleMax !== null) {
                        $item['max'] = $styleMax;
                    }
                    if ($subCol !== null) {
                        $item['sub'] = $this->s($r[$subCol] ?? null);
                    }
                    // "% of target" label — only when the row has no explicit
                    // sub column to show and both value and max are numeric.
                    if ($showPercent && ! isset($item['sub'])) {
                        $pct = $this->percentOf($item['value'] ?? null, $item['max'] ?? null);
                        if ($pct !== null) {
                            $item['sub'] = $pct.'%';
                        }
                    }
                    $items[] = $item;
                }

                return [
                    'items' => $items,
                    'title' => $this->s($style['title'] ?? null),
                    'format' => $styleFormat ?? ($formats[$valueCol] ?? null),
                ];

            case 'scatter':
                $xCol = $this->col($map, 'xCol');
                $yCol = $this->col($map, 'yCol');
                if ($xCol === null || $yCol === null) {
                    $this->fail('map.xCol and map.yCol are required for scatter.');
                }
                $sizeCol = $this->col($map, 'sizeCol');
                $labelCol = $this->col($map, 'labelCol');
                $colorCol = $this->col($map, 'colorCol');
                // A category column colors the cloud: each distinct value takes
                // the next palette slot (cycled), so points group visually.
                $categoryColors = [];
                $points = [];
                foreach ($rows as $r) {
                    $point = ['x' => $r[$xCol] ?? null, 'y' => $r[$yCol] ?? null];
                    if ($labelCol !== null) {
                        $point['label'] = $this->s($r[$labelCol] ?? null);
                    }
                    if ($sizeCol !== null) {
                        $point['size'] = $r[$sizeCol] ?? null;
                    }
                    if ($colorCol !== null && ($key = $this->s($r[$colorCol] ?? null)) !== null) {
                        $categoryColors[$key] ??= count($categoryColors);
                        $point['color'] = self::CATEGORY_PALETTE[$categoryColors[$key] % count(self::CATEGORY_PALETTE)];
                        // The category doubles as the point label when no
                        // dedicated label column was mapped.
                        $point['label'] ??= $key;
                    }
                    $points[] = $point;
                }

                return [
                    'points' => $points,
                    'title' => $this->s($style['title'] ?? null),
                    'xLabel' => $this->s($style['xLabel'] ?? null) ?? $xCol,
                    'yLabel' => $this->s($style['yLabel'] ?? null) ?? $yCol,
                    'pointSize' => $style['pointSize'] ?? null,
                ];

            case 'combo':
                $labelCol = $this->col($map, 'labelCol');
                $seriesDefs = is_array($map['series'] ?? null) ? $map['series'] : [];
                if ($labelCol === null || $seriesDefs === []) {
                    $this->fail('map.labelCol and map.series[{name, col, role}] are required for combo.');
                }
                $categories = [];
                foreach ($rows as $r) {
                    $categories[] = $this->s($r[$labelCol] ?? null) ?? '';
                }
                // Roles split the SAME series list into the two block wells.
                // Resolution order, most specific first:
                //   1. map.series[].role      — hand-written specs;
                //   2. style.comboRoles[col]  — what the builder UI writes (it
                //      works for kind=model too, whose spec carries no map);
                //   3. positional             — first metric bars, rest lines,
                //      the shape a combo exists for (volume × rate).
                $styleRoles = is_array($style['comboRoles'] ?? null) ? $style['comboRoles'] : [];
                $barDefs = [];
                $lineDefs = [];
                $index = 0;
                foreach ($seriesDefs as $def) {
                    if (! is_array($def)) {
                        continue;
                    }
                    $role = $def['role'] ?? null;
                    if (! in_array($role, self::COMBO_ROLES, true)) {
                        $role = $styleRoles[$this->col($def, 'col') ?? ''] ?? null;
                    }
                    if (! in_array($role, self::COMBO_ROLES, true)) {
                        $role = $index === 0 ? 'bar' : 'line';
                    }
                    if ($role === 'bar') {
                        $barDefs[] = $def;
                    } else {
                        $lineDefs[] = $def;
                    }
                    $index++;
                }
                if ($barDefs === [] || $lineDefs === []) {
                    $this->fail(
                        'combo requires at least one series with role "bar" and one with role "line".',
                        ['reason' => 'combo_roles'],
                    );
                }

                return [
                    'categories' => $categories,
                    'bars' => $this->seriesFromDefs($barDefs, $rows, withKey: 'values', formats: $formats, override: $styleFormat, colors: $this->styleColors($style)),
                    // Lines continue the palette after the bars, so a combo
                    // never draws two wells in the same color.
                    'lines' => $this->seriesFromDefs($lineDefs, $rows, withKey: 'points', formats: $formats, override: $styleFormat, colors: $this->styleColors($style), colorOffset: count($barDefs)),
                    'dualAxis' => ($style['dualAxis'] ?? null) === true,
                    'title' => $this->s($style['title'] ?? null),
                    'unit' => $this->s($style['unit'] ?? null),
                ];

            case 'trend':
                $xCol = $this->col($map, 'xCol');
                $valueCol = $this->col($map, 'valueCol');
                if ($xCol === null || $valueCol === null) {
                    $this->fail('map.xCol (temporal) and map.valueCol are required for trend.');
                }
                $xLabels = [];
                $points = [];
                foreach ($rows as $r) {
                    $xLabels[] = $this->s($r[$xCol] ?? null) ?? '';
                    $points[] = $r[$valueCol] ?? 0;
                }
                // The two MOST RECENT buckets are the last two rows: the
                // temporal dimension is ordered ascending (SqlBuilder's default
                // for a date bucket), so "current" is the tail of the series.
                $count = count($points);
                $value = $count > 0 ? $points[$count - 1] : null;
                $previous = $count > 1 ? $points[$count - 2] : null;

                return [
                    'value' => $value,
                    'previousValue' => $previous,
                    // null (not 0) when there is no previous bucket or it is
                    // zero — an undefined ratio must never render as "0%".
                    'deltaPct' => $this->deltaPct($value, $previous),
                    'points' => $points,
                    'xLabels' => $xLabels,
                    'title' => $this->s($style['title'] ?? null),
                    'unit' => $this->s($style['unit'] ?? null),
                    'label' => $this->s($style['label'] ?? null),
                    'invert' => ($style['invert'] ?? null) === true,
                    'format' => $styleFormat ?? ($formats[$valueCol] ?? null),
                    // KPI-card presentation. All optional; absent keys leave
                    // the block exactly as earlier revisions built it.
                    'info' => $this->s($style['info'] ?? null),
                    'caption' => $this->s($style['caption'] ?? null),
                    'accent' => $this->s($style['accent'] ?? null),
                    'variant' => $this->s($style['variant'] ?? null),
                    'spark' => $this->s($style['spark'] ?? null),
                ];
        }

        $this->fail("Unsupported block type \"{$type}\".", ['type' => $type]);
    }

    /**
     * {label, value, color?, k?} items for bar/donut/funnel — style.colors
     * cycles per item when no colorCol provides one (reference behavior).
     * Drill keys ride INSIDE each item (a dropped invalid item keeps the
     * remaining keys aligned for free).
     *
     * @param  list<array<string, mixed>>  $rows
     * @param  list<array{from: string, as: string}>  $drill
     * @return list<array<string, mixed>>
     */
    private function labelValueItems(array $rows, string $labelCol, string $valueCol, ?string $colorCol, array $style, array $drill = []): array
    {
        $colors = $this->styleColors($style);

        $data = [];
        foreach ($rows as $i => $r) {
            $item = [
                'label' => $this->s($r[$labelCol] ?? null),
                'value' => $r[$valueCol] ?? null,
            ];
            $color = $colorCol !== null ? $this->s($r[$colorCol] ?? null) : null;
            if ($color === null && $colors !== []) {
                $color = $colors[$i % count($colors)];
            }
            if ($color !== null) {
                $item['color'] = $color;
            }
            if ($drill !== [] && ($k = $this->drillKeys($r, $drill)) !== []) {
                $item['k'] = $k;
            }
            $data[] = $item;
        }

        return $data;
    }

    /**
     * Block-level drill-key list aligned with the data axis (categories /
     * xLabels / table rows). Null when the plan is empty so the input key
     * simply disappears for non-drill renders.
     *
     * @param  list<array<string, mixed>>  $rows
     * @param  list<array{from: string, as: string}>  $drill
     * @return list<array<string, string|int|float|bool>>|null
     */
    private function drillList(array $rows, array $drill): ?array
    {
        if ($drill === []) {
            return null;
        }

        return array_map(fn (array $r) => $this->drillKeys($r, $drill), $rows);
    }

    /**
     * One data point's drill keys: `as` name → RAW (pre-format) scalar value.
     * Null and non-scalar cells are omitted — a click cannot filter on them.
     *
     * @param  array<string, mixed>  $row
     * @param  list<array{from: string, as: string}>  $drill
     * @return array<string, string|int|float|bool>
     */
    private function drillKeys(array $row, array $drill): array
    {
        $keys = [];
        foreach ($drill as $entry) {
            $value = $row[$entry['from']] ?? null;
            if (is_scalar($value)) {
                $keys[$entry['as']] = $value;
            }
        }

        return $keys;
    }

    /**
     * Series defs [{name, col, color?, dashed?, area?}] → validator series
     * input. A null point becomes 0 so every series stays aligned with the
     * x axis / categories (dropping it would shift the whole series).
     *
     * @param  list<mixed>  $defs
     * @param  list<array<string, mixed>>  $rows
     * @return list<array<string, mixed>>
     */
    /**
     * Presentation descriptors carried by the normalized columns, keyed by the
     * column name spec.map addresses. The model/pivot paths inherit them from
     * the dataset field's `semanticType`; a kind=sql widget has no dataset, so
     * WidgetRenderer infers them from the result itself (SqlColumnFormats)
     * before calling in. A column with no provable intent simply carries none.
     *
     * @param  list<array{name: string, type: string, format?: array}>  $columns
     * @return array<string, array<string, mixed>>
     */
    private function formatsOf(array $columns): array
    {
        $formats = [];

        foreach ($columns as $column) {
            $format = $column['format'] ?? null;
            if (is_array($format) && $format !== [] && is_string($column['name'] ?? null)) {
                $formats[$column['name']] = $format;
            }
        }

        return $formats;
    }

    /**
     * style.colors, normalized to a list of non-empty strings. Shared by every
     * consumer so a palette set once in the preferences panel means the same
     * thing on items (bar/donut/funnel/kpis) and on series (bars/line/combo).
     *
     * @param  array<string, mixed>  $style
     * @return list<string>
     */
    private function styleColors(array $style): array
    {
        $colors = [];
        foreach ((array) ($style['colors'] ?? []) as $c) {
            if (is_string($c) && $c !== '') {
                $colors[] = $c;
            }
        }

        return $colors;
    }

    /**
     * @param  array<string, array<string, mixed>>  $formats  column name => descriptor
     * @param  array<string, mixed>|null  $override  spec.display.style.format
     * @param  list<string>  $colors  style.colors fallback, cycled per series
     * @param  int  $colorOffset  where this well starts in the palette (combo's
     *                            lines continue after its bars, matching
     *                            BlockValidator::multiSeries' offset)
     */
    private function seriesFromDefs(array $defs, array $rows, string $withKey, array $formats = [], ?array $override = null, array $colors = [], int $colorOffset = 0): array
    {
        $series = [];
        $i = 0;
        foreach ($defs as $def) {
            if (! is_array($def)) {
                continue;
            }
            $col = $this->col($def, 'col');
            if ($col === null) {
                continue;
            }
            $values = [];
            foreach ($rows as $r) {
                $values[] = $r[$col] ?? 0;
            }
            $serie = [
                'name' => $this->s($def['name'] ?? null) ?? $col,
                $withKey => $values,
            ];
            // An explicit per-series color wins; otherwise fall back to the
            // style palette. Indexing on the KEPT series (not on $defs) keeps
            // the palette aligned when an invalid def is skipped.
            $c = $this->s($def['color'] ?? null);
            if ($c === null && $colors !== []) {
                $c = $colors[($colorOffset + $i) % count($colors)];
            }
            if ($c !== null) {
                $serie['color'] = $c;
            }
            $i++;
            if (($def['dashed'] ?? null) === true) {
                $serie['dashed'] = true;
            }
            if (($def['area'] ?? null) === true) {
                $serie['area'] = true;
            }
            // Per SERIES, not per block: a combo of "revenue (BRL)" against
            // "conversion (%)" has two intents on one chart, and a single
            // block-level descriptor could only ever be right about one.
            $format = $override ?? ($formats[$col] ?? null);
            if ($format !== null) {
                $serie['format'] = $format;
            }
            $series[] = $serie;
        }

        return $series;
    }

    /**
     * Percent change between the current and the previous bucket, rounded to
     * 2 decimals. Null when there is no previous bucket, when either side is
     * non-numeric, or when the previous value is ZERO (growth from nothing is
     * undefined — the client renders "—", never "+∞" or a misleading 0%).
     * The denominator is |previous| so a negative baseline keeps the sign of
     * the actual movement.
     */
    /**
     * The between-step annotations of a `stages` block, measured SERVER-SIDE.
     *
     * Same rule TrendBlock.deltaPct follows: the number on screen is the number
     * the backend measured, and the client never re-derives a ratio. It also
     * has to be here for BlockMetrics/BlockTabulator (alerts, CSV) — those read
     * the BUILT block, so a client-computed annotation would be invisible to an
     * alert and absent from an export.
     *
     * The FLAVOR is configured per gap because one visual legitimately mixes
     * them: "1.462,0% of the baseline" is a ratio while "+26,2 K" is an
     * absolute delta. `style.annotate` is one kind for every gap, or a list
     * aligned with the gaps ('off' skips one). A zero baseline yields NO entry
     * — an undefined ratio must never render as 0%.
     *
     * @param  list<array<string, mixed>>  $steps
     * @param  array<string, mixed>  $style
     * @param  array<string, mixed>|null  $format  block format (delta reuses it)
     * @return list<array<string, mixed>>
     */
    private function stageAnnotations(array $steps, array $style, ?array $format): array
    {
        $raw = $style['annotate'] ?? null;
        if ($raw === null || $raw === 'off') {
            return [];
        }
        $kinds = is_array($raw) ? array_values($raw) : null;
        $notes = is_array($style['stageNotes'] ?? null) ? array_values($style['stageNotes']) : [];
        $invert = ($style['invert'] ?? null) === true;

        $out = [];
        for ($i = 0; $i < count($steps) - 1; $i++) {
            $kind = $kinds === null ? $raw : ($kinds[$i] ?? 'off');
            if (! in_array($kind, ['ratio', 'pct', 'delta'], true)) {
                continue;
            }

            $prev = $steps[$i]['value'] ?? null;
            $next = $steps[$i + 1]['value'] ?? null;
            if (! is_numeric($prev) || ! is_numeric($next)) {
                continue;
            }

            $value = match ($kind) {
                'ratio' => (float) $prev === 0.0 ? null : round(($next + 0) / ($prev + 0) * 100, 2),
                'pct' => $this->deltaPct($next, $prev),
                'delta' => round(($next + 0) - ($prev + 0), 6),
            };
            if ($value === null) {
                continue;
            }

            // 'ratio' compares against 100% (parity), the other two against 0.
            $baseline = $kind === 'ratio' ? 100 : 0;
            $dir = $value > $baseline ? 'up' : ($value < $baseline ? 'down' : null);

            $entry = ['after' => $i, 'kind' => $kind, 'value' => $value];
            // A delta is a real quantity and takes the block's descriptor. A
            // ratio/pct is ALREADY a percentage NUMBER (x100 applied above) —
            // the same convention TrendBlock.deltaPct uses — so it carries no
            // percent descriptor: Intl's percent style would scale it a second
            // time (1461.01 → "146.101%"). The renderer appends the sign.
            if ($kind === 'delta' && $format !== null) {
                $entry['format'] = $format;
            }
            if ($dir !== null) {
                $entry['dir'] = $dir;
                $entry['tone'] = ($dir === 'up') === ! $invert ? 'pos' : 'neg';
            }
            $note = $this->s($notes[$i] ?? null);
            if ($note !== null) {
                $entry['note'] = $note;
            }

            $out[] = $entry;
        }

        return $out;
    }

    private function deltaPct(mixed $value, mixed $previous): int|float|null
    {
        if (! is_numeric($value) || ! is_numeric($previous)) {
            return null;
        }
        $prev = $previous + 0;
        if ((float) $prev === 0.0) {
            return null;
        }

        return round((($value + 0) - $prev) / abs($prev) * 100, 2);
    }

    /** value/max as a rounded percentage, or null when either side is unusable. */
    private function percentOf(mixed $value, mixed $max): int|float|null
    {
        if (! is_numeric($value) || ! is_numeric($max) || (float) ($max + 0) === 0.0) {
            return null;
        }

        return round((($value + 0) / ($max + 0)) * 100, 1);
    }

    /**
     * Positional tuples → assoc rows keyed by column name (the map addresses
     * columns by name, like the reference did with assoc PDO rows).
     *
     * @param  list<array{name: string, type: string}>  $columns
     * @param  list<list<mixed>>  $rows
     * @return list<array<string, mixed>>
     */
    private function assocRows(array $columns, array $rows): array
    {
        $names = array_column($columns, 'name');

        return array_map(
            fn (array $row) => array_combine($names, array_pad(array_slice($row, 0, count($names)), count($names), null)),
            $rows,
        );
    }

    /** @return list<string> column names whose normalized type is in $types */
    private function columnsOfType(array $columns, array $types): array
    {
        return array_values(array_map(
            fn (array $c) => $c['name'],
            array_filter($columns, fn (array $c) => in_array($c['type'], $types, true)),
        ));
    }

    private function firstNot(array $names, ?string $skip): ?string
    {
        foreach ($names as $name) {
            if ($name !== $skip) {
                return $name;
            }
        }

        return $names[0] ?? null;
    }

    /** @return list<string> */
    private function allNot(array $names, ?string $skip): array
    {
        return array_values(array_filter($names, fn (string $n) => $n !== $skip));
    }

    /** Non-empty column name out of a map entry, or null. */
    private function col(array $arr, string $key): ?string
    {
        $v = $arr[$key] ?? null;

        return is_string($v) && trim($v) !== '' ? trim($v) : null;
    }

    /**
     * Canonical, locale-free stringification for string-typed contract fields
     * (kpis.value, list items, xLabels): ints/floats via PHP's shortest
     * round-trip cast ('200.5'), booleans as 'true'/'false'. Null/arrays
     * (incl. the __binary marker) → null.
     */
    private function s(mixed $v): ?string
    {
        if ($v === null || is_array($v) || is_object($v)) {
            return null;
        }
        if (is_bool($v)) {
            return $v ? 'true' : 'false';
        }
        $s = (string) $v;

        return $s === '' ? null : $s;
    }

    /** Table cell: numbers stay raw (the renderer aligns/sums), rest stringifies. */
    private function cell(mixed $v): string|int|float
    {
        if (is_int($v) || is_float($v)) {
            return $v;
        }
        if (is_array($v) && ($v['__binary'] ?? false) === true) {
            return '(binary)';
        }

        return $this->s($v) ?? '';
    }

    private function fail(string $message, array $details = []): never
    {
        throw new ApiException(
            ErrorCodes::WIDGET_INVALID_SPEC,
            $message,
            422,
            ['reason' => 'map'] + $details,
        );
    }
}
