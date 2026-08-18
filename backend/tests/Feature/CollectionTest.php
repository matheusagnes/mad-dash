<?php

namespace Tests\Feature;

use App\Models\Collection;
use App\Models\Dashboard;
use App\Models\Dataset;
use App\Models\Organization;
use App\Models\Widget;
use Tests\ClientDatabaseTestCase;

/**
 * Collections: CRUD + role gates, the "delete uncollects, never deletes" rule,
 * and the two ADDITIVE hooks on the three item domains — the optional
 * `?collection=` list filter and the optional `collectionUlid` on PATCH.
 */
class CollectionTest extends ClientDatabaseTestCase
{
    /** A valid sql-kind widget spec (mirrors WidgetTest::validSpec). */
    private function widgetSpec(): array
    {
        return [
            'sql' => 'SELECT status, COUNT(*) AS n FROM orders GROUP BY status',
            'params' => [],
            'map' => ['labelCol' => 'status', 'valueCol' => 'n'],
            'display' => ['type' => 'bar'],
        ];
    }

    private function makeCollection(string $name = 'Finance', ?string $color = 'blue'): string
    {
        return $this->postJson('/api/v1/collections', ['name' => $name, 'color' => $color])
            ->assertStatus(201)
            ->json('data.ulid');
    }

    public function test_crud_lifecycle(): void
    {
        $this->actingAsOrgUser('owner');

        $create = $this->postJson('/api/v1/collections', [
            'name' => 'Finance',
            'description' => 'Everything the CFO looks at',
            'color' => 'green',
        ]);

        $create->assertStatus(201)
            ->assertJsonPath('data.name', 'Finance')
            ->assertJsonPath('data.slug', 'finance')
            ->assertJsonPath('data.color', 'green')
            ->assertJsonPath('data.counts.dashboards', 0);

        $ulid = $create->json('data.ulid');
        $this->assertNotEmpty($ulid);

        $this->getJson('/api/v1/collections')
            ->assertOk()
            ->assertJsonPath('data.0.ulid', $ulid);

        $this->getJson("/api/v1/collections/{$ulid}")
            ->assertOk()
            ->assertJsonPath('data.name', 'Finance');

        // Renaming never re-slugs — the slug is a stable identifier.
        $this->patchJson("/api/v1/collections/{$ulid}", ['name' => 'Finance & Ops', 'color' => null])
            ->assertOk()
            ->assertJsonPath('data.name', 'Finance & Ops')
            ->assertJsonPath('data.slug', 'finance')
            ->assertJsonPath('data.color', null);

        $this->deleteJson("/api/v1/collections/{$ulid}")->assertStatus(204);

        $this->getJson("/api/v1/collections/{$ulid}")
            ->assertStatus(404)
            ->assertJsonPath('error.code', 'resource.not_found');
    }

    public function test_slug_collisions_get_a_numeric_suffix(): void
    {
        $this->actingAsOrgUser('owner');

        $this->postJson('/api/v1/collections', ['name' => 'Finance'])
            ->assertStatus(201)->assertJsonPath('data.slug', 'finance');
        $this->postJson('/api/v1/collections', ['name' => 'Finance'])
            ->assertStatus(201)->assertJsonPath('data.slug', 'finance-2');
    }

    public function test_color_must_come_from_the_fixed_palette(): void
    {
        $this->actingAsOrgUser('owner');

        // A hex value is exactly what the column must never store.
        $this->postJson('/api/v1/collections', ['name' => 'Nope', 'color' => '#ff0000'])
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'validation.failed');

        foreach (Collection::COLORS as $color) {
            $this->postJson('/api/v1/collections', ['name' => "C {$color}", 'color' => $color])
                ->assertStatus(201)
                ->assertJsonPath('data.color', $color);
        }
    }

    public function test_writes_need_editor_and_delete_needs_admin(): void
    {
        $this->actingAsOrgUser('viewer');
        $this->postJson('/api/v1/collections', ['name' => 'Nope'])
            ->assertStatus(403)
            ->assertJsonPath('error.code', 'auth.forbidden');

        $this->actingAsOrgUser('editor');
        $ulid = $this->makeCollection('Editable');
        $this->patchJson("/api/v1/collections/{$ulid}", ['name' => 'Still editable'])->assertOk();
        // Deleting fans out over three domains — admin+ only.
        $this->deleteJson("/api/v1/collections/{$ulid}")
            ->assertStatus(403)
            ->assertJsonPath('error.code', 'auth.forbidden');

        $this->actingAsOrgUser('admin', $this->organization);
        $this->deleteJson("/api/v1/collections/{$ulid}")->assertStatus(204);
    }

    public function test_another_organizations_collection_is_a_404(): void
    {
        $this->actingAsOrgUser('owner');
        $ulid = $this->makeCollection('Theirs');

        $this->actingAsOrgUser('owner', Organization::create(['name' => 'Other', 'slug' => 'other-org']));

        $this->getJson("/api/v1/collections/{$ulid}")->assertStatus(404);
        // And it cannot be used as a filing target from the other tenant either.
        $dashboard = $this->postJson('/api/v1/dashboards', ['name' => 'Mine'])->json('data.ulid');
        $this->patchJson("/api/v1/dashboards/{$dashboard}", ['collectionUlid' => $ulid])->assertStatus(404);
    }

    public function test_deleting_a_collection_uncollects_its_items_instead_of_deleting_them(): void
    {
        $this->actingAsOrgUser('owner');
        $collection = $this->makeCollection('Finance');

        [$dashboard, $widget, $dataset] = $this->itemsIn($collection);

        $this->deleteJson("/api/v1/collections/{$collection}")->assertStatus(204);

        // Every item still exists — and is back to uncollected.
        $this->getJson("/api/v1/dashboards/{$dashboard}")->assertOk()->assertJsonPath('data.collection', null);
        $this->getJson("/api/v1/widgets/{$widget}")->assertOk()->assertJsonPath('data.collection', null);
        $this->getJson("/api/v1/datasets/{$dataset}")->assertOk()->assertJsonPath('data.collection', null);

        $this->assertNull(Dashboard::query()->where('ulid', $dashboard)->firstOrFail()->collection_id);
        $this->assertNull(Widget::query()->where('ulid', $widget)->firstOrFail()->collection_id);
        $this->assertNull(Dataset::query()->where('ulid', $dataset)->firstOrFail()->collection_id);
    }

    public function test_index_counts_items_per_kind(): void
    {
        $this->actingAsOrgUser('owner');
        $collection = $this->makeCollection('Finance');
        $this->itemsIn($collection);

        $this->getJson('/api/v1/collections')
            ->assertOk()
            ->assertJsonPath('data.0.counts.dashboards', 1)
            ->assertJsonPath('data.0.counts.widgets', 1)
            ->assertJsonPath('data.0.counts.datasets', 1);
    }

    public function test_list_endpoints_filter_by_collection_and_default_to_everything(): void
    {
        $this->actingAsOrgUser('owner');
        $collection = $this->makeCollection('Finance');
        [$dashboard, $widget, $dataset] = $this->itemsIn($collection);

        // A second, uncollected item per domain.
        $looseDashboard = $this->postJson('/api/v1/dashboards', ['name' => 'Loose dash'])->json('data.ulid');
        $looseWidget = $this->postJson('/api/v1/widgets', [
            'name' => 'Loose widget',
            'dataSourceUlid' => $this->dataSource()->ulid,
            'kind' => 'sql',
            'spec' => $this->widgetSpec(),
        ])->json('data.ulid');
        $looseDataset = $this->postJson('/api/v1/datasets', [
            'name' => 'Loose model',
            'dataSourceUlid' => $this->dataSource()->ulid,
            'definition' => $this->datasetDefinition(),
        ])->json('data.ulid');

        $endpoints = [
            'dashboards' => [$dashboard, $looseDashboard],
            'widgets' => [$widget, $looseWidget],
            'datasets' => [$dataset, $looseDataset],
        ];

        foreach ($endpoints as $endpoint => [$inside, $outside]) {
            // No param → unchanged behaviour: everything.
            $all = $this->getJson("/api/v1/{$endpoint}")->assertOk()->json('data.*.ulid');
            $this->assertContains($inside, $all, $endpoint);
            $this->assertContains($outside, $all, $endpoint);

            $filtered = $this->getJson("/api/v1/{$endpoint}?collection={$collection}")->assertOk()->json('data.*.ulid');
            $this->assertSame([$inside], $filtered, $endpoint);

            $none = $this->getJson("/api/v1/{$endpoint}?collection=none")->assertOk()->json('data.*.ulid');
            $this->assertSame([$outside], $none, $endpoint);
        }
    }

    public function test_assignment_is_additive_and_an_explicit_null_uncollects(): void
    {
        $this->actingAsOrgUser('owner');
        $collection = $this->makeCollection('Finance');
        [$dashboard, $widget, $dataset] = $this->itemsIn($collection);

        foreach ([
            "/api/v1/dashboards/{$dashboard}",
            "/api/v1/widgets/{$widget}",
            "/api/v1/datasets/{$dataset}",
        ] as $url) {
            $this->patchJson($url, ['collectionUlid' => null])
                ->assertOk()
                ->assertJsonPath('data.collection', null);

            // Filing back in, then a PATCH that omits the key entirely: the
            // assignment must survive (absent ≠ null).
            $this->patchJson($url, ['collectionUlid' => $collection])
                ->assertOk()
                ->assertJsonPath('data.collection.ulid', $collection);

            $this->patchJson($url, ['name' => 'Renamed'])
                ->assertOk()
                ->assertJsonPath('data.collection.ulid', $collection);
        }
    }

    /**
     * One dashboard + one widget + one dataset, all filed under $collection.
     *
     * @return array{string, string, string} their ulids
     */
    private function itemsIn(string $collection): array
    {
        $dataSource = $this->dataSource();

        $dashboard = $this->postJson('/api/v1/dashboards', ['name' => 'Revenue'])->json('data.ulid');
        $widget = $this->postJson('/api/v1/widgets', [
            'name' => 'Orders by status',
            'dataSourceUlid' => $dataSource->ulid,
            'kind' => 'sql',
            'spec' => $this->widgetSpec(),
        ])->json('data.ulid');
        $dataset = $this->postJson('/api/v1/datasets', [
            'name' => 'Orders',
            'dataSourceUlid' => $dataSource->ulid,
            'definition' => $this->datasetDefinition(),
        ])->json('data.ulid');

        $this->patchJson("/api/v1/dashboards/{$dashboard}", ['collectionUlid' => $collection])
            ->assertOk()->assertJsonPath('data.collection.ulid', $collection);
        $this->patchJson("/api/v1/widgets/{$widget}", ['collectionUlid' => $collection])
            ->assertOk()->assertJsonPath('data.collection.ulid', $collection);
        $this->patchJson("/api/v1/datasets/{$dataset}", ['collectionUlid' => $collection])
            ->assertOk()->assertJsonPath('data.collection.ulid', $collection);

        return [$dashboard, $widget, $dataset];
    }

    /** Minimal single-table semantic definition over the sales fixture. */
    private function datasetDefinition(): array
    {
        $this->seedSalesOnce();

        return [
            'primary' => 'o',
            'tables' => [['alias' => 'o', 'name' => 'orders']],
            'fields' => [
                ['name' => 'status', 'table' => 'o', 'column' => 'status', 'type' => 'string'],
                ['name' => 'total', 'table' => 'o', 'column' => 'total', 'type' => 'number'],
            ],
            'metrics' => [['name' => 'revenue', 'agg' => 'sum', 'field' => 'total']],
        ];
    }

    private bool $seeded = false;

    private function seedSalesOnce(): void
    {
        if (! $this->seeded) {
            $this->seedSales();
            $this->seeded = true;
        }
    }
}
