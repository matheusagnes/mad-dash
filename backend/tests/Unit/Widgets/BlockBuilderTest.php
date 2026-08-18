<?php

namespace Tests\Unit\Widgets;

use App\Exceptions\ApiException;
use App\Services\Widgets\BlockBuilder;
use PHPUnit\Framework\TestCase;

/**
 * Golden per-type mapping cases for BlockBuilder (normalized {columns, rows}
 * → frontend-contract block) plus the auto-map heuristics used when spec.map
 * is absent.
 */
class BlockBuilderTest extends TestCase
{
    private BlockBuilder $builder;

    protected function setUp(): void
    {
        $this->builder = new BlockBuilder;
    }

    /** @return list<array{name: string, type: string}> */
    private function cols(array $pairs): array
    {
        return array_map(fn (array $p) => ['name' => $p[0], 'type' => $p[1]], $pairs);
    }

    public function test_bar_with_explicit_map_and_cycling_colors(): void
    {
        $block = $this->builder->build(
            'bar',
            $this->cols([['country', 'string'], ['revenue', 'number']]),
            [['BR', 200.5], ['DE', 99.9], ['JP', 300.75]],
            ['labelCol' => 'country', 'valueCol' => 'revenue'],
            ['title' => 'Revenue', 'unit' => 'USD', 'colors' => ['#111', '#222']],
        );

        $this->assertEquals([
            'type' => 'bar',
            'horizontal' => false,
            'data' => [
                ['label' => 'BR', 'value' => 200.5, 'color' => '#111'],
                ['label' => 'DE', 'value' => 99.9, 'color' => '#222'],
                ['label' => 'JP', 'value' => 300.75, 'color' => '#111'], // colors cycle
            ],
            'title' => 'Revenue',
            'unit' => 'USD',
        ], $block);
    }

    public function test_bar_auto_map_picks_first_string_label_and_first_numeric_value(): void
    {
        $block = $this->builder->build(
            'bar',
            $this->cols([['id', 'number'], ['country', 'string'], ['revenue', 'number']]),
            [[1, 'BR', 200.5], [2, 'DE', 99.9]],
            [], // no map → auto
            [],
        );

        // label = first string column; value = first numeric column that is
        // not the label ('id' — first in declaration order).
        $this->assertSame('bar', $block['type']);
        $this->assertEquals(['label' => 'BR', 'value' => 1], $block['data'][0]);
    }

    public function test_row_with_null_label_is_dropped_by_the_validator(): void
    {
        $block = $this->builder->build(
            'bar',
            $this->cols([['country', 'string'], ['revenue', 'number']]),
            [['BR', 200.5], [null, 42.0]],
            ['labelCol' => 'country', 'valueCol' => 'revenue'],
            [],
        );

        $this->assertCount(1, $block['data']);
        $this->assertSame('BR', $block['data'][0]['label']);
    }

    public function test_kpis_first_row_raw_values_stringified_without_locale(): void
    {
        $block = $this->builder->build(
            'kpis',
            $this->cols([['orders_count', 'number'], ['top_order', 'number']]),
            [[66983, 66983.6], [1, 1.0]], // only the first row feeds KPIs
            ['items' => [
                ['label' => 'Orders', 'col' => 'orders_count'],
                ['label' => 'Top order', 'col' => 'top_order', 'tone' => 'pos'],
            ]],
            [],
        );

        // Canonical stringification — '66983.6', NEVER '66.983,60'.
        $this->assertEquals([
            'type' => 'kpis',
            'items' => [
                ['label' => 'Orders', 'value' => '66983'],
                ['label' => 'Top order', 'value' => '66983.6', 'tone' => 'pos'],
            ],
        ], $block);
    }

    public function test_kpis_auto_map_uses_numeric_columns(): void
    {
        $block = $this->builder->build(
            'kpis',
            $this->cols([['label', 'string'], ['total', 'number'], ['count', 'number']]),
            [['x', 10.5, 3]],
            [],
            [],
        );

        $this->assertSame(['label' => 'total', 'value' => '10.5'], $block['items'][0]);
        $this->assertSame(['label' => 'count', 'value' => '3'], $block['items'][1]);
    }

    public function test_line_series_with_default_palette_and_null_points_as_zero(): void
    {
        $block = $this->builder->build(
            'line',
            $this->cols([['month', 'string'], ['revenue', 'number'], ['orders', 'number']]),
            [['2025-01', 10, 1], ['2025-02', null, 2]],
            ['xCol' => 'month', 'series' => [
                ['name' => 'Revenue', 'col' => 'revenue'],
                ['name' => 'Orders', 'col' => 'orders', 'dashed' => true],
            ]],
            ['title' => 'Trend'],
        );

        $this->assertSame(['2025-01', '2025-02'], $block['xLabels']);
        $this->assertEquals(
            ['name' => 'Revenue', 'color' => 'var(--c-1)', 'points' => [10, 0], 'dashed' => false, 'area' => false],
            $block['series'][0],
        );
        $this->assertEquals(
            ['name' => 'Orders', 'color' => 'var(--c-2)', 'points' => [1, 2], 'dashed' => true, 'area' => false],
            $block['series'][1],
        );
        $this->assertSame('Trend', $block['title']);
    }

    public function test_line_auto_map_prefers_date_column_for_x_and_all_numerics_as_series(): void
    {
        $block = $this->builder->build(
            'line',
            $this->cols([['day', 'date'], ['revenue', 'number'], ['orders', 'number']]),
            [['2025-01-01', 5, 1], ['2025-01-02', 7, 2]],
            [],
            [],
        );

        $this->assertSame(['2025-01-01', '2025-01-02'], $block['xLabels']);
        $this->assertCount(2, $block['series']);
        $this->assertSame('revenue', $block['series'][0]['name']);
        $this->assertSame([5, 7], $block['series'][0]['points']);
    }

    public function test_area_block(): void
    {
        $block = $this->builder->build(
            'area',
            $this->cols([['month', 'string'], ['value', 'number']]),
            [['Jan', 1], ['Feb', 2]],
            ['xCol' => 'month', 'series' => [['name' => 'V', 'col' => 'value']]],
            [],
        );

        $this->assertSame('area', $block['type']);
        // area series never carry dashed/area flags (line-only).
        $this->assertArrayNotHasKey('dashed', $block['series'][0]);
    }

    public function test_bars_multi_series_categories(): void
    {
        $block = $this->builder->build(
            'bars',
            $this->cols([['quarter', 'string'], ['sales', 'number'], ['costs', 'number']]),
            [['Q1', 100, 60], ['Q2', 120, 70]],
            ['labelCol' => 'quarter', 'series' => [
                ['name' => 'Sales', 'col' => 'sales'],
                ['name' => 'Costs', 'col' => 'costs'],
            ]],
            ['stacked' => true],
        );

        $this->assertSame('bars', $block['type']);
        $this->assertSame(['Q1', 'Q2'], $block['categories']);
        $this->assertTrue($block['stacked']);
        $this->assertSame([100, 120], $block['series'][0]['values']);
        $this->assertSame([60, 70], $block['series'][1]['values']);
    }

    public function test_donut_with_center_value(): void
    {
        $block = $this->builder->build(
            'donut',
            $this->cols([['status', 'string'], ['n', 'number']]),
            [['paid', 3], ['pending', 1]],
            ['labelCol' => 'status', 'valueCol' => 'n'],
            ['centerValue' => '4', 'centerLabel' => 'orders'],
        );

        $this->assertSame('donut', $block['type']);
        $this->assertSame('4', $block['centerValue']);
        $this->assertSame('orders', $block['centerLabel']);
    }

    public function test_gauge_takes_value_from_first_row_and_max_from_style(): void
    {
        $block = $this->builder->build(
            'gauge',
            $this->cols([['pct', 'number']]),
            [[72.5]],
            ['valueCol' => 'pct'],
            ['max' => 100, 'unit' => '%', 'zones' => [['upTo' => 50, 'tone' => 'neg'], ['upTo' => 100, 'tone' => 'pos']]],
        );

        $this->assertEquals(
            ['type' => 'gauge', 'value' => 72.5, 'max' => 100, 'unit' => '%',
                'zones' => [['upTo' => 50, 'tone' => 'neg'], ['upTo' => 100, 'tone' => 'pos']]],
            $block,
        );
    }

    public function test_gauge_without_any_max_is_rejected(): void
    {
        $this->expectException(ApiException::class);
        $this->expectExceptionMessage('gauge requires a maximum');

        $this->builder->build('gauge', $this->cols([['pct', 'number']]), [[72.5]], ['valueCol' => 'pct'], []);
    }

    public function test_funnel_steps(): void
    {
        $block = $this->builder->build(
            'funnel',
            $this->cols([['stage', 'string'], ['n', 'number']]),
            [['Visited', 100], ['Bought', 10]],
            ['labelCol' => 'stage', 'valueCol' => 'n'],
            [],
        );

        $this->assertSame('funnel', $block['type']);
        $this->assertSame([['label' => 'Visited', 'value' => 100], ['label' => 'Bought', 'value' => 10]], $block['steps']);
    }

    public function test_progress_with_style_max_fallback(): void
    {
        $block = $this->builder->build(
            'progress',
            $this->cols([['goal', 'string'], ['done', 'number']]),
            [['Docs', 3]],
            ['labelCol' => 'goal', 'valueCol' => 'done'],
            ['max' => 10],
        );

        $this->assertEquals(['label' => 'Docs', 'value' => 3, 'max' => 10], $block['items'][0]);
    }

    public function test_list_items_are_stringified(): void
    {
        $block = $this->builder->build(
            'list',
            $this->cols([['product', 'string'], ['qty', 'number']]),
            [['Beans', 4], ['Filter', 1]],
            ['titleCol' => 'product', 'rightCol' => 'qty'],
            [],
        );

        $this->assertEquals(['title' => 'Beans', 'right' => '4'], $block['items'][0]);
    }

    public function test_table_falls_back_to_result_columns_with_numbers_right_aligned(): void
    {
        $block = $this->builder->build(
            'table',
            $this->cols([['id', 'number'], ['product', 'string'], ['price', 'number']]),
            [[1, 'Beans', 20.0], [2, null, 60.0]],
            [],
            ['title' => 'Items'],
        );

        $this->assertEquals(
            [
                ['key' => 'id', 'label' => 'id', 'align' => 'right'],
                ['key' => 'product', 'label' => 'product'],
                ['key' => 'price', 'label' => 'price', 'align' => 'right'],
            ],
            $block['columns'],
        );
        // Numbers stay raw; null stringifies to ''.
        $this->assertEquals(['id' => 1, 'product' => 'Beans', 'price' => 20.0], $block['rows'][0]);
        $this->assertSame('', $block['rows'][1]['product']);
        $this->assertSame('Items', $block['title']);
    }

    public function test_table_style_align_overrides_the_default_alignment(): void
    {
        // Auto-column path: the fallback right-aligns numbers, style.align wins.
        $auto = $this->builder->build(
            'table',
            $this->cols([['product', 'string'], ['price', 'number']]),
            [['Beans', 20.0]],
            [],
            ['align' => ['product' => 'right', 'price' => 'left', 'ghost' => 'right']],
        );

        $this->assertSame('right', $auto['columns'][0]['align']);
        $this->assertSame('left', $auto['columns'][1]['align']);

        // Explicit map.columns path takes the same override.
        $explicit = $this->builder->build(
            'table',
            $this->cols([['product', 'string'], ['price', 'number']]),
            [['Beans', 20.0]],
            ['columns' => [['key' => 'product', 'label' => 'Produto'], ['key' => 'price', 'label' => 'Preço']]],
            ['align' => ['price' => 'left']],
        );

        $this->assertSame('left', $explicit['columns'][1]['align']);
        $this->assertArrayNotHasKey('align', $explicit['columns'][0]);
    }

    public function test_empty_rows_for_a_chart_yield_an_informative_callout(): void
    {
        $block = $this->builder->build(
            'bar',
            $this->cols([['country', 'string'], ['revenue', 'number']]),
            [],
            ['labelCol' => 'country', 'valueCol' => 'revenue'],
            [],
        );

        $this->assertSame('callout', $block['type']);
        $this->assertSame('info', $block['intent']);
    }

    public function test_empty_rows_for_a_table_render_an_empty_table(): void
    {
        $block = $this->builder->build(
            'table',
            $this->cols([['id', 'number'], ['product', 'string']]),
            [],
            [],
            [],
        );

        $this->assertSame('table', $block['type']);
        $this->assertSame([], $block['rows']);
        $this->assertCount(2, $block['columns']);
    }

    public function test_missing_required_map_key_is_rejected(): void
    {
        $this->expectException(ApiException::class);
        $this->expectExceptionMessage('map.labelCol and map.valueCol are required for bar.');

        $this->builder->build(
            'bar',
            $this->cols([['country', 'string'], ['revenue', 'number']]),
            [['BR', 1]],
            ['labelCol' => 'country'], // valueCol missing → explicit map is trusted, not patched
            [],
        );
    }

    public function test_unsupported_type_is_rejected(): void
    {
        $this->expectException(ApiException::class);

        $this->builder->build('timeline', $this->cols([['a', 'string']]), [['x']], [], []);
    }

    // ---------------------------------------------------------------- scatter

    public function test_scatter_maps_two_numeric_axes_with_labels_from_style(): void
    {
        $block = $this->builder->build(
            'scatter',
            $this->cols([['city', 'string'], ['spend', 'number'], ['revenue', 'number']]),
            [['BR', 10, 100], ['DE', 20, 250.5]],
            ['xCol' => 'spend', 'yCol' => 'revenue', 'labelCol' => 'city'],
            ['xLabel' => 'Spend', 'yLabel' => 'Revenue', 'title' => 'ROI'],
        );

        $this->assertEquals([
            'type' => 'scatter',
            'points' => [
                ['x' => 10, 'y' => 100, 'label' => 'BR'],
                ['x' => 20, 'y' => 250.5, 'label' => 'DE'],
            ],
            'title' => 'ROI',
            'xLabel' => 'Spend',
            'yLabel' => 'Revenue',
        ], $block);
    }

    public function test_scatter_size_column_produces_bubbles_and_axis_labels_default_to_columns(): void
    {
        $block = $this->builder->build(
            'scatter',
            $this->cols([['spend', 'number'], ['revenue', 'number'], ['orders', 'number']]),
            [[10, 100, 3]],
            ['xCol' => 'spend', 'yCol' => 'revenue', 'sizeCol' => 'orders'],
            [],
        );

        $this->assertSame(['x' => 10, 'y' => 100, 'size' => 3], $block['points'][0]);
        // No style labels → the mapped column names name the axes.
        $this->assertSame('spend', $block['xLabel']);
        $this->assertSame('revenue', $block['yLabel']);
    }

    public function test_scatter_color_column_assigns_one_cycling_palette_slot_per_category(): void
    {
        $block = $this->builder->build(
            'scatter',
            $this->cols([['segment', 'string'], ['x', 'number'], ['y', 'number']]),
            [['SMB', 1, 2], ['Enterprise', 3, 4], ['SMB', 5, 6]],
            ['xCol' => 'x', 'yCol' => 'y', 'colorCol' => 'segment'],
            [],
        );

        // Same category → same color; the category doubles as the point label.
        $this->assertSame('var(--c-1)', $block['points'][0]['color']);
        $this->assertSame('var(--c-2)', $block['points'][1]['color']);
        $this->assertSame('var(--c-1)', $block['points'][2]['color']);
        $this->assertSame('SMB', $block['points'][0]['label']);
    }

    public function test_scatter_auto_map_takes_the_first_two_numeric_columns(): void
    {
        $block = $this->builder->build(
            'scatter',
            $this->cols([['city', 'string'], ['spend', 'number'], ['revenue', 'number']]),
            [['BR', 10, 100]],
            [],
            [],
        );

        $this->assertSame(['x' => 10, 'y' => 100, 'label' => 'BR'], $block['points'][0]);
    }

    public function test_scatter_without_both_axes_is_rejected(): void
    {
        $this->expectException(ApiException::class);
        $this->expectExceptionMessage('map.xCol and map.yCol are required for scatter.');

        $this->builder->build(
            'scatter',
            $this->cols([['spend', 'number'], ['revenue', 'number']]),
            [[1, 2]],
            ['xCol' => 'spend'],
            [],
        );
    }

    public function test_scatter_point_size_style_rides_on_the_block(): void
    {
        $block = $this->builder->build(
            'scatter',
            $this->cols([['x', 'number'], ['y', 'number']]),
            [[1, 2]],
            ['xCol' => 'x', 'yCol' => 'y'],
            ['pointSize' => 14],
        );

        $this->assertSame(14, $block['pointSize']);
    }

    // ------------------------------------------------------------------ combo

    public function test_combo_splits_series_by_role_into_bars_and_lines(): void
    {
        $block = $this->builder->build(
            'combo',
            $this->cols([['month', 'string'], ['revenue', 'number'], ['margin', 'number']]),
            [['Jan', 100, 12.5], ['Feb', 140, 15.0]],
            ['labelCol' => 'month', 'series' => [
                ['name' => 'Revenue', 'col' => 'revenue', 'role' => 'bar'],
                ['name' => 'Margin', 'col' => 'margin', 'role' => 'line'],
            ]],
            ['dualAxis' => true, 'title' => 'Revenue × margin', 'unit' => 'R$'],
        );

        $this->assertEquals([
            'type' => 'combo',
            'categories' => ['Jan', 'Feb'],
            'bars' => [['name' => 'Revenue', 'color' => 'var(--c-1)', 'values' => [100, 140]]],
            // Lines continue the palette after the bars — never repeat --c-1.
            'lines' => [['name' => 'Margin', 'color' => 'var(--c-2)', 'points' => [12.5, 15.0], 'dashed' => false]],
            'dualAxis' => true,
            'title' => 'Revenue × margin',
            'unit' => 'R$',
        ], $block);
    }

    public function test_combo_without_roles_defaults_first_metric_to_bar_and_rest_to_line(): void
    {
        $block = $this->builder->build(
            'combo',
            $this->cols([['month', 'string'], ['revenue', 'number'], ['margin', 'number'], ['churn', 'number']]),
            [['Jan', 100, 12.5, 2]],
            ['labelCol' => 'month', 'series' => [
                ['name' => 'Revenue', 'col' => 'revenue'],
                ['name' => 'Margin', 'col' => 'margin'],
                ['name' => 'Churn', 'col' => 'churn'],
            ]],
            [],
        );

        $this->assertCount(1, $block['bars']);
        $this->assertCount(2, $block['lines']);
        $this->assertSame('Revenue', $block['bars'][0]['name']);
        $this->assertFalse($block['dualAxis']);
    }

    public function test_combo_auto_map_assigns_bar_then_lines_over_numeric_columns(): void
    {
        $block = $this->builder->build(
            'combo',
            $this->cols([['month', 'string'], ['revenue', 'number'], ['margin', 'number']]),
            [['Jan', 100, 12.5]],
            [],
            [],
        );

        $this->assertSame(['revenue'], array_column($block['bars'], 'name'));
        $this->assertSame(['margin'], array_column($block['lines'], 'name'));
    }

    public function test_combo_with_a_single_well_populated_is_rejected(): void
    {
        $this->expectException(ApiException::class);
        $this->expectExceptionMessage('combo requires at least one series with role "bar" and one with role "line".');

        $this->builder->build(
            'combo',
            $this->cols([['month', 'string'], ['revenue', 'number'], ['margin', 'number']]),
            [['Jan', 100, 12.5]],
            ['labelCol' => 'month', 'series' => [
                ['name' => 'Revenue', 'col' => 'revenue', 'role' => 'bar'],
                ['name' => 'Margin', 'col' => 'margin', 'role' => 'bar'],
            ]],
            [],
        );
    }

    // ------------------------------------------------------------------ trend

    public function test_trend_computes_the_delta_from_the_two_most_recent_buckets(): void
    {
        $block = $this->builder->build(
            'trend',
            $this->cols([['month', 'date'], ['revenue', 'number']]),
            [['2024-01', 100], ['2024-02', 120], ['2024-03', 150]],
            ['xCol' => 'month', 'valueCol' => 'revenue'],
            ['title' => 'Revenue', 'unit' => 'R$', 'label' => 'This month'],
        );

        $this->assertEquals([
            'type' => 'trend',
            'value' => 150,
            'points' => [100, 120, 150],
            'invert' => false,
            'title' => 'Revenue',
            'label' => 'This month',
            'unit' => 'R$',
            'previousValue' => 120,
            'deltaPct' => 25.0,
            'xLabels' => ['2024-01', '2024-02', '2024-03'],
        ], $block);
    }

    public function test_trend_delta_is_null_when_the_previous_bucket_is_zero(): void
    {
        $block = $this->builder->build(
            'trend',
            $this->cols([['month', 'date'], ['revenue', 'number']]),
            [['2024-01', 0], ['2024-02', 90]],
            ['xCol' => 'month', 'valueCol' => 'revenue'],
            [],
        );

        // Growth from nothing is undefined — never 0%, never infinity.
        $this->assertSame(0, $block['previousValue']);
        $this->assertArrayNotHasKey('deltaPct', $block);
    }

    public function test_trend_with_a_single_bucket_has_no_previous_value_or_delta(): void
    {
        $block = $this->builder->build(
            'trend',
            $this->cols([['month', 'date'], ['revenue', 'number']]),
            [['2024-01', 42]],
            ['xCol' => 'month', 'valueCol' => 'revenue'],
            [],
        );

        $this->assertSame(42, $block['value']);
        $this->assertSame([42], $block['points']);
        $this->assertArrayNotHasKey('previousValue', $block);
        $this->assertArrayNotHasKey('deltaPct', $block);
    }

    public function test_trend_delta_keeps_the_movement_sign_over_a_negative_baseline(): void
    {
        $block = $this->builder->build(
            'trend',
            $this->cols([['month', 'date'], ['result', 'number']]),
            [['2024-01', -50], ['2024-02', -20]],
            ['xCol' => 'month', 'valueCol' => 'result'],
            [],
        );

        // (-20 - -50) / |-50| = +60% — a loss shrinking IS an improvement.
        $this->assertSame(60.0, $block['deltaPct']);
    }

    public function test_trend_auto_map_prefers_the_date_column_for_the_buckets(): void
    {
        $block = $this->builder->build(
            'trend',
            $this->cols([['day', 'date'], ['signups', 'number']]),
            [['2024-01-01', 5], ['2024-01-02', 8]],
            [],
            [],
        );

        $this->assertSame([5, 8], $block['points']);
        $this->assertSame(['2024-01-01', '2024-01-02'], $block['xLabels']);
    }

    public function test_trend_without_a_value_column_is_rejected(): void
    {
        $this->expectException(ApiException::class);
        $this->expectExceptionMessage('map.xCol (temporal) and map.valueCol are required for trend.');

        $this->builder->build(
            'trend',
            $this->cols([['month', 'date'], ['revenue', 'number']]),
            [['2024-01', 1]],
            ['xCol' => 'month'],
            [],
        );
    }

    // --------------------------------------------------------- progress/goal

    public function test_progress_accepts_a_target_alias_and_renders_a_percent_label(): void
    {
        $block = $this->builder->build(
            'progress',
            $this->cols([['goal', 'string'], ['done', 'number']]),
            [['Docs', 3]],
            ['labelCol' => 'goal', 'valueCol' => 'done'],
            ['target' => 8, 'showPercent' => true],
        );

        $this->assertEquals(['label' => 'Docs', 'value' => 3, 'max' => 8, 'sub' => '37.5%'], $block['items'][0]);
    }

    public function test_progress_target_column_wins_over_the_style_target(): void
    {
        $block = $this->builder->build(
            'progress',
            $this->cols([['goal', 'string'], ['done', 'number'], ['quota', 'number']]),
            [['Docs', 3, 6]],
            ['labelCol' => 'goal', 'valueCol' => 'done', 'targetCol' => 'quota'],
            ['target' => 100],
        );

        $this->assertSame(6, $block['items'][0]['max']);
    }

    // ------------------------------------------------------------------ drill

    public function test_bar_items_carry_raw_drill_keys_per_item(): void
    {
        $block = $this->builder->build(
            'bar',
            $this->cols([['country', 'string'], ['revenue', 'number']]),
            [['BR', 200.5], ['DE', 99.9]],
            ['labelCol' => 'country', 'valueCol' => 'revenue'],
            [],
            [['from' => 'country', 'as' => 'country']],
        );

        $this->assertSame([
            ['label' => 'BR', 'value' => 200.5, 'k' => ['country' => 'BR']],
            ['label' => 'DE', 'value' => 99.9, 'k' => ['country' => 'DE']],
        ], $block['data']);
    }

    public function test_drill_keys_use_raw_values_and_omit_nulls(): void
    {
        // The k value stays the RAW cell (number 7, not '7'); a NULL cell
        // contributes no key at all (a click cannot filter on it).
        $block = $this->builder->build(
            'bar',
            $this->cols([['label', 'string'], ['bucket', 'number'], ['v', 'number']]),
            [['a', 7, 1.5], ['b', null, 2.5]],
            ['labelCol' => 'label', 'valueCol' => 'v'],
            [],
            [['from' => 'bucket', 'as' => 'bucket'], ['from' => 'label', 'as' => 'segment']],
        );

        $this->assertSame(['bucket' => 7, 'segment' => 'a'], $block['data'][0]['k']);
        $this->assertSame(['segment' => 'b'], $block['data'][1]['k']);
    }

    public function test_no_drill_plan_means_no_k_anywhere(): void
    {
        $block = $this->builder->build(
            'bar',
            $this->cols([['country', 'string'], ['revenue', 'number']]),
            [['BR', 200.5]],
            ['labelCol' => 'country', 'valueCol' => 'revenue'],
            [],
        );

        $this->assertArrayNotHasKey('k', $block);
        $this->assertArrayNotHasKey('k', $block['data'][0]);
    }

    public function test_table_carries_a_block_level_k_list_aligned_with_rows(): void
    {
        $block = $this->builder->build(
            'table',
            $this->cols([['country', 'string'], ['revenue', 'number']]),
            [['BR', 200.5], [null, 42.0]],
            [],
            [],
            [['from' => 'country', 'as' => 'country']],
        );

        $this->assertSame([['BR', '200.5'], ['', '42']], array_map('array_values', array_map(
            fn (array $r) => array_map(strval(...), $r),
            $block['rows'],
        )));
        $this->assertSame([['country' => 'BR'], []], $block['k']);
        // Rows themselves never gain a k key (would collide with a column).
        $this->assertArrayNotHasKey('k', $block['rows'][0]);
    }

    public function test_line_and_bars_carry_a_block_level_k_list_aligned_with_the_axis(): void
    {
        $line = $this->builder->build(
            'line',
            $this->cols([['month', 'date'], ['revenue', 'number']]),
            [['2025-01-01', 10], ['2025-02-01', 20]],
            ['xCol' => 'month', 'series' => [['name' => 'Revenue', 'col' => 'revenue']]],
            [],
            [['from' => 'month', 'as' => 'month']],
        );

        $this->assertSame([['month' => '2025-01-01'], ['month' => '2025-02-01']], $line['k']);

        $bars = $this->builder->build(
            'bars',
            $this->cols([['country', 'string'], ['q1', 'number'], ['q2', 'number']]),
            [['BR', 1, 2], ['DE', 3, 4]],
            ['labelCol' => 'country', 'series' => [
                ['name' => 'Q1', 'col' => 'q1'], ['name' => 'Q2', 'col' => 'q2'],
            ]],
            [],
            [['from' => 'country', 'as' => 'country']],
        );

        $this->assertSame([['country' => 'BR'], ['country' => 'DE']], $bars['k']);
    }

    public function test_donut_and_funnel_items_carry_k(): void
    {
        $donut = $this->builder->build(
            'donut',
            $this->cols([['status', 'string'], ['n', 'number']]),
            [['paid', 4], ['pending', 1]],
            ['labelCol' => 'status', 'valueCol' => 'n'],
            [],
            [['from' => 'status', 'as' => 'status']],
        );
        $this->assertSame(['status' => 'paid'], $donut['data'][0]['k']);

        $funnel = $this->builder->build(
            'funnel',
            $this->cols([['step', 'string'], ['n', 'number']]),
            [['visit', 100], ['buy', 7]],
            ['labelCol' => 'step', 'valueCol' => 'n'],
            [],
            [['from' => 'step', 'as' => 'step']],
        );
        $this->assertSame(['step' => 'buy'], $funnel['steps'][1]['k']);
    }

    // ------------------------------------------------- kpi-card presentation

    public function test_trend_passes_the_card_presentation_style_through(): void
    {
        $block = $this->builder->build(
            'trend',
            $this->cols([['d', 'date'], ['n', 'number']]),
            [['2026-07', 10], ['2026-08', 30]],
            ['xCol' => 'd', 'valueCol' => 'n'],
            [
                'title' => 'Vendido', 'info' => 'Soma', 'caption' => 'vs mês ant.',
                'accent' => 'var(--c-3)', 'variant' => 'kpi', 'spark' => 'area',
            ],
        );

        $this->assertSame('Soma', $block['info']);
        $this->assertSame('vs mês ant.', $block['caption']);
        $this->assertSame('var(--c-3)', $block['accent']);
        $this->assertSame('kpi', $block['variant']);
        $this->assertSame('area', $block['spark']);
        $this->assertSame(200.0, $block['deltaPct'], 'the delta stays server-measured');
    }

    public function test_a_null_kpi_metric_keeps_its_box_instead_of_vanishing(): void
    {
        $block = $this->builder->build(
            'kpis',
            $this->cols([['contrato', 'number'], ['particular', 'number']]),
            [[null, 475.46]],
            ['items' => [
                ['label' => 'Contrato', 'col' => 'contrato'],
                ['label' => 'Particular', 'col' => 'particular'],
            ]],
            [],
        );

        // BlockValidator drops a value-LESS item, which would silently delete
        // the card. '' keeps it so the renderer can draw its placeholder.
        $this->assertCount(2, $block['items']);
        $this->assertSame('', $block['items'][0]['value']);
    }

    public function test_style_colors_cycle_per_kpi_item_and_per_series(): void
    {
        $kpis = $this->builder->build(
            'kpis',
            $this->cols([['a', 'number'], ['b', 'number'], ['c', 'number']]),
            [[1, 2, 3]],
            ['items' => [['label' => 'A', 'col' => 'a'], ['label' => 'B', 'col' => 'b'], ['label' => 'C', 'col' => 'c']]],
            ['colors' => ['var(--c-5)', '#ff0000']],
        );
        $this->assertSame(['var(--c-5)', '#ff0000', 'var(--c-5)'], array_column($kpis['items'], 'color'));

        $bars = $this->builder->build(
            'bars',
            $this->cols([['m', 'string'], ['a', 'number'], ['b', 'number']]),
            [['Jan', 1, 2]],
            ['labelCol' => 'm', 'series' => [['name' => 'A', 'col' => 'a'], ['name' => 'B', 'col' => 'b']]],
            ['colors' => ['#111111', '#222222']],
        );
        $this->assertSame(['#111111', '#222222'], array_column($bars['series'], 'color'));
    }

    public function test_an_explicit_series_color_outranks_the_style_palette(): void
    {
        $bars = $this->builder->build(
            'bars',
            $this->cols([['m', 'string'], ['a', 'number'], ['b', 'number']]),
            [['Jan', 1, 2]],
            ['labelCol' => 'm', 'series' => [['name' => 'A', 'col' => 'a', 'color' => '#abcdef'], ['name' => 'B', 'col' => 'b']]],
            ['colors' => ['#111111', '#222222']],
        );

        $this->assertSame(['#abcdef', '#222222'], array_column($bars['series'], 'color'));
    }

    public function test_combo_lines_continue_the_palette_after_its_bars(): void
    {
        $combo = $this->builder->build(
            'combo',
            $this->cols([['m', 'string'], ['a', 'number'], ['b', 'number'], ['c', 'number']]),
            [['Jan', 1, 2, 3]],
            ['labelCol' => 'm', 'series' => [
                ['name' => 'A', 'col' => 'a', 'role' => 'bar'],
                ['name' => 'B', 'col' => 'b', 'role' => 'line'],
                ['name' => 'C', 'col' => 'c', 'role' => 'line'],
            ]],
            ['colors' => ['#111111', '#222222', '#333333']],
        );

        // One bar → the lines start at palette slot 1, never repeating slot 0.
        $this->assertSame(['#111111'], array_column($combo['bars'], 'color'));
        $this->assertSame(['#222222', '#333333'], array_column($combo['lines'], 'color'));
    }

    // ----------------------------------------------------------- stages

    /** @return array{0: list<array{name:string,type:string}>, 1: list<list<mixed>>} */
    private function stageRows(): array
    {
        return [
            $this->cols([['etapa', 'string'], ['valor', 'number']]),
            [['Base histórica', 1923.33], ['Realizado', 28119.0]],
        ];
    }

    public function test_stages_measures_the_gap_ratio_server_side(): void
    {
        [$cols, $rows] = $this->stageRows();
        $block = $this->builder->build('stages', $cols, $rows, [], [
            'annotate' => 'ratio',
            'stageNotes' => ['da base histórica (3m)'],
        ]);

        $this->assertSame('stages', $block['type']);
        $this->assertSame(['Base histórica', 'Realizado'], array_column($block['steps'], 'label'));

        $this->assertCount(1, $block['annotations']);
        $a = $block['annotations'][0];
        $this->assertSame(0, $a['after']);
        $this->assertSame('ratio', $a['kind']);
        $this->assertSame(1462.0, $a['value']); // 28119 / 1923.33 * 100
        $this->assertSame('up', $a['dir']);
        $this->assertSame('pos', $a['tone']);
        $this->assertSame('da base histórica (3m)', $a['note']);
        // ratio/pct carry NO percent descriptor — the value is already a
        // percentage number, so Intl's percent style would scale it twice.
        $this->assertArrayNotHasKey('format', $a);
    }

    public function test_stages_supports_a_different_flavor_per_gap(): void
    {
        // The reference layout mixes them: a ratio of the baseline, then an
        // absolute closing difference.
        $block = $this->builder->build(
            'stages',
            $this->cols([['etapa', 'string'], ['valor', 'number']]),
            [['Base', 100.0], ['Projeção', 250.0], ['Saldo', 300.0]],
            [],
            ['annotate' => ['ratio', 'delta']],
        );

        $this->assertSame('ratio', $block['annotations'][0]['kind']);
        $this->assertSame(250.0, $block['annotations'][0]['value']);
        $this->assertSame('delta', $block['annotations'][1]['kind']);
        $this->assertSame(50.0, $block['annotations'][1]['value']);
    }

    public function test_stages_skips_a_gap_marked_off_and_one_with_a_zero_baseline(): void
    {
        $off = $this->builder->build(
            'stages',
            $this->cols([['etapa', 'string'], ['valor', 'number']]),
            [['A', 10.0], ['B', 20.0], ['C', 30.0]],
            [],
            ['annotate' => ['off', 'pct']],
        );
        $this->assertCount(1, $off['annotations']);
        $this->assertSame(1, $off['annotations'][0]['after']);

        // Growth from nothing is UNDEFINED — it must never render as 0%.
        $zero = $this->builder->build(
            'stages',
            $this->cols([['etapa', 'string'], ['valor', 'number']]),
            [['A', 0.0], ['B', 20.0]],
            [],
            ['annotate' => 'ratio'],
        );
        $this->assertArrayNotHasKey('annotations', $zero);
    }

    public function test_stages_invert_flips_the_annotation_tone(): void
    {
        $block = $this->builder->build(
            'stages',
            $this->cols([['etapa', 'string'], ['valor', 'number']]),
            [['A', 100.0], ['B', 200.0]],
            [],
            ['annotate' => 'pct', 'invert' => true],
        );

        // A rise in a cost metric is a loss.
        $this->assertSame('up', $block['annotations'][0]['dir']);
        $this->assertSame('neg', $block['annotations'][0]['tone']);
    }

    public function test_stages_defaults_to_no_annotation_and_takes_the_ladder_geometry(): void
    {
        [$cols, $rows] = $this->stageRows();

        $bare = $this->builder->build('stages', $cols, $rows, [], []);
        $this->assertArrayNotHasKey('annotations', $bare);

        $geom = $this->builder->build('stages', $cols, $rows, [], [
            'widthMode' => 'value',
            'indentPct' => 99,
        ]);
        $this->assertSame('value', $geom['widthMode']);
        $this->assertSame(20, $geom['indentPct']); // clamped to 0-20
    }

    public function test_stages_auto_maps_like_the_label_value_family(): void
    {
        [$cols, $rows] = $this->stageRows();
        $block = $this->builder->build('stages', $cols, $rows, [], []);

        $this->assertSame('Base histórica', $block['steps'][0]['label']);
        $this->assertSame(1923.33, $block['steps'][0]['value']);
    }
}
