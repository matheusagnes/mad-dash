<?php

namespace Tests\Feature;

use App\Models\BrowseTable;
use App\Models\Dashboard;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\User;
use App\Models\Widget;
use App\Models\XrayRun;
use App\Services\Dashboards\LayoutDoc;
use App\Services\Dashboards\LayoutSanitizer;
use App\Services\DatabaseManager\SchemaCache;
use App\Services\Widgets\WidgetSpecValidator;
use Tests\ClientDatabaseTestCase;

/**
 * X-ray end to end: one click over a physical table produces a real model,
 * real widgets and a real dashboard draft — every one of them editable and
 * deletable like anything a user built by hand — and "descartar" takes exactly
 * what it created back out.
 */
class XrayTest extends ClientDatabaseTestCase
{
    protected function setUp(): void
    {
        parent::setUp();
        $this->seedSales();
    }

    private function readySource(): DataSource
    {
        $dataSource = $this->dataSource();
        app(SchemaCache::class)->sync($dataSource);

        return $dataSource;
    }

    /** @return array<string, mixed> */
    private function xray(DataSource $dataSource, string $table = 'orders', array $extra = []): array
    {
        return $this->postJson('/api/v1/browse/xray', array_merge([
            'datasource' => $dataSource->ulid,
            'table' => $table,
        ], $extra))->assertCreated()->json();
    }

    // --- generation -------------------------------------------------------

    public function test_it_builds_a_model_widgets_and_a_dashboard_from_one_table(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->readySource();

        $payload = $this->xray($dataSource, 'orders', ['name' => 'Raio-X: pedidos']);

        $dashboard = Dashboard::query()->where('ulid', $payload['data']['ulid'])->firstOrFail();
        $this->assertSame('Raio-X: pedidos', $dashboard->name);

        $run = XrayRun::query()->where('dashboard_id', $dashboard->id)->firstOrFail();
        $this->assertTrue($run->dataset_generated);
        $this->assertSame('orders', $run->source_table);

        // The model is an ordinary dataset over the table.
        $dataset = Dataset::query()->whereKey($run->dataset_id)->firstOrFail();
        $this->assertSame('orders', $dataset->definition['tables'][0]['name']);
        $this->assertContains('total_rows', array_column($dataset->definition['metrics'], 'name'));

        // Every widget it created exists and is on the draft layout.
        $widgets = Widget::query()->whereIn('ulid', $run->widgetUlids())->get();
        $this->assertCount(count($run->widgetUlids()), $widgets);

        $items = LayoutDoc::widgetItems($dashboard->layout_json);
        $this->assertSame($run->widgetUlids(), array_column($items, 'widget'));
    }

    public function test_the_generated_cards_cover_the_expected_slots(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->readySource();

        $payload = $this->xray($dataSource, 'orders', [
            'labels' => [
                'kpis' => 'Indicadores',
                'rowCount' => 'Registros',
                'overTime' => 'ao longo do tempo',
                'by' => 'por',
                'sample' => 'Amostra',
            ],
        ]);

        $ulids = $payload['meta']['xray']['widgets'];
        $names = Widget::query()->whereIn('ulid', $ulids)->pluck('name', 'ulid');

        $ordered = array_map(fn (string $ulid) => $names[$ulid], $ulids);

        $this->assertSame('Indicadores', $ordered[0]);
        $this->assertContains('Amostra', $ordered);
        // order_date is a date column, so a time series was planned.
        $this->assertNotEmpty(array_filter($ordered, fn (string $n) => str_contains($n, 'ao longo do tempo')));
        // status has three distinct values, so a breakdown was planned.
        $this->assertNotEmpty(array_filter($ordered, fn (string $n) => str_contains($n, 'por status')));
    }

    /**
     * The vocabulary has to reach the MODEL, not just the widget titles: a
     * generated title is composed from a metric label, so a half-translated
     * vocabulary produced "Sum of total ao longo do tempo" on a pt-BR studio.
     */
    public function test_the_vocabulary_also_names_the_generated_metrics(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->readySource();

        $payload = $this->xray($dataSource, 'orders', [
            'labels' => [
                'kpis' => 'Indicadores',
                'rowCount' => 'Registros',
                'overTime' => 'ao longo do tempo',
                'by' => 'por',
                'sample' => 'Amostra',
                'sum' => 'Soma',
                'avg' => 'Média',
                'of' => 'de',
            ],
        ]);

        $dataset = Dataset::query()->where('ulid', $payload['meta']['xray']['dataset'])->firstOrFail();
        $labels = array_column($dataset->definition['metrics'], 'label', 'field');

        $this->assertSame('Registros', $labels['*']);
        $this->assertSame('Soma de total', $labels['total']);

        // …and therefore no widget title is bilingual any more.
        $names = Widget::query()->whereIn('ulid', $payload['meta']['xray']['widgets'])->pluck('name');
        $this->assertContains('Soma de total ao longo do tempo', $names->all());
        $this->assertContains('Soma de total por status', $names->all());
        $this->assertEmpty($names->filter(fn (string $n) => str_contains($n, 'Sum of'))->all());
    }

    /** The same vocabulary on "criar modelo a partir desta tabela". */
    public function test_create_model_from_table_accepts_the_metric_vocabulary(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->readySource();

        $created = $this->postJson('/api/v1/browse/models', [
            'datasource' => $dataSource->ulid,
            'table' => 'orders',
            'name' => 'Pedidos',
            'labels' => ['rowCount' => 'Registros', 'sum' => 'Soma', 'avg' => 'Média', 'of' => 'de'],
        ])->assertCreated()->json('data');

        $dataset = Dataset::query()->where('ulid', $created['ulid'])->firstOrFail();
        $labels = array_column($dataset->definition['metrics'], 'label', 'field');

        $this->assertSame('Registros', $labels['*']);
        $this->assertSame('Soma de total', $labels['total']);

        // No vocabulary = the neutral English defaults, unchanged.
        $plain = $this->postJson('/api/v1/browse/models', [
            'datasource' => $dataSource->ulid,
            'table' => 'orders',
            'name' => 'Orders',
        ])->assertCreated()->json('data');

        $english = Dataset::query()->where('ulid', $plain['ulid'])->firstOrFail();
        $this->assertSame(
            'Sum of total',
            array_column($english->definition['metrics'], 'label', 'field')['total'],
        );
    }

    public function test_every_generated_widget_validates_against_the_spec_validator(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->readySource();

        $payload = $this->xray($dataSource, 'orders');
        $validator = app(WidgetSpecValidator::class);

        $widgets = Widget::query()->whereIn('ulid', $payload['meta']['xray']['widgets'])->with('dataset')->get();

        $this->assertGreaterThan(1, $widgets->count());

        foreach ($widgets as $widget) {
            // Throws on any violation — the assertion is that it does not.
            $validator->validate($widget->spec, $widget->kind, $dataSource->engine, $widget->dataset);
            $this->assertNotEmpty($widget->spec);
        }
    }

    public function test_the_generated_widgets_actually_render(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->readySource();

        $payload = $this->xray($dataSource, 'orders');

        foreach ($payload['meta']['xray']['widgets'] as $ulid) {
            $this->getJson("/api/v1/widgets/{$ulid}/render")->assertOk();
        }
    }

    // --- formatting -------------------------------------------------------

    public function test_the_kpi_row_carries_a_format_descriptor_for_every_number(): void
    {
        // The first number a new user ever sees. Without a descriptor the
        // renderer prints the canonical string verbatim — "196285.43" where
        // every hand-built widget in the product prints "196.285,43".
        $this->actingAsOrgUser('owner');
        $dataSource = $this->readySource();

        $payload = $this->xray($dataSource, 'orders');
        $kpis = $this->getJson("/api/v1/widgets/{$payload['meta']['xray']['widgets'][0]}/render")
            ->assertOk()
            ->json('data.block');

        $this->assertSame('kpis', $kpis['type']);

        foreach ($kpis['items'] as $item) {
            $this->assertArrayHasKey('format', $item, $item['label']);
        }

        // The row count is a number of rows; `total` is money.
        $this->assertSame(['kind' => 'number'], $kpis['items'][0]['format']);
        $this->assertSame('currency', $kpis['items'][1]['format']['kind']);
    }

    public function test_the_generated_model_infers_the_presentation_intent_of_its_columns(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->readySource();

        $payload = $this->xray($dataSource, 'orders');
        $run = XrayRun::query()
            ->where('dashboard_id', Dashboard::query()->where('ulid', $payload['data']['ulid'])->value('id'))
            ->firstOrFail();

        $fields = collect(Dataset::query()->whereKey($run->dataset_id)->firstOrFail()->definition['fields'])
            ->keyBy('name');

        $this->assertSame('currency', $fields['total']['semanticType']);
        // A foreign key is a number the way a phone number is: no grouping.
        $this->assertArrayNotHasKey('semanticType', $fields['customer_id']);
        // Dates and text carry no numeric intent at all.
        $this->assertArrayNotHasKey('semanticType', $fields['order_date']);
        $this->assertArrayNotHasKey('semanticType', $fields['status']);
    }

    public function test_the_organizations_currency_lands_on_the_generated_money_columns(): void
    {
        config(['mad-dash.browse.currency' => 'BRL']);

        $this->actingAsOrgUser('owner');
        $dataSource = $this->readySource();

        $payload = $this->xray($dataSource, 'orders');
        $kpis = $this->getJson("/api/v1/widgets/{$payload['meta']['xray']['widgets'][0]}/render")
            ->assertOk()
            ->json('data.block');

        $this->assertSame(
            ['kind' => 'currency', 'currency' => 'BRL'],
            $kpis['items'][1]['format'],
        );
    }

    public function test_a_breakdown_and_a_time_series_inherit_the_same_descriptor(): void
    {
        // One format channel, whatever the chart: the money that reads
        // "R$ 1.000" in the KPI row must not read "1000" on the bar next to it.
        config(['mad-dash.browse.currency' => 'BRL']);

        $this->actingAsOrgUser('owner');
        $dataSource = $this->readySource();

        $payload = $this->xray($dataSource, 'orders');
        $found = ['area' => false, 'bar' => false, 'donut' => false];

        foreach ($payload['meta']['xray']['widgets'] as $ulid) {
            $block = $this->getJson("/api/v1/widgets/{$ulid}/render")->assertOk()->json('data.block');

            if ($block['type'] === 'area') {
                $found['area'] = true;
                $this->assertSame('currency', $block['series'][0]['format']['kind']);
            }

            if (in_array($block['type'], ['bar', 'donut'], true)) {
                $found[$block['type']] = true;
                $this->assertSame('currency', $block['format']['kind']);
            }
        }

        $this->assertTrue($found['area'], 'no time series was generated');
        $this->assertTrue($found['bar'] || $found['donut'], 'no breakdown was generated');
    }

    public function test_the_widget_cap_is_enforced(): void
    {
        config(['mad-dash.browse.xray.max_widgets' => 2]);

        $this->actingAsOrgUser('owner');
        $dataSource = $this->readySource();

        $payload = $this->xray($dataSource, 'orders');

        $this->assertCount(2, $payload['meta']['xray']['widgets']);
    }

    public function test_the_layout_never_exceeds_the_sanitizer_cap(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->readySource();

        $payload = $this->xray($dataSource, 'orders');
        $dashboard = Dashboard::query()->where('ulid', $payload['data']['ulid'])->firstOrFail();

        $this->assertLessThanOrEqual(
            LayoutSanitizer::MAX_LAYOUT_ITEMS,
            count(LayoutDoc::items($dashboard->layout_json)),
        );
    }

    public function test_a_text_only_table_still_produces_a_dashboard(): void
    {
        $this->clientPdo->exec('CREATE TABLE notes (label TEXT, body TEXT)');
        $this->clientPdo->exec("INSERT INTO notes (label, body) VALUES ('a', 'x'), ('b', 'y'), ('a', 'z')");

        $this->actingAsOrgUser('owner');
        $dataSource = $this->readySource();

        $payload = $this->xray($dataSource, 'notes');

        $this->assertNotEmpty($payload['meta']['xray']['widgets']);
        // No numeric measure exists, so the KPI row is the row count alone.
        $kpi = Widget::query()->where('ulid', $payload['meta']['xray']['widgets'][0])->firstOrFail();
        $this->assertSame(['total_rows'], $kpi->spec['query']['metrics']);
    }

    // --- from an existing model -------------------------------------------

    public function test_it_can_x_ray_an_existing_model(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->readySource();

        $created = $this->postJson('/api/v1/browse/models', [
            'datasource' => $dataSource->ulid,
            'table' => 'orders',
            'name' => 'Pedidos',
        ])->assertCreated()->json('data');

        $payload = $this->postJson('/api/v1/browse/xray', ['dataset' => $created['ulid']])
            ->assertCreated()->json();

        $run = XrayRun::query()->where('dashboard_id', Dashboard::query()
            ->where('ulid', $payload['data']['ulid'])->value('id'))->firstOrFail();

        $this->assertFalse($run->dataset_generated);
        $this->assertNull($run->source_table);
        // No raw sample without a table X-ray owns: the sample is a model table.
        $sample = Widget::query()->where('ulid', end($payload['meta']['xray']['widgets']))->firstOrFail();
        $this->assertSame('model', $sample->kind);
    }

    // --- provenance + discard ---------------------------------------------

    public function test_the_provenance_endpoint_answers_for_generated_and_hand_built_dashboards(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->readySource();

        $payload = $this->xray($dataSource, 'orders');
        $ulid = $payload['data']['ulid'];

        $this->getJson("/api/v1/browse/xray/{$ulid}")
            ->assertOk()
            ->assertJsonPath('data.dashboard', $ulid)
            ->assertJsonPath('data.datasetGenerated', true);

        $hand = $this->postJson('/api/v1/dashboards', ['name' => 'Feito à mão'])->assertCreated()->json('data');

        $this->getJson("/api/v1/browse/xray/{$hand['ulid']}")
            ->assertOk()
            ->assertJsonPath('data', null);
    }

    public function test_discard_trashes_everything_it_created(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->readySource();

        $payload = $this->xray($dataSource, 'orders');
        $ulid = $payload['data']['ulid'];
        $widgets = $payload['meta']['xray']['widgets'];
        $datasetUlid = $payload['meta']['xray']['dataset'];

        $this->deleteJson("/api/v1/browse/xray/{$ulid}")->assertNoContent();

        $this->assertSame(0, Dashboard::query()->where('ulid', $ulid)->count());
        $this->assertSame(0, Widget::query()->whereIn('ulid', $widgets)->count());
        $this->assertSame(0, Dataset::query()->where('ulid', $datasetUlid)->count());
        $this->assertSame(0, XrayRun::query()->count());

        // Soft deletes: everything is recoverable from the trash.
        $this->assertSame(1, Dashboard::withTrashed()->where('ulid', $ulid)->count());
        $this->assertSame(count($widgets), Widget::withTrashed()->whereIn('ulid', $widgets)->count());
    }

    public function test_discard_keeps_a_model_the_user_already_owned(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->readySource();

        $created = $this->postJson('/api/v1/browse/models', [
            'datasource' => $dataSource->ulid,
            'table' => 'orders',
        ])->assertCreated()->json('data');

        $payload = $this->postJson('/api/v1/browse/xray', ['dataset' => $created['ulid']])
            ->assertCreated()->json();

        $this->deleteJson("/api/v1/browse/xray/{$payload['data']['ulid']}")->assertNoContent();

        $this->assertSame(1, Dataset::query()->where('ulid', $created['ulid'])->count());
    }

    public function test_discarding_a_hand_built_dashboard_is_a_404(): void
    {
        $this->actingAsOrgUser('owner');

        $hand = $this->postJson('/api/v1/dashboards', ['name' => 'Feito à mão'])->assertCreated()->json('data');

        $this->deleteJson("/api/v1/browse/xray/{$hand['ulid']}")->assertNotFound();
    }

    // --- refusals + permissions -------------------------------------------

    public function test_a_table_the_semantic_layer_cannot_address_is_refused_gracefully(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->readySource();

        // An index row for a table name no identifier rule accepts.
        BrowseTable::create([
            'organization_id' => $this->organization->id,
            'data_source_id' => $dataSource->id,
            'table_name' => 'weird name',
            'table_type' => 'table',
            'columns_count' => 1,
            'columns_json' => [['name' => 'a', 'type' => 'TEXT']],
            'search_text' => 'weird name a',
            'synced_at' => now(),
        ]);

        $this->postJson('/api/v1/browse/xray', [
            'datasource' => $dataSource->ulid,
            'table' => 'weird name',
        ])
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'validation.failed')
            ->assertJsonPath('error.details.reason', 'table_not_supported');

        // The same table refuses a preview rather than half-working.
        $this->getJson('/api/v1/browse/tables/preview?datasource='.$dataSource->ulid.'&table=weird name')
            ->assertStatus(422)
            ->assertJsonPath('error.details.reason', 'table_not_supported');
    }

    public function test_a_request_without_a_table_or_a_model_is_refused(): void
    {
        $this->actingAsOrgUser('owner');

        $this->postJson('/api/v1/browse/xray', [])
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'validation.failed');
    }

    public function test_a_viewer_cannot_generate_or_discard(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->readySource();
        $payload = $this->xray($dataSource, 'orders');

        $viewer = User::factory()->create(['current_organization_id' => $this->organization->id]);
        $this->organization->users()->attach($viewer->id, ['role' => 'viewer', 'joined_at' => now()]);
        $this->actingAs($viewer);

        $this->postJson('/api/v1/browse/xray', [
            'datasource' => $dataSource->ulid,
            'table' => 'orders',
        ])->assertForbidden();

        $this->deleteJson("/api/v1/browse/xray/{$payload['data']['ulid']}")->assertForbidden();

        // Reading the provenance is fine — the banner is not a mutation.
        $this->getJson("/api/v1/browse/xray/{$payload['data']['ulid']}")->assertOk();
    }

    public function test_a_restricted_connection_cannot_be_x_rayed_without_a_grant(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->readySource();
        $dataSource->forceFill(['restricted' => true])->save();

        $member = User::factory()->create(['current_organization_id' => $this->organization->id]);
        $this->organization->users()->attach($member->id, ['role' => 'editor', 'joined_at' => now()]);
        $this->actingAs($member);

        $this->postJson('/api/v1/browse/xray', [
            'datasource' => $dataSource->ulid,
            'table' => 'orders',
        ])->assertNotFound();

        $this->postJson('/api/v1/browse/models', [
            'datasource' => $dataSource->ulid,
            'table' => 'orders',
        ])->assertNotFound();
    }

    // --- "create model from this table" -----------------------------------

    public function test_creating_a_model_from_a_table_maps_columns_and_metrics(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->readySource();

        $dataset = $this->postJson('/api/v1/browse/models', [
            'datasource' => $dataSource->ulid,
            'table' => 'order_items',
            'name' => 'Itens do pedido',
        ])->assertCreated()->json('data');

        $this->assertSame('Itens do pedido', $dataset['name']);
        $this->assertSame(
            ['id', 'order_id', 'product', 'qty', 'price'],
            array_column($dataset['definition']['fields'], 'name'),
        );

        $metrics = array_column($dataset['definition']['metrics'], 'name');
        $this->assertContains('total_rows', $metrics);
        // qty and price are measures; the primary key and the foreign key are not.
        $this->assertContains('sum_qty', $metrics);
        $this->assertContains('sum_price', $metrics);
        $this->assertNotContains('sum_id', $metrics);
        $this->assertNotContains('sum_order_id', $metrics);
    }
}
