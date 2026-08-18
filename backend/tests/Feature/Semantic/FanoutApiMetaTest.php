<?php

namespace Tests\Feature\Semantic;

use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\Widget;
use Tests\ClientDatabaseTestCase;

/**
 * The fan-out trust signal on the WIRE: `meta.fanoutSafe` +
 * `meta.dedupedAliases` on the dataset preview and on model-widget renders,
 * so the builder can show it without inspecting SQL (which never leaves the
 * server).
 */
class FanoutApiMetaTest extends ClientDatabaseTestCase
{
    /** orders ─many→ order_items, both keyed. */
    private function definition(bool $declared = true): array
    {
        $tables = [
            ['alias' => 'o', 'name' => 'orders'] + ($declared ? ['key' => 'id'] : []),
            ['alias' => 'i', 'name' => 'order_items'] + ($declared ? ['key' => 'id'] : []),
        ];
        $join = ['left' => 'o', 'right' => 'i', 'type' => 'left',
            'on' => [['left' => 'id', 'right' => 'order_id']]];
        if ($declared) {
            $join['cardinality'] = 'many';
        }

        return [
            'primary' => 'o',
            'tables' => $tables,
            'joins' => [$join],
            'fields' => [
                ['name' => 'total', 'label' => 'Total', 'type' => 'number', 'table' => 'o', 'column' => 'total'],
                ['name' => 'product', 'label' => 'Product', 'type' => 'string', 'table' => 'i', 'column' => 'product'],
            ],
            'metrics' => [
                ['name' => 'revenue', 'label' => 'Revenue', 'agg' => 'sum', 'field' => 'total'],
            ],
        ];
    }

    private function makeDataset(DataSource $dataSource, bool $declared = true): Dataset
    {
        return Dataset::create([
            'data_source_id' => $dataSource->id,
            'name' => 'Sales',
            'slug' => 'sales-'.fake()->unique()->lexify('????'),
            'definition' => $this->definition($declared),
        ]);
    }

    private function previewQuery(): array
    {
        return ['dimensions' => ['product'], 'metrics' => ['revenue']];
    }

    public function test_preview_reports_the_deduplicated_aliases(): void
    {
        $this->seedSales();
        $dataset = $this->makeDataset($this->dataSource());

        $response = $this->postJson("/api/v1/datasets/{$dataset->ulid}/preview", [
            'query' => $this->previewQuery(),
        ]);

        $response->assertOk()
            ->assertJsonPath('meta.fanoutSafe', true)
            ->assertJsonPath('meta.dedupedAliases', ['o'])
            ->assertJsonPath('meta.warnings', []);

        // Order #1 (120.50) has two items and must count 120.50 under each.
        $byProduct = [];
        foreach ($response->json('data.rows') as [$product, $revenue]) {
            $byProduct[$product] = $revenue;
        }
        $this->assertEqualsWithDelta(120.5, $byProduct['Café ☕'], 0.001);
        $this->assertEqualsWithDelta(120.5, $byProduct['Filter'], 0.001);

        $this->assertNoSqlKeyAnywhere($response->json());
    }

    public function test_preview_is_honest_when_it_cannot_deduplicate(): void
    {
        $this->seedSales();
        $dataset = $this->makeDataset($this->dataSource(), declared: false);

        $this->postJson("/api/v1/datasets/{$dataset->ulid}/preview", ['query' => $this->previewQuery()])
            ->assertOk()
            ->assertJsonPath('meta.fanoutSafe', false)
            ->assertJsonPath('meta.dedupedAliases', [])
            ->assertJsonPath('meta.warnings', ['fanout']);
    }

    public function test_model_widget_render_carries_the_signal_too(): void
    {
        $this->seedSales();
        $dataset = $this->makeDataset($this->dataSource());
        $widget = Widget::create([
            'dataset_id' => $dataset->id,
            'data_source_id' => $dataset->data_source_id,
            'kind' => 'model',
            'name' => 'Revenue by product',
            'spec' => [
                'query' => $this->previewQuery(),
                'params' => [],
                'map' => ['labelCol' => 'product', 'valueCol' => 'revenue'],
                'display' => ['type' => 'bar', 'style' => ['title' => 'Revenue by product']],
            ],
        ]);

        $response = $this->getJson("/api/v1/widgets/{$widget->ulid}/render");

        $response->assertOk()
            ->assertJsonPath('meta.fanoutSafe', true)
            ->assertJsonPath('meta.dedupedAliases', ['o']);

        $this->assertNoSqlKeyAnywhere($response->json());
    }

    /** The API never returns SQL to any client (recursive assertion). */
    private function assertNoSqlKeyAnywhere(mixed $payload, string $path = 'response'): void
    {
        if (! is_array($payload)) {
            return;
        }

        foreach ($payload as $key => $value) {
            if (is_string($key)) {
                $this->assertNotSame('sql', strtolower($key), "Key `sql` leaked at {$path}.{$key}");
            }
            $this->assertNoSqlKeyAnywhere($value, $path.'.'.$key);
        }
    }
}
