<?php

namespace Tests\Unit\Widgets;

use App\Exceptions\ApiException;
use App\Services\Widgets\PivotBuilder;
use Tests\TestCase;

class PivotBuilderTest extends TestCase
{
    private PivotBuilder $builder;

    protected function setUp(): void
    {
        parent::setUp();
        $this->builder = new PivotBuilder;
    }

    /** country × quarter, one sum measure — the canonical case. */
    public function test_builds_dense_matrix_with_totals(): void
    {
        // rows: country, quarter, revenue(sum)
        $rows = [
            ['BR', 'Q1', 100],
            ['BR', 'Q2', 200],
            ['US', 'Q1', 50],
            // US×Q2 intentionally missing → null cell
        ];

        ['block' => $block, 'warnings' => $warnings] = $this->builder->build(
            $rows, 1, 1,
            [['key' => 'm0', 'label' => 'Revenue', 'agg' => 'sum', 'valueIndex' => 2]],
            ['Country'], ['Quarter'],
        );

        $this->assertSame('pivot', $block['type']);
        $this->assertSame([['BR'], ['US']], $block['rowHeaders']);
        $this->assertSame([['Q1'], ['Q2']], $block['colHeaders']);
        $this->assertSame([[100, 200], [50, null]], $block['cells']);
        $this->assertSame([[300], [50]], $block['rowTotals']);
        $this->assertSame([150, 200], $block['colTotals']);
        $this->assertSame([350], $block['grandTotal']);
        $this->assertSame([], $warnings);
    }

    public function test_axis_order_preserves_sql_order(): void
    {
        $rows = [
            ['Z', 'b', 1],
            ['A', 'a', 2],
            ['Z', 'a', 3],
        ];

        ['block' => $block] = $this->builder->build(
            $rows, 1, 1,
            [['key' => 'm0', 'label' => 'N', 'agg' => 'count', 'valueIndex' => 2]],
            ['Letter'], ['Group'],
        );

        // First-seen order, NOT alphabetical: the query layer owns ordering.
        $this->assertSame([['Z'], ['A']], $block['rowHeaders']);
        $this->assertSame([['b'], ['a']], $block['colHeaders']);
    }

    public function test_degenerate_zero_col_pivot(): void
    {
        $rows = [['BR', 100], ['US', 50]];

        ['block' => $block] = $this->builder->build(
            $rows, 1, 0,
            [['key' => 'm0', 'label' => 'Revenue', 'agg' => 'sum', 'valueIndex' => 1]],
            ['Country'], [],
        );

        $this->assertSame([[]], $block['colHeaders']);
        $this->assertSame([[100], [50]], $block['cells']);
        $this->assertSame([150], $block['grandTotal']);
    }

    public function test_multi_measure_interleaving(): void
    {
        // country, quarter, revenue(sum), orders(count)
        $rows = [['BR', 'Q1', 100, 3], ['BR', 'Q2', 200, 5]];

        ['block' => $block] = $this->builder->build(
            $rows, 1, 1,
            [
                ['key' => 'm0', 'label' => 'Revenue', 'agg' => 'sum', 'valueIndex' => 2],
                ['key' => 'm1', 'label' => 'Orders', 'agg' => 'count', 'valueIndex' => 3],
            ],
            ['Country'], ['Quarter'],
        );

        // cells[row][group * measures + measure]
        $this->assertSame([[100, 3, 200, 5]], $block['cells']);
        $this->assertSame([[300, 8]], $block['rowTotals']);
        $this->assertSame([100, 3, 200, 5], $block['colTotals']);
        $this->assertSame([300, 8], $block['grandTotal']);
    }

    public function test_min_max_fold_instead_of_add(): void
    {
        $rows = [['BR', 'Q1', 10], ['BR', 'Q2', 40]];

        ['block' => $block] = $this->builder->build(
            $rows, 1, 1,
            [['key' => 'm0', 'label' => 'Max ticket', 'agg' => 'max', 'valueIndex' => 2]],
            ['Country'], ['Quarter'],
        );

        $this->assertSame([[40]], $block['rowTotals']);
        $this->assertSame([40], $block['grandTotal']);
    }

    public function test_avg_uses_weighted_companions_never_average_of_averages(): void
    {
        // avg cells 10 and 20; naive average-of-averages = 15.
        // Weighted by counts (1 and 9): (10*1 + 20*9) / 10 = 19.
        // country, quarter, avg, sum_companion, count_companion
        $rows = [
            ['BR', 'Q1', 10, 10, 1],
            ['BR', 'Q2', 20, 180, 9],
        ];

        ['block' => $block, 'warnings' => $warnings] = $this->builder->build(
            $rows, 1, 1,
            [[
                'key' => 'm0', 'label' => 'Avg ticket', 'agg' => 'avg',
                'valueIndex' => 2, 'sumIndex' => 3, 'countIndex' => 4,
            ]],
            ['Country'], ['Quarter'],
        );

        $this->assertSame([[19.0]], $block['rowTotals']);
        $this->assertSame([19.0], $block['grandTotal']);
        $this->assertSame([], $warnings);
    }

    public function test_avg_without_companions_yields_null_totals_and_warning(): void
    {
        $rows = [['BR', 'Q1', 10], ['BR', 'Q2', 20]];

        ['block' => $block, 'warnings' => $warnings] = $this->builder->build(
            $rows, 1, 1,
            [['key' => 'm0', 'label' => 'Avg', 'agg' => 'avg', 'valueIndex' => 2]],
            ['Country'], ['Quarter'],
        );

        $this->assertSame([[null]], $block['rowTotals']);
        $this->assertContains('avg_totals_unavailable', $warnings);
        // The cells themselves are untouched — only totals degrade.
        $this->assertSame([[10, 20]], $block['cells']);
    }

    public function test_count_distinct_totals_are_null_with_warning(): void
    {
        $rows = [['BR', 'Q1', 7], ['BR', 'Q2', 9]];

        ['block' => $block, 'warnings' => $warnings] = $this->builder->build(
            $rows, 1, 1,
            [['key' => 'm0', 'label' => 'Buyers', 'agg' => 'countDistinct', 'valueIndex' => 2]],
            ['Country'], ['Quarter'],
        );

        $this->assertSame([[7, 9]], $block['cells']);
        $this->assertSame([[null]], $block['rowTotals']);
        $this->assertSame([null], $block['grandTotal']);
        $this->assertContains('countdistinct_totals_unavailable', $warnings);
    }

    public function test_row_subtotals_for_nested_row_axis(): void
    {
        // region, country, quarter, revenue
        $rows = [
            ['South', 'BR', 'Q1', 100],
            ['South', 'AR', 'Q1', 50],
            ['North', 'US', 'Q1', 80],
        ];

        ['block' => $block] = $this->builder->build(
            $rows, 2, 1,
            [['key' => 'm0', 'label' => 'Revenue', 'agg' => 'sum', 'valueIndex' => 3]],
            ['Region', 'Country'], ['Quarter'],
            ['rowSubtotals' => true],
        );

        $subtotals = $block['rowSubtotals'];
        $this->assertCount(2, $subtotals);
        $this->assertSame(['South'], $subtotals[0]['path']);
        $this->assertSame([150], $subtotals[0]['cells']);
        $this->assertSame([150], $subtotals[0]['total']);
        $this->assertSame(['North'], $subtotals[1]['path']);
        $this->assertSame([80], $subtotals[1]['cells']);
    }

    public function test_null_dimension_values_group_consistently(): void
    {
        $rows = [
            [null, 'Q1', 10],
            [null, 'Q1', 5], // same (null) row key → later tuple wins the cell
        ];

        ['block' => $block] = $this->builder->build(
            $rows, 1, 1,
            [['key' => 'm0', 'label' => 'V', 'agg' => 'sum', 'valueIndex' => 2]],
            ['Country'], ['Quarter'],
        );

        // A single row bucket for the null key (SQL GROUP BY would have merged
        // these anyway; the builder just tolerates duplicates defensively).
        $this->assertCount(1, $block['rowHeaders']);
    }

    public function test_cell_cap_throws_pivot_too_large(): void
    {
        config(['mad-dash.limits.pivot_cells' => 4]);

        $rows = [
            ['a', 'x', 1], ['a', 'y', 1], ['a', 'z', 1],
            ['b', 'x', 1], ['b', 'y', 1],
        ];

        try {
            $this->builder->build(
                $rows, 1, 1,
                [['key' => 'm0', 'label' => 'V', 'agg' => 'sum', 'valueIndex' => 2]],
                ['R'], ['C'],
            );
            $this->fail('expected ApiException');
        } catch (ApiException $e) {
            $this->assertSame('pivot.too_large', $e->errorCode);
            $this->assertSame(422, $e->status);
            $this->assertArrayHasKey('hint', $e->details);
        }
    }

    public function test_col_cap_throws(): void
    {
        config(['mad-dash.limits.pivot_cols' => 2]);

        $rows = [['a', 'x', 1], ['a', 'y', 1], ['a', 'z', 1]];

        $this->expectException(ApiException::class);

        $this->builder->build(
            $rows, 1, 1,
            [['key' => 'm0', 'label' => 'V', 'agg' => 'sum', 'valueIndex' => 2]],
            ['R'], ['C'],
        );
    }
}
