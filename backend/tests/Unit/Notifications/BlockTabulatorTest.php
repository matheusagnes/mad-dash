<?php

namespace Tests\Unit\Notifications;

use App\Services\Notifications\BlockTabulator;
use PHPUnit\Framework\TestCase;

/**
 * Block → email table. The reduction must match the studio's own "Dados" tab
 * (frontend/src/shared/blocks/blockToRows.ts) — an emailed table that differs
 * from what the user sees on screen is a support ticket waiting to happen.
 */
class BlockTabulatorTest extends TestCase
{
    private BlockTabulator $tabulator;

    protected function setUp(): void
    {
        parent::setUp();
        $this->tabulator = new BlockTabulator;
    }

    public function test_table_block_keeps_labels_and_column_order(): void
    {
        $table = $this->tabulator->tabulate([
            'type' => 'table',
            'columns' => [
                ['key' => 'country', 'label' => 'País'],
                ['key' => 'revenue', 'label' => 'Receita', 'align' => 'right'],
            ],
            'rows' => [
                ['country' => 'BR', 'revenue' => 200.5],
                ['country' => 'JP', 'revenue' => 300.75],
            ],
        ]);

        $this->assertSame(['País', 'Receita'], $table['headers']);
        $this->assertSame([['BR', '200.5'], ['JP', '300.75']], $table['rows']);
    }

    public function test_badge_cells_reduce_to_their_label(): void
    {
        $table = $this->tabulator->tabulate([
            'type' => 'table',
            'columns' => [['key' => 'status', 'label' => 'Status']],
            'rows' => [['status' => ['label' => 'paid', 'tone' => 'pos']]],
        ]);

        $this->assertSame([['paid']], $table['rows']);
    }

    public function test_bar_block_becomes_label_value_pairs(): void
    {
        $table = $this->tabulator->tabulate([
            'type' => 'bar',
            'unit' => 'BRL',
            'data' => [['label' => 'BR', 'value' => 200.5], ['label' => 'DE', 'value' => 99.9]],
        ]);

        $this->assertSame(['', 'BRL'], $table['headers']);
        $this->assertSame([['BR', '200.5'], ['DE', '99.9']], $table['rows']);
    }

    public function test_multi_series_line_block_becomes_one_column_per_series(): void
    {
        $table = $this->tabulator->tabulate([
            'type' => 'line',
            'xLabels' => ['Jan', 'Feb'],
            'series' => [
                ['name' => 'Revenue', 'points' => [10, 20]],
                ['name' => 'Cost', 'points' => [4, null]],
            ],
        ]);

        $this->assertSame(['', 'Revenue', 'Cost'], $table['headers']);
        $this->assertSame([['Jan', '10', '4'], ['Feb', '20', '']], $table['rows']);
    }

    public function test_kpis_block_becomes_label_value_rows(): void
    {
        $table = $this->tabulator->tabulate([
            'type' => 'kpis',
            'items' => [['label' => 'Receita', 'value' => '1200'], ['label' => 'Pedidos', 'value' => '42']],
        ]);

        $this->assertSame([['Receita', '1200'], ['Pedidos', '42']], $table['rows']);
    }

    public function test_pivot_block_is_flattened_with_totals(): void
    {
        $table = $this->tabulator->tabulate([
            'type' => 'pivot',
            'rowFields' => ['País'],
            'colFields' => ['Trimestre'],
            'rowHeaders' => [['BR'], ['DE']],
            'colHeaders' => [['Q1'], ['Q2']],
            'measures' => [['key' => 'total', 'label' => 'Total']],
            'cells' => [[10, 20], [5, null]],
            'rowTotals' => [[30], [5]],
            'colTotals' => [15, 20],
            'grandTotal' => [35],
        ]);

        $this->assertSame(['País', 'Q1', 'Q2', 'Total'], $table['headers']);
        $this->assertSame(
            [['BR', '10', '20', '30'], ['DE', '5', '', '5'], ['Total', '15', '20', '35']],
            $table['rows'],
        );
    }

    public function test_a_callout_block_has_no_tabular_form(): void
    {
        $this->assertNull($this->tabulator->tabulate(['type' => 'callout', 'text' => 'no results']));
        $this->assertNull($this->tabulator->tabulate([]));
    }
}
