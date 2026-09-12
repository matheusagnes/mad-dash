<?php

namespace Tests\Feature;

use App\Models\Dashboard;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\User;
use App\Models\Widget;
use App\Services\Dashboards\LayoutDoc;
use App\Services\DatabaseManager\SchemaCache;
use App\Services\Widgets\WidgetWriter;
use Tests\ClientDatabaseTestCase;

class BusinessKitTest extends ClientDatabaseTestCase
{
    private const URL = '/api/v1/browse/business-kits';

    private function source(): DataSource
    {
        $this->actingAsOrgUser('owner');
        $this->seedSales();
        $source = $this->dataSource();
        app(SchemaCache::class)->sync($source);

        return $source;
    }

    private function payload(DataSource $source, array $extra = []): array
    {
        return array_replace([
            'kit' => 'sales', 'datasource' => $source->ulid, 'table' => 'orders',
            'name' => 'Sales kit', 'description' => 'One row per sale. Sum and average of non-null values.',
            'mapping' => ['date' => 'order_date', 'value' => 'total', 'group' => 'status'],
        ], $extra);
    }

    private function blocks(array $payload): array
    {
        $id = $this->postJson(self::URL, $payload)->assertCreated()->json('data.ulid');
        $dashboard = Dashboard::where('ulid', $id)->firstOrFail();
        $this->assertNull($dashboard->published_version_id);
        $this->assertSame($payload['description'], $dashboard->description);

        return array_map(fn ($item) => $this->getJson('/api/v1/widgets/'.$item['widget'].'/render')
            ->assertOk()->json('data.block'), LayoutDoc::widgetItems($dashboard->layout_json));
    }

    public function test_preview_and_field_listing_create_nothing_and_do_not_return_sql(): void
    {
        $source = $this->source();
        $fields = $this->getJson(self::URL.'/fields?'.http_build_query([
            'datasource' => $source->ulid, 'table' => 'orders',
        ]))->assertOk()->json('data');
        $this->assertSame('number', array_column($fields, 'type', 'name')['total']);
        $this->postJson(self::URL.'/preview', $this->payload($source))
            ->assertOk()->assertJsonPath('data.cards.0.type', 'kpis');
        $this->assertSame(0, Dashboard::count());
        $this->assertSame(0, Dataset::count());
        $this->assertSame(0, Widget::count());
    }

    public function test_sales_respects_the_explicit_status_mapping_and_currency_and_all_cards_render(): void
    {
        $source = $this->source();
        $blocks = $this->blocks($this->payload($source, [
            'mapping' => ['date' => 'order_date', 'value' => 'total', 'group' => 'status', 'status' => 'status'],
            'statusValue' => 'paid', 'currency' => 'BRL',
        ]));
        $this->assertEquals(3, $blocks[0]['items'][0]['value']);
        $this->assertEquals(501.25, $blocks[0]['items'][1]['value']);
        $this->assertEqualsWithDelta(501.25 / 3, $blocks[0]['items'][2]['value'], 0.001);
        $this->assertSame('currency', $blocks[0]['items'][1]['format']['kind']);
        $definition = Dataset::firstOrFail()->definition;
        $this->assertNotContains('customer_id', array_column($definition['fields'], 'column'));
        $this->assertSame(['kpis', 'area', 'bar', 'table'], array_column($blocks, 'type'));
    }

    public function test_reviewed_notes_are_saved_and_rendered_unchanged_without_inventing_a_source(): void
    {
        $source = $this->source();
        $payload = $this->payload($source, [
            'locale' => 'pt-BR', 'readerSource' => '  Vendas do ERP fictício  ',
            'mapping' => ['date' => 'order_date', 'value' => 'total', 'group' => 'status', 'status' => 'status'],
            'statusValue' => 'paid',
        ]);
        $cards = $this->postJson(self::URL.'/preview', $payload)->assertOk()->json('data.cards');
        $this->assertSame(0, Widget::count());
        $this->assertSame(0, Dataset::count());
        $this->assertSame(0, Dashboard::count());
        $this->assertStringContainsString('contagem de linhas após os filtros', $cards[0]['readerNotes']['definition']);
        $this->assertStringContainsString('soma dos valores não nulos de Total', $cards[0]['readerNotes']['definition']);
        $this->assertStringContainsString('Incluir somente Status = "paid"', $cards[0]['readerNotes']['definition']);
        $this->assertStringContainsString('Agrupamento por Order date (mês)', $cards[1]['readerNotes']['definition']);
        $this->assertStringContainsString('até 10 grupos com os maiores valores', $cards[2]['readerNotes']['definition']);
        $this->assertStringContainsString('até 50 dias com registros, do mais recente ao mais antigo', $cards[3]['readerNotes']['definition']);
        $id = $this->postJson(self::URL, $payload)->assertCreated()->json('data.ulid');
        $dashboard = Dashboard::where('ulid', $id)->firstOrFail();
        $this->assertNull($dashboard->published_version_id);
        foreach ($dashboard->widgetUlids() as $index => $ulid) {
            $notes = $cards[$index]['readerNotes'];
            $this->assertSame('Vendas do ERP fictício', $notes['source']);
            $this->assertSame($notes, Widget::where('ulid', $ulid)->firstOrFail()->spec['display']['style']['readerNotes']);
            $this->getJson('/api/v1/widgets/'.$ulid.'/render')->assertOk()->assertJsonPath('meta.readerNotes', $notes);
        }
        $withoutSource = $this->postJson(self::URL.'/preview', $this->payload($source))->assertOk()->json('data.cards');
        foreach ($withoutSource as $card) {
            $this->assertArrayNotHasKey('source', $card['readerNotes']);
            $this->assertStringNotContainsString($source->database, $card['readerNotes']['definition']);
            $this->assertStringContainsString('The kit applies no fixed filter.', $card['readerNotes']['definition']);
        }
    }

    public function test_note_inputs_are_validated_before_preview_and_creation(): void
    {
        $source = $this->source();
        foreach ([['locale' => 'unknown'], ['readerSource' => str_repeat('á', 301)], ['readerSource' => ['bad']]] as $extra) {
            foreach (['/preview', ''] as $suffix) {
                $this->postJson(self::URL.$suffix, $this->payload($source, $extra))->assertUnprocessable();
            }
        }
        // Escaping exact status values can exceed the note limit despite valid input lengths.
        $long = $this->payload($source, [
            'locale' => 'es', 'labels' => ['count' => str_repeat('c', 120), 'sum' => str_repeat('s', 120), 'avg' => str_repeat('a', 120)],
            'mapping' => ['date' => 'order_date', 'value' => 'total', 'status' => 'status'],
            'statusValue' => str_repeat("a\x01", 100),
        ]);
        // This bounded input remains a complete, untruncated definition in the preview.
        $cards = $this->postJson(self::URL.'/preview', $long)->assertOk()->json('data.cards');
        foreach ($cards as $card) {
            $this->assertLessThanOrEqual(2000, mb_strlen($card['readerNotes']['definition']));
            $this->assertStringContainsString(json_encode($long['statusValue']), $card['readerNotes']['definition']);
        }
        $this->assertSame(0, Widget::count());
    }

    public function test_receivables_excludes_zero_negative_and_null_balances_from_every_card(): void
    {
        $source = $this->source();
        $this->clientPdo->exec('UPDATE orders SET total = CASE id WHEN 1 THEN 10 WHEN 2 THEN 0 WHEN 3 THEN NULL WHEN 4 THEN -4 WHEN 5 THEN 25 ELSE 0 END');
        $blocks = $this->blocks($this->payload($source, ['kit' => 'receivables']));
        $this->assertEquals(2, $blocks[0]['items'][0]['value']);
        $this->assertEquals(35, $blocks[0]['items'][1]['value']);
        $this->assertEquals(17.5, $blocks[0]['items'][2]['value']);
        foreach (Widget::all() as $widget) {
            $this->assertContains(['field' => 'kit_value', 'op' => '>', 'value' => 0], $widget->spec['query']['filters']);
            $this->assertStringContainsString('Include only Total > 0', $widget->spec['display']['style']['readerNotes']['definition']);
        }
    }

    public function test_operations_counts_rows_but_averages_only_non_null_durations(): void
    {
        $source = $this->source();
        $this->clientPdo->exec('UPDATE orders SET total = CASE id WHEN 1 THEN 2 WHEN 2 THEN 3 ELSE NULL END');
        $blocks = $this->blocks($this->payload($source, ['kit' => 'operations']));
        $this->assertCount(2, $blocks[0]['items']);
        $this->assertEquals(6, $blocks[0]['items'][0]['value']);
        $this->assertEquals(2.5, $blocks[0]['items'][1]['value']);
        $this->assertNotSame('currency', $blocks[0]['items'][1]['format']['kind'] ?? null);
        $notes = Widget::firstOrFail()->spec['display']['style']['readerNotes']['definition'];
        $this->assertStringContainsString('row count after filters', $notes);
        $this->assertStringContainsString('average of non-null values of Total', $notes);
        $this->assertStringContainsString('nulls are excluded from both the sum and count', $notes);
    }

    public function test_invalid_or_stale_mapping_is_rejected_before_writes(): void
    {
        $source = $this->source();
        foreach (['missing', 'status'] as $column) {
            $this->postJson(self::URL, $this->payload($source, [
                'mapping' => ['date' => 'order_date', 'value' => $column],
            ]))->assertUnprocessable()->assertJsonPath('error.details.field', 'mapping.value');
        }
        $this->postJson(self::URL, $this->payload($source, [
            'mapping' => ['date' => 'order_date', 'value' => 'total', 'status' => 'status'],
        ]))->assertUnprocessable()->assertJsonPath('error.details.field', 'statusValue');
        $this->assertSame(0, Dataset::count());
        $this->assertSame(0, Dashboard::count());
    }

    public function test_failure_while_saving_rolls_back_the_entire_kit(): void
    {
        $source = $this->source();
        $this->mock(WidgetWriter::class)->shouldReceive('create')->once()->andThrow(new \RuntimeException('simulated write failure'));
        $this->postJson(self::URL, $this->payload($source))->assertServerError();
        $this->assertSame(0, Dataset::count());
        $this->assertSame(0, Widget::count());
        $this->assertSame(0, Dashboard::count());
    }

    public function test_viewers_and_ungranted_editors_cannot_use_the_endpoints(): void
    {
        $source = $this->source();
        $source->forceFill(['restricted' => true])->save();
        foreach (['viewer' => 403, 'editor' => 404] as $role => $status) {
            $user = User::factory()->create(['current_organization_id' => $this->organization->id]);
            $this->organization->users()->attach($user, ['role' => $role, 'joined_at' => now()]);
            $this->actingAs($user);
            $this->getJson(self::URL.'/fields?'.http_build_query(['datasource' => $source->ulid, 'table' => 'orders']))->assertStatus($status);
            $this->postJson(self::URL.'/preview', $this->payload($source))->assertStatus($status);
            $this->postJson(self::URL, $this->payload($source))->assertStatus($status);
        }
    }

    public function test_other_tenants_cannot_map_preview_or_create_from_a_guessed_source(): void
    {
        $source = $this->source();
        $payload = $this->payload($source);
        $this->actingAsOrgUser('owner');
        $this->getJson(self::URL.'/fields?'.http_build_query(['datasource' => $source->ulid, 'table' => 'orders']))->assertNotFound();
        $this->postJson(self::URL.'/preview', $payload)->assertNotFound();
        $this->postJson(self::URL, $payload)->assertNotFound();
    }
}
