<?php

namespace Tests\Feature;

use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\Widget;
use Tests\ClientDatabaseTestCase;

/**
 * End-to-end: a dataset field's semantic type reaches the RENDERED BLOCK as a
 * format descriptor, through the whole pipeline (DatasetValidator →
 * DatasetCompiler → SqlBuilder columns → WidgetRenderer → BlockBuilder →
 * BlockValidator → wire). The unit suites pin each hop; this one proves they
 * are actually wired together.
 */
class SemanticFormatRenderTest extends ClientDatabaseTestCase
{
    private function definition(): array
    {
        return [
            'primary' => 'o',
            'tables' => [
                ['alias' => 'o', 'name' => 'orders'],
                ['alias' => 'c', 'name' => 'customers'],
            ],
            'joins' => [
                ['left' => 'o', 'right' => 'c', 'type' => 'left', 'on' => [['left' => 'customer_id', 'right' => 'id']]],
            ],
            'fields' => [
                ['name' => 'status', 'label' => 'Status', 'type' => 'string', 'table' => 'o', 'column' => 'status'],
                [
                    'name' => 'total', 'label' => 'Total', 'type' => 'number', 'table' => 'o', 'column' => 'total',
                    'semanticType' => 'currency', 'formatOptions' => ['currency' => 'BRL', 'decimals' => 2],
                ],
                [
                    'name' => 'country', 'label' => 'Country', 'type' => 'string', 'table' => 'c', 'column' => 'country',
                    'semanticType' => 'country',
                ],
                [
                    'name' => 'name', 'label' => 'Customer', 'type' => 'string', 'table' => 'c', 'column' => 'name',
                    'semanticType' => 'identifier',
                ],
            ],
            'metrics' => [
                ['name' => 'revenue', 'label' => 'Revenue', 'agg' => 'sum', 'field' => 'total'],
                ['name' => 'avg_ticket', 'label' => 'Avg ticket', 'agg' => 'avg', 'field' => 'total'],
                ['name' => 'orders_count', 'label' => 'Orders', 'agg' => 'count', 'field' => '*'],
                ['name' => 'buyers', 'label' => 'Buyers', 'agg' => 'countDistinct', 'field' => 'total'],
            ],
        ];
    }

    private function dataset(DataSource $dataSource): Dataset
    {
        return Dataset::create([
            'data_source_id' => $dataSource->id,
            'name' => 'Sales',
            'slug' => 'sales-'.fake()->unique()->lexify('????'),
            'definition' => $this->definition(),
        ]);
    }

    private function widget(Dataset $dataset, array $spec): Widget
    {
        return Widget::create([
            'dataset_id' => $dataset->id,
            'data_source_id' => $dataset->data_source_id,
            'kind' => 'model',
            'name' => 'Formatted widget',
            'spec' => $spec,
        ]);
    }

    public function test_a_currency_metric_reaches_the_block_as_a_currency_descriptor(): void
    {
        $this->seedSales();
        $widget = $this->widget($this->dataset($this->dataSource()), [
            'query' => [
                'dimensions' => [['field' => 'country']],
                'metrics' => ['revenue'],
            ],
            'map' => ['labelCol' => 'country', 'valueCol' => 'revenue'],
            'display' => ['type' => 'bar', 'style' => []],
        ]);

        $this->getJson("/api/v1/widgets/{$widget->ulid}/render")
            ->assertOk()
            ->assertJsonPath('data.block.type', 'bar')
            // sum(total) inherits `total`'s currency intent.
            ->assertJsonPath('data.block.format.kind', 'currency')
            ->assertJsonPath('data.block.format.currency', 'BRL')
            ->assertJsonPath('data.block.format.decimals', 2);
    }

    public function test_counting_metrics_render_as_plain_numbers_not_currency(): void
    {
        $this->seedSales();
        $widget = $this->widget($this->dataset($this->dataSource()), [
            'query' => [
                'dimensions' => [['field' => 'country']],
                'metrics' => ['orders_count', 'buyers'],
            ],
            'map' => [
                'labelCol' => 'country',
                'series' => [
                    ['name' => 'Orders', 'col' => 'orders_count'],
                    ['name' => 'Buyers', 'col' => 'buyers'],
                ],
            ],
            'display' => ['type' => 'bars', 'style' => []],
        ]);

        $response = $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertOk();

        // countDistinct(total) counts ROWS, not money — inheriting BRL here
        // would print "R$ 4" for "4 buyers".
        $this->assertSame('number', $response->json('data.block.series.0.format.kind'));
        $this->assertSame('number', $response->json('data.block.series.1.format.kind'));
        $this->assertNull($response->json('data.block.series.1.format.currency'));
    }

    public function test_a_multi_metric_chart_carries_one_descriptor_per_series(): void
    {
        $this->seedSales();
        $widget = $this->widget($this->dataset($this->dataSource()), [
            'query' => [
                'dimensions' => [['field' => 'country']],
                'metrics' => ['avg_ticket', 'orders_count'],
            ],
            'map' => [
                'labelCol' => 'country',
                'series' => [
                    ['name' => 'Avg ticket', 'col' => 'avg_ticket'],
                    ['name' => 'Orders', 'col' => 'orders_count'],
                ],
            ],
            'display' => ['type' => 'bars', 'style' => []],
        ]);

        $response = $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertOk();

        // avg keeps the base field's intent; count does not.
        $this->assertSame('currency', $response->json('data.block.series.0.format.kind'));
        $this->assertSame('BRL', $response->json('data.block.series.0.format.currency'));
        $this->assertSame('number', $response->json('data.block.series.1.format.kind'));
    }

    public function test_a_table_carries_descriptors_per_column_and_none_for_reserved_intents(): void
    {
        $this->seedSales();
        $widget = $this->widget($this->dataset($this->dataSource()), [
            'query' => [
                'dimensions' => [['field' => 'country'], ['field' => 'name']],
                'metrics' => ['revenue'],
            ],
            'display' => ['type' => 'table', 'style' => []],
        ]);

        $response = $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertOk();
        $columns = collect($response->json('data.block.columns'))->keyBy('key');

        $this->assertSame('currency', $columns['revenue']['format']['kind']);
        // country/identifier are reserved in v1 — no descriptor is emitted at
        // all rather than a hint no renderer honours.
        $this->assertArrayNotHasKey('format', $columns['country']);
        $this->assertArrayNotHasKey('format', $columns['name']);
    }

    public function test_an_explicit_style_format_overrides_the_inherited_intent(): void
    {
        $this->seedSales();
        $widget = $this->widget($this->dataset($this->dataSource()), [
            'query' => [
                'dimensions' => [['field' => 'country']],
                'metrics' => ['revenue'],
            ],
            'map' => ['labelCol' => 'country', 'valueCol' => 'revenue'],
            'display' => [
                'type' => 'bar',
                'style' => ['format' => ['kind' => 'currency', 'currency' => 'USD']],
            ],
        ]);

        $this->getJson("/api/v1/widgets/{$widget->ulid}/render")
            ->assertOk()
            ->assertJsonPath('data.block.format.currency', 'USD');
    }

    public function test_a_dataset_without_semantic_types_emits_no_descriptors(): void
    {
        $this->seedSales();

        $definition = $this->definition();
        foreach ($definition['fields'] as $i => $field) {
            unset($definition['fields'][$i]['semanticType'], $definition['fields'][$i]['formatOptions']);
        }

        $dataset = Dataset::create([
            'data_source_id' => $this->dataSource()->id,
            'name' => 'Plain sales',
            'slug' => 'plain-'.fake()->unique()->lexify('????'),
            'definition' => $definition,
        ]);

        $widget = $this->widget($dataset, [
            'query' => ['dimensions' => [['field' => 'country']], 'metrics' => ['revenue']],
            'map' => ['labelCol' => 'country', 'valueCol' => 'revenue'],
            'display' => ['type' => 'bar', 'style' => []],
        ]);

        $block = $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertOk()->json('data.block');

        // The no-regression fence: payloads of existing datasets are unchanged.
        $this->assertArrayNotHasKey('format', $block);
    }

    public function test_a_pivot_carries_a_descriptor_per_measure(): void
    {
        $this->seedSales();
        $widget = $this->widget($this->dataset($this->dataSource()), [
            'pivot' => [
                'rows' => [['field' => 'country']],
                'cols' => [['field' => 'status']],
                'values' => [['metric' => 'revenue'], ['metric' => 'orders_count']],
            ],
            'display' => ['type' => 'pivot', 'style' => []],
        ]);
        $widget->forceFill(['kind' => 'pivot'])->save();

        $response = $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertOk();

        $this->assertSame('currency', $response->json('data.block.measures.0.format.kind'));
        $this->assertSame('BRL', $response->json('data.block.measures.0.format.currency'));
        $this->assertSame('number', $response->json('data.block.measures.1.format.kind'));
    }
}
