<?php

namespace Tests\Unit\Widgets;

use App\Services\Widgets\BlockBuilder;
use App\Services\Widgets\BlockValidator;
use PHPUnit\Framework\TestCase;

/**
 * Format-hint decoration: the descriptors a dataset's semantic types put on an
 * emitted block. The channel mirrors `unit` — flat on the block for
 * single-value types, per SERIES / COLUMN / ITEM where a block renders more
 * than one value — and an explicit spec.display.style.format always wins.
 */
class BlockFormatTest extends TestCase
{
    private BlockBuilder $builder;

    protected function setUp(): void
    {
        $this->builder = new BlockBuilder;
    }

    /**
     * Columns as WidgetRenderer builds them for a model widget: name, type and
     * the descriptor inherited from the dataset field.
     *
     * @param  list<array{0: string, 1: string, 2?: array}>  $specs
     * @return list<array<string, mixed>>
     */
    private function cols(array $specs): array
    {
        return array_map(
            fn (array $s) => ['name' => $s[0], 'type' => $s[1]] + (isset($s[2]) ? ['format' => $s[2]] : []),
            $specs,
        );
    }

    private const BRL = ['kind' => 'currency', 'currency' => 'BRL', 'decimals' => 2];

    // --- single-value blocks: block-level, next to `unit` ------------------

    public function test_bar_carries_the_value_columns_currency_descriptor(): void
    {
        $block = $this->builder->build(
            'bar',
            $this->cols([['country', 'string'], ['revenue', 'number', self::BRL]]),
            [['BR', 200.5], ['DE', 99.9]],
            ['labelCol' => 'country', 'valueCol' => 'revenue'],
            [],
        );

        $this->assertSame(self::BRL, $block['format']);
    }

    public function test_trend_and_gauge_and_progress_carry_the_descriptor(): void
    {
        $columns = $this->cols([['month', 'date'], ['revenue', 'number', self::BRL]]);
        $rows = [['2025-01-01', 100], ['2025-02-01', 150]];

        $trend = $this->builder->build('trend', $columns, $rows, ['xCol' => 'month', 'valueCol' => 'revenue'], []);
        $this->assertSame(self::BRL, $trend['format']);

        $gauge = $this->builder->build('gauge', $columns, $rows, ['valueCol' => 'revenue'], ['max' => 500]);
        $this->assertSame(self::BRL, $gauge['format']);

        $progress = $this->builder->build(
            'progress',
            $columns,
            $rows,
            ['labelCol' => 'month', 'valueCol' => 'revenue'],
            ['max' => 500],
        );
        $this->assertSame(self::BRL, $progress['format']);
    }

    public function test_a_percent_average_rides_as_a_percent_descriptor(): void
    {
        $percent = ['kind' => 'percent', 'decimals' => 1];

        $block = $this->builder->build(
            'bar',
            $this->cols([['country', 'string'], ['avg_margin', 'number', $percent]]),
            [['BR', 0.42]],
            ['labelCol' => 'country', 'valueCol' => 'avg_margin'],
            [],
        );

        $this->assertSame($percent, $block['format']);
    }

    public function test_a_plain_column_produces_no_descriptor(): void
    {
        $block = $this->builder->build(
            'bar',
            $this->cols([['country', 'string'], ['revenue', 'number']]),
            [['BR', 200.5]],
            ['labelCol' => 'country', 'valueCol' => 'revenue'],
            [],
        );

        $this->assertArrayNotHasKey('format', $block);
    }

    // --- multi-value blocks: one descriptor per rendered value ------------

    public function test_multi_series_blocks_carry_a_descriptor_per_series(): void
    {
        // The case a block-level hint could not express: money and a rate on
        // one chart.
        $percent = ['kind' => 'percent'];
        $columns = $this->cols([
            ['month', 'date'],
            ['revenue', 'number', self::BRL],
            ['conversion', 'number', $percent],
        ]);
        $rows = [['2025-01-01', 100, 0.3], ['2025-02-01', 150, 0.4]];

        $bars = $this->builder->build('bars', $columns, $rows, [
            'labelCol' => 'month',
            'series' => [['name' => 'Revenue', 'col' => 'revenue'], ['name' => 'Conversion', 'col' => 'conversion']],
        ], []);

        $this->assertSame(self::BRL, $bars['series'][0]['format']);
        $this->assertSame($percent, $bars['series'][1]['format']);
        $this->assertArrayNotHasKey('format', $bars);

        $line = $this->builder->build('line', $columns, $rows, [
            'xCol' => 'month',
            'series' => [['name' => 'Revenue', 'col' => 'revenue'], ['name' => 'Conversion', 'col' => 'conversion']],
        ], []);

        $this->assertSame(self::BRL, $line['series'][0]['format']);
        $this->assertSame($percent, $line['series'][1]['format']);
    }

    public function test_combo_carries_descriptors_on_both_wells(): void
    {
        $percent = ['kind' => 'percent'];

        $block = $this->builder->build(
            'combo',
            $this->cols([
                ['month', 'date'],
                ['revenue', 'number', self::BRL],
                ['conversion', 'number', $percent],
            ]),
            [['2025-01-01', 100, 0.3]],
            [
                'labelCol' => 'month',
                'series' => [
                    ['name' => 'Revenue', 'col' => 'revenue', 'role' => 'bar'],
                    ['name' => 'Conversion', 'col' => 'conversion', 'role' => 'line'],
                ],
            ],
            [],
        );

        $this->assertSame(self::BRL, $block['bars'][0]['format']);
        $this->assertSame($percent, $block['lines'][0]['format']);
    }

    public function test_kpis_carry_a_descriptor_per_item(): void
    {
        $block = $this->builder->build(
            'kpis',
            $this->cols([['revenue', 'number', self::BRL], ['orders', 'number', ['kind' => 'number']]]),
            [[1234.5, 42]],
            ['items' => [
                ['label' => 'Revenue', 'col' => 'revenue'],
                ['label' => 'Orders', 'col' => 'orders'],
            ]],
            [],
        );

        // The VALUE stays a canonical, locale-free string — the descriptor is
        // how the client re-renders it in the viewer's locale.
        $this->assertSame('1234.5', $block['items'][0]['value']);
        $this->assertSame(self::BRL, $block['items'][0]['format']);
        $this->assertSame(['kind' => 'number'], $block['items'][1]['format']);
    }

    public function test_table_carries_a_descriptor_per_column(): void
    {
        $block = $this->builder->build(
            'table',
            $this->cols([
                ['customer', 'string'],
                ['site', 'string', ['kind' => 'url']],
                ['email', 'string', ['kind' => 'email']],
                ['revenue', 'number', self::BRL],
            ]),
            [['ACME', 'https://acme.test', 'a@acme.test', 10.5]],
            [],
            [],
        );

        $byKey = array_column($block['columns'], null, 'key');
        $this->assertArrayNotHasKey('format', $byKey['customer']);
        $this->assertSame(['kind' => 'url'], $byKey['site']['format']);
        $this->assertSame(['kind' => 'email'], $byKey['email']['format']);
        $this->assertSame(self::BRL, $byKey['revenue']['format']);
    }

    // --- precedence and validation ----------------------------------------

    public function test_an_explicit_style_format_overrides_the_inherited_one(): void
    {
        $usd = ['kind' => 'currency', 'currency' => 'USD'];

        $block = $this->builder->build(
            'bar',
            $this->cols([['country', 'string'], ['revenue', 'number', self::BRL]]),
            [['BR', 200.5]],
            ['labelCol' => 'country', 'valueCol' => 'revenue'],
            ['format' => $usd],
        );

        $this->assertSame($usd, $block['format']);
    }

    public function test_a_sql_widget_without_semantic_columns_is_undecorated(): void
    {
        // kind=sql has no dataset, so no column carries a descriptor.
        $block = $this->builder->build(
            'bar',
            [['name' => 'country', 'type' => 'string'], ['name' => 'revenue', 'type' => 'number']],
            [['BR', 200.5]],
            ['labelCol' => 'country', 'valueCol' => 'revenue'],
            ['unit' => 'USD'],
        );

        $this->assertArrayNotHasKey('format', $block);
        $this->assertSame('USD', $block['unit']);
    }

    public function test_the_validator_drops_a_descriptor_with_an_unknown_kind(): void
    {
        // A hint no renderer understands is worse than none.
        $block = BlockValidator::build('bar', [
            'data' => [['label' => 'BR', 'value' => 1]],
            'format' => ['kind' => 'klingon-credits'],
        ]);

        $this->assertArrayNotHasKey('format', $block);
    }

    public function test_the_validator_degrades_bad_options_but_keeps_the_kind(): void
    {
        $block = BlockValidator::build('bar', [
            'data' => [['label' => 'BR', 'value' => 1]],
            'format' => ['kind' => 'currency', 'currency' => 'brl', 'decimals' => 99, 'compact' => 'yes'],
        ]);

        $this->assertSame(['kind' => 'currency', 'currency' => 'BRL'], $block['format']);
    }
}
