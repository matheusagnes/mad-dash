<?php

namespace Tests\Feature\Ai;

use App\Ai\Tools;
use App\Models\AccessGrant;
use App\Models\Collection;
use App\Models\Dashboard;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\User;
use App\Models\Widget;
use App\Services\Access\AccessGrantWriter;
use App\Support\TenantContext;
use Laravel\Ai\Contracts\Tool;
use Laravel\Ai\Tools\Request as ToolRequest;
use Laravel\Sanctum\Sanctum;
use Tests\ClientDatabaseTestCase;

/**
 * Granular permissions reach the assistant's tool belt: the agent sees exactly
 * what its user sees, no more. A restricted data source or collection the user
 * was not granted is absent from every list tool and comes back as the
 * ordinary `resource.not_found` RESULT (never an exception) when asked for by
 * ulid — existence must not leak to a model any more than to a browser.
 */
class AccessToolsTest extends ClientDatabaseTestCase
{
    private User $owner;

    private DataSource $restricted;

    private DataSource $open;

    protected function setUp(): void
    {
        parent::setUp();

        $this->seedSales();
        $this->owner = $this->actingAsOrgUser('owner');

        $this->restricted = $this->dataSource(['name' => 'Finance DB']);
        $this->open = $this->dataSource(['name' => 'Public DB']);
    }

    /** @return array<string, mixed> */
    private function invoke(Tool $tool, array $arguments = []): array
    {
        return (array) json_decode($tool->handle(new ToolRequest($arguments, 'call_1')), true);
    }

    /**
     * A member, signed in the way the chat request signs them in: a tool's
     * `$this->user` is always `$request->user()` (AiChatController), and the
     * `org` middleware has already primed TenantContext.
     */
    private function member(string $role): User
    {
        $user = User::factory()->create(['current_organization_id' => $this->organization->id]);
        $this->organization->users()->attach($user->id, ['role' => $role, 'joined_at' => now()]);

        Sanctum::actingAs($user);
        app(TenantContext::class)->set($this->organization);

        return $user;
    }

    /** Restricts a subject through the real write path. */
    private function restrict(object $subject, string $subjectType, array $grantees = []): void
    {
        app(AccessGrantWriter::class)->sync(
            $subject,
            $subjectType,
            true,
            array_map(fn (User $user) => $user->ulid, $grantees),
            $this->owner->id,
        );
    }

    private function makeWidget(DataSource $dataSource, string $name): Widget
    {
        return Widget::create([
            'data_source_id' => $dataSource->id,
            'kind' => 'sql',
            'name' => $name,
            'spec' => [
                'sql' => 'SELECT status, COUNT(*) AS n FROM orders GROUP BY status',
                'params' => [],
                'map' => ['labelCol' => 'status', 'valueCol' => 'n'],
                'display' => ['type' => 'bar'],
            ],
        ]);
    }

    private function makeDataset(DataSource $dataSource, string $name): Dataset
    {
        return Dataset::create([
            'data_source_id' => $dataSource->id,
            'name' => $name,
            'slug' => str($name)->slug()->value(),
            'definition' => [
                'primary' => 'o',
                'tables' => [['alias' => 'o', 'name' => 'orders']],
                'joins' => [],
                'fields' => [['name' => 'total', 'type' => 'number', 'table' => 'o', 'column' => 'total']],
                'metrics' => [['name' => 'revenue', 'agg' => 'sum', 'field' => 'total']],
            ],
        ]);
    }

    public function test_list_data_sources_omits_a_restricted_connector(): void
    {
        $editor = $this->member('editor');
        $this->restrict($this->restricted, AccessGrant::SUBJECT_DATASOURCE);

        $result = $this->invoke(new Tools\ListDataSources($editor));

        $this->assertSame(1, $result['count']);
        $this->assertSame(['Public DB'], array_column($result['dataSources'], 'name'));
    }

    public function test_asking_for_a_restricted_connector_by_ulid_is_a_not_found_result(): void
    {
        $editor = $this->member('editor');
        $this->restrict($this->restricted, AccessGrant::SUBJECT_DATASOURCE);

        foreach ([
            new Tools\GetDataSourceSchema($editor),
            new Tools\TestDataSource($editor),
        ] as $tool) {
            $result = $this->invoke($tool, ['dataSourceUlid' => $this->restricted->ulid]);

            // A RESULT, not an exception — and the same code an unknown ulid
            // gets, so the agent cannot tell the two apart.
            $this->assertSame('resource.not_found', $result['error']['code']);
        }

        // Building on it is refused at the same choke point.
        $probe = $this->invoke(new Tools\ProbeDatasetSql($editor), [
            'dataSourceUlid' => $this->restricted->ulid,
            'sql' => 'SELECT 1',
        ]);
        $this->assertSame('resource.not_found', $probe['error']['code']);

        $create = $this->invoke(new Tools\CreateWidget($editor), [
            'name' => 'Sneaky',
            'kind' => 'sql',
            'dataSourceUlid' => $this->restricted->ulid,
            'spec' => json_encode(['sql' => 'SELECT 1 AS n', 'map' => ['valueCol' => 'n'], 'display' => ['type' => 'kpi']]),
        ]);
        $this->assertSame('resource.not_found', $create['error']['code']);
    }

    public function test_a_granted_member_reaches_the_restricted_connector(): void
    {
        $editor = $this->member('editor');
        $this->restrict($this->restricted, AccessGrant::SUBJECT_DATASOURCE, [$editor]);

        $this->assertSame(2, $this->invoke(new Tools\ListDataSources($editor))['count']);

        $schema = $this->invoke(new Tools\GetDataSourceSchema($editor), [
            'dataSourceUlid' => $this->restricted->ulid,
        ]);
        $this->assertSame($this->restricted->ulid, $schema['dataSourceUlid']);
    }

    public function test_downstream_datasets_and_widgets_disappear_from_the_tool_belt(): void
    {
        $hiddenDataset = $this->makeDataset($this->restricted, 'Finance model');
        $this->makeDataset($this->open, 'Public model');
        $hiddenWidget = $this->makeWidget($this->restricted, 'Finance widget');
        $this->makeWidget($this->open, 'Public widget');

        $editor = $this->member('editor');
        $this->restrict($this->restricted, AccessGrant::SUBJECT_DATASOURCE);

        $datasets = $this->invoke(new Tools\ListDatasets($editor));
        $this->assertSame(['Public model'], array_column($datasets['datasets'], 'name'));

        $widgets = $this->invoke(new Tools\ListWidgets($editor));
        $this->assertSame(['Public widget'], array_column($widgets['widgets'], 'name'));

        $this->assertSame(
            'resource.not_found',
            $this->invoke(new Tools\GetDataset($editor), ['datasetUlid' => $hiddenDataset->ulid])['error']['code'],
        );
        $this->assertSame(
            'resource.not_found',
            $this->invoke(new Tools\GetWidget($editor), ['widgetUlid' => $hiddenWidget->ulid])['error']['code'],
        );
    }

    public function test_a_restricted_collection_hides_its_dashboards_from_the_tool_belt(): void
    {
        $collection = Collection::create(['name' => 'Board', 'slug' => 'board']);

        $hidden = Dashboard::create(['name' => 'Board deck', 'slug' => 'board-deck']);
        $hidden->collection_id = $collection->id;
        $hidden->save();

        Dashboard::create(['name' => 'Everyone deck', 'slug' => 'everyone-deck']);

        $viewer = $this->member('viewer');
        $this->restrict($collection, AccessGrant::SUBJECT_COLLECTION);

        $list = $this->invoke(new Tools\ListDashboards($viewer));
        $this->assertSame(['Everyone deck'], array_column($list['dashboards'], 'name'));

        $this->assertSame(
            'resource.not_found',
            $this->invoke(new Tools\GetDashboard($viewer), ['dashboardUlid' => $hidden->ulid])['error']['code'],
        );
    }

    public function test_an_admin_still_sees_everything_through_the_tools(): void
    {
        $admin = $this->member('admin');
        $this->restrict($this->restricted, AccessGrant::SUBJECT_DATASOURCE);

        $this->assertSame(2, $this->invoke(new Tools\ListDataSources($admin))['count']);
    }
}
