<?php

namespace Tests\Unit\Widgets;

use App\Services\Widgets\BlockValidator;
use PHPUnit\Framework\Attributes\DataProvider;
use PHPUnit\Framework\TestCase;

/**
 * Contract semantics of BlockValidator for the display types added alongside
 * the scatter/combo/trend renderers.
 *
 * BlockValidator is the PHP MIRROR of the frontend runtime validator
 * (frontend/src/shared/blocks/contract/validate.ts) — the assertions here
 * encode the shared rules both sides must agree on: invalid items inside a
 * list are dropped, a block left with nothing usable becomes null, and the
 * default series palette is assigned by position.
 */
class BlockValidatorTest extends TestCase
{
    // ---------------------------------------------------------------- scatter

    public function test_scatter_keeps_optional_point_fields_and_drops_unusable_points(): void
    {
        $block = BlockValidator::build('scatter', [
            'points' => [
                ['x' => 1, 'y' => 2, 'label' => 'BR', 'size' => 5, 'color' => 'var(--c-1)'],
                ['x' => 3, 'y' => 4],
                ['x' => 'not a number', 'y' => 6],   // dropped: x unusable
                ['y' => 7],                           // dropped: no x
                'nonsense',                           // dropped: not an object
            ],
            'title' => 'ROI',
            'xLabel' => 'Spend',
            'yLabel' => 'Revenue',
            'pointSize' => 12,
        ]);

        $this->assertSame([
            'type' => 'scatter',
            'points' => [
                ['x' => 1, 'y' => 2, 'label' => 'BR', 'size' => 5, 'color' => 'var(--c-1)'],
                ['x' => 3, 'y' => 4],
            ],
            'title' => 'ROI',
            'xLabel' => 'Spend',
            'yLabel' => 'Revenue',
            'pointSize' => 12,
        ], $block);
    }

    public function test_scatter_coerces_numeric_strings_like_the_frontend_validator(): void
    {
        $block = BlockValidator::build('scatter', [['x' => '1.5', 'y' => '2']]);

        $this->assertNull($block, 'a list input is not a points object');

        $block = BlockValidator::build('scatter', ['points' => [['x' => '1.5', 'y' => '2']]]);

        $this->assertSame([['x' => 1.5, 'y' => 2]], $block['points']);
    }

    public function test_scatter_without_a_single_usable_point_is_null(): void
    {
        $this->assertNull(BlockValidator::build('scatter', ['points' => [['x' => null, 'y' => null]]]));
        $this->assertNull(BlockValidator::build('scatter', ['points' => []]));
    }

    // ------------------------------------------------------------------ combo

    public function test_combo_colors_follow_series_names_across_both_wells(): void
    {
        $block = BlockValidator::build('combo', [
            'categories' => ['Jan', 'Feb'],
            'bars' => [
                ['name' => 'Revenue', 'values' => [1, 2]],
                ['name' => 'Cost', 'values' => [3, 4]],
            ],
            'lines' => [['name' => 'Margin', 'points' => [5, 6]]],
        ]);

        $this->assertSame('var(--c-6)', $block['bars'][0]['color']);
        $this->assertSame('var(--c-3)', $block['bars'][1]['color']);
        // The name, not the well position, selects the automatic color.
        $this->assertSame('var(--c-2)', $block['lines'][0]['color']);
        $this->assertFalse($block['dualAxis']);
    }

    public function test_combo_needs_categories_and_both_wells(): void
    {
        $bars = [['name' => 'Revenue', 'values' => [1]]];
        $lines = [['name' => 'Margin', 'points' => [2]]];

        $this->assertNull(BlockValidator::build('combo', ['categories' => [], 'bars' => $bars, 'lines' => $lines]));
        $this->assertNull(BlockValidator::build('combo', ['categories' => ['Jan'], 'bars' => [], 'lines' => $lines]));
        $this->assertNull(BlockValidator::build('combo', ['categories' => ['Jan'], 'bars' => $bars, 'lines' => []]));
        $this->assertNotNull(BlockValidator::build('combo', ['categories' => ['Jan'], 'bars' => $bars, 'lines' => $lines]));
    }

    public function test_combo_honours_explicit_colors_dashed_lines_and_dual_axis(): void
    {
        $block = BlockValidator::build('combo', [
            'categories' => ['Jan'],
            'bars' => [['name' => 'Revenue', 'values' => [1], 'color' => '#abc']],
            'lines' => [['name' => 'Margin', 'points' => [2], 'dashed' => true]],
            'dualAxis' => true,
            'unit' => 'R$',
        ]);

        $this->assertSame('#abc', $block['bars'][0]['color']);
        $this->assertTrue($block['lines'][0]['dashed']);
        $this->assertTrue($block['dualAxis']);
        $this->assertSame('R$', $block['unit']);
    }

    // ------------------------------------------------------------------ trend

    public function test_trend_requires_a_value_and_normalizes_the_optional_fields(): void
    {
        $block = BlockValidator::build('trend', [
            'value' => 150,
            'previousValue' => 120,
            'deltaPct' => 25.0,
            'points' => [100, 120, 150],
            'xLabels' => ['Jan', 'Feb', 'Mar'],
            'label' => 'This month',
            'unit' => 'R$',
            'invert' => true,
        ]);

        $this->assertSame([
            'type' => 'trend',
            'value' => 150,
            'points' => [100, 120, 150],
            'invert' => true,
            'label' => 'This month',
            'unit' => 'R$',
            'previousValue' => 120,
            'deltaPct' => 25.0,
            'xLabels' => ['Jan', 'Feb', 'Mar'],
        ], $block);
    }

    public function test_trend_without_a_numeric_value_is_null(): void
    {
        $this->assertNull(BlockValidator::build('trend', ['points' => [1, 2]]));
        $this->assertNull(BlockValidator::build('trend', ['value' => 'n/a']));
    }

    public function test_trend_drops_misaligned_bucket_labels(): void
    {
        $block = BlockValidator::build('trend', [
            'value' => 3,
            'points' => [1, 2, 3],
            'xLabels' => ['Jan', 'Feb'], // one short — a shifted label would lie
        ]);

        $this->assertArrayNotHasKey('xLabels', $block);
        $this->assertSame([1, 2, 3], $block['points']);
    }

    public function test_trend_survives_without_a_sparkline_series(): void
    {
        // A single-bucket trend still renders the big number.
        $block = BlockValidator::build('trend', ['value' => 42, 'points' => []]);

        $this->assertSame(42, $block['value']);
        $this->assertSame([], $block['points']);
        $this->assertArrayNotHasKey('previousValue', $block);
        $this->assertArrayNotHasKey('deltaPct', $block);
    }

    public function test_trend_keeps_a_zero_delta_but_omits_a_null_one(): void
    {
        $zero = BlockValidator::build('trend', ['value' => 10, 'points' => [10, 10], 'deltaPct' => 0]);
        $none = BlockValidator::build('trend', ['value' => 10, 'points' => [0, 10], 'deltaPct' => null]);

        $this->assertSame(0, $zero['deltaPct'], 'flat IS a result — 0% must survive');
        $this->assertArrayNotHasKey('deltaPct', $none, 'undefined growth must not render as 0%');
    }

    // ------------------------------------------------- kpi-card presentation

    public function test_trend_carries_the_optional_card_presentation_fields(): void
    {
        $block = BlockValidator::build('trend', [
            'value' => 10,
            'points' => [8, 10],
            'info' => 'Soma das vendas',
            'caption' => 'vs mês anterior',
            'accent' => 'var(--c-4)',
            'variant' => 'kpi',
            'spark' => 'area',
        ]);

        $this->assertSame('Soma das vendas', $block['info']);
        $this->assertSame('vs mês anterior', $block['caption']);
        $this->assertSame('var(--c-4)', $block['accent']);
        $this->assertSame('kpi', $block['variant']);
        $this->assertSame('area', $block['spark']);
    }

    public function test_trend_drops_an_out_of_enum_variant_or_spark_without_losing_the_rest(): void
    {
        $block = BlockValidator::build('trend', [
            'value' => 10,
            'points' => [10],
            'caption' => 'kept',
            'variant' => 'fancy',
            'spark' => 'sparkles',
        ]);

        $this->assertArrayNotHasKey('variant', $block);
        $this->assertArrayNotHasKey('spark', $block);
        $this->assertSame('kept', $block['caption'], 'one bad option must not cost the others');
    }

    /** @return list<array{mixed}> */
    public static function unsafeColors(): array
    {
        return [
            ['url(javascript:alert(1))'],
            ['expression(alert(1))'],
            ['red; background: url(x)'],
            [''],
            ['var(--c-1) /* */'],
            [42],
        ];
    }

    #[DataProvider('unsafeColors')]
    public function test_an_unsafe_accent_is_dropped(mixed $color): void
    {
        // These values land in a style attribute and in ECharts options.
        $block = BlockValidator::build('trend', ['value' => 1, 'points' => [1], 'accent' => $color]);

        $this->assertArrayNotHasKey('accent', $block);
    }

    public function test_kpis_keeps_a_valueless_item_and_takes_variant_columns_and_empty_text(): void
    {
        $block = BlockValidator::build('kpis', [
            'items' => [
                ['label' => 'Contrato', 'value' => '', 'info' => 'Média', 'color' => 'var(--c-2)'],
                ['label' => 'Particular', 'value' => '475.46'],
                // No value at all is still a dropped item — only '' survives.
                ['label' => 'Ghost'],
            ],
            'variant' => 'boxed',
            'columns' => 99,
            'emptyText' => 'n/d',
        ]);

        $this->assertCount(2, $block['items']);
        $this->assertSame('', $block['items'][0]['value']);
        $this->assertSame('Média', $block['items'][0]['info']);
        $this->assertSame('var(--c-2)', $block['items'][0]['color']);
        $this->assertSame('boxed', $block['variant']);
        $this->assertSame(6, $block['columns'], 'columns clamp to 1-6');
        $this->assertSame('n/d', $block['emptyText']);

        $low = BlockValidator::build('kpis', ['items' => [['label' => 'a', 'value' => '1']], 'columns' => 0]);
        $this->assertSame(1, $low['columns']);
    }

    // -------------------------------------------------------------- stages

    public function test_stages_drops_a_dangling_annotation_but_keeps_the_block(): void
    {
        $block = BlockValidator::build('stages', [
            'steps' => [
                ['label' => 'A', 'value' => 10],
                ['label' => 'B', 'value' => 20],
            ],
            'annotations' => [
                ['after' => 0, 'kind' => 'ratio', 'value' => 200, 'dir' => 'up', 'tone' => 'pos'],
                // after > steps-2 would render between the WRONG bars.
                ['after' => 5, 'kind' => 'ratio', 'value' => 1],
                ['after' => -1, 'kind' => 'ratio', 'value' => 1],
                ['after' => 0, 'kind' => 'sorcery', 'value' => 1],
                ['after' => 0, 'kind' => 'delta'],
            ],
        ]);

        $this->assertCount(1, $block['annotations']);
        $this->assertSame(0, $block['annotations'][0]['after']);
    }

    public function test_stages_carries_per_step_tone_and_format_and_clamps_the_indent(): void
    {
        $block = BlockValidator::build('stages', [
            'steps' => [
                ['label' => 'A', 'value' => 10, 'tone' => 'neg', 'format' => ['kind' => 'currency'], 'color' => 'var(--c-2)'],
                ['label' => 'B', 'value' => 20],
                ['label' => 'Ghost'],
            ],
            'widthMode' => 'value',
            'indentPct' => 99,
        ]);

        $this->assertCount(2, $block['steps'], 'a value-less step is dropped');
        $this->assertSame('neg', $block['steps'][0]['tone']);
        $this->assertSame('currency', $block['steps'][0]['format']['kind']);
        $this->assertSame('var(--c-2)', $block['steps'][0]['color']);
        $this->assertSame('value', $block['widthMode']);
        $this->assertSame(20, $block['indentPct']);
    }

    public function test_stages_with_no_usable_step_is_null(): void
    {
        $this->assertNull(BlockValidator::build('stages', ['steps' => [['label' => 'A']]]));
    }

    // ------------------------------------------------------------- regression

    public function test_bars_series_still_use_the_values_key_and_carry_no_dashed_flag(): void
    {
        $block = BlockValidator::build('bars', [
            'categories' => ['Jan'],
            'series' => [['name' => 'Revenue', 'values' => [1], 'dashed' => true]],
        ]);

        $this->assertSame(['name' => 'Revenue', 'color' => 'var(--c-6)', 'values' => [1]], $block['series'][0]);
    }
}
