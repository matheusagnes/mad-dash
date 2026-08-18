<?php

namespace Tests\Feature;

use App\Models\AccessGrant;
use App\Models\Collection;
use App\Models\Dashboard;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\User;
use App\Models\Widget;
use App\Support\TenantContext;
use Laravel\Sanctum\Sanctum;
use Tests\ClientDatabaseTestCase;

/**
 * Granular permissions: a data source or a collection can be RESTRICTED, and a
 * restricted subject is only visible to the members it was granted to.
 *
 * The three rules asserted throughout:
 *  - default is unchanged — nothing is restricted until an admin says so;
 *  - HIDDEN MEANS ABSENT: an inaccessible resource 404s exactly like a
 *    cross-tenant one, and so does everything downstream of it (datasets,
 *    widgets, and the items filed in a restricted folder);
 *  - the ONE 403 lives on the dashboard render path, where the user
 *    legitimately sees the page that carries the cell.
 */
class AccessControlTest extends ClientDatabaseTestCase
{
    private User $owner;

    private DataSource $restrictedSource;

    private DataSource $openSource;

    protected function setUp(): void
    {
        parent::setUp();

        $this->seedSales();
        $this->owner = $this->actingAsOrgUser('owner');

        $this->restrictedSource = $this->dataSource(['name' => 'Finance DB']);
        $this->openSource = $this->dataSource(['name' => 'Public DB']);
    }

    // ── Fixtures ─────────────────────────────────────────────────────────

    /** A second member of the acting organization. */
    private function member(string $role): User
    {
        $user = User::factory()->create(['current_organization_id' => $this->organization->id]);
        $this->organization->users()->attach($user->id, ['role' => $role, 'joined_at' => now()]);

        return $user;
    }

    /** Re-authenticates as $user without creating a new organization. */
    private function signIn(User $user): User
    {
        Sanctum::actingAs($user);
        app(TenantContext::class)->set($this->organization);
        $this->user = $user;

        return $user;
    }

    /** PUT the access state of a data source as the owner. */
    private function restrictSource(DataSource $dataSource, array $userUlids = []): void
    {
        $this->signIn($this->owner);

        $this->putJson("/api/v1/datasources/{$dataSource->ulid}/access", [
            'restricted' => true,
            'userIds' => $userUlids,
        ])->assertOk();
    }

    private function restrictCollection(Collection $collection, array $userUlids = []): void
    {
        $this->signIn($this->owner);

        $this->putJson("/api/v1/collections/{$collection->ulid}/access", [
            'restricted' => true,
            'userIds' => $userUlids,
        ])->assertOk();
    }

    private function widgetSpec(): array
    {
        return [
            'sql' => 'SELECT status, COUNT(*) AS n FROM orders GROUP BY status',
            'params' => [],
            'map' => ['labelCol' => 'status', 'valueCol' => 'n'],
            'display' => ['type' => 'bar'],
        ];
    }

    private function makeWidget(DataSource $dataSource, string $name = 'Orders'): Widget
    {
        return Widget::create([
            'data_source_id' => $dataSource->id,
            'kind' => 'sql',
            'name' => $name,
            'spec' => $this->widgetSpec(),
        ]);
    }

    private function makeDataset(DataSource $dataSource, string $name = 'Orders model'): Dataset
    {
        return Dataset::create([
            'data_source_id' => $dataSource->id,
            'name' => $name,
            'slug' => str($name)->slug()->value(),
            'definition' => [
                'primary' => 'o',
                'tables' => [
                    ['alias' => 'o', 'name' => 'orders'],
                    ['alias' => 'c', 'name' => 'customers'],
                ],
                'joins' => [[
                    'left' => 'o', 'right' => 'c', 'type' => 'left',
                    'on' => [['left' => 'customer_id', 'right' => 'id']],
                ]],
                'fields' => [
                    ['name' => 'country', 'type' => 'string', 'table' => 'c', 'column' => 'country'],
                    ['name' => 'total', 'type' => 'number', 'table' => 'o', 'column' => 'total'],
                ],
                'metrics' => [['name' => 'revenue', 'agg' => 'sum', 'field' => 'total']],
            ],
        ]);
    }

    // ── The access endpoints ─────────────────────────────────────────────

    public function test_access_state_starts_open_with_no_members(): void
    {
        $this->getJson("/api/v1/datasources/{$this->restrictedSource->ulid}/access")
            ->assertOk()
            ->assertJsonPath('data.restricted', false)
            ->assertJsonPath('data.members', []);

        // The default is what every existing workspace already has.
        $this->getJson('/api/v1/datasources')
            ->assertOk()
            ->assertJsonPath('data.0.restricted', false);
    }

    public function test_admin_restricts_a_subject_and_grants_members(): void
    {
        $viewer = $this->member('viewer');

        $response = $this->putJson("/api/v1/datasources/{$this->restrictedSource->ulid}/access", [
            'restricted' => true,
            'userIds' => [$viewer->ulid],
        ]);

        $response->assertOk()
            ->assertJsonPath('data.restricted', true)
            ->assertJsonPath('data.members.0.ulid', $viewer->ulid)
            ->assertJsonPath('data.members.0.name', $viewer->name)
            ->assertJsonPath('data.members.0.email', $viewer->email);

        // GET mirrors PUT, and the flag reaches the list payload.
        $this->getJson("/api/v1/datasources/{$this->restrictedSource->ulid}/access")
            ->assertOk()
            ->assertJsonPath('data.restricted', true)
            ->assertJsonCount(1, 'data.members');

        $this->getJson("/api/v1/datasources/{$this->restrictedSource->ulid}")
            ->assertOk()
            ->assertJsonPath('data.restricted', true);
    }

    public function test_the_member_list_is_a_replacement_not_a_delta(): void
    {
        $first = $this->member('viewer');
        $second = $this->member('viewer');

        $this->putJson("/api/v1/datasources/{$this->restrictedSource->ulid}/access", [
            'restricted' => true,
            'userIds' => [$first->ulid, $second->ulid],
        ])->assertOk()->assertJsonCount(2, 'data.members');

        $this->putJson("/api/v1/datasources/{$this->restrictedSource->ulid}/access", [
            'restricted' => true,
            'userIds' => [$second->ulid],
        ])->assertOk()
            ->assertJsonCount(1, 'data.members')
            ->assertJsonPath('data.members.0.ulid', $second->ulid);

        $this->assertDatabaseMissing('access_grants', [
            'subject_type' => AccessGrant::SUBJECT_DATASOURCE,
            'subject_id' => $this->restrictedSource->id,
            'user_id' => $first->id,
        ]);
    }

    public function test_a_user_id_outside_the_organization_is_rejected(): void
    {
        $outsider = User::factory()->create();

        $this->putJson("/api/v1/datasources/{$this->restrictedSource->ulid}/access", [
            'restricted' => true,
            'userIds' => [$outsider->ulid],
        ])->assertStatus(422)
            ->assertJsonPath('error.code', 'validation.failed')
            ->assertJsonPath('error.details.userIds', ['not_a_member']);

        // Nothing was applied — the whole request failed.
        $this->assertFalse($this->restrictedSource->fresh()->restricted);
    }

    public function test_access_endpoints_are_admin_only(): void
    {
        foreach (['viewer', 'editor'] as $role) {
            $this->signIn($this->member($role));

            $this->getJson("/api/v1/datasources/{$this->restrictedSource->ulid}/access")
                ->assertStatus(403)
                ->assertJsonPath('error.code', 'auth.forbidden');

            $this->putJson("/api/v1/datasources/{$this->restrictedSource->ulid}/access", [
                'restricted' => true,
            ])->assertStatus(403);
        }
    }

    // ── Restricted data source ───────────────────────────────────────────

    public function test_a_restricted_data_source_is_invisible_without_a_grant(): void
    {
        $editor = $this->member('editor');
        $this->restrictSource($this->restrictedSource);
        $this->signIn($editor);

        $ulid = $this->restrictedSource->ulid;

        $list = $this->getJson('/api/v1/datasources')->assertOk()->json('data');
        $this->assertSame([$this->openSource->ulid], array_column($list, 'ulid'));

        // Every by-ulid route answers 404 — never 403: existence must not leak.
        $this->getJson("/api/v1/datasources/{$ulid}")
            ->assertStatus(404)
            ->assertJsonPath('error.code', 'resource.not_found');
        $this->getJson("/api/v1/datasources/{$ulid}/schema")->assertStatus(404);
        $this->postJson("/api/v1/datasources/{$ulid}/test")->assertStatus(404);
        $this->postJson("/api/v1/datasources/{$ulid}/query", ['sql' => 'SELECT 1'])->assertStatus(404);
        $this->patchJson("/api/v1/datasources/{$ulid}", ['name' => 'Renamed'])->assertStatus(404);
    }

    public function test_a_granted_member_sees_the_restricted_data_source_again(): void
    {
        $editor = $this->member('editor');
        $this->restrictSource($this->restrictedSource, [$editor->ulid]);
        $this->signIn($editor);

        $list = $this->getJson('/api/v1/datasources')->assertOk()->json('data');
        $this->assertCount(2, $list);

        $this->getJson("/api/v1/datasources/{$this->restrictedSource->ulid}")
            ->assertOk()
            ->assertJsonPath('data.restricted', true);
        $this->getJson("/api/v1/datasources/{$this->restrictedSource->ulid}/schema")->assertOk();
        $this->postJson("/api/v1/datasources/{$this->restrictedSource->ulid}/query", [
            'sql' => 'SELECT COUNT(*) AS n FROM orders',
        ])->assertOk();
    }

    public function test_admins_and_owners_always_see_every_resource(): void
    {
        $admin = $this->member('admin');
        $this->restrictSource($this->restrictedSource);

        foreach ([$admin, $this->owner] as $privileged) {
            $this->signIn($privileged);

            $this->assertCount(2, $this->getJson('/api/v1/datasources')->assertOk()->json('data'));
            $this->getJson("/api/v1/datasources/{$this->restrictedSource->ulid}")->assertOk();
        }
    }

    // ── Downstream: datasets and widgets ─────────────────────────────────

    public function test_datasets_of_a_restricted_data_source_are_hidden(): void
    {
        $hidden = $this->makeDataset($this->restrictedSource, 'Finance model');
        $visible = $this->makeDataset($this->openSource, 'Public model');

        $editor = $this->member('editor');
        $this->restrictSource($this->restrictedSource);
        $this->signIn($editor);

        $list = $this->getJson('/api/v1/datasets')->assertOk()->json('data');
        $this->assertSame([$visible->ulid], array_column($list, 'ulid'));

        $this->getJson("/api/v1/datasets/{$hidden->ulid}")
            ->assertStatus(404)
            ->assertJsonPath('error.code', 'resource.not_found');
        $this->postJson("/api/v1/datasets/{$hidden->ulid}/preview", [
            'query' => ['dimensions' => ['country'], 'metrics' => ['revenue']],
        ])->assertStatus(404);
        $this->getJson("/api/v1/datasets/{$hidden->ulid}/field-values?field=country")->assertStatus(404);

        // And a new dataset cannot be pointed at the hidden connector either.
        $this->postJson('/api/v1/datasets', [
            'name' => 'Sneaky',
            'dataSourceUlid' => $this->restrictedSource->ulid,
            'definition' => $hidden->definition,
        ])->assertStatus(404);
    }

    public function test_widgets_of_a_restricted_data_source_are_hidden(): void
    {
        $hidden = $this->makeWidget($this->restrictedSource, 'Finance widget');
        $visible = $this->makeWidget($this->openSource, 'Public widget');

        $editor = $this->member('editor');
        $this->restrictSource($this->restrictedSource);
        $this->signIn($editor);

        // The index doubles as the dashboard editor's widget library.
        $list = $this->getJson('/api/v1/widgets')->assertOk()->json('data');
        $this->assertSame([$visible->ulid], array_column($list, 'ulid'));

        $this->getJson("/api/v1/widgets/{$hidden->ulid}")
            ->assertStatus(404)
            ->assertJsonPath('error.code', 'resource.not_found');
        // Standalone render (no ?dash=) — hidden means absent, not forbidden.
        $this->getJson("/api/v1/widgets/{$hidden->ulid}/render")
            ->assertStatus(404)
            ->assertJsonPath('error.code', 'resource.not_found');
        $this->deleteJson("/api/v1/widgets/{$hidden->ulid}")->assertStatus(404);
    }

    public function test_a_widget_cannot_be_built_on_a_hidden_data_source(): void
    {
        $editor = $this->member('editor');
        $this->restrictSource($this->restrictedSource);
        $this->signIn($editor);

        $payload = [
            'name' => 'Sneaky',
            'kind' => 'sql',
            'dataSourceUlid' => $this->restrictedSource->ulid,
            'spec' => $this->widgetSpec(),
        ];

        $this->postJson('/api/v1/widgets', $payload)->assertStatus(404);
        $this->postJson('/api/v1/widgets/preview', $payload)->assertStatus(404);
    }

    // ── Restricted collection ────────────────────────────────────────────

    public function test_a_restricted_collection_hides_itself_and_its_items(): void
    {
        $collection = Collection::create(['name' => 'Board', 'slug' => 'board']);

        $dashboard = Dashboard::create(['name' => 'Board deck', 'slug' => 'board-deck']);
        $dashboard->collection_id = $collection->id;
        $dashboard->save();

        $widget = $this->makeWidget($this->openSource, 'Board widget');
        $widget->collection_id = $collection->id;
        $widget->save();

        $dataset = $this->makeDataset($this->openSource, 'Board model');
        $dataset->collection_id = $collection->id;
        $dataset->save();

        $open = Dashboard::create(['name' => 'Everyone deck', 'slug' => 'everyone-deck']);

        $viewer = $this->member('viewer');
        $this->restrictCollection($collection);
        $this->signIn($viewer);

        $collections = $this->getJson('/api/v1/collections')->assertOk()->json('data');
        $this->assertSame([], array_column($collections, 'ulid'));
        $this->getJson("/api/v1/collections/{$collection->ulid}")->assertStatus(404);

        $dashboards = $this->getJson('/api/v1/dashboards')->assertOk()->json('data');
        $this->assertSame([$open->ulid], array_column($dashboards, 'ulid'));

        $this->getJson("/api/v1/dashboards/{$dashboard->ulid}")
            ->assertStatus(404)
            ->assertJsonPath('error.code', 'resource.not_found');
        $this->getJson("/api/v1/widgets/{$widget->ulid}")->assertStatus(404);
        $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertStatus(404);
        $this->getJson("/api/v1/datasets/{$dataset->ulid}")->assertStatus(404);

        $this->assertSame([], array_column($this->getJson('/api/v1/widgets')->json('data'), 'ulid'));
        $this->assertSame([], array_column($this->getJson('/api/v1/datasets')->json('data'), 'ulid'));
    }

    public function test_a_granted_member_sees_the_restricted_collection(): void
    {
        $collection = Collection::create(['name' => 'Board', 'slug' => 'board']);
        $dashboard = Dashboard::create(['name' => 'Board deck', 'slug' => 'board-deck']);
        $dashboard->collection_id = $collection->id;
        $dashboard->save();

        $viewer = $this->member('viewer');
        $this->restrictCollection($collection, [$viewer->ulid]);
        $this->signIn($viewer);

        $this->getJson('/api/v1/collections')
            ->assertOk()
            ->assertJsonPath('data.0.ulid', $collection->ulid)
            ->assertJsonPath('data.0.restricted', true);
        $this->getJson("/api/v1/dashboards/{$dashboard->ulid}")->assertOk();
    }

    public function test_an_item_cannot_be_filed_into_a_hidden_collection(): void
    {
        $collection = Collection::create(['name' => 'Board', 'slug' => 'board']);
        $editor = $this->member('editor');
        $this->restrictCollection($collection);
        $this->signIn($editor);

        $dashboard = $this->postJson('/api/v1/dashboards', ['name' => 'Mine'])->json('data.ulid');

        $this->patchJson("/api/v1/dashboards/{$dashboard}", ['collectionUlid' => $collection->ulid])
            ->assertStatus(404);
        // Nor used as a list filter.
        $this->getJson("/api/v1/dashboards?collection={$collection->ulid}")->assertStatus(404);
    }

    // ── The one 403: a cell inside a dashboard the user does see ─────────

    public function test_a_dashboard_cell_over_a_restricted_source_answers_403(): void
    {
        $hidden = $this->makeWidget($this->restrictedSource, 'Finance widget');
        $visible = $this->makeWidget($this->openSource, 'Public widget');

        $dashboard = Dashboard::create(['name' => 'Mixed deck', 'slug' => 'mixed-deck']);
        $dashboard->layout_json = ['tabs' => [], 'items' => [
            ['kind' => 'widget', 'widget' => $hidden->ulid, 'x' => 0, 'y' => 0, 'w' => 6, 'h' => 4],
            ['kind' => 'widget', 'widget' => $visible->ulid, 'x' => 6, 'y' => 0, 'w' => 6, 'h' => 4],
        ]];
        $dashboard->save();

        $editor = $this->member('editor');
        $this->restrictSource($this->restrictedSource);
        $this->signIn($editor);

        // The page itself still loads — the dashboard is not in a hidden folder.
        $this->getJson("/api/v1/dashboards/{$dashboard->ulid}")->assertOk();

        // The cell over the restricted source is a 403, NOT a 404: the user
        // legitimately sees the dashboard that carries it.
        $this->getJson("/api/v1/widgets/{$hidden->ulid}/render?dash={$dashboard->ulid}&mode=draft")
            ->assertStatus(403)
            ->assertJsonPath('error.code', 'auth.forbidden');

        // Its neighbour renders normally.
        $this->getJson("/api/v1/widgets/{$visible->ulid}/render?dash={$dashboard->ulid}&mode=draft")
            ->assertOk();
    }

    public function test_a_dashboard_in_a_hidden_collection_is_a_404_even_from_a_cell(): void
    {
        $collection = Collection::create(['name' => 'Board', 'slug' => 'board']);
        $widget = $this->makeWidget($this->openSource);

        $dashboard = Dashboard::create(['name' => 'Board deck', 'slug' => 'board-deck']);
        $dashboard->collection_id = $collection->id;
        $dashboard->layout_json = ['tabs' => [], 'items' => [
            ['kind' => 'widget', 'widget' => $widget->ulid, 'x' => 0, 'y' => 0, 'w' => 6, 'h' => 4],
        ]];
        $dashboard->save();

        $editor = $this->member('editor');
        $this->restrictCollection($collection);
        $this->signIn($editor);

        $this->getJson("/api/v1/widgets/{$widget->ulid}/render?dash={$dashboard->ulid}&mode=draft")
            ->assertStatus(404)
            ->assertJsonPath('error.code', 'resource.not_found');
    }

    // ── Search ───────────────────────────────────────────────────────────

    public function test_search_excludes_everything_the_member_cannot_see(): void
    {
        $collection = Collection::create(['name' => 'Secret folder', 'slug' => 'secret-folder']);

        $hiddenWidget = $this->makeWidget($this->restrictedSource, 'Secret widget');
        $hiddenDataset = $this->makeDataset($this->restrictedSource, 'Secret model');

        $dashboard = Dashboard::create(['name' => 'Secret deck', 'slug' => 'secret-deck']);
        $dashboard->collection_id = $collection->id;
        $dashboard->save();

        $viewer = $this->member('viewer');
        $this->restrictSource($this->restrictedSource);
        $this->restrictCollection($collection);
        $this->signIn($viewer);

        $data = $this->getJson('/api/v1/search?q=secret')->assertOk()->json('data');

        $this->assertSame([], $data['widgets']);
        $this->assertSame([], $data['datasets']);
        $this->assertSame([], $data['dashboards']);
        $this->assertSame([], $data['collections']);

        // The restricted connector is gone from its group too...
        $this->assertSame(
            [],
            $this->getJson('/api/v1/search?q=finance')->assertOk()->json('data.datasources'),
        );

        // ...while an owner still finds all of it.
        $this->signIn($this->owner);
        $owned = $this->getJson('/api/v1/search?q=secret')->assertOk()->json('data');
        $this->assertSame([$hiddenWidget->ulid], array_column($owned['widgets'], 'ulid'));
        $this->assertSame([$hiddenDataset->ulid], array_column($owned['datasets'], 'ulid'));
        $this->assertSame([$dashboard->ulid], array_column($owned['dashboards'], 'ulid'));
        $this->assertSame([$collection->ulid], array_column($owned['collections'], 'ulid'));
    }

    // ── Lifecycle ────────────────────────────────────────────────────────

    public function test_grants_are_dropped_when_the_subject_is_deleted(): void
    {
        $viewer = $this->member('viewer');
        $collection = Collection::create(['name' => 'Board', 'slug' => 'board']);

        $this->restrictSource($this->restrictedSource, [$viewer->ulid]);
        $this->restrictCollection($collection, [$viewer->ulid]);

        $this->assertDatabaseCount('access_grants', 2);

        $this->deleteJson("/api/v1/datasources/{$this->restrictedSource->ulid}")->assertStatus(204);
        $this->deleteJson("/api/v1/collections/{$collection->ulid}")->assertStatus(204);

        // Both subjects only SOFT-delete, which no foreign key would catch.
        $this->assertDatabaseCount('access_grants', 0);
    }

    public function test_un_restricting_makes_a_subject_org_visible_again(): void
    {
        $editor = $this->member('editor');
        $this->restrictSource($this->restrictedSource);

        $this->signIn($editor);
        $this->getJson("/api/v1/datasources/{$this->restrictedSource->ulid}")->assertStatus(404);

        $this->signIn($this->owner);
        $this->putJson("/api/v1/datasources/{$this->restrictedSource->ulid}/access", [
            'restricted' => false,
        ])->assertOk()->assertJsonPath('data.restricted', false);

        $this->signIn($editor);
        $this->getJson("/api/v1/datasources/{$this->restrictedSource->ulid}")->assertOk();
    }
}
