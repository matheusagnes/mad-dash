<?php

namespace Tests\Feature;

use App\Models\Dashboard;
use App\Models\Dataset;
use App\Models\SolutionInstallation;
use App\Models\Widget;
use App\Services\Access\AccessPolicy;
use App\Services\Dashboards\DashboardService;
use App\Services\DatabaseManager\SchemaCache;
use App\Services\Solutions\SolutionExporter;
use App\Services\Solutions\SolutionImporter;
use App\Services\Widgets\WidgetSpecValidator;
use App\Services\Widgets\WidgetWriter;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Facades\DB;
use RuntimeException;
use Tests\ClientDatabaseTestCase;

class SolutionPackageTest extends ClientDatabaseTestCase
{
    private const URL = '/api/v1/solution-packages';

    private function package(): array
    {
        $this->actingAsOrgUser();
        $this->seedSales();
        $source = $this->dataSource(['password' => 'not-exported-secret']);
        app(SchemaCache::class)->sync($source);
        $dashboardId = $this->postJson('/api/v1/browse/business-kits', [
            'kit' => 'sales', 'datasource' => $source->ulid, 'table' => 'orders',
            'name' => 'Sales kit', 'mapping' => ['date' => 'order_date', 'value' => 'total', 'group' => 'status'],
        ])->assertCreated()->json('data.ulid');
        $dashboard = Dashboard::where('ulid', $dashboardId)->firstOrFail();
        $model = Dataset::firstOrFail();
        $writer = app(WidgetWriter::class);
        $sql = $writer->create([
            'name' => 'Rows from SQL', 'kind' => 'sql', 'dataSourceUlid' => $source->ulid,
            'spec' => ['sql' => 'SELECT COUNT(*) AS amount FROM orders', 'params' => [], 'map' => ['items' => [['col' => 'amount', 'label' => 'Rows']]], 'display' => ['type' => 'kpis']],
        ]);
        $pivot = $writer->create([
            'name' => 'Pivot', 'kind' => 'pivot', 'datasetUlid' => $model->ulid,
            'spec' => ['pivot' => ['rows' => ['kit_group'], 'cols' => [], 'values' => [array_column($model->definition['metrics'], 'name')[0]]]],
        ]);
        $second = app(DashboardService::class)->create(['name' => 'Details']);
        app(DashboardService::class)->update($second, ['layout' => [
            ['widget' => $sql->ulid, 'x' => 0, 'y' => 0, 'w' => 6, 'h' => 4],
            ['widget' => $pivot->ulid, 'x' => 6, 'y' => 0, 'w' => 6, 'h' => 4],
        ]]);
        $chart = Widget::where('kind', 'model')->where('name', '!=', '')->get()->first(fn ($widget) => ($widget->spec['display']['type'] ?? '') === 'bar');
        $spec = $chart->spec;
        $spec['display']['drill'] = ['enabled' => true, 'mode' => 'dashboard', 'target' => ['dashboard' => $second->ulid]];
        $writer->update($chart, ['spec' => $spec]);
        app(DashboardService::class)->update($dashboard, ['filters' => [[
            'key' => 'status', 'type' => 'select', 'label' => 'Status',
            'optionsSource' => ['dataset' => $model->ulid, 'field' => 'kit_group'],
        ]]]);
        $response = $this->get(self::URL.'/export?dashboard='.$dashboardId)->assertOk();
        $this->assertSame($response->getContent(), $this->get(self::URL.'/export?dashboard='.$dashboardId)->getContent());
        $this->assertStringNotContainsString('not-exported-secret', $response->getContent());
        $this->assertStringNotContainsString($source->ulid, $response->getContent());
        $this->assertStringNotContainsString($dashboardId, $response->getContent());
        $this->assertStringNotContainsString($model->ulid, $response->getContent());
        $this->assertStringNotContainsString($this->clientDbPath, $response->getContent());

        return json_decode($response->getContent(), true);
    }

    private function destination(array $doc): array
    {
        $this->actingAsOrgUser();
        $target = $this->dataSource(['name' => 'Customer B database']);

        return [$doc['sources'][0]['key'] => $target->ulid];
    }

    private function upload(array $doc, array $mapping, array $extra = []): array
    {
        return $extra + [
            'file' => UploadedFile::fake()->createWithContent('sales.mad-dash.json', json_encode($doc)),
            'mapping' => json_encode($mapping), 'installationKey' => 'customer-sales',
        ];
    }

    private function applyPackage(array $doc, array $mapping): array
    {
        $plan = $this->post(self::URL.'/plan', $this->upload($doc, $mapping))->assertOk()->json('data');
        $this->assertTrue($plan['canApply'], json_encode($plan));

        return $this->post(self::URL.'/apply', $this->upload($doc, $mapping, ['reviewToken' => $plan['reviewToken']]))->assertOk()->json('data');
    }

    public function test_inspect_summarizes_the_file_before_anything_is_mapped(): void
    {
        $doc = $this->package();

        $this->post(self::URL.'/inspect', ['file' => $this->upload($doc, [])['file']])
            ->assertOk()
            ->assertJsonPath('data.key', $doc['key'])
            ->assertJsonPath('data.counts.dashboards', count($doc['dashboards']))
            ->assertJsonPath('data.counts.widgets', count($doc['widgets']));
    }

    public function test_complete_graph_round_trip_renders_in_a_different_organization_and_is_idempotent(): void
    {
        $doc = $this->package();
        $this->assertCount(2, $doc['dashboards']);
        $mapping = $this->destination($doc);
        $before = [Dataset::count(), Widget::count(), Dashboard::count(), SolutionInstallation::count()];
        DB::enableQueryLog();
        $plan = app(SolutionImporter::class)->plan($doc, $mapping, 'customer-sales');
        $queries = DB::getQueryLog();
        DB::disableQueryLog();
        $this->assertTrue($plan['canApply'], json_encode($plan));
        foreach ($queries as $query) {
            $this->assertMatchesRegularExpression('/^select/i', $query['query']);
        }
        $this->assertSame($before, [Dataset::count(), Widget::count(), Dashboard::count(), SolutionInstallation::count()]);
        $result = $this->applyPackage($doc, $mapping);
        $this->assertCount(2, $result['dashboards']);
        $model = Dataset::firstOrFail();
        $this->assertSame(current($mapping), $model->dataSource->ulid);
        $this->assertNull($model->materialization);
        foreach (Widget::all() as $widget) {
            $this->getJson('/api/v1/widgets/'.$widget->ulid.'/render')->assertOk();
        }
        $sql = Widget::where('name', 'Rows from SQL')->firstOrFail();
        $this->assertEquals(6, $this->getJson('/api/v1/widgets/'.$sql->ulid.'/render')->json('data.block.items.0.value'));
        $dashboard = Dashboard::where('name', 'Sales kit')->firstOrFail();
        $this->assertSame($model->ulid, $dashboard->filters_json[0]['optionsSource']['dataset']);
        $this->assertNull($dashboard->published_version_id);
        $this->assertSame([], $dashboard->timelines_json);
        $chart = Widget::all()->first(fn ($widget) => data_get($widget->spec, 'display.drill.mode') === 'dashboard');
        $this->assertSame(Dashboard::where('name', 'Details')->firstOrFail()->ulid, data_get($chart->spec, 'display.drill.target.dashboard'));
        $again = $this->applyPackage($doc, $mapping);
        $this->assertSame(['unchanged'], array_values(array_unique(array_column($again['entries'], 'status'))));
        $this->assertSame(count($doc['widgets']), Widget::count());
        $this->assertSame(1, SolutionInstallation::count());
        $serialized = json_encode($again);
        $this->assertStringNotContainsString('SELECT', $serialized);
        $this->assertStringNotContainsString('"spec"', $serialized);
    }

    public function test_renaming_origin_content_preserves_package_identities_and_updates_the_installation(): void
    {
        $doc = $this->package();
        $origin = $this->organization;
        $root = Dashboard::where('name', 'Sales kit')->firstOrFail();
        $widget = Widget::where('name', 'Rows from SQL')->firstOrFail();
        $source = $widget->dataSource;
        $mapping = $this->destination($doc);
        $destination = $this->organization;
        $this->applyPackage($doc, $mapping);
        $this->actingAsOrgUser('owner', $origin);
        $widget->update(['name' => 'Renamed SQL analysis']);
        $source->update(['name' => 'Renamed connection']);
        $root->update(['name' => 'Renamed sales dashboard']);
        $next = app(SolutionExporter::class)->export($root->ulid);
        $this->assertSame($doc['key'], $next['key']);
        $this->assertSame(array_column($doc['sources'], 'key'), array_column($next['sources'], 'key'));
        $this->assertSame(array_column($doc['widgets'], 'key'), array_column($next['widgets'], 'key'));
        $this->actingAsOrgUser('owner', $destination);
        $result = $this->applyPackage($next, $mapping);
        $this->assertNotContains('created', array_column($result['entries'], 'status'));
        $this->assertTrue(Widget::where('name', 'Renamed SQL analysis')->exists());
        $this->assertSame(count($doc['widgets']), Widget::count());
    }

    public function test_upgrades_update_owned_resources_and_leave_absent_ones_unmanaged(): void
    {
        $doc = $this->package();
        $mapping = $this->destination($doc);
        $this->applyPackage($doc, $mapping);
        $doc['dashboards'][0]['name'] = 'Sales v2';
        $doc['models'][0]['definition']['fields'][0]['label'] = 'Updated field label';
        $doc['widgets'][] = $doc['widgets'][0] + [];
        $doc['widgets'][array_key_last($doc['widgets'])]['key'] = 'new-metric';
        $result = $this->applyPackage($doc, $mapping);
        $this->assertContains('updated', array_column($result['entries'], 'status'));
        $this->assertContains('created', array_column($result['entries'], 'status'));
        $this->assertContains('name', array_merge(...array_column($result['entries'], 'changes')));
        $this->assertContains('fields', array_merge(...array_column($result['entries'], 'changes')));
        $doc['widgets'] = array_values(array_filter($doc['widgets'], fn ($item) => $item['key'] !== 'new-metric'));
        $result = $this->applyPackage($doc, $mapping);
        $this->assertContains('unmanaged', array_column($result['entries'], 'status'));
        $this->assertSame(count($doc['widgets']) + 1, Widget::count());
    }

    public function test_local_edits_and_stale_reviews_cannot_be_overwritten(): void
    {
        $doc = $this->package();
        $mapping = $this->destination($doc);
        $this->applyPackage($doc, $mapping);
        $review = $this->post(self::URL.'/plan', $this->upload($doc, $mapping))->assertOk()->json('data');
        Widget::firstOrFail()->update(['name' => 'Customer customized this']);
        $this->post(self::URL.'/apply', $this->upload($doc, $mapping, ['reviewToken' => $review['reviewToken']]))
            ->assertUnprocessable()->assertJsonPath('error.details.reason', 'review_stale');
        $next = $this->post(self::URL.'/plan', $this->upload($doc, $mapping))->assertOk()->json('data');
        $this->assertFalse($next['canApply']);
        $this->assertContains('local_changes', array_column($next['entries'], 'reason'));
        $this->assertSame('Customer customized this', Widget::firstOrFail()->name);
    }

    public function test_plan_rejects_missing_edges_invalid_specs_and_mismatched_engines_without_writes(): void
    {
        $doc = $this->package();
        $mapping = $this->destination($doc);
        $broken = $doc;
        $broken['widgets'][0]['source'] = 'does-not-exist';
        $this->post(self::URL.'/plan', $this->upload($broken, $mapping))->assertUnprocessable()->assertJsonPath('error.details.reason', 'unknown_reference');
        $broken = $doc;
        $broken['sources'][0]['engine'] = 'pgsql';
        $this->post(self::URL.'/plan', $this->upload($broken, $mapping))->assertUnprocessable()->assertJsonPath('error.details.reason', 'engine_mismatch');
        $broken = $doc;
        foreach ($broken['widgets'] as &$widget) {
            if ($widget['kind'] === 'sql') {
                $widget['spec']['sql'] = 'DELETE FROM orders';
            }
        }
        unset($widget);
        $this->post(self::URL.'/plan', $this->upload($broken, $mapping))->assertOk()->assertJsonPath('data.canApply', false);
        $this->assertSame(0, Widget::count());
        $this->assertSame(0, Dataset::count());
        $this->assertSame(0, Dashboard::count());
    }

    public function test_apply_rolls_back_all_created_objects_when_a_writer_fails(): void
    {
        $doc = $this->package();
        $mapping = $this->destination($doc);
        $plan = app(SolutionImporter::class)->plan($doc, $mapping, 'customer-sales');
        $writer = \Mockery::mock(WidgetWriter::class, [app(WidgetSpecValidator::class), app(AccessPolicy::class)])->makePartial();
        $writer->shouldReceive('create')->andThrow(new RuntimeException('Injected failure'));
        $this->instance(WidgetWriter::class, $writer);
        try {
            app(SolutionImporter::class)->apply($doc, $mapping, 'customer-sales', $plan['reviewToken'], $this->user->id);
            $this->fail('Expected the writer to fail');
        } catch (RuntimeException $error) {
            $this->assertSame('Injected failure', $error->getMessage());
        }
        $this->assertSame(0, Dataset::count());
        $this->assertSame(0, Dashboard::count());
        $this->assertSame(0, Widget::count());
        $this->assertSame(0, SolutionInstallation::count());
    }

    public function test_review_is_bound_to_file_mapping_and_organization_and_trash_is_not_restored(): void
    {
        $doc = $this->package();
        $mapping = $this->destination($doc);
        $this->applyPackage($doc, $mapping);
        $review = app(SolutionImporter::class)->plan($doc, $mapping, 'customer-sales');
        $changed = $doc;
        $changed['name'] = 'Changed package';
        $this->post(self::URL.'/apply', $this->upload($changed, $mapping, ['reviewToken' => $review['reviewToken']]))
            ->assertUnprocessable()->assertJsonPath('error.details.reason', 'review_stale');
        Dashboard::firstOrFail()->delete();
        $next = app(SolutionImporter::class)->plan($doc, $mapping, 'customer-sales');
        $this->assertFalse($next['canApply']);
        $this->assertContains('missing_resource', array_column($next['entries'], 'reason'));
        $this->assertSame(1, Dashboard::onlyTrashed()->count());
        $otherMapping = $this->destination($doc);
        $this->post(self::URL.'/apply', $this->upload($doc, $otherMapping, ['reviewToken' => $review['reviewToken']]))
            ->assertUnprocessable()->assertJsonPath('error.details.reason', 'review_stale');
        $this->assertSame(0, SolutionInstallation::count());
    }

    public function test_malformed_layouts_unknown_versions_and_duplicate_keys_fail_closed(): void
    {
        $doc = $this->package();
        $mapping = $this->destination($doc);
        foreach ([
            array_replace($doc, ['version' => 2]),
            array_replace($doc, ['sources' => [$doc['sources'][0], $doc['sources'][0]]]),
            array_replace($doc, ['unexpected' => true]),
        ] as $broken) {
            $this->post(self::URL.'/plan', $this->upload($broken, $mapping))->assertUnprocessable();
        }
        $doc['dashboards'][0]['layout']['items'][] = 'bad card';
        $this->post(self::URL.'/plan', $this->upload($doc, $mapping))->assertUnprocessable();
        $this->assertSame(0, Dashboard::count());
    }

    public function test_roles_cross_tenant_sources_and_hidden_dependencies_are_enforced(): void
    {
        $doc = $this->package();
        $origin = $this->organization;
        $root = Dashboard::where('name', 'Sales kit')->firstOrFail();
        $source = Dataset::firstOrFail()->dataSource;
        $mapping = $this->destination($doc);
        $this->get(self::URL.'/export?dashboard='.$root->ulid)->assertNotFound();
        $this->post(self::URL.'/plan', $this->upload($doc, [$doc['sources'][0]['key'] => $source->ulid]))->assertNotFound();
        $destination = $this->organization;
        $this->actingAsOrgUser('editor', $origin);
        $source->restricted = true;
        $source->save();
        $this->get(self::URL.'/export?dashboard='.$root->ulid)->assertNotFound();
        $this->actingAsOrgUser('editor', $destination);
        $plan = $this->post(self::URL.'/plan', $this->upload($doc, $mapping))->assertOk()->json('data');
        $this->post(self::URL.'/apply', $this->upload($doc, $mapping, ['reviewToken' => $plan['reviewToken']]))->assertForbidden();
        $this->actingAsOrgUser('viewer', $destination);
        $this->post(self::URL.'/inspect', $this->upload($doc, $mapping))->assertForbidden();
        $this->get(self::URL.'/export?dashboard='.$root->ulid)->assertForbidden();
    }
}
