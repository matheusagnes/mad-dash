<?php

namespace Tests\Feature;

use App\Models\Dashboard;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\Widget;
use App\Services\Dashboards\DashboardPublisher;
use App\Services\Onboarding\BusinessSampleInstaller;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Tests\TestCase;

class BusinessSampleTest extends TestCase
{
    use RefreshDatabase;

    private array $files = [];

    protected function tearDown(): void
    {
        foreach ($this->files as $file) {
            if (is_file($file)) {
                unlink($file);
            }
        }
        parent::tearDown();
    }

    private function install(string $locale = 'en'): array
    {
        $data = $this->postJson('/api/v1/onboarding/sample-data', ['profile' => 'business', 'locale' => $locale])
            ->assertOk()->json('data');
        $this->files[] = DataSource::where('ulid', $data['dataSource']['ulid'])->firstOrFail()->database;

        return $data;
    }

    public function test_complete_business_dashboard_renders_real_numbers_and_excludes_unpaid_orders_and_non_overdue_balances(): void
    {
        $this->actingAsOrgUser();
        $data = $this->install();
        $dashboard = Dashboard::where('ulid', $data['dashboard']['ulid'])->firstOrFail();
        $this->assertNotNull($dashboard->published_version_id);
        $this->assertCount(6, $dashboard->widgetUlids());
        $blocks = [];
        foreach ($dashboard->widgetUlids() as $ulid) {
            $blocks[] = $this->getJson("/api/v1/widgets/{$ulid}/render?dash={$dashboard->ulid}")->assertOk()->json('data.block');
        }
        $this->assertEquals([10, 5060, 506], array_column($blocks[0]['items'], 'value'));
        $this->assertSame('BRL', $blocks[0]['items'][1]['format']['currency']);
        $this->assertSame(['2026-06-01', '2026-07-01', '2026-08-01'], $blocks[1]['xLabels']);
        $this->assertEquals(14130, array_sum($blocks[1]['series'][0]['points']));
        $this->assertEquals(5060, $blocks[2]['value']);
        $this->assertEquals(6000, $blocks[2]['max']);
        $this->assertSame('2026-08-31', $blocks[2]['goal']['to']);
        $this->assertEquals([3, 1350, 450], array_column($blocks[3]['items'], 'value'));
        $this->assertSame(['kpis', 'area', 'gauge', 'kpis', 'bar', 'bar'], array_column($blocks, 'type'));
        $this->getJson('/api/v1/onboarding')->assertOk()
            ->assertJsonPath('data.facts.sampleDashboard', $dashboard->ulid)
            ->assertJsonPath('data.done.dashboard', true);
        $this->assertEqualsCanonicalizing(['orders', 'receivables'], array_column($this->getJson('/api/v1/browse/tables')->assertOk()->json('data'), 'name'));
    }

    public function test_reopening_uses_exact_ids_preserves_user_edits_and_does_not_republish(): void
    {
        $this->actingAsOrgUser();
        $this->organization->update(['settings' => ['locale' => 'es', 'custom' => true]]);
        $data = $this->install('pt-BR');
        $this->assertSame('Minha empresa · exemplo', $data['dashboard']['name']);
        $dashboard = Dashboard::where('ulid', $data['dashboard']['ulid'])->firstOrFail();
        $version = $dashboard->published_version_id;
        $this->patchJson('/api/v1/dashboards/'.$dashboard->ulid, ['name' => 'Minha versão'])->assertOk();
        $source = DataSource::firstOrFail();
        $source->update(['name' => 'Minha conexão']);
        Dataset::firstOrFail()->update(['name' => 'Meu modelo']);
        $widget = Widget::where('ulid', $dashboard->widgetUlids()[0])->firstOrFail();
        $spec = $widget->spec;
        $spec['display']['style']['readerNotes'] = ['definition' => 'Minha explicação revisada', 'source' => 'Minha origem'];
        $widget->update(['spec' => $spec]);
        $reopened = $this->install('en');
        $this->assertFalse($reopened['created']);
        $this->assertSame($data['dashboard']['ulid'], $reopened['dashboard']['ulid']);
        $this->assertSame('Minha versão', $reopened['dashboard']['name']);
        $this->assertSame($version, $dashboard->fresh()->published_version_id);
        $this->assertSame($spec['display']['style']['readerNotes'], $widget->fresh()->spec['display']['style']['readerNotes']);
        $this->assertSame(1, DataSource::count());
        $this->assertSame(2, Dataset::count());
        $this->assertSame(6, Widget::count());
        $this->assertTrue($this->organization->fresh()->settings['custom']);
        $this->assertSame('es', $this->organization->fresh()->settings['locale']);
    }

    public function test_new_sample_notes_describe_the_final_fixed_period_goal_and_receivables_cutoff_in_each_locale(): void
    {
        foreach (['pt-BR' => 'Meta ilustrativa de 6000', 'en' => 'Illustrative target of 6000', 'es' => 'Meta ilustrativa de 6000'] as $locale => $goalText) {
            $this->actingAsOrgUser();
            $data = $this->install($locale);
            $dashboard = Dashboard::where('ulid', $data['dashboard']['ulid'])->firstOrFail();
            $notes = [];
            foreach ($dashboard->widgetUlids() as $ulid) {
                $notes[] = $this->getJson("/api/v1/widgets/{$ulid}/render?dash={$dashboard->ulid}")
                    ->assertOk()->json('meta.readerNotes');
            }
            $this->assertCount(6, $notes);
            foreach ($notes as $note) {
                $this->assertSame($data['dataSource']['name'], $note['source']);
                $this->assertLessThanOrEqual(2000, mb_strlen($note['definition']));
            }
            foreach ([0, 4] as $index) {
                $this->assertStringContainsString('>= "2026-08-01"', $notes[$index]['definition']);
                $this->assertStringContainsString('< "2026-09-01"', $notes[$index]['definition']);
                $this->assertStringContainsString('= "paid"', $notes[$index]['definition']);
            }
            $this->assertStringNotContainsString('2026-08-01', $notes[1]['definition']);
            $this->assertStringContainsString($goalText, $notes[2]['definition']);
            $this->assertStringContainsString('2026-08-01', $notes[2]['definition']);
            $this->assertStringContainsString('2026-08-31', $notes[2]['definition']);
            foreach ([3, 5] as $index) {
                $this->assertStringContainsString('> 0', $notes[$index]['definition']);
                $this->assertStringContainsString('< "2026-09-01"', $notes[$index]['definition']);
                $this->assertStringNotContainsString('"paid"', $notes[$index]['definition']);
            }
        }
    }

    public function test_installations_have_separate_databases_and_cannot_reuse_other_tenant_registry_ids(): void
    {
        $this->actingAsOrgUser();
        $first = $this->install();
        $registry = $this->organization->fresh()->settings[BusinessSampleInstaller::REGISTRY];
        $this->actingAsOrgUser();
        $this->organization->update(['settings' => [BusinessSampleInstaller::REGISTRY => $registry]]);
        $second = $this->install('es');
        $this->assertSame('Mi empresa · ejemplo', $second['dashboard']['name']);
        $this->assertNotSame($first['dashboard']['ulid'], $second['dashboard']['ulid']);
        $this->assertNotSame($this->files[0], $this->files[1]);
        $this->getJson('/api/v1/dashboards/'.$first['dashboard']['ulid'])->assertNotFound();
    }

    public function test_unrelated_objects_with_sample_names_are_never_taken_over(): void
    {
        $this->actingAsOrgUser();
        $this->organization->update(['settings' => [BusinessSampleInstaller::REGISTRY => ['source' => [1, 2], 'model' => 'bad', 'dashboard' => null]]]);
        $dashboard = Dashboard::create(['name' => 'My business · sample', 'slug' => 'my-business-sample']);
        $data = $this->install();
        $this->assertNotSame($dashboard->ulid, $data['dashboard']['ulid']);
        $this->assertNull($dashboard->fresh()->published_version_id);
        $this->assertSame(2, Dashboard::count());
    }

    public function test_failure_rolls_back_objects_registry_and_database_file(): void
    {
        $this->actingAsOrgUser();
        $before = glob(storage_path('app/demo/business/*.sqlite'));
        $this->mock(DashboardPublisher::class)->shouldReceive('publish')->once()->andThrow(new \RuntimeException('Fixture publish failure'));
        $this->postJson('/api/v1/onboarding/sample-data', ['profile' => 'business'])->assertStatus(500);
        $this->assertSame(0, DataSource::count());
        $this->assertSame(0, Dataset::count());
        $this->assertSame(0, Widget::count());
        $this->assertSame(0, Dashboard::count());
        $this->assertArrayNotHasKey(BusinessSampleInstaller::REGISTRY, $this->organization->fresh()->settings ?? []);
        $this->assertSame($before, glob(storage_path('app/demo/business/*.sqlite')));
    }

    public function test_role_validation_and_sqlite_policy_apply_to_business_profile(): void
    {
        $this->actingAsOrgUser('viewer');
        $this->postJson('/api/v1/onboarding/sample-data', ['profile' => 'business'])->assertForbidden();
        $this->actingAsOrgUser();
        $this->postJson('/api/v1/onboarding/sample-data', ['profile' => 'unknown'])->assertUnprocessable();
        $this->postJson('/api/v1/onboarding/sample-data', ['profile' => 'business', 'locale' => 'unknown'])->assertUnprocessable();
        $before = glob(storage_path('app/demo/business/*.sqlite'));
        config(['mad-dash.security.allow_sqlite' => false]);
        $this->postJson('/api/v1/onboarding/sample-data', ['profile' => 'business'])->assertUnprocessable();
        $this->assertSame(0, DataSource::count());
        $this->assertSame($before, glob(storage_path('app/demo/business/*.sqlite')));
    }

    public function test_configured_sqlite_root_is_used_for_managed_sample_files(): void
    {
        $this->actingAsOrgUser();
        $root = sys_get_temp_dir().'/business-sample-'.bin2hex(random_bytes(8));
        mkdir($root);
        config(['mad-dash.security.sqlite_root' => $root]);
        try {
            $this->install();
            $this->assertStringStartsWith(realpath($root).DIRECTORY_SEPARATOR, realpath($this->files[0]));
        } finally {
            foreach ($this->files as $file) {
                if (is_file($file)) {
                    unlink($file);
                }
            }
            foreach ([$root.'/demo/business', $root.'/demo', $root] as $directory) {
                if (is_dir($directory)) {
                    rmdir($directory);
                }
            }
        }
    }

    public function test_current_resource_permissions_hide_the_example_and_refuse_reopening_without_creating_a_copy(): void
    {
        $this->actingAsOrgUser();
        $data = $this->install();
        $this->putJson('/api/v1/datasources/'.$data['dataSource']['ulid'].'/access', ['restricted' => true, 'userIds' => []])->assertOk();
        $this->actingAsOrgUser('editor', $this->organization);
        $this->getJson('/api/v1/onboarding')->assertOk()
            ->assertJsonPath('data.facts.sampleDashboard', null)
            ->assertJsonPath('data.facts.sampleModel', null)
            ->assertJsonPath('data.facts.sampleData', false);
        $this->postJson('/api/v1/onboarding/sample-data', ['profile' => 'business'])->assertNotFound();
        $this->assertSame(1, DataSource::count());
    }

    public function test_governed_editors_cannot_create_a_connection_through_the_sample_button(): void
    {
        $this->actingAsOrgUser('editor');
        $this->organization->forceFill(['row_security_enforced' => true])->save();
        $this->postJson('/api/v1/onboarding/sample-data', ['profile' => 'business'])->assertForbidden();
        $this->assertSame(0, DataSource::count());
        $this->assertSame(0, Dashboard::count());
    }
}
