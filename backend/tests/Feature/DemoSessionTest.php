<?php

namespace Tests\Feature;

use App\Models\Dashboard;
use App\Models\DemoSession;
use App\Models\Organization;
use App\Models\User;
use App\Services\Demo\DemoSessions;
use App\Services\Onboarding\BusinessSampleInstaller;
use App\Services\Query\QueryCache;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Mail;
use Tests\TestCase;

class DemoSessionTest extends TestCase
{
    use RefreshDatabase;

    private string $root = '';

    protected function setUp(): void
    {
        parent::setUp();
        if (PHP_OS_FAMILY !== 'Linux') {
            $this->markTestSkipped('Public demo query isolation requires Linux; run playwright.demo and DemoSessionTest in the demo container.');
        }
        $this->root = sys_get_temp_dir().'/mad-demo-'.bin2hex(random_bytes(8));
        mkdir($this->root);
        config(['demo.enabled' => true, 'demo.starts_per_minute' => 10, 'mad-dash.security.sqlite_root' => $this->root]);
        Mail::fake();
        Http::preventStrayRequests();
    }

    protected function tearDown(): void
    {
        foreach ($this->root === '' ? [] : glob($this->root.'/demo/business/*.sqlite') as $path) {
            unlink($path);
        }
        foreach ($this->root === '' ? [] : [$this->root.'/demo/business', $this->root.'/demo', $this->root] as $directory) {
            if (is_dir($directory)) {
                rmdir($directory);
            }
        }
        parent::tearDown();
    }

    private function start(): array
    {
        $this->app['auth']->forgetGuards();

        return $this->postJson('/api/v1/demo/sessions', ['locale' => 'pt-BR'])->assertCreated()->json('data');
    }

    private function asDemo(array $session): static
    {
        $this->app['auth']->forgetGuards();

        return $this->withHeader('Authorization', 'Bearer '.$session['token']);
    }

    public function test_anonymous_visitor_gets_an_expiring_real_workspace_without_registration_or_outbound_messages(): void
    {
        config(['mad-dash.auth.registration_enabled' => false]);
        $session = $this->start();
        $this->assertSame(1, DemoSession::count());
        $this->assertNotNull(User::firstOrFail()->demo_expires_at);
        $this->assertNotNull(DB::table('personal_access_tokens')->first()->expires_at);
        $this->asDemo($session)->getJson('/api/v1/auth/me')->assertOk()->assertJsonPath('data.user.demo.dashboardUlid', $session['demo']['dashboardUlid']);
        $dashboard = $this->asDemo($session)->getJson('/api/v1/dashboards/'.$session['demo']['dashboardUlid'])->assertOk();
        $widget = Dashboard::firstOrFail()->widgetUlids()[0];
        $render = $this->asDemo($session)->getJson('/api/v1/widgets/'.$widget.'/render')->assertOk();
        $this->assertEquals(5060, $render->json('data.block.items.1.value'));
        $this->assertSame('Minha empresa · exemplo', $dashboard->json('data.name'));
        Mail::assertNothingSent();
        Http::assertNothingSent();
    }

    public function test_two_visitors_have_separate_files_and_cannot_read_or_change_each_others_content(): void
    {
        $first = $this->start();
        $second = $this->start();
        $this->assertCount(2, DemoSession::pluck('database_path')->unique());
        $this->asDemo($second)->getJson('/api/v1/dashboards/'.$first['demo']['dashboardUlid'])->assertNotFound();
        $this->asDemo($second)->patchJson('/api/v1/dashboards/'.$first['demo']['dashboardUlid'], ['name' => 'Stolen'])->assertNotFound();
        $this->asDemo($first)->patchJson('/api/v1/dashboards/'.$first['demo']['dashboardUlid'], ['name' => 'My experiment'])->assertOk();
        $this->asDemo($second)->getJson('/api/v1/dashboards')->assertOk()->assertJsonCount(1, 'data')->assertJsonPath('data.0.name', 'Minha empresa · exemplo');
    }

    public function test_reset_replaces_only_its_own_workspace_and_revokes_the_previous_token(): void
    {
        $first = $this->start();
        $other = $this->start();
        $replacement = $this->asDemo($first)->postJson('/api/v1/demo/reset')->assertCreated()->json('data');
        $this->assertNotSame($first['demo']['dashboardUlid'], $replacement['demo']['dashboardUlid']);
        $this->asDemo($first)->getJson('/api/v1/auth/me')->assertUnauthorized();
        $this->asDemo($replacement)->getJson('/api/v1/dashboards/'.$replacement['demo']['dashboardUlid'])->assertOk();
        $this->asDemo($other)->getJson('/api/v1/dashboards/'.$other['demo']['dashboardUlid'])->assertOk();
        $this->assertSame(1, app(DemoSessions::class)->prune());
        $this->assertSame(2, DemoSession::count());
        $this->assertCount(2, glob($this->root.'/demo/business/*.sqlite'));
    }

    public function test_expiration_is_enforced_before_cleanup_and_cleanup_preserves_ordinary_accounts(): void
    {
        $normal = Organization::create(['name' => 'Real company', 'slug' => 'real-company']);
        $user = User::factory()->create(['current_organization_id' => $normal->id]);
        $normal->users()->attach($user->id, ['role' => 'owner']);
        $session = $this->start();
        $path = DemoSession::firstOrFail()->database_path;
        $this->travel(31)->minutes();
        $this->asDemo($session)->getJson('/api/v1/dashboards')->assertUnauthorized();
        $this->assertFileExists($path);
        $this->artisan('mad-dash:prune-demos')->assertSuccessful();
        $this->assertFileDoesNotExist($path);
        $this->assertSame(0, DemoSession::count());
        $this->assertTrue(Organization::whereKey($normal->id)->exists());
        $this->assertTrue(User::whereKey($user->id)->exists());
    }

    public function test_external_side_effects_and_alternate_authentication_channels_are_refused(): void
    {
        $session = $this->start();
        $dashboard = $session['demo']['dashboardUlid'];
        foreach (['/api/v1/datasources', '/api/v1/uploads/csv', '/api/v1/notification-channels',
            '/api/v1/auth/register', '/api/v1/auth/login', '/api/v1/organizations/current/invitations',
            '/api/v1/dashboards/'.$dashboard.'/public-link', '/api/v1/dashboards/'.$dashboard.'/embed-token',
            '/api/v1/dashboards/'.$dashboard.'/subscriptions'] as $url) {
            $response = $this->asDemo($session)->postJson($url, []);
            $this->assertContains($response->status(), [401, 403], $url);
        }
        foreach (['/api/embed/v1/dashboards/x', '/api/public/v1/dashboards/x', '/scim/v2/Users'] as $url) {
            $this->asDemo($session)->getJson($url)->assertForbidden();
        }
        Mail::assertNothingSent();
        Http::assertNothingSent();
    }

    public function test_mode_is_opt_in_and_turning_it_off_does_not_upgrade_temporary_users_to_normal_accounts(): void
    {
        config(['demo.enabled' => false]);
        $this->getJson('/api/v1/demo/config')->assertOk()->assertJsonPath('data.enabled', false);
        $this->postJson('/api/v1/demo/sessions', ['locale' => 'en'])->assertNotFound();
        config(['demo.enabled' => true]);
        $session = $this->start();
        config(['demo.enabled' => false]);
        $this->asDemo($session)->getJson('/api/v1/auth/me')->assertUnauthorized();
    }

    public function test_capacity_and_object_limits_are_enforced_without_partial_creation(): void
    {
        config(['demo.max_sessions' => 1]);
        $session = $this->start();
        $this->postJson('/api/v1/demo/sessions', ['locale' => 'en'])->assertStatus(429);
        $this->assertSame(1, DemoSession::count());
        foreach (range(2, 10) as $number) {
            $this->asDemo($session)->postJson('/api/v1/dashboards', ['name' => 'Experiment '.$number])->assertCreated();
        }
        $this->asDemo($session)->postJson('/api/v1/dashboards', ['name' => 'Over budget'])->assertUnprocessable();
        $this->assertSame(10, Dashboard::count());
    }

    public function test_reset_at_capacity_succeeds_and_failed_replacement_preserves_the_original(): void
    {
        config(['demo.max_sessions' => 1]);
        $first = $this->start();
        $replacement = $this->asDemo($first)->postJson('/api/v1/demo/reset')->assertCreated()->json('data');
        $this->asDemo($replacement)->getJson('/api/v1/auth/me')->assertOk();
        app(DemoSessions::class)->prune();
        $path = DemoSession::firstOrFail()->database_path;
        $this->mock(BusinessSampleInstaller::class)->shouldReceive('install')->once()->andThrow(new \RuntimeException('Simulated installer failure'));
        $this->asDemo($replacement)->postJson('/api/v1/demo/reset')->assertStatus(500);
        $this->asDemo($replacement)->getJson('/api/v1/auth/me')->assertOk();
        $this->assertSame(1, DemoSession::count());
        $this->assertSame(1, User::count());
        $this->assertSame(1, Organization::count());
        $this->assertFileExists($path);
        $this->assertCount(1, glob($this->root.'/demo/business/*.sqlite'));
    }

    public function test_cleanup_removes_query_logs_and_forever_cache_indexes_only_for_the_expired_session(): void
    {
        $first = $this->start();
        $old = DemoSession::firstOrFail();
        $widget = Dashboard::firstOrFail()->widgetUlids()[0];
        $this->asDemo($first)->getJson('/api/v1/widgets/'.$widget.'/render')->assertOk();
        $this->assertTrue(DB::table('query_runs')->where('organization_id', $old->organization_id)->exists());
        $oldSource = DB::table('data_sources')->where('organization_id', $old->organization_id)->value('id');
        app(QueryCache::class)->put('demo-old-result', ['rows' => [[1]]], 3600, ['datasource' => $oldSource]);
        $this->travel(31)->minutes();
        $other = $this->start(); // Provisioning also prunes expired sessions.
        $this->assertDatabaseMissing('users', ['id' => $old->user_id]);
        $this->assertDatabaseMissing('query_runs', ['organization_id' => $old->organization_id]);
        $this->assertFalse(Cache::has('demo-old-result'));
        $this->assertFalse(Cache::has('md:keys:datasource:'.$oldSource));
        $this->asDemo($other)->getJson('/api/v1/auth/me')->assertOk();
    }
}
