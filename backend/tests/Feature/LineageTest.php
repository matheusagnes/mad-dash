<?php

namespace Tests\Feature;

use App\Models\Dashboard;
use App\Models\DashboardSubscription;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\PublicLink;
use App\Models\User;
use App\Models\Widget;
use App\Services\Dashboards\DashboardPublisher;
use App\Services\Lineage\LineageCache;
use App\Support\TenantContext;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;
use Laravel\Sanctum\Sanctum;
use Tests\TestCase;

/**
 * Lineage & impact analysis: the graph derived from the stored definitions,
 * the impact summary a destructive edit is confirmed against, and the badge
 * counts.
 *
 * The load-bearing assertions here are the ones about what the feature must
 * NOT do: it must not run a query per node, it must not show a member
 * something they cannot open, it must not present an inferred SQL edge as
 * fact, and it must not keep serving a graph that a write has invalidated.
 */
class LineageTest extends TestCase
{
    use RefreshDatabase;

    private DataSource $source;

    private Dataset $dataset;

    protected function setUp(): void
    {
        parent::setUp();

        $this->actingAsOrgUser('owner');
        $this->source = $this->makeSource('Warehouse');
        $this->dataset = $this->makeDataset($this->source);
    }

    // ── fixtures ─────────────────────────────────────────────────────────

    private function makeSource(string $name): DataSource
    {
        return DataSource::create([
            'name' => $name,
            'engine' => 'pgsql',
            'mode' => 'direct',
            'host' => 'db.internal',
            'port' => 5432,
            'database' => 'warehouse',
            'username' => 'reader',
        ]);
    }

    private function makeDataset(DataSource $source, string $name = 'Sales'): Dataset
    {
        return Dataset::create([
            'data_source_id' => $source->id,
            'name' => $name,
            'slug' => Str::slug($name).'-'.fake()->unique()->lexify('????'),
            'definition' => [
                'primary' => 'o',
                'tables' => [
                    ['alias' => 'o', 'name' => 'orders', 'schema' => 'public'],
                    ['alias' => 'c', 'name' => 'customers'],
                ],
                'joins' => [
                    ['left' => 'o', 'right' => 'c', 'type' => 'left', 'on' => [['left' => 'customer_id', 'right' => 'id']]],
                ],
                'fields' => [
                    ['name' => 'country', 'label' => 'País', 'type' => 'string', 'table' => 'c', 'column' => 'country'],
                    ['name' => 'total', 'label' => 'Total', 'type' => 'number', 'table' => 'o', 'column' => 'total'],
                    ['name' => 'status', 'label' => 'Status', 'type' => 'string', 'table' => 'o', 'column' => 'status'],
                ],
                'metrics' => [
                    ['name' => 'revenue', 'label' => 'Receita', 'agg' => 'sum', 'field' => 'total'],
                ],
            ],
        ]);
    }

    private function makeModelWidget(Dataset $dataset, string $name = 'Receita por país'): Widget
    {
        return Widget::create([
            'dataset_id' => $dataset->id,
            'data_source_id' => $dataset->data_source_id,
            'kind' => 'model',
            'name' => $name,
            'spec' => [
                'query' => [
                    'dimensions' => [['field' => 'country']],
                    'metrics' => ['revenue'],
                    'orderBy' => [['ref' => 'revenue', 'dir' => 'desc']],
                ],
                'params' => [],
                'map' => ['labelCol' => 'country', 'valueCol' => 'revenue'],
                'display' => ['type' => 'bar'],
            ],
        ]);
    }

    private function makeSqlWidget(DataSource $source, string $name = 'Pedidos por status'): Widget
    {
        return Widget::create([
            'data_source_id' => $source->id,
            'kind' => 'sql',
            'name' => $name,
            'spec' => [
                'sql' => 'SELECT status, COUNT(*) AS n FROM public.orders GROUP BY status',
                'params' => [],
                'map' => ['labelCol' => 'status', 'valueCol' => 'n'],
                'display' => ['type' => 'bar'],
            ],
        ]);
    }

    private function makeDashboard(array $widgetUlids, string $name = 'Visão executiva'): Dashboard
    {
        return Dashboard::create([
            'name' => $name,
            'slug' => Str::slug($name).'-'.fake()->unique()->lexify('????'),
            'layout_json' => [
                'tabs' => [],
                'items' => array_map(
                    fn (string $ulid, int $i) => ['kind' => 'widget', 'widget' => $ulid, 'x' => 0, 'y' => $i, 'w' => 6, 'h' => 4],
                    $widgetUlids,
                    array_keys($widgetUlids),
                ),
            ],
        ]);
    }

    private function member(string $role): User
    {
        $user = User::factory()->create(['current_organization_id' => $this->organization->id]);
        $this->organization->users()->attach($user->id, ['role' => $role, 'joined_at' => now()]);

        return $user;
    }

    private function signIn(User $user): void
    {
        Sanctum::actingAs($user);
        app(TenantContext::class)->set($this->organization);
        $this->user = $user;
    }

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

    /** @param  list<array<string, mixed>>  $nodes */
    private function ids(array $nodes): array
    {
        return array_map(fn (array $node) => $node['id'], $nodes);
    }

    // ── graph construction, per node type ────────────────────────────────

    public function test_datasource_graph_reaches_tables_datasets_widgets_and_dashboards(): void
    {
        $widget = $this->makeModelWidget($this->dataset);
        $dashboard = $this->makeDashboard([$widget->ulid]);

        $response = $this->getJson('/api/v1/lineage/graph?node=datasource:'.$this->source->ulid)
            ->assertOk()
            ->assertJsonPath('data.root.type', 'datasource')
            ->assertJsonPath('data.truncated', false);

        $ids = $this->ids($response->json('data.nodes'));

        $this->assertContains('table:'.$this->source->ulid.':public.orders', $ids);
        $this->assertContains('table:'.$this->source->ulid.':customers', $ids);
        $this->assertContains('dataset:'.$this->dataset->ulid, $ids);
        $this->assertContains('field:'.$this->dataset->ulid.':country', $ids);
        $this->assertContains('metric:'.$this->dataset->ulid.':revenue', $ids);
        $this->assertContains('widget:'.$widget->ulid, $ids);
        $this->assertContains('dashboard:'.$dashboard->ulid, $ids);

        $this->assertNoSqlKeyAnywhere($response->json());
    }

    public function test_dataset_graph_carries_certain_table_edges_and_field_definitions(): void
    {
        $response = $this->getJson('/api/v1/lineage/graph?node=dataset:'.$this->dataset->ulid)->assertOk();

        $edges = collect($response->json('data.edges'));

        $tableEdge = $edges->firstWhere('to', 'dataset:'.$this->dataset->ulid);
        $this->assertNotNull($tableEdge);

        // A declared table list is stored intent, never a guess.
        $this->assertSame(
            ['certain'],
            $edges->where('to', 'dataset:'.$this->dataset->ulid)->pluck('confidence')->unique()->values()->all(),
        );

        $this->assertTrue($edges->contains(
            fn (array $edge) => $edge['from'] === 'dataset:'.$this->dataset->ulid
                && $edge['to'] === 'field:'.$this->dataset->ulid.':total'
                && $edge['kind'] === 'defines',
        ));

        // A metric folds exactly one field — that reference is an edge too.
        $this->assertTrue($edges->contains(
            fn (array $edge) => $edge['from'] === 'field:'.$this->dataset->ulid.':total'
                && $edge['to'] === 'metric:'.$this->dataset->ulid.':revenue'
                && $edge['kind'] === 'usesField',
        ));
    }

    public function test_model_widget_graph_names_the_fields_and_metrics_it_uses(): void
    {
        $widget = $this->makeModelWidget($this->dataset);

        $edges = collect(
            $this->getJson('/api/v1/lineage/graph?node=widget:'.$widget->ulid)->assertOk()->json('data.edges'),
        );

        $this->assertTrue($edges->contains(
            fn (array $edge) => $edge['from'] === 'field:'.$this->dataset->ulid.':country'
                && $edge['to'] === 'widget:'.$widget->ulid
                && $edge['kind'] === 'usesField',
        ));
        $this->assertTrue($edges->contains(
            fn (array $edge) => $edge['from'] === 'metric:'.$this->dataset->ulid.':revenue'
                && $edge['to'] === 'widget:'.$widget->ulid
                && $edge['kind'] === 'usesMetric',
        ));
        // `status` is defined by the dataset but not referenced by this spec.
        $this->assertFalse($edges->contains(
            fn (array $edge) => $edge['from'] === 'field:'.$this->dataset->ulid.':status'
                && $edge['to'] === 'widget:'.$widget->ulid,
        ));
    }

    public function test_sql_widget_table_edges_are_marked_inferred(): void
    {
        $widget = $this->makeSqlWidget($this->source);

        $response = $this->getJson('/api/v1/lineage/graph?node=widget:'.$widget->ulid)->assertOk();
        $edges = collect($response->json('data.edges'));

        $tableEdge = $edges->first(
            fn (array $edge) => $edge['from'] === 'table:'.$this->source->ulid.':public.orders'
                && $edge['to'] === 'widget:'.$widget->ulid,
        );

        $this->assertNotNull($tableEdge, 'The conservative parser should have found public.orders.');
        $this->assertSame('inferred', $tableEdge['confidence']);

        // The connection edge itself is stored, so it is certain.
        $connection = $edges->first(
            fn (array $edge) => $edge['from'] === 'datasource:'.$this->source->ulid
                && $edge['to'] === 'widget:'.$widget->ulid,
        );
        $this->assertSame('certain', $connection['confidence']);

        $this->assertNoSqlKeyAnywhere($response->json());
    }

    public function test_dashboard_graph_labels_draft_and_published_widget_sets_separately(): void
    {
        $kept = $this->makeModelWidget($this->dataset, 'Fica');
        $dropped = $this->makeModelWidget($this->dataset, 'Sai do rascunho');

        $dashboard = $this->makeDashboard([$kept->ulid, $dropped->ulid]);
        app(DashboardPublisher::class)->publish($dashboard, null, $this->user);

        // The draft moves on: the second widget is removed from the layout,
        // but viewers still see it until the dashboard is republished.
        $dashboard->refresh();
        $dashboard->layout_json = [
            'tabs' => [],
            'items' => [['kind' => 'widget', 'widget' => $kept->ulid, 'x' => 0, 'y' => 0, 'w' => 6, 'h' => 4]],
        ];
        $dashboard->save();

        $edges = collect(
            $this->getJson('/api/v1/lineage/graph?node=dashboard:'.$dashboard->ulid)->assertOk()->json('data.edges'),
        )->where('to', 'dashboard:'.$dashboard->ulid);

        $origins = fn (string $widgetUlid) => $edges
            ->where('from', 'widget:'.$widgetUlid)->pluck('origin')->sort()->values()->all();

        $this->assertSame(['draft', 'published'], $origins($kept->ulid));
        $this->assertSame(['published'], $origins($dropped->ulid));
    }

    public function test_distribution_objects_hang_off_their_dashboard_and_widget(): void
    {
        $widget = $this->makeModelWidget($this->dataset);
        $dashboard = $this->makeDashboard([$widget->ulid]);

        $subscription = DashboardSubscription::create([
            'dashboard_id' => $dashboard->id,
            'recipients' => ['ana@example.com'],
            'schedule_kind' => 'weekly',
            'hour' => 8,
            'weekday' => 1,
            'timezone' => 'America/Sao_Paulo',
        ]);
        PublicLink::create([
            'organization_id' => $this->organization->id,
            'dashboard_id' => $dashboard->id,
            'token' => PublicLink::mintToken(),
        ]);

        $ids = $this->ids(
            $this->getJson('/api/v1/lineage/graph?node=dashboard:'.$dashboard->ulid)->assertOk()->json('data.nodes'),
        );

        $this->assertContains('subscription:'.$subscription->ulid, $ids);
        $this->assertContains('publicLink:'.$dashboard->ulid.':0', $ids);

        // The public link's TOKEN is a credential and must never travel.
        $this->assertStringNotContainsString(
            'token',
            strtolower(json_encode($this->getJson('/api/v1/lineage/graph?node=dashboard:'.$dashboard->ulid)->json())),
        );
    }

    public function test_field_node_is_addressable_on_its_own(): void
    {
        $widget = $this->makeModelWidget($this->dataset);

        $response = $this->getJson(
            '/api/v1/lineage/graph?node=field:'.$this->dataset->ulid.':country&direction=downstream',
        )->assertOk();

        $this->assertSame('field', $response->json('data.root.type'));
        $this->assertContains('widget:'.$widget->ulid, $this->ids($response->json('data.nodes')));
    }

    public function test_unknown_node_is_a_404(): void
    {
        $this->getJson('/api/v1/lineage/graph?node=dataset:01JXXXXXXXXXXXXXXXXXXXXXXX')
            ->assertStatus(404)
            ->assertJsonPath('error.code', 'resource.not_found');
    }

    // ── impact ───────────────────────────────────────────────────────────

    public function test_impact_groups_everything_downstream_of_a_dataset(): void
    {
        $widget = $this->makeModelWidget($this->dataset);
        $other = $this->makeModelWidget($this->dataset, 'Segundo widget');
        $dashboard = $this->makeDashboard([$widget->ulid, $other->ulid]);

        DashboardSubscription::create([
            'dashboard_id' => $dashboard->id,
            'recipients' => ['ana@example.com'],
            'schedule_kind' => 'weekly',
            'hour' => 8,
            'weekday' => 1,
            'timezone' => 'America/Sao_Paulo',
        ]);

        $response = $this->getJson('/api/v1/lineage/impact?node=dataset:'.$this->dataset->ulid)->assertOk();

        $groups = collect($response->json('data.groups'))->keyBy('type');

        $this->assertSame(2, $groups['widget']['count']);
        $this->assertSame(1, $groups['dashboard']['count']);
        $this->assertSame(1, $groups['subscription']['count']);
        $this->assertSame(4, $response->json('data.total'));
        // Fields and metrics are structure, not impact — they are traversed
        // through but never listed as something that "breaks".
        $this->assertFalse($groups->has('field'));
        $this->assertFalse($groups->has('metric'));

        $this->assertSame('/widgets/'.$widget->ulid.'/edit', $groups['widget']['items'][0]['href']);
    }

    public function test_impact_of_an_unused_dataset_is_empty_not_missing(): void
    {
        $response = $this->getJson('/api/v1/lineage/impact?node=dataset:'.$this->dataset->ulid)->assertOk();

        $this->assertSame(0, $response->json('data.total'));
        $this->assertSame([], $response->json('data.groups'));
    }

    public function test_dataset_usage_names_the_widgets_behind_each_field_and_metric(): void
    {
        $widget = $this->makeModelWidget($this->dataset);

        $response = $this->getJson('/api/v1/lineage/datasets/'.$this->dataset->ulid.'/usage')->assertOk();

        $this->assertSame($widget->ulid, $response->json('data.fields.country.0.ulid'));
        $this->assertSame($widget->ulid, $response->json('data.metrics.revenue.0.ulid'));
        $this->assertSame([], $response->json('data.fields.status'));
    }

    // ── badge counts ─────────────────────────────────────────────────────

    public function test_counts_answers_a_whole_list_page_in_one_call(): void
    {
        $widget = $this->makeModelWidget($this->dataset);
        $this->makeDashboard([$widget->ulid]);
        $lonely = $this->makeDataset($this->source, 'Sem uso');

        $counts = $this->getJson('/api/v1/lineage/counts?type=dataset')->assertOk()->json('data');

        $this->assertSame(2, $counts[$this->dataset->ulid]);
        $this->assertSame(0, $counts[$lonely->ulid]);
    }

    // ── bounding ─────────────────────────────────────────────────────────

    public function test_depth_is_clamped_and_a_stopped_walk_reports_truncation(): void
    {
        $widget = $this->makeModelWidget($this->dataset);
        $dashboard = $this->makeDashboard([$widget->ulid]);

        // depth=1 from the connection reaches the dataset and its tables, and
        // stops before the widget — and says so.
        $response = $this->getJson(
            '/api/v1/lineage/graph?node=datasource:'.$this->source->ulid.'&direction=downstream&depth=1',
        )->assertOk();

        $ids = $this->ids($response->json('data.nodes'));
        $this->assertContains('dataset:'.$this->dataset->ulid, $ids);
        $this->assertNotContains('widget:'.$widget->ulid, $ids);
        $this->assertNotContains('dashboard:'.$dashboard->ulid, $ids);
        $this->assertTrue($response->json('data.truncated'));
        $this->assertSame(1, $response->json('data.depth'));
    }

    public function test_node_budget_caps_the_graph_and_flags_it(): void
    {
        config(['mad-dash.lineage.max_nodes' => 2]);

        $this->makeModelWidget($this->dataset);

        $response = $this->getJson('/api/v1/lineage/graph?node=datasource:'.$this->source->ulid)->assertOk();

        $this->assertTrue($response->json('data.truncated'));
        $this->assertLessThanOrEqual(3, count($response->json('data.nodes')));
    }

    public function test_traversal_is_one_bounded_load_and_never_a_query_per_node(): void
    {
        // A workspace wide enough that a per-node lookup would be obvious.
        for ($i = 0; $i < 6; $i++) {
            $dataset = $this->makeDataset($this->source, "Modelo {$i}");
            $widgets = [];
            for ($w = 0; $w < 3; $w++) {
                $widgets[] = $this->makeModelWidget($dataset, "Widget {$i}-{$w}")->ulid;
            }
            $this->makeDashboard($widgets, "Painel {$i}");
        }

        app(LineageCache::class)->bump($this->organization->id);

        DB::flushQueryLog();
        DB::enableQueryLog();
        $this->getJson('/api/v1/lineage/graph?node=datasource:'.$this->source->ulid)->assertOk();
        $cold = DB::getQueryLog();
        DB::disableQueryLog();

        // ~10 index loads + auth/tenant/access lookups. The number is flat in
        // the size of the workspace, which is the property under test.
        $this->assertLessThanOrEqual(20, count($cold), 'Index build should be a fixed number of queries.');

        // Second call: the index is cached, so only auth/tenant remain.
        DB::flushQueryLog();
        DB::enableQueryLog();
        $this->getJson('/api/v1/lineage/graph?node=datasource:'.$this->source->ulid)->assertOk();
        $warm = count(DB::getQueryLog());
        DB::disableQueryLog();

        $this->assertLessThan(count($cold), $warm);
    }

    // ── cache invalidation ───────────────────────────────────────────────

    public function test_a_write_invalidates_the_cached_graph(): void
    {
        $first = $this->getJson('/api/v1/lineage/impact?node=dataset:'.$this->dataset->ulid)->assertOk();
        $this->assertSame(0, $first->json('data.total'));

        $widget = $this->makeModelWidget($this->dataset);

        $second = $this->getJson('/api/v1/lineage/impact?node=dataset:'.$this->dataset->ulid)->assertOk();
        $this->assertSame(1, $second->json('data.total'));
        $this->assertSame($widget->ulid, $second->json('data.groups.0.items.0.ulid'));

        // …and a delete puts it back.
        $widget->delete();

        $this->assertSame(
            0,
            $this->getJson('/api/v1/lineage/impact?node=dataset:'.$this->dataset->ulid)->assertOk()->json('data.total'),
        );
    }

    public function test_cache_version_moves_on_every_relevant_write(): void
    {
        $cache = app(LineageCache::class);
        $before = $cache->version($this->organization->id);

        $this->makeSqlWidget($this->source);

        $this->assertGreaterThan($before, $cache->version($this->organization->id));
    }

    // ── permissions ──────────────────────────────────────────────────────

    public function test_a_member_never_sees_downstream_objects_behind_a_restricted_connection(): void
    {
        $widget = $this->makeModelWidget($this->dataset);
        $this->makeDashboard([$widget->ulid]);

        $open = $this->makeSource('Aberta');
        $openDataset = $this->makeDataset($open, 'Modelo aberto');

        $viewer = $this->member('viewer');

        $this->putJson("/api/v1/datasources/{$this->source->ulid}/access", [
            'restricted' => true,
            'userIds' => [],
        ])->assertOk();

        $this->signIn($viewer);

        // The restricted connection is not even addressable.
        $this->getJson('/api/v1/lineage/graph?node=datasource:'.$this->source->ulid)->assertStatus(404);

        // Nor is anything downstream of it, through any other entry point.
        $counts = $this->getJson('/api/v1/lineage/counts?type=dataset')->assertOk()->json('data');
        $this->assertArrayNotHasKey($this->dataset->ulid, $counts);
        $this->assertArrayHasKey($openDataset->ulid, $counts);

        $ids = $this->ids($this->getJson('/api/v1/lineage/overview')->assertOk()->json('data.nodes'));
        $this->assertNotContains('dataset:'.$this->dataset->ulid, $ids);
        $this->assertNotContains('widget:'.$widget->ulid, $ids);
        $this->assertContains('dataset:'.$openDataset->ulid, $ids);
    }

    public function test_an_admin_keeps_seeing_everything(): void
    {
        $widget = $this->makeModelWidget($this->dataset);

        $this->putJson("/api/v1/datasources/{$this->source->ulid}/access", [
            'restricted' => true,
            'userIds' => [],
        ])->assertOk();

        $ids = $this->ids($this->getJson('/api/v1/lineage/overview')->assertOk()->json('data.nodes'));

        $this->assertContains('widget:'.$widget->ulid, $ids);
    }

    public function test_lineage_is_scoped_to_the_organization(): void
    {
        $mine = $this->dataset->ulid;

        $otherOrgUser = $this->actingAsOrgUser('owner');
        $otherSource = $this->makeSource('Outra org');
        $this->makeDataset($otherSource, 'Modelo alheio');

        $counts = $this->getJson('/api/v1/lineage/counts?type=dataset')->assertOk()->json('data');

        $this->assertArrayNotHasKey($mine, $counts);
        $this->assertNotNull($otherOrgUser);
    }

    // ── overview ─────────────────────────────────────────────────────────

    public function test_overview_returns_the_whole_workspace_grouped_by_layer(): void
    {
        $widget = $this->makeModelWidget($this->dataset);
        $dashboard = $this->makeDashboard([$widget->ulid]);

        $response = $this->getJson('/api/v1/lineage/overview')->assertOk();

        $layers = collect($response->json('data.nodes'))->pluck('layer')->unique()->sort()->values()->all();

        $this->assertSame(['model', 'source', 'visual'], $layers);
        $this->assertContains('dashboard:'.$dashboard->ulid, $this->ids($response->json('data.nodes')));
        $this->assertFalse($response->json('data.truncated'));
    }

    public function test_overview_reports_truncation_when_it_hits_its_budget(): void
    {
        config(['mad-dash.lineage.max_overview_nodes' => 2]);

        $this->makeModelWidget($this->dataset);

        $response = $this->getJson('/api/v1/lineage/overview')->assertOk();

        $this->assertTrue($response->json('data.truncated'));
        $this->assertCount(2, $response->json('data.nodes'));
    }

    public function test_the_endpoints_require_authentication(): void
    {
        app(TenantContext::class)->clear();
        $this->app['auth']->forgetGuards();

        $this->getJson('/api/v1/lineage/overview')->assertStatus(401);
    }
}
