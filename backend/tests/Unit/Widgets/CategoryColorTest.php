<?php

namespace Tests\Unit\Widgets;

use App\Services\Widgets\BlockBuilder;
use App\Services\Widgets\BlockValidator;
use App\Services\Widgets\CategoryColor;
use PHPUnit\Framework\TestCase;

class CategoryColorTest extends TestCase
{
    public function test_utf8_colors_match_the_shared_cross_language_vectors(): void
    {
        $vectors = json_decode(file_get_contents(dirname(__DIR__, 4).'/frontend/src/shared/blocks/category-color.vectors.json'), true);
        foreach ($vectors as $vector) {
            $this->assertSame($vector['token'], CategoryColor::token($vector['label']));
        }
    }

    public function test_series_keep_colors_when_reordered_filtered_or_moved_between_wells(): void
    {
        $series = [['name' => 'Revenue', 'points' => [1]], ['name' => 'Cost', 'points' => [2]]];
        $baseline = BlockValidator::build('line', ['xLabels' => ['Jan'], 'series' => $series]);
        $reversed = BlockValidator::build('area', ['xLabels' => ['Jan'], 'series' => array_reverse($series)]);
        $this->assertSame($baseline['series'][0]['color'], $reversed['series'][1]['color']);
        $combo = BlockValidator::build('combo', ['categories' => ['Jan'], 'bars' => [['name' => 'Cost', 'values' => [1]]], 'lines' => [$series[0]]]);
        $this->assertSame($baseline['series'][0]['color'], $combo['lines'][0]['color']);
        $explicit = BlockValidator::build('line', ['xLabels' => ['Jan'], 'series' => [['name' => 'Revenue', 'points' => [1], 'color' => '#123456']]]);
        $this->assertSame('#123456', $explicit['series'][0]['color']);
    }

    public function test_scatter_category_colors_ignore_row_order_and_subset(): void
    {
        $builder = new BlockBuilder;
        $columns = [['name' => 'x', 'type' => 'number'], ['name' => 'y', 'type' => 'number'], ['name' => 'seller', 'type' => 'string']];
        $map = ['xCol' => 'x', 'yCol' => 'y', 'colorCol' => 'seller'];
        $all = $builder->build('scatter', $columns, [[1, 2, 'Ana'], [3, 4, 'Bruno']], $map, []);
        $subset = $builder->build('scatter', $columns, [[9, 10, 'Bruno']], $map, []);
        $this->assertSame($all['points'][1]['color'], $subset['points'][0]['color']);
        $this->assertSame(CategoryColor::token('Bruno'), $subset['points'][0]['color']);
    }
}
