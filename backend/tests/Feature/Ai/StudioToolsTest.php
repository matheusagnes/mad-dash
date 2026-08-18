<?php

namespace Tests\Feature\Ai;

use App\Ai\Agents\StudioAssistant;
use App\Ai\Tools;
use App\Models\Dashboard;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\Organization;
use App\Models\User;
use App\Models\Widget;
use App\Services\Dashboards\DashboardService;
use App\Services\Semantic\DatasetWriter;
use App\Services\Widgets\WidgetWriter;
use App\Support\TenantContext;
use Illuminate\JsonSchema\JsonSchemaTypeFactory;
use Laravel\Ai\Approvals\Approval;
use Laravel\Ai\Contracts\Approvable;
use Laravel\Ai\Contracts\Tool;
use Laravel\Ai\ObjectSchema;
use Laravel\Ai\Tools\Request as ToolRequest;
use Laravel\Ai\Tools\ToolNameResolver;
use PHPUnit\Framework\Attributes\DataProvider;
use Tests\ClientDatabaseTestCase;

/**
 * The assistant's tool belt, exercised the way the agent loop does it:
 * handle() with a Laravel\Ai\Tools\Request against a primed TenantContext.
 *
 * Two contracts are asserted throughout: a failure comes back as a
 * `{"error":{"code":…}}` RESULT (never an exception, so the model can
 * self-correct), and every result stays inside the acting organization.
 */
class StudioToolsTest extends ClientDatabaseTestCase
{
    /** @return array<string, mixed> */
    private function invoke(Tool $tool, array $arguments = []): array
    {
        return (array) json_decode($tool->handle(new ToolRequest($arguments, 'call_1')), true);
    }

    private function validSqlSpec(array $overrides = []): array
    {
        return array_merge([
            'sql' => 'SELECT c.country AS country, SUM(o.total) AS revenue '
                .'FROM orders o JOIN customers c ON c.id = o.customer_id GROUP BY c.country',
            'map' => ['labelCol' => 'country', 'valueCol' => 'revenue'],
            'display' => ['type' => 'bar', 'style' => ['title' => 'Revenue']],
        ], $overrides);
    }

    private function tableDefinition(): array
    {
        return [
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
        ];
    }

    // ── Naming contract ──────────────────────────────────────────────────

    public function test_every_tool_serializes_a_snake_case_name(): void
    {
        $user = $this->actingAsOrgUser('editor');

        $names = array_map(
            fn (Tool $tool) => ToolNameResolver::resolve($tool),
            [...(new StudioAssistant($user))->tools()],
        );

        $this->assertSame($names, array_unique($names), 'Tool names must be unique.');

        foreach ($names as $name) {
            $this->assertMatchesRegularExpression('/^[a-z][a-z0-9_]*$/', $name);
        }

        // The frontend keys cache invalidation off these substrings.
        $this->assertContains('list_data_sources', $names);
        $this->assertContains('get_data_source_schema', $names);
        $this->assertContains('create_dataset', $names);
        $this->assertContains('probe_dataset_sql', $names);
        $this->assertContains('create_widget', $names);
        $this->assertContains('preview_widget', $names);
        $this->assertContains('update_dashboard_doc', $names);
        $this->assertContains('delete_dashboard', $names);

        foreach ($names as $name) {
            $this->assertTrue(
                (bool) preg_match('/(data_source|dataset|widget|dashboard)/', $name),
                "Tool name [{$name}] carries no resource keyword.",
            );
        }
    }

    public function test_every_tool_exposes_a_description_and_a_serializable_schema(): void
    {
        $user = $this->actingAsOrgUser('editor');

        foreach ((new StudioAssistant($user))->tools() as $tool) {
            $name = ToolNameResolver::resolve($tool);

            $this->assertNotEmpty((string) $tool->description(), "[{$name}] has no description.");

            $schema = $tool->schema(new JsonSchemaTypeFactory);
            $this->assertIsArray($schema);

            if ($schema !== []) {
                // The gateways serialize through ObjectSchema; a malformed
                // type would only blow up at request time otherwise.
                $serialized = (new ObjectSchema($schema))->toSchema();
                $this->assertArrayHasKey('properties', $serialized, "[{$name}] serialized without properties.");
            }
        }
    }

    // ── Data sources ─────────────────────────────────────────────────────

    public function test_list_data_sources_returns_summaries_without_secrets(): void
    {
        $user = $this->actingAsOrgUser('editor');
        $this->dataSource(['name' => 'Sales DB', 'password' => 'super-secret']);

        $result = $this->invoke(new Tools\ListDataSources($user));

        $this->assertSame(1, $result['count']);
        $this->assertSame('Sales DB', $result['dataSources'][0]['name']);
        $this->assertTrue($result['dataSources'][0]['hasPassword']);
        $this->assertArrayNotHasKey('password', $result['dataSources'][0]);
    }

    public function test_list_data_sources_never_leaks_another_organization(): void
    {
        $user = $this->actingAsOrgUser('editor');
        $mine = $this->dataSource(['name' => 'Mine']);

        $other = Organization::create(['name' => 'Other', 'slug' => 'other-'.fake()->unique()->lexify('????')]);
        app(TenantContext::class)->set($other);
        DataSource::create(['name' => 'Theirs', 'engine' => 'sqlite', 'database' => $this->clientDbPath]);
        app(TenantContext::class)->set($this->organization);

        $result = $this->invoke(new Tools\ListDataSources($user));

        $this->assertSame([$mine->ulid], array_column($result['dataSources'], 'ulid'));
    }

    public function test_get_data_source_schema_lists_tables_and_columns(): void
    {
        $user = $this->actingAsOrgUser('editor');
        $this->seedSales();
        $dataSource = $this->dataSource();

        $result = $this->invoke(new Tools\GetDataSourceSchema($user), [
            'dataSourceUlid' => $dataSource->ulid,
        ]);

        $this->assertSame('sqlite', $result['engine']);
        $this->assertContains('orders', array_column($result['tables'], 'name'));
        $this->assertContains('customers', array_column($result['tables'], 'name'));
    }

    public function test_get_data_source_schema_can_filter_tables(): void
    {
        $user = $this->actingAsOrgUser('editor');
        $this->seedSales();
        $dataSource = $this->dataSource();

        $result = $this->invoke(new Tools\GetDataSourceSchema($user), [
            'dataSourceUlid' => $dataSource->ulid,
            'tableFilter' => 'customer',
        ]);

        $this->assertSame(['customers'], array_column($result['tables'], 'name'));
    }

    public function test_an_unknown_ulid_comes_back_as_a_not_found_result(): void
    {
        $user = $this->actingAsOrgUser('editor');

        $result = $this->invoke(new Tools\GetDataSourceSchema($user), [
            'dataSourceUlid' => str_repeat('z', 26),
        ]);

        $this->assertSame('resource.not_found', $result['error']['code']);
    }

    public function test_create_data_source_stores_the_password_without_echoing_it(): void
    {
        $user = $this->actingAsOrgUser('editor');

        $raw = $this->invoke(new Tools\CreateDataSource($user), [
            'name' => 'From chat',
            'engine' => 'sqlite',
            'database' => $this->clientDbPath,
            'password' => 'p4ssw0rd-from-chat',
        ]);

        $this->assertTrue($raw['created']);
        $this->assertSame('From chat', $raw['dataSource']['name']);
        $this->assertTrue($raw['dataSource']['hasPassword']);
        $this->assertStringNotContainsString('p4ssw0rd-from-chat', json_encode($raw));
        $this->assertSame($user->id, DataSource::query()->where('name', 'From chat')->value('created_by'));
    }

    public function test_create_data_source_rejects_an_unknown_engine(): void
    {
        $user = $this->actingAsOrgUser('editor');

        $result = $this->invoke(new Tools\CreateDataSource($user), [
            'name' => 'Nope', 'engine' => 'oracle', 'database' => 'x',
        ]);

        $this->assertSame('validation.failed', $result['error']['code']);
        $this->assertSame('engine', $result['error']['details']['field']);
    }

    public function test_create_data_source_requires_a_name(): void
    {
        $user = $this->actingAsOrgUser('editor');

        $result = $this->invoke(new Tools\CreateDataSource($user), ['engine' => 'sqlite', 'database' => 'x']);

        $this->assertSame('validation.failed', $result['error']['code']);
        $this->assertSame('name', $result['error']['details']['field']);
    }

    public function test_update_data_source_keeps_untouched_secrets(): void
    {
        $user = $this->actingAsOrgUser('editor');
        $dataSource = $this->dataSource(['password' => 'keep-me']);

        $result = $this->invoke(new Tools\UpdateDataSource($user), [
            'dataSourceUlid' => $dataSource->ulid,
            'name' => 'Renamed connector',
        ]);

        $this->assertSame('Renamed connector', $result['dataSource']['name']);
        $this->assertTrue($result['dataSource']['hasPassword']);
        $this->assertSame('keep-me', DataSource::query()->whereKey($dataSource->id)->first()->password);
    }

    public function test_test_data_source_reports_the_connection_steps(): void
    {
        $user = $this->actingAsOrgUser('editor');
        $this->seedSales();
        $dataSource = $this->dataSource();

        $result = $this->invoke(new Tools\TestDataSource($user), ['dataSourceUlid' => $dataSource->ulid]);

        $this->assertTrue($result['ok']);
        $this->assertNotEmpty($result['steps']);
    }

    // ── Datasets ─────────────────────────────────────────────────────────

    public function test_create_dataset_stores_the_normalized_definition(): void
    {
        $user = $this->actingAsOrgUser('editor');
        $this->seedSales();
        $dataSource = $this->dataSource();

        $result = $this->invoke(new Tools\CreateDataset($user), [
            'name' => 'Sales model',
            'dataSourceUlid' => $dataSource->ulid,
            'definition' => json_encode($this->tableDefinition()),
        ]);

        $this->assertTrue($result['created']);
        $this->assertSame('sales-model', $result['dataset']['slug']);
        $this->assertSame(['country', 'total'], array_column($result['dataset']['definition']['fields'], 'name'));
        $this->assertNotEmpty($result['dataset']['ulid']);
    }

    public function test_create_dataset_surfaces_an_unknown_field_reference(): void
    {
        $user = $this->actingAsOrgUser('editor');
        $dataSource = $this->dataSource();

        $definition = $this->tableDefinition();
        $definition['metrics'] = [['name' => 'revenue', 'agg' => 'sum', 'field' => 'totl']];

        $result = $this->invoke(new Tools\CreateDataset($user), [
            'name' => 'Broken model',
            'dataSourceUlid' => $dataSource->ulid,
            'definition' => json_encode($definition),
        ]);

        $this->assertSame('dataset.unknown_field', $result['error']['code']);
        $this->assertSame(0, Dataset::query()->count());
    }

    public function test_create_dataset_rejects_malformed_json(): void
    {
        $user = $this->actingAsOrgUser('editor');
        $dataSource = $this->dataSource();

        $result = $this->invoke(new Tools\CreateDataset($user), [
            'name' => 'Broken json',
            'dataSourceUlid' => $dataSource->ulid,
            'definition' => '{"primary": "o",',
        ]);

        $this->assertSame('validation.failed', $result['error']['code']);
        $this->assertSame('definition', $result['error']['details']['field']);
    }

    public function test_get_and_list_datasets_expose_fields_and_metrics(): void
    {
        $user = $this->actingAsOrgUser('editor');
        $dataSource = $this->dataSource();
        $dataset = $this->makeDataset($dataSource);

        $list = $this->invoke(new Tools\ListDatasets($user));
        $this->assertSame(1, $list['count']);
        $this->assertSame(['country', 'total'], $list['datasets'][0]['fields']);
        $this->assertSame(['revenue'], $list['datasets'][0]['metrics']);

        $show = $this->invoke(new Tools\GetDataset($user), ['datasetUlid' => $dataset->ulid]);
        $this->assertSame('tables', $show['dataset']['base']);
        $this->assertArrayHasKey('definition', $show['dataset']);
    }

    public function test_update_dataset_replaces_the_definition(): void
    {
        $user = $this->actingAsOrgUser('editor');
        $dataSource = $this->dataSource();
        $dataset = $this->makeDataset($dataSource);

        $definition = $this->tableDefinition();
        $definition['fields'][] = ['name' => 'status', 'type' => 'string', 'table' => 'o', 'column' => 'status'];

        $result = $this->invoke(new Tools\UpdateDataset($user), [
            'datasetUlid' => $dataset->ulid,
            'name' => 'Renamed model',
            'definition' => json_encode($definition),
        ]);

        $this->assertTrue($result['updated']);
        $this->assertSame('Renamed model', $result['dataset']['name']);
        $this->assertSame(2, $result['dataset']['version']);
        $this->assertContains('status', array_column($result['dataset']['definition']['fields'], 'name'));
    }

    public function test_a_dataset_of_another_organization_is_invisible(): void
    {
        $user = $this->actingAsOrgUser('editor');
        $dataSource = $this->dataSource();

        $other = Organization::create(['name' => 'Other', 'slug' => 'other-'.fake()->unique()->lexify('????')]);
        app(TenantContext::class)->set($other);
        $foreignSource = DataSource::create(['name' => 'Theirs', 'engine' => 'sqlite', 'database' => $this->clientDbPath]);
        $foreign = $this->makeDataset($foreignSource, 'Their model');
        app(TenantContext::class)->set($this->organization);

        $this->makeDataset($dataSource);

        $result = $this->invoke(new Tools\GetDataset($user), ['datasetUlid' => $foreign->ulid]);
        $this->assertSame('resource.not_found', $result['error']['code']);

        $list = $this->invoke(new Tools\ListDatasets($user));
        $this->assertSame(1, $list['count']);
    }

    public function test_probe_dataset_sql_returns_columns_and_sample_rows(): void
    {
        $user = $this->actingAsOrgUser('editor');
        $this->seedSales();
        $dataSource = $this->dataSource();

        $result = $this->invoke(new Tools\ProbeDatasetSql($user), [
            'dataSourceUlid' => $dataSource->ulid,
            'sql' => 'SELECT country, name FROM customers ORDER BY id',
        ]);

        $this->assertSame(['country', 'name'], array_column($result['columns'], 'name'));
        $this->assertCount(4, $result['sampleRows']);
        $this->assertFalse($result['meta']['truncated']);
    }

    public function test_probe_dataset_sql_refuses_a_write_statement(): void
    {
        $user = $this->actingAsOrgUser('editor');
        $this->seedSales();
        $dataSource = $this->dataSource();

        $result = $this->invoke(new Tools\ProbeDatasetSql($user), [
            'dataSourceUlid' => $dataSource->ulid,
            'sql' => 'DELETE FROM customers',
        ]);

        $this->assertSame('sql.forbidden', $result['error']['code']);
    }

    // ── Widgets ──────────────────────────────────────────────────────────

    public function test_create_widget_validates_and_returns_the_ulid(): void
    {
        $user = $this->actingAsOrgUser('editor');
        $this->seedSales();
        $dataSource = $this->dataSource();

        $result = $this->invoke(new Tools\CreateWidget($user), [
            'name' => 'Revenue by country',
            'kind' => 'sql',
            'dataSourceUlid' => $dataSource->ulid,
            'spec' => json_encode($this->validSqlSpec()),
        ]);

        $this->assertTrue($result['created']);
        $this->assertSame('sql', $result['widget']['kind']);
        $this->assertNotEmpty($result['widget']['ulid']);
        $this->assertSame(1, Widget::query()->count());
    }

    public function test_create_widget_surfaces_an_invalid_spec(): void
    {
        $user = $this->actingAsOrgUser('editor');
        $dataSource = $this->dataSource();

        $result = $this->invoke(new Tools\CreateWidget($user), [
            'name' => 'Bad widget',
            'kind' => 'sql',
            'dataSourceUlid' => $dataSource->ulid,
            'spec' => json_encode($this->validSqlSpec(['display' => ['type' => 'sunburst']])),
        ]);

        $this->assertSame('widget.invalid_spec', $result['error']['code']);
        $this->assertSame(0, Widget::query()->count());
    }

    public function test_create_widget_surfaces_the_placeholder_mismatch_details(): void
    {
        $user = $this->actingAsOrgUser('editor');
        $dataSource = $this->dataSource();

        $result = $this->invoke(new Tools\CreateWidget($user), [
            'name' => 'Mismatched params',
            'kind' => 'sql',
            'dataSourceUlid' => $dataSource->ulid,
            'spec' => json_encode($this->validSqlSpec([
                'sql' => 'SELECT country FROM customers WHERE country = :country',
            ])),
        ]);

        $this->assertSame('widget.invalid_spec', $result['error']['code']);
        $this->assertSame(['country'], $result['error']['details']['undeclared']);
    }

    public function test_a_model_widget_without_a_dataset_is_rejected(): void
    {
        $user = $this->actingAsOrgUser('editor');
        $dataSource = $this->dataSource();

        $result = $this->invoke(new Tools\CreateWidget($user), [
            'name' => 'Orphan model widget',
            'kind' => 'model',
            'dataSourceUlid' => $dataSource->ulid,
            'spec' => json_encode(['query' => ['dimensions' => [], 'metrics' => []]]),
        ]);

        $this->assertSame('widget.invalid_spec', $result['error']['code']);
        $this->assertSame('dataset_required', $result['error']['details']['reason']);
    }

    public function test_update_widget_replaces_the_spec(): void
    {
        $user = $this->actingAsOrgUser('editor');
        $this->seedSales();
        $dataSource = $this->dataSource();
        $widget = $this->makeWidget($dataSource);

        $result = $this->invoke(new Tools\UpdateWidget($user), [
            'widgetUlid' => $widget->ulid,
            'name' => 'Renamed widget',
            'spec' => json_encode($this->validSqlSpec([
                'sql' => 'SELECT status, COUNT(*) AS n FROM orders GROUP BY status',
                'map' => ['labelCol' => 'status', 'valueCol' => 'n'],
            ])),
        ]);

        $this->assertTrue($result['updated']);
        $this->assertSame('Renamed widget', $result['widget']['name']);
        $this->assertStringContainsString('GROUP BY status', Widget::query()->whereKey($widget->id)->first()->spec['sql']);
    }

    public function test_get_and_list_widgets_behave_like_the_api(): void
    {
        $user = $this->actingAsOrgUser('editor');
        $this->seedSales();
        $widget = $this->makeWidget($this->dataSource());

        $list = $this->invoke(new Tools\ListWidgets($user), ['kind' => 'sql']);
        $this->assertSame(1, $list['count']);
        $this->assertArrayNotHasKey('spec', $list['widgets'][0]);

        $show = $this->invoke(new Tools\GetWidget($user), ['widgetUlid' => $widget->ulid]);
        $this->assertArrayHasKey('spec', $show['widget']);
        $this->assertSame($widget->ulid, $show['widget']['ulid']);
    }

    public function test_preview_widget_renders_without_persisting(): void
    {
        $user = $this->actingAsOrgUser('editor');
        $this->seedSales();
        $dataSource = $this->dataSource();

        $result = $this->invoke(new Tools\PreviewWidget($user), [
            'kind' => 'sql',
            'dataSourceUlid' => $dataSource->ulid,
            'spec' => json_encode($this->validSqlSpec()),
        ]);

        $this->assertTrue($result['ok']);
        $this->assertSame('bar', $result['blockType']);
        $this->assertSame(0, Widget::query()->count());
        $this->assertStringNotContainsString('SELECT', $result['blockPreview']);
    }

    public function test_preview_widget_surfaces_a_query_error(): void
    {
        $user = $this->actingAsOrgUser('editor');
        $this->seedSales();
        $dataSource = $this->dataSource();

        $result = $this->invoke(new Tools\PreviewWidget($user), [
            'kind' => 'sql',
            'dataSourceUlid' => $dataSource->ulid,
            'spec' => json_encode($this->validSqlSpec([
                'sql' => 'SELECT missing_column AS country, 1 AS revenue FROM customers',
            ])),
        ]);

        $this->assertSame('query.failed', $result['error']['code']);
    }

    // ── Dashboards ───────────────────────────────────────────────────────

    public function test_create_dashboard_starts_empty(): void
    {
        $user = $this->actingAsOrgUser('editor');

        $result = $this->invoke(new Tools\CreateDashboard($user), ['name' => 'Sales overview']);

        $this->assertTrue($result['created']);
        $this->assertSame('sales-overview', $result['dashboard']['slug']);
        $this->assertSame([], $result['dashboard']['layout']);
    }

    public function test_update_dashboard_doc_appends_widgets_to_the_grid(): void
    {
        $user = $this->actingAsOrgUser('editor');
        $this->seedSales();
        $dataSource = $this->dataSource();
        $first = $this->makeWidget($dataSource, 'First');
        $second = $this->makeWidget($dataSource, 'Second');
        $dashboard = app(DashboardService::class)->create(['name' => 'Board'], $user->id);

        $one = $this->invoke(new Tools\UpdateDashboardDoc($user), [
            'dashboardUlid' => $dashboard->ulid,
            'addWidgetUlid' => $first->ulid,
        ]);

        // The sanitizer normalizes to the {tabs, items} document; no tabs
        // declared means one implicit tab.
        $this->assertSame(
            ['tabs' => [], 'items' => [['widget' => $first->ulid, 'x' => 0, 'y' => 0, 'w' => 6, 'h' => 4]]],
            $one['dashboard']['layout'],
        );

        $two = $this->invoke(new Tools\UpdateDashboardDoc($user), [
            'dashboardUlid' => $dashboard->ulid,
            'addWidgetUlid' => $second->ulid,
        ]);

        // Second tile goes to the right half of the same row (12-column grid).
        $this->assertSame(6, $two['dashboard']['layout']['items'][1]['x']);
        $this->assertSame(4, $two['dashboard']['layout']['items'][1]['y']);
    }

    public function test_adding_a_widget_twice_is_a_no_op(): void
    {
        $user = $this->actingAsOrgUser('editor');
        $this->seedSales();
        $widget = $this->makeWidget($this->dataSource());
        $dashboard = app(DashboardService::class)->create(['name' => 'Board'], $user->id);

        $this->invoke(new Tools\UpdateDashboardDoc($user), [
            'dashboardUlid' => $dashboard->ulid, 'addWidgetUlid' => $widget->ulid,
        ]);
        $again = $this->invoke(new Tools\UpdateDashboardDoc($user), [
            'dashboardUlid' => $dashboard->ulid, 'addWidgetUlid' => $widget->ulid,
        ]);

        $this->assertCount(1, $again['dashboard']['layout']['items']);
    }

    public function test_a_layout_referencing_an_unknown_widget_is_rejected(): void
    {
        $user = $this->actingAsOrgUser('editor');
        $dashboard = app(DashboardService::class)->create(['name' => 'Board'], $user->id);

        $result = $this->invoke(new Tools\UpdateDashboardDoc($user), [
            'dashboardUlid' => $dashboard->ulid,
            'layout' => json_encode([['widget' => str_repeat('b', 26), 'x' => 0, 'y' => 0, 'w' => 6, 'h' => 4]]),
        ]);

        $this->assertSame('dashboard.invalid_draft', $result['error']['code']);
        $this->assertSame('layout.unknown_widget', $result['error']['details']['issues'][0]['code']);
    }

    public function test_get_dashboard_names_the_widgets_it_places(): void
    {
        $user = $this->actingAsOrgUser('editor');
        $this->seedSales();
        $widget = $this->makeWidget($this->dataSource(), 'Revenue');
        $dashboard = app(DashboardService::class)->create(['name' => 'Board'], $user->id);
        $this->invoke(new Tools\UpdateDashboardDoc($user), [
            'dashboardUlid' => $dashboard->ulid, 'addWidgetUlid' => $widget->ulid,
        ]);

        $result = $this->invoke(new Tools\GetDashboard($user), ['dashboardUlid' => $dashboard->ulid]);

        $this->assertSame('Revenue', $result['dashboard']['widgetNames'][$widget->ulid]);
        $this->assertSame(1, $result['dashboard']['widgetsCount']);
    }

    public function test_list_dashboards_is_scoped_to_the_organization(): void
    {
        $user = $this->actingAsOrgUser('editor');
        app(DashboardService::class)->create(['name' => 'Mine'], $user->id);

        $other = Organization::create(['name' => 'Other', 'slug' => 'other-'.fake()->unique()->lexify('????')]);
        app(TenantContext::class)->set($other);
        app(DashboardService::class)->create(['name' => 'Theirs'], $user->id);
        app(TenantContext::class)->set($this->organization);

        $result = $this->invoke(new Tools\ListDashboards($user));

        $this->assertSame(['Mine'], array_column($result['dashboards'], 'name'));
    }

    // ── Deletes: approval + roles ────────────────────────────────────────

    /** @return array<string, array{0: class-string, 1: string}> */
    public static function deleteToolProvider(): array
    {
        return [
            'widget' => [Tools\DeleteWidget::class, 'widgetUlid'],
            'dataset' => [Tools\DeleteDataset::class, 'datasetUlid'],
            'data source' => [Tools\DeleteDataSource::class, 'dataSourceUlid'],
            'dashboard' => [Tools\DeleteDashboard::class, 'dashboardUlid'],
        ];
    }

    #[DataProvider('deleteToolProvider')]
    public function test_every_delete_tool_always_requests_approval(string $class, string $argument): void
    {
        $user = $this->actingAsOrgUser('owner');

        /** @var Approvable $tool */
        $tool = new $class($user);
        $approval = $tool->shouldRequestApproval(new ToolRequest([$argument => str_repeat('a', 26)], 'call_1'));

        $this->assertInstanceOf(Approval::class, $approval);
        $this->assertNotEmpty($approval->reason);
    }

    public function test_an_editor_may_delete_a_widget(): void
    {
        $user = $this->actingAsOrgUser('editor');
        $this->seedSales();
        $widget = $this->makeWidget($this->dataSource());

        $result = $this->invoke(new Tools\DeleteWidget($user), ['widgetUlid' => $widget->ulid]);

        $this->assertTrue($result['deleted']);
        $this->assertSame($widget->ulid, $result['ulid']);
        $this->assertSame(0, Widget::query()->count());
    }

    public function test_an_editor_may_not_delete_a_data_source(): void
    {
        $user = $this->actingAsOrgUser('editor');
        $dataSource = $this->dataSource();

        $result = $this->invoke(new Tools\DeleteDataSource($user), ['dataSourceUlid' => $dataSource->ulid]);

        $this->assertSame('auth.forbidden', $result['error']['code']);
        $this->assertSame('admin', $result['error']['details']['requiredRole']);
        $this->assertSame(1, DataSource::query()->count());
    }

    public function test_an_editor_may_not_delete_a_dataset_or_a_dashboard(): void
    {
        $user = $this->actingAsOrgUser('editor');
        $dataset = $this->makeDataset($this->dataSource());
        $dashboard = app(DashboardService::class)->create(['name' => 'Board'], $user->id);

        $this->assertSame(
            'auth.forbidden',
            $this->invoke(new Tools\DeleteDataset($user), ['datasetUlid' => $dataset->ulid])['error']['code'],
        );
        $this->assertSame(
            'auth.forbidden',
            $this->invoke(new Tools\DeleteDashboard($user), ['dashboardUlid' => $dashboard->ulid])['error']['code'],
        );

        $this->assertSame(1, Dataset::query()->count());
        $this->assertSame(1, Dashboard::query()->count());
    }

    public function test_an_admin_may_delete_a_data_source(): void
    {
        $user = $this->actingAsOrgUser('admin');
        $dataSource = $this->dataSource();

        $result = $this->invoke(new Tools\DeleteDataSource($user), ['dataSourceUlid' => $dataSource->ulid]);

        $this->assertTrue($result['deleted']);
        $this->assertSame(0, DataSource::query()->count());
    }

    public function test_a_delete_cannot_reach_across_organizations(): void
    {
        $user = $this->actingAsOrgUser('owner');

        $other = Organization::create(['name' => 'Other', 'slug' => 'other-'.fake()->unique()->lexify('????')]);
        app(TenantContext::class)->set($other);
        $foreign = DataSource::create(['name' => 'Theirs', 'engine' => 'sqlite', 'database' => $this->clientDbPath]);
        app(TenantContext::class)->set($this->organization);

        $result = $this->invoke(new Tools\DeleteDataSource($user), ['dataSourceUlid' => $foreign->ulid]);

        $this->assertSame('resource.not_found', $result['error']['code']);
        $this->assertNotNull(DataSource::withoutGlobalScope('organization')->whereKey($foreign->id)->first());
    }

    public function test_a_user_who_left_the_organization_gets_forbidden(): void
    {
        $this->actingAsOrgUser('owner');
        $dataSource = $this->dataSource();

        $stranger = User::factory()->create();

        $result = $this->invoke(new Tools\DeleteDataSource($stranger), ['dataSourceUlid' => $dataSource->ulid]);

        $this->assertSame('auth.forbidden', $result['error']['code']);
        $this->assertNull($result['error']['details']['role']);
    }

    // ── Fixtures ─────────────────────────────────────────────────────────

    private function makeDataset(DataSource $dataSource, string $name = 'Sales model'): Dataset
    {
        return app(DatasetWriter::class)->create($dataSource, [
            'name' => $name,
            'definition' => $this->tableDefinition(),
        ]);
    }

    private function makeWidget(DataSource $dataSource, string $name = 'Revenue by country'): Widget
    {
        return app(WidgetWriter::class)->create([
            'name' => $name,
            'kind' => 'sql',
            'dataSourceUlid' => $dataSource->ulid,
            'spec' => $this->validSqlSpec(),
        ]);
    }
}
