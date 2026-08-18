<?php

namespace Tests\Feature;

use App\Models\Dashboard;
use App\Models\Dataset;
use App\Models\User;
use App\Models\Widget;
use Laravel\Sanctum\Sanctum;
use Tests\ClientDatabaseTestCase;

/**
 * Widget CRUD + save-time spec validation (kind=sql). Rendering lives in
 * WidgetRenderTest.
 */
class WidgetTest extends ClientDatabaseTestCase
{
    /** A valid sql-kind spec with one optional select param. */
    private function validSpec(array $overrides = []): array
    {
        return array_merge([
            'sql' => 'SELECT c.country AS country, SUM(o.total) AS revenue '
                .'FROM orders o JOIN customers c ON c.id = o.customer_id '
                .'WHERE (:country IS NULL OR c.country = :country) '
                .'GROUP BY c.country',
            'params' => [[
                'name' => 'country',
                'label' => 'Country',
                'kind' => 'select',
                'type' => 'string',
                'options' => ['BR', 'DE', 'JP'],
                'default' => '',
            ]],
            'map' => ['labelCol' => 'country', 'valueCol' => 'revenue'],
            'display' => ['type' => 'bar', 'style' => ['title' => 'Revenue by country']],
        ], $overrides);
    }

    private function storePayload(array $specOverrides = [], array $overrides = []): array
    {
        return array_merge([
            'name' => 'Revenue by country',
            'dataSourceUlid' => $this->dataSource()->ulid,
            'kind' => 'sql',
            'spec' => $this->validSpec($specOverrides),
        ], $overrides);
    }

    public function test_crud_lifecycle(): void
    {
        $this->actingAsOrgUser('owner');

        $create = $this->postJson('/api/v1/widgets', $this->storePayload());

        $create->assertStatus(201)
            ->assertJsonPath('data.name', 'Revenue by country')
            ->assertJsonPath('data.kind', 'sql')
            ->assertJsonPath('data.dataSource.engine', 'sqlite')
            ->assertJsonPath('data.display', null); // spec fields stay under data.spec

        $ulid = $create->json('data.ulid');
        $this->assertNotEmpty($ulid);
        $this->assertSame(40, strlen($create->json('data.specHash')));

        // Index is a summary — no spec on the wire.
        $index = $this->getJson('/api/v1/widgets');
        $index->assertOk()->assertJsonPath('data.0.ulid', $ulid);
        $this->assertArrayNotHasKey('spec', $index->json('data.0'));

        // Show includes the spec (the builder needs the SQL to edit it).
        $this->getJson("/api/v1/widgets/{$ulid}")
            ->assertOk()
            ->assertJsonPath('data.spec.display.type', 'bar')
            ->assertJsonPath('data.spec.params.0.name', 'country');

        $hashBefore = $create->json('data.specHash');
        $update = $this->patchJson("/api/v1/widgets/{$ulid}", [
            'name' => 'Renamed widget',
            'spec' => $this->validSpec([
                'sql' => 'SELECT status, COUNT(*) AS n FROM orders GROUP BY status',
                'params' => [],
                'map' => ['labelCol' => 'status', 'valueCol' => 'n'],
            ]),
        ]);
        $update->assertOk()
            ->assertJsonPath('data.name', 'Renamed widget');
        $this->assertNotSame($hashBefore, $update->json('data.specHash'));

        $this->deleteJson("/api/v1/widgets/{$ulid}")->assertStatus(204);

        $this->getJson("/api/v1/widgets/{$ulid}")
            ->assertStatus(404)
            ->assertJsonPath('error.code', 'resource.not_found');
    }

    public function test_index_filters_by_kind_and_search(): void
    {
        $this->actingAsOrgUser('owner');
        $this->postJson('/api/v1/widgets', $this->storePayload())->assertStatus(201);
        $this->postJson('/api/v1/widgets', $this->storePayload(
            overrides: ['name' => 'Orders table'],
        ))->assertStatus(201);

        $this->getJson('/api/v1/widgets?kind=sql')
            ->assertOk()
            ->assertJsonPath('meta.total', 2);

        $search = $this->getJson('/api/v1/widgets?search=orders');
        $search->assertOk()->assertJsonPath('meta.total', 1);
        $this->assertSame('Orders table', $search->json('data.0.name'));
    }

    public function test_param_set_mismatch_is_rejected_with_details(): void
    {
        $this->actingAsOrgUser('owner');

        // SQL uses :country but the declaration list declares :status instead.
        $response = $this->postJson('/api/v1/widgets', $this->storePayload([
            'params' => [['name' => 'status', 'kind' => 'search', 'type' => 'string']],
        ]));

        $response->assertStatus(422)
            ->assertJsonPath('error.code', 'widget.invalid_spec')
            ->assertJsonPath('error.details.undeclared.0', 'country') // placeholder without declaration
            ->assertJsonPath('error.details.missing.0', 'status');    // declaration without placeholder
    }

    public function test_model_kind_requires_a_dataset(): void
    {
        $this->actingAsOrgUser('owner');

        // Supported since M2 — but only attached to a dataset.
        $this->postJson('/api/v1/widgets', $this->storePayload(overrides: ['kind' => 'model']))
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'widget.invalid_spec')
            ->assertJsonPath('error.details.reason', 'dataset_required');
    }

    public function test_pivot_kind_requires_a_dataset_and_saves_with_one(): void
    {
        $this->actingAsOrgUser('owner');

        // Without a dataset the kind is refused (mirror of the model rule).
        $this->postJson('/api/v1/widgets', $this->storePayload(overrides: ['kind' => 'pivot']))
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'widget.invalid_spec')
            ->assertJsonPath('error.details.reason', 'dataset_required');

        // Attached to a dataset, a valid spec.pivot saves (M4).
        $dataset = Dataset::create([
            'data_source_id' => $this->dataSource()->id,
            'name' => 'Sales',
            'slug' => 'sales-pivot-crud',
            'definition' => [
                'primary' => 'o',
                'tables' => [
                    ['alias' => 'o', 'name' => 'orders'],
                    ['alias' => 'c', 'name' => 'customers'],
                ],
                'joins' => [
                    ['left' => 'o', 'right' => 'c', 'type' => 'left', 'on' => [['left' => 'customer_id', 'right' => 'id']]],
                ],
                'fields' => [
                    ['name' => 'country', 'label' => 'Country', 'type' => 'string', 'table' => 'c', 'column' => 'country'],
                    ['name' => 'total', 'label' => 'Total', 'type' => 'number', 'table' => 'o', 'column' => 'total'],
                ],
                'metrics' => [
                    ['name' => 'revenue', 'label' => 'Revenue', 'agg' => 'sum', 'field' => 'total'],
                ],
            ],
        ]);

        $this->postJson('/api/v1/widgets', [
            'name' => 'Revenue pivot',
            'datasetUlid' => $dataset->ulid,
            'kind' => 'pivot',
            'spec' => [
                'pivot' => [
                    'rows' => ['country'],
                    'values' => ['revenue'],
                ],
                'params' => [],
            ],
        ])->assertStatus(201)
            ->assertJsonPath('data.kind', 'pivot')
            ->assertJsonPath('data.dataset.ulid', $dataset->ulid);
    }

    public function test_dml_sql_is_rejected_at_save_time(): void
    {
        $this->actingAsOrgUser('owner');

        $this->postJson('/api/v1/widgets', $this->storePayload([
            'sql' => 'DELETE FROM orders',
            'params' => [],
        ]))->assertStatus(422)
            ->assertJsonPath('error.code', 'sql.forbidden');
    }

    public function test_unknown_display_type_is_rejected(): void
    {
        $this->actingAsOrgUser('owner');

        $this->postJson('/api/v1/widgets', $this->storePayload([
            'display' => ['type' => 'hologram'],
        ]))->assertStatus(422)
            ->assertJsonPath('error.code', 'widget.invalid_spec')
            ->assertJsonPath('error.details.field', 'display.type');
    }

    public function test_cross_tenant_widget_is_a_404(): void
    {
        $this->actingAsOrgUser('owner');
        $foreign = $this->postJson('/api/v1/widgets', $this->storePayload())->json('data.ulid');

        // Fresh user in a fresh organization.
        $this->actingAsOrgUser('owner');

        $this->getJson("/api/v1/widgets/{$foreign}")
            ->assertStatus(404)
            ->assertJsonPath('error.code', 'resource.not_found');
    }

    public function test_viewer_cannot_create_update_or_delete(): void
    {
        $this->actingAsOrgUser('owner');
        $ulid = $this->postJson('/api/v1/widgets', $this->storePayload())->json('data.ulid');

        // Same organization, viewer role.
        $viewer = User::factory()->create(['current_organization_id' => $this->organization->id]);
        $this->organization->users()->attach($viewer->id, ['role' => 'viewer', 'joined_at' => now()]);
        Sanctum::actingAs($viewer);

        $this->postJson('/api/v1/widgets', ['name' => 'x'])
            ->assertStatus(403)->assertJsonPath('error.code', 'auth.forbidden');
        $this->patchJson("/api/v1/widgets/{$ulid}", ['name' => 'x'])
            ->assertStatus(403)->assertJsonPath('error.code', 'auth.forbidden');
        $this->deleteJson("/api/v1/widgets/{$ulid}")
            ->assertStatus(403)->assertJsonPath('error.code', 'auth.forbidden');

        // Viewers can still read.
        $this->getJson("/api/v1/widgets/{$ulid}")->assertOk();
    }

    public function test_spec_hash_is_computed_on_save(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();

        $widget = Widget::create([
            'data_source_id' => $dataSource->id,
            'kind' => 'sql',
            'name' => 'Hash check',
            'spec' => $this->validSpec(),
        ]);

        $this->assertSame(40, strlen($widget->spec_hash));
        $original = $widget->spec_hash;

        // Key order does not matter — canonical JSON hashing.
        $widget->update(['spec' => array_reverse($this->validSpec(), preserve_keys: true)]);
        $this->assertSame($original, $widget->spec_hash);

        // A real content change does.
        $widget->update(['spec' => $this->validSpec(['limit' => 5])]);
        $this->assertNotSame($original, $widget->spec_hash);
    }

    /**
     * Deleting a widget must not leave dangling references behind: an orphan
     * layout item breaks its cell AND makes the whole draft unsavable
     * (dashboard.invalid_draft / layout.unknown_widget on the next PATCH).
     */
    public function test_deleting_a_widget_prunes_it_from_every_draft_of_its_organization(): void
    {
        $this->actingAsOrgUser('owner');
        $keep = $this->postJson('/api/v1/widgets', $this->storePayload())->json('data.ulid');
        $doomed = $this->postJson('/api/v1/widgets', $this->storePayload([], ['name' => 'Doomed']))
            ->json('data.ulid');

        $dashboard = Dashboard::create(['name' => 'Board', 'slug' => 'board']);
        $this->patchJson("/api/v1/dashboards/{$dashboard->ulid}", [
            'layout' => [
                ['widget' => $keep, 'x' => 0, 'y' => 0, 'w' => 6, 'h' => 4],
                [
                    'widget' => $doomed, 'x' => 6, 'y' => 0, 'w' => 6, 'h' => 4,
                    'bindings' => ['country' => ['target' => 'param', 'param' => 'country']],
                ],
            ],
            'filters' => [['key' => 'country', 'label' => 'Country', 'type' => 'text']],
        ])->assertOk();

        // Another organization referencing a widget of its own — untouched.
        $this->actingAsOrgUser('owner');
        $foreignWidget = $this->postJson('/api/v1/widgets', $this->storePayload())->json('data.ulid');
        $foreign = Dashboard::create(['name' => 'Foreign', 'slug' => 'foreign']);
        $this->patchJson("/api/v1/dashboards/{$foreign->ulid}", [
            'layout' => [['widget' => $foreignWidget, 'x' => 0, 'y' => 0, 'w' => 6, 'h' => 4]],
        ])->assertOk();

        $this->actingAsOrgUser('owner', $dashboard->organization);
        $before = $dashboard->refresh()->draft_updated_at;

        $this->travel(1)->second();
        $this->deleteJson("/api/v1/widgets/{$doomed}")->assertStatus(204);

        // The orphan item (and its bindings) is gone; the survivor is intact.
        $dashboard->refresh();
        $this->assertSame([$keep], array_column($dashboard->layout_json['items'], 'widget'));
        $this->assertTrue($dashboard->draft_updated_at->greaterThan($before));
        // Filter DEFINITIONS never reference a widget — nothing pruned there.
        $this->assertSame(['country'], array_column($dashboard->filters_json, 'key'));

        // The other organization's draft is untouched.
        $this->assertSame(
            [$foreignWidget],
            array_column($foreign->refresh()->layout_json['items'], 'widget'),
        );

        // …and the draft saves again instead of tripping layout validation.
        $this->getJson("/api/v1/dashboards/{$dashboard->ulid}")
            ->assertOk()
            ->assertJsonPath('data.layout.items.0.widget', $keep);
        $this->patchJson("/api/v1/dashboards/{$dashboard->ulid}", [
            'layout' => $dashboard->layout_json,
        ])->assertOk();
    }

    /**
     * GET /widgets/{ulid} is open to every member (the assistant resolves a
     * widget's NAME through it) but the SPEC — which, for kind=sql, is the
     * statement itself — is editor+ only. Every route that could act on a spec
     * is `org.role:editor`, so a viewer holding one could do nothing with it
     * except read the SQL, the table names and the columns it discloses.
     */
    public function test_a_viewer_reads_a_widget_without_its_spec(): void
    {
        $this->seedSales();
        $this->actingAsOrgUser('owner');
        $ulid = $this->postJson('/api/v1/widgets', $this->storePayload())->json('data.ulid');

        $this->actingAsOrgUser('viewer', $this->organization);

        $response = $this->getJson("/api/v1/widgets/{$ulid}")->assertOk()
            ->assertJsonPath('data.ulid', $ulid)
            // Everything the assistant's context chip and the card need is
            // still there — this is a narrower payload, not a 403.
            ->assertJsonPath('data.name', 'Revenue by country')
            ->assertJsonPath('data.kind', 'sql')
            ->assertJsonPath('data.params.0.name', 'country');

        $this->assertArrayNotHasKey('spec', $response->json('data'));
        $this->assertNoSqlKeyAnywhere($response->json());
        $this->assertStringNotContainsString('SELECT', $response->getContent());
        $this->assertStringNotContainsString('orders', $response->getContent());
    }

    /** …and the builder, which is editor+, still gets everything it edits. */
    public function test_an_editor_reads_the_full_spec(): void
    {
        $this->seedSales();
        $this->actingAsOrgUser('owner');
        $ulid = $this->postJson('/api/v1/widgets', $this->storePayload())->json('data.ulid');

        foreach (['editor', 'admin', 'owner'] as $role) {
            $this->actingAsOrgUser($role, $this->organization);

            $this->getJson("/api/v1/widgets/{$ulid}")
                ->assertOk()
                ->assertJsonPath('data.spec.display.type', 'bar')
                ->assertJsonPath('data.spec.params.0.name', 'country')
                ->assertJsonPath('data.spec.map.labelCol', 'country');

            $this->assertStringContainsString(
                'FROM orders',
                (string) $this->getJson("/api/v1/widgets/{$ulid}")->json('data.spec.sql'),
            );
        }
    }

    /** No response on this path may carry a `sql` key at any depth. */
    private function assertNoSqlKeyAnywhere(mixed $payload, string $path = 'response'): void
    {
        if (! is_array($payload)) {
            return;
        }

        foreach ($payload as $key => $value) {
            if (is_string($key)) {
                $this->assertNotSame('sql', strtolower($key), "Key `sql` leaked into the response at {$path}.{$key}");
                $this->assertNotSame('spec', strtolower($key), "Key `spec` leaked into the response at {$path}.{$key}");
            }
            $this->assertNoSqlKeyAnywhere($value, $path.'.'.$key);
        }
    }

    /** Published history is immutable — pruning only ever touches drafts. */
    public function test_deleting_a_widget_leaves_published_version_snapshots_intact(): void
    {
        $this->seedSales();
        $this->actingAsOrgUser('owner');
        $ulid = $this->postJson('/api/v1/widgets', $this->storePayload())->json('data.ulid');

        $dashboard = Dashboard::create(['name' => 'Frozen', 'slug' => 'frozen']);
        $this->patchJson("/api/v1/dashboards/{$dashboard->ulid}", [
            'layout' => [['widget' => $ulid, 'x' => 0, 'y' => 0, 'w' => 6, 'h' => 4]],
        ])->assertOk();
        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/publish")->assertOk();

        $this->deleteJson("/api/v1/widgets/{$ulid}")->assertStatus(204);

        $this->assertSame(['tabs' => [], 'items' => []], $dashboard->refresh()->layout_json);

        // The frozen snapshot keeps the shape it was published with.
        $snapshot = $dashboard->publishedVersion->snapshot;
        $this->assertSame([$ulid], array_column($snapshot['layout']['items'], 'widget'));
        $this->assertArrayHasKey($ulid, $snapshot['widgets']);
    }
}
