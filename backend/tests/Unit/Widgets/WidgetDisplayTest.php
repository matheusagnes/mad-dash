<?php

namespace Tests\Unit\Widgets;

use App\Services\Widgets\WidgetDisplay;
use PHPUnit\Framework\TestCase;

/**
 * Conversion matrix (ported from the reference) — which display types a base
 * type can switch to, and the fail-safe convertType behavior. No locale
 * formatting exists in this class by design.
 */
class WidgetDisplayTest extends TestCase
{
    public function test_allowed_types_matrix(): void
    {
        $family = ['bar', 'donut', 'funnel', 'progress', 'stages'];
        $this->assertSame($family, WidgetDisplay::allowedTypes('bar'));
        $this->assertSame($family, WidgetDisplay::allowedTypes('progress'));
        $this->assertSame($family, WidgetDisplay::allowedTypes('stages'));
        $this->assertSame(['line', 'area', 'bar', 'donut'], WidgetDisplay::allowedTypes('line'));
        $this->assertSame([], WidgetDisplay::allowedTypes('table'));
        $this->assertSame([], WidgetDisplay::allowedTypes('kpis'));
    }

    public function test_allowed_types_shrink_for_multi_series_blocks(): void
    {
        $multi = [
            'type' => 'line',
            'xLabels' => ['a', 'b'],
            'series' => [
                ['name' => 's1', 'color' => 'var(--c-1)', 'points' => [1, 2]],
                ['name' => 's2', 'color' => 'var(--c-2)', 'points' => [3, 4]],
            ],
        ];

        $this->assertSame(['line', 'area'], WidgetDisplay::allowedTypes('line', $multi));
    }

    public function test_bar_converts_to_donut_carrying_title_and_unit(): void
    {
        $bar = [
            'type' => 'bar',
            'horizontal' => false,
            'data' => [['label' => 'BR', 'value' => 200.5], ['label' => 'DE', 'value' => 99.9]],
            'title' => 'Revenue',
            'unit' => 'USD',
        ];

        $donut = WidgetDisplay::convertType($bar, 'donut');

        $this->assertSame('donut', $donut['type']);
        $this->assertSame('Revenue', $donut['title']);
        $this->assertEquals(['label' => 'BR', 'value' => 200.5], $donut['data'][0]);
    }

    public function test_bar_converts_to_progress_with_max_of_largest_value(): void
    {
        $bar = [
            'type' => 'bar',
            'horizontal' => false,
            'data' => [['label' => 'BR', 'value' => 200], ['label' => 'DE', 'value' => 100]],
        ];

        $progress = WidgetDisplay::convertType($bar, 'progress');

        $this->assertSame('progress', $progress['type']);
        $this->assertEquals(['label' => 'BR', 'value' => 200, 'max' => 200], $progress['items'][0]);
        $this->assertEquals(['label' => 'DE', 'value' => 100, 'max' => 200], $progress['items'][1]);
    }

    public function test_single_series_line_converts_to_bar(): void
    {
        $line = [
            'type' => 'line',
            'xLabels' => ['Jan', 'Feb'],
            'series' => [['name' => 'Revenue', 'color' => 'var(--c-1)', 'points' => [10, 20]]],
        ];

        $bar = WidgetDisplay::convertType($line, 'bar');

        $this->assertSame('bar', $bar['type']);
        $this->assertEquals(
            [['label' => 'Jan', 'value' => 10], ['label' => 'Feb', 'value' => 20]],
            $bar['data'],
        );
    }

    public function test_multi_series_line_to_bar_is_a_noop(): void
    {
        $line = [
            'type' => 'line',
            'xLabels' => ['Jan'],
            'series' => [
                ['name' => 's1', 'color' => 'var(--c-1)', 'points' => [1]],
                ['name' => 's2', 'color' => 'var(--c-2)', 'points' => [2]],
            ],
        ];

        $this->assertSame($line, WidgetDisplay::convertType($line, 'bar'));
    }

    public function test_line_area_swap_preserves_series_shape(): void
    {
        $line = [
            'type' => 'line',
            'xLabels' => ['Jan', 'Feb'],
            'series' => [['name' => 'V', 'color' => 'var(--c-1)', 'points' => [1, 2], 'dashed' => true, 'area' => false]],
            'unit' => '%',
        ];

        $area = WidgetDisplay::convertType($line, 'area');

        $this->assertSame('area', $area['type']);
        $this->assertSame([1, 2], $area['series'][0]['points']);
        $this->assertSame('%', $area['unit']);
    }

    public function test_incompatible_target_returns_block_untouched(): void
    {
        $kpis = ['type' => 'kpis', 'items' => [['label' => 'A', 'value' => '1']]];

        $this->assertSame($kpis, WidgetDisplay::convertType($kpis, 'bar'));
    }
}
