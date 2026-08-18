<?php

namespace Tests\Feature;

use App\Models\Widget;
use Tests\ClientDatabaseTestCase;

/**
 * End-to-end for the kind=sql half of format descriptors.
 *
 * A model widget inherits its intent from the dataset field it selects; a SQL
 * widget has no dataset, so WidgetRenderer infers it from the result itself
 * (SqlColumnFormats). This suite proves the inference is actually wired into
 * the pipeline — and, just as importantly, that it stays off where guessing
 * would be wrong: `SqlColumnFormatsTest` pins the rule, this pins the wiring
 * and the two failure modes a user would actually notice.
 */
class SqlWidgetFormatRenderTest extends ClientDatabaseTestCase
{
    private function widget(array $spec, string $name = 'SQL widget'): Widget
    {
        return Widget::create([
            'data_source_id' => $this->dataSource()->id,
            'kind' => 'sql',
            'name' => $name,
            'spec' => $spec + ['params' => []],
        ]);
    }

    public function test_a_money_measure_reaches_a_kpi_item_as_a_format_descriptor(): void
    {
        $this->seedSales();

        // The demo shape that started this: three KPIs over one row, printed
        // raw ("116952.36") in a pt-BR workspace next to a table showing
        // "3.604,54".
        $widget = $this->widget([
            'sql' => 'SELECT SUM(total) AS revenue, COUNT(*) AS orders, AVG(total) AS avg_ticket FROM orders',
            'map' => ['items' => [
                ['label' => 'Revenue', 'col' => 'revenue'],
                ['label' => 'Orders', 'col' => 'orders'],
                ['label' => 'Avg ticket', 'col' => 'avg_ticket'],
            ]],
            'display' => ['type' => 'kpis', 'style' => []],
        ]);

        $response = $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertOk();

        // Money by name, decimals by shape — the client re-renders it in the
        // reader's locale.
        $this->assertSame('currency', $response->json('data.block.items.0.format.kind'));
        $this->assertSame('currency', $response->json('data.block.items.2.format.kind'));
        // A bare row count with a neutral name is left exactly as it came:
        // under-formatting costs a separator, over-formatting prints a lie.
        $this->assertNull($response->json('data.block.items.1.format'));

        // The values themselves stay canonical on the wire — the server never
        // locale-formats.
        $this->assertMatchesRegularExpression('/^\d+(\.\d+)?$/', $response->json('data.block.items.0.value'));
    }

    public function test_a_year_column_is_never_localized_into_a_thousands_separator(): void
    {
        $this->seedSales();

        $widget = $this->widget([
            'sql' => "SELECT CAST(strftime('%Y', order_date) AS INTEGER) AS year, SUM(total) AS revenue "
                .'FROM orders GROUP BY 1 ORDER BY 1',
            'map' => ['labelCol' => 'year', 'valueCol' => 'revenue'],
            'display' => ['type' => 'bar', 'style' => []],
        ], 'Revenue by year');

        $response = $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertOk();

        $columns = collect($response->json('data.columns'))->keyBy('name');
        // "2.026" for a year would be worse than the bug being fixed.
        $this->assertArrayNotHasKey('format', $columns['year']);
        $this->assertSame('currency', $columns['revenue']['format']['kind']);
    }

    public function test_an_explicit_style_format_still_wins_over_the_inference(): void
    {
        $this->seedSales();

        $widget = $this->widget([
            'sql' => 'SELECT SUM(total) AS revenue FROM orders',
            'map' => ['items' => [['label' => 'Revenue', 'col' => 'revenue']]],
            'display' => [
                'type' => 'kpis',
                // What the builder's preferences panel writes.
                'style' => ['format' => ['kind' => 'number', 'decimals' => 0, 'compact' => true]],
            ],
        ]);

        $this->getJson("/api/v1/widgets/{$widget->ulid}/render")
            ->assertOk()
            ->assertJsonPath('data.block.items.0.format.kind', 'number')
            ->assertJsonPath('data.block.items.0.format.compact', true);
    }

    public function test_identifier_columns_are_left_alone_in_a_table(): void
    {
        $this->seedSales();

        $widget = $this->widget([
            'sql' => 'SELECT id AS customer_id, name AS customer FROM customers ORDER BY id',
            'map' => [],
            'display' => ['type' => 'table', 'style' => []],
        ], 'Customers');

        $response = $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertOk();

        $columns = collect($response->json('data.block.columns'))->keyBy('key');
        $this->assertArrayNotHasKey('format', $columns['customer_id']);
    }
}
