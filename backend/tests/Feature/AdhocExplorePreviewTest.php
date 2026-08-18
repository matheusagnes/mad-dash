<?php

namespace Tests\Feature;

use App\Models\Dataset;
use Tests\ClientDatabaseTestCase;

/**
 * The additive `table` input of POST /widgets/preview — ad-hoc exploration
 * ("ask without saving") straight off a connection, with no dataset row.
 *
 * The whole point of the extension is that it changes NOTHING downstream: the
 * transient model goes through the same compile → guard → transport → blocks
 * pipeline, so the assertions here are the same ones a saved model widget
 * gets — real aggregated values, no persistence, and no `sql` key anywhere in
 * the response.
 */
class AdhocExplorePreviewTest extends ClientDatabaseTestCase
{
    private function preview(array $payload)
    {
        return $this->postJson('/api/v1/widgets/preview', $payload);
    }

    private function byCountry(array $overrides = []): array
    {
        return array_merge([
            'query' => [
                'dimensions' => [['field' => 'country']],
                'metrics' => ['rows'],
                'orderBy' => [['ref' => 'rows', 'dir' => 'desc']],
            ],
            'display' => ['type' => 'bar', 'style' => ['title' => 'Customers by country']],
        ], $overrides);
    }

    public function test_previewing_a_data_source_table_renders_a_block_without_any_dataset(): void
    {
        $this->seedSales();
        $dataSource = $this->dataSource();

        $response = $this->preview([
            'dataSourceUlid' => $dataSource->ulid,
            'table' => 'customers',
            'kind' => 'model',
            'spec' => $this->byCountry(),
        ]);

        $response->assertOk()
            ->assertJsonPath('data.block.type', 'bar')
            ->assertJsonPath('data.block.title', 'Customers by country');

        // One customer per country in the fixture (BR / DE / JP).
        $data = $response->json('data.block.data');
        $labels = array_column($data, 'label');
        $this->assertContains('BR', $labels);
        $this->assertContains('JP', $labels);
        foreach ($data as $item) {
            $this->assertSame(1, (int) $item['value']);
        }

        // Nothing was persisted: exploring is not modelling.
        $this->assertSame(0, Dataset::query()->withTrashed()->count());
    }

    public function test_the_synthesized_model_exposes_every_column_as_a_field(): void
    {
        $this->seedSales();
        $dataSource = $this->dataSource();

        $response = $this->preview([
            'dataSourceUlid' => $dataSource->ulid,
            'table' => 'orders',
            'kind' => 'model',
            'spec' => [
                'query' => [
                    // customer_id and total are columns nobody modelled — the
                    // synthesized model exposes every one of them as a ref.
                    'dimensions' => [['field' => 'customer_id']],
                    'metrics' => ['sum_total'],
                    'filters' => [['field' => 'status', 'op' => '=', 'value' => 'paid']],
                    'orderBy' => [['ref' => 'sum_total', 'dir' => 'desc']],
                ],
                'display' => ['type' => 'table', 'style' => []],
            ],
        ]);

        // Three paid orders: customers 1 (120.5 + 80) and 3 (300.75).
        $response->assertOk()->assertJsonPath('data.block.type', 'table');
        $this->assertCount(2, $response->json('data.block.rows'));
        $this->assertSame(
            ['customer_id', 'sum_total'],
            array_column($response->json('data.columns'), 'ref'),
        );
    }

    public function test_an_unknown_table_is_refused_before_any_query_runs(): void
    {
        $this->seedSales();
        $dataSource = $this->dataSource();

        $this->preview([
            'dataSourceUlid' => $dataSource->ulid,
            'table' => 'orders; DROP TABLE customers',
            'kind' => 'model',
            'spec' => $this->byCountry(),
        ])
            ->assertStatus(422)
            ->assertJsonPath('error.details.reason', 'table_not_found');

        // The injection attempt did not touch the client database.
        $this->assertSame(
            4,
            (int) $this->clientPdo->query('SELECT COUNT(*) FROM customers')->fetchColumn(),
        );
    }

    public function test_a_saved_dataset_still_wins_over_the_table_hint(): void
    {
        $this->seedSales();
        $dataSource = $this->dataSource();
        $dataset = Dataset::create([
            'data_source_id' => $dataSource->id,
            'name' => 'Orders',
            'slug' => 'orders-'.fake()->unique()->lexify('????'),
            'definition' => [
                'primary' => 'o',
                'tables' => [['alias' => 'o', 'name' => 'orders']],
                'joins' => [],
                'fields' => [
                    ['name' => 'status', 'label' => 'Status', 'type' => 'string', 'table' => 'o', 'column' => 'status'],
                ],
                'metrics' => [['name' => 'orders_count', 'label' => 'Orders', 'agg' => 'count', 'field' => '*']],
            ],
        ]);

        // `country` only exists in the ad-hoc customers model — resolving it
        // would prove the table hint took over the saved dataset.
        $this->preview([
            'datasetUlid' => $dataset->ulid,
            'table' => 'customers',
            'kind' => 'model',
            'spec' => $this->byCountry(),
        ])->assertStatus(422);
    }

    public function test_the_ad_hoc_preview_response_carries_no_sql_key_anywhere(): void
    {
        $this->seedSales();
        $dataSource = $this->dataSource();

        $response = $this->preview([
            'dataSourceUlid' => $dataSource->ulid,
            'table' => 'orders',
            'kind' => 'model',
            'spec' => $this->byCountry([
                'query' => [
                    'dimensions' => [['field' => 'status']],
                    'metrics' => ['rows'],
                    'orderBy' => [],
                ],
            ]),
        ]);

        $response->assertOk();
        $this->assertNoSqlKeyAnywhere($response->json());
        $this->assertStringNotContainsStringIgnoringCase('select', $response->getContent());
    }

    /**
     * The literal spec shapes the explore client emits on "salvar como
     * widget" (frontend lib/question-spec). If the validator ever stops
     * accepting one of them, saving an explored question breaks — and it
     * would break at the very end of the flow, after the work was done.
     */
    public function test_the_specs_the_explore_client_saves_pass_the_widget_validator(): void
    {
        $this->seedSales();
        $dataSource = $this->dataSource();
        $dataset = Dataset::create([
            'data_source_id' => $dataSource->id,
            'name' => 'Sales',
            'slug' => 'sales-'.fake()->unique()->lexify('????'),
            'definition' => [
                'primary' => 'o',
                'tables' => [['alias' => 'o', 'name' => 'orders']],
                'joins' => [],
                'fields' => [
                    ['name' => 'order_date', 'label' => 'Order date', 'type' => 'date', 'table' => 'o', 'column' => 'order_date'],
                    ['name' => 'status', 'label' => 'Status', 'type' => 'string', 'table' => 'o', 'column' => 'status'],
                    ['name' => 'total', 'label' => 'Total', 'type' => 'number', 'table' => 'o', 'column' => 'total'],
                ],
                'metrics' => [['name' => 'revenue', 'label' => 'Revenue', 'agg' => 'sum', 'field' => 'total']],
            ],
        ]);

        $this->postJson('/api/v1/widgets', [
            'name' => 'Pergunta sobre Sales',
            'datasetUlid' => $dataset->ulid,
            'kind' => 'model',
            'spec' => [
                'query' => [
                    'dimensions' => [['field' => 'status']],
                    'metrics' => ['revenue'],
                    'filters' => [['field' => 'status', 'op' => '=', 'value' => 'paid']],
                    'orderBy' => [['ref' => 'revenue', 'dir' => 'desc']],
                    'limit' => 100,
                ],
                'display' => ['type' => 'bar', 'style' => []],
            ],
        ])->assertCreated();

        $this->postJson('/api/v1/widgets', [
            'name' => 'Pergunta dinâmica',
            'datasetUlid' => $dataset->ulid,
            'kind' => 'pivot',
            'spec' => [
                'pivot' => [
                    'rows' => [['field' => 'status']],
                    'cols' => [['field' => 'order_date']],
                    'values' => [['metric' => 'revenue']],
                    'options' => [
                        'rowTotals' => true,
                        'colTotals' => true,
                        'grandTotal' => true,
                        'rowSubtotals' => false,
                    ],
                    'filters' => [],
                ],
                'display' => ['style' => []],
            ],
        ])->assertCreated();
    }

    /** A render/preview response must not contain a key named `sql`, at any depth. */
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
