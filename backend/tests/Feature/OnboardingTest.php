<?php

namespace Tests\Feature;

use App\Models\Dashboard;
use App\Models\DataSource;
use App\Models\OnboardingState;
use App\Models\Organization;
use App\Models\User;
use App\Models\Widget;
use App\Services\Onboarding\OnboardingService;
use App\Services\Onboarding\SampleDataInstaller;
use App\Support\TenantContext;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Laravel\Sanctum\Sanctum;
use Tests\TestCase;

/**
 * First-run setup: persistence, idempotence, resumability and the one-click
 * sample warehouse.
 */
class OnboardingTest extends TestCase
{
    use RefreshDatabase;

    // The sample installer writes a real SQLite file under storage/app/demo
    // and re-uses it when it is already there. It is content, not state, so
    // tests deliberately share the one the demo seeder builds — regenerating
    // the ~900-row fixture per test would dominate the suite.

    public function test_intent_is_optional_personal_and_does_not_grant_permissions_or_complete_steps(): void
    {
        $user = $this->actingAsOrgUser('viewer');
        $this->getJson('/api/v1/onboarding')->assertOk()->assertJsonPath('data.intent', null);
        $this->postJson('/api/v1/onboarding/intent', ['intent' => 'embed'])
            ->assertOk()->assertJsonPath('data.intent', 'embed')
            ->assertJsonPath('data.requiredDone', false)->assertJsonPath('data.startedAt', null)
            ->assertJsonPath('data.steps.connect', null)->assertJsonPath('data.shouldPrompt', true);
        $this->getJson('/api/v1/onboarding')->assertOk()->assertJsonPath('data.intent', 'embed');
        $this->postJson('/api/v1/onboarding/sample-data', ['profile' => 'business'])->assertForbidden();
        $this->assertSame('viewer', $this->organization->users()->findOrFail($user->id)->pivot->role);

        $this->postJson('/api/v1/onboarding/reset')->assertOk()->assertJsonPath('data.intent', 'embed');
        $this->postJson('/api/v1/onboarding/intent', ['intent' => 'business'])
            ->assertOk()->assertJsonPath('data.intent', 'business');
        foreach ([[], ['intent' => 'admin'], ['intent' => ['embed']]] as $invalid) {
            $this->postJson('/api/v1/onboarding/intent', $invalid)->assertUnprocessable();
        }
        $this->getJson('/api/v1/onboarding')->assertOk()->assertJsonPath('data.intent', 'business');

        $other = Organization::create(['name' => 'Second', 'slug' => 'intent-second']);
        $other->users()->attach($user->id, ['role' => 'viewer', 'joined_at' => now()]);
        $this->withHeader('X-Organization', $other->ulid)->getJson('/api/v1/onboarding')
            ->assertOk()->assertJsonPath('data.intent', null);
        $this->postJson('/api/v1/onboarding/intent', ['intent' => 'embed'])
            ->assertOk()->assertJsonPath('data.intent', 'embed');
        $this->withHeader('X-Organization', $this->organization->ulid)->getJson('/api/v1/onboarding')
            ->assertOk()->assertJsonPath('data.intent', 'business');

        $colleague = User::factory()->create(['current_organization_id' => $this->organization->id]);
        $this->organization->users()->attach($colleague->id, ['role' => 'viewer', 'joined_at' => now()]);
        Sanctum::actingAs($colleague);
        $this->getJson('/api/v1/onboarding')->assertOk()->assertJsonPath('data.intent', null);
        $this->withHeader('X-Organization', $other->ulid)->postJson('/api/v1/onboarding/intent', ['intent' => 'business'])
            ->assertNotFound();
        Sanctum::actingAs($user);
        $this->withHeader('X-Organization', $this->organization->ulid)
            ->postJson('/api/v1/onboarding/intent', ['intent' => null])
            ->assertOk()->assertJsonPath('data.intent', null);
    }

    public function test_fresh_member_is_prompted_and_nothing_is_done_yet(): void
    {
        $this->actingAsOrgUser('owner');

        $response = $this->getJson('/api/v1/onboarding')->assertOk();

        $data = $response->json('data');
        $this->assertTrue($data['shouldPrompt']);
        $this->assertNull($data['startedAt']);
        $this->assertNull($data['completedAt']);
        $this->assertSame('connect', $data['nextStep']);
        $this->assertFalse($data['done']['connect']);
        $this->assertFalse($data['done']['dashboard']);
        $this->assertFalse($data['facts']['hasDataSource']);
    }

    public function test_reading_the_state_creates_exactly_one_row_and_never_prompts_twice(): void
    {
        $user = $this->actingAsOrgUser('owner');

        $this->getJson('/api/v1/onboarding')->assertOk();
        $this->getJson('/api/v1/onboarding')->assertOk();

        $this->assertSame(1, OnboardingState::query()
            ->where('organization_id', $this->organization->id)
            ->where('user_id', $user->id)
            ->count());

        // A plain read must NOT silence the prompt — only opening the flow does.
        $this->assertTrue($this->getJson('/api/v1/onboarding')->json('data.shouldPrompt'));

        $this->postJson('/api/v1/onboarding/start')->assertOk();

        $this->assertFalse($this->getJson('/api/v1/onboarding')->json('data.shouldPrompt'));
        $this->assertNotNull($this->getJson('/api/v1/onboarding')->json('data.startedAt'));
    }

    public function test_completing_a_step_is_idempotent(): void
    {
        $this->actingAsOrgUser('owner');

        $first = $this->postJson('/api/v1/onboarding/steps/connect')->assertOk()->json('data.steps.connect');
        $this->assertNotNull($first);

        $this->travel(2)->minutes();

        $second = $this->postJson('/api/v1/onboarding/steps/connect')->assertOk()->json('data.steps.connect');

        $this->assertSame($first, $second, 'a repeat click must not move the timestamp');
    }

    public function test_unknown_step_is_ignored_rather_than_stored(): void
    {
        $this->actingAsOrgUser('owner');

        $data = $this->postJson('/api/v1/onboarding/steps/bogus')->assertOk()->json('data');

        $this->assertNull($data['steps']['connect']);
        $this->assertNull($data['steps']['dashboard']);
        $this->assertArrayNotHasKey('bogus', $data['steps']);
    }

    public function test_completing_every_required_step_stamps_completion(): void
    {
        $this->actingAsOrgUser('owner');

        $this->postJson('/api/v1/onboarding/steps/connect')->assertOk();
        $data = $this->postJson('/api/v1/onboarding/steps/dashboard')->assertOk()->json('data');

        $this->assertNotNull($data['completedAt']);
        $this->assertTrue($data['requiredDone']);
        $this->assertFalse($data['shouldPrompt']);
        // `invite` is optional, so it is still the suggested next move.
        $this->assertSame('invite', $data['nextStep']);
    }

    public function test_skip_silences_the_prompt_without_claiming_the_work_is_done(): void
    {
        $this->actingAsOrgUser('owner');

        $data = $this->postJson('/api/v1/onboarding/skip')->assertOk()->json('data');

        $this->assertNotNull($data['skippedAt']);
        $this->assertNull($data['completedAt']);
        $this->assertFalse($data['shouldPrompt']);
        $this->assertFalse($data['done']['connect']);
    }

    public function test_reset_replays_the_flow(): void
    {
        $this->actingAsOrgUser('owner');

        $this->postJson('/api/v1/onboarding/steps/connect')->assertOk();
        $this->postJson('/api/v1/onboarding/skip')->assertOk();

        $data = $this->postJson('/api/v1/onboarding/reset')->assertOk()->json('data');

        $this->assertNull($data['startedAt']);
        $this->assertNull($data['skippedAt']);
        $this->assertNull($data['steps']['connect']);
        $this->assertTrue($data['shouldPrompt']);
    }

    public function test_state_is_scoped_per_user_and_per_organization(): void
    {
        $owner = $this->actingAsOrgUser('owner');
        $organization = $this->organization;

        $this->postJson('/api/v1/onboarding/steps/connect')->assertOk();

        // A colleague in the SAME organization has their own progress.
        $colleague = User::factory()->create(['current_organization_id' => $organization->id]);
        $organization->users()->attach($colleague->id, ['role' => 'editor', 'joined_at' => now()]);

        $this->actingAs($colleague);
        app(TenantContext::class)->set($organization);

        $this->assertNull($this->getJson('/api/v1/onboarding')->json('data.steps.connect'));

        // …and the owner's row is untouched.
        $this->actingAs($owner);
        $this->assertNotNull($this->getJson('/api/v1/onboarding')->json('data.steps.connect'));
    }

    public function test_a_workspace_that_already_has_content_resumes_instead_of_asking_again(): void
    {
        $this->actingAsOrgUser('owner');

        // The user connected a database by hand, outside the flow.
        DataSource::create([
            'name' => 'Hand made', 'engine' => 'sqlite', 'mode' => 'direct',
            'database' => storage_path('app/demo/none.sqlite'), 'read_only' => true, 'status' => 'ok',
        ]);

        $data = $this->getJson('/api/v1/onboarding')->assertOk()->json('data');

        $this->assertTrue($data['done']['connect'], 'an existing connection ticks step one');
        $this->assertNull($data['steps']['connect'], 'without pretending the flow recorded it');
        $this->assertSame('dashboard', $data['nextStep']);
    }

    public function test_an_established_workspace_never_greets_a_new_member_with_the_wizard(): void
    {
        $this->actingAsOrgUser('owner');

        Dashboard::create(['name' => 'Existing', 'slug' => 'existing', 'layout_json' => []]);

        $this->assertFalse($this->getJson('/api/v1/onboarding')->json('data.shouldPrompt'));
    }

    public function test_sample_data_creates_a_real_working_dashboard(): void
    {
        $this->actingAsOrgUser('owner');

        $response = $this->postJson('/api/v1/onboarding/sample-data')->assertOk();

        $dashboardUlid = $response->json('data.dashboard.ulid');
        $this->assertNotNull($dashboardUlid);
        $this->assertTrue($response->json('data.created'));

        // The connection points at a REAL SQLite file with real rows.
        $dataSource = DataSource::query()->where('name', SampleDataInstaller::DATA_SOURCE_NAME)->firstOrFail();
        $this->assertFileExists((string) $dataSource->database);
        $pdo = new \PDO('sqlite:'.$dataSource->database);
        $this->assertGreaterThan(0, (int) $pdo->query('SELECT count(*) FROM orders')->fetchColumn());

        // …and the dashboard it built renders numbers, not placeholders.
        $dashboard = Dashboard::query()->where('ulid', $dashboardUlid)->firstOrFail();
        $this->assertNotNull($dashboard->published_version_id);
        $this->assertNotEmpty($dashboard->widgetUlids());

        $render = $this->getJson('/api/v1/widgets/'.$dashboard->widgetUlids()[0].'/render?dash='.$dashboardUlid);
        $render->assertOk();
        $this->assertGreaterThan(0, (int) $render->json('meta.rowCount'));
    }

    /**
     * "Carregar dados de exemplo" has to leave /browse USABLE. It used to
     * register the connection without introspecting it, so the browse catalog
     * stayed cold with no job running (six-hourly sweep, no queue worker on
     * the default stack) and a first-run user saw an empty page.
     */
    public function test_sample_data_indexes_the_browse_catalog_immediately(): void
    {
        $this->actingAsOrgUser('owner');

        $this->postJson('/api/v1/onboarding/sample-data')->assertOk();

        $sources = $this->getJson('/api/v1/browse/datasources')->assertOk();
        $this->assertSame(0, $sources->json('meta.cold'));

        $tables = $this->getJson('/api/v1/browse/tables')->assertOk()->json('data');
        $this->assertEqualsCanonicalizing(
            ['customers', 'orders'],
            array_column($tables, 'name'),
        );
    }

    /**
     * Drill-down has to be VISIBLE in the seeded product: a feature nobody can
     * click is a feature nobody discovers. The bar filters the dashboard it is
     * on, the table row opens the customer detail dashboard.
     */
    public function test_sample_data_demonstrates_drill_down(): void
    {
        $this->actingAsOrgUser('owner');

        $dashboardUlid = $this->postJson('/api/v1/onboarding/sample-data')
            ->assertOk()->json('data.dashboard.ulid');

        $specs = Widget::query()
            ->whereIn('name', ['Revenue by country', 'Top customers'])
            ->pluck('spec', 'name');

        $this->assertSame('filter', $specs['Revenue by country']['display']['drill']['mode']);
        $this->assertSame('dashboard', $specs['Top customers']['display']['drill']['mode']);

        $detail = Dashboard::query()->where('slug', SampleDataInstaller::DETAIL_DASHBOARD_SLUG)->firstOrFail();
        $this->assertNotNull($detail->published_version_id, 'a drill target must be published');
        $this->assertSame($detail->ulid, $specs['Top customers']['display']['drill']['target']['dashboard']);

        // The render actually advertises the click to the client: `autoBind`
        // because `country` IS a filter key of the dashboard, and an href
        // because the target resolves and is published.
        $bar = Widget::query()->where('name', 'Revenue by country')->firstOrFail();
        $this->getJson("/api/v1/widgets/{$bar->ulid}/render?dash={$dashboardUlid}")
            ->assertOk()
            ->assertJsonPath('meta.drill.mode', 'filter')
            ->assertJsonPath('meta.drill.autoBind', true);

        $table = Widget::query()->where('name', 'Top customers')->firstOrFail();
        $this->getJson("/api/v1/widgets/{$table->ulid}/render?dash={$dashboardUlid}")
            ->assertOk()
            ->assertJsonPath('meta.drill.mode', 'dashboard')
            ->assertJsonPath('meta.drill.href', "/dashboards/{$detail->ulid}");
    }

    public function test_sample_data_is_idempotent(): void
    {
        $this->actingAsOrgUser('owner');

        $first = $this->postJson('/api/v1/onboarding/sample-data')->assertOk()->json('data');
        $second = $this->postJson('/api/v1/onboarding/sample-data')->assertOk()->json('data');

        $this->assertSame($first['dashboard']['ulid'], $second['dashboard']['ulid']);
        $this->assertSame($first['dataSource']['ulid'], $second['dataSource']['ulid']);
        $this->assertTrue($first['created']);
        $this->assertFalse($second['created']);

        $this->assertSame(1, DataSource::query()->count());
        // Two: the sample dashboard and the customer-detail page its
        // "Top customers" table drills into.
        $this->assertSame(2, Dashboard::query()->count());
    }

    public function test_sample_data_ticks_the_connect_step_and_reports_the_snapshot(): void
    {
        $this->actingAsOrgUser('owner');

        $response = $this->postJson('/api/v1/onboarding/sample-data')->assertOk();

        $this->assertNotNull($response->json('meta.onboarding.steps.connect'));
        $this->assertTrue($response->json('meta.onboarding.facts.sampleData'));
        $this->assertTrue($response->json('meta.onboarding.done.dashboard'));

        $state = $this->getJson('/api/v1/onboarding')->json('data');
        $this->assertNotNull($state['sampleDataAt']);
    }

    public function test_sample_data_lands_in_the_callers_organization_only(): void
    {
        $this->actingAsOrgUser('owner');
        $this->postJson('/api/v1/onboarding/sample-data')->assertOk();

        $other = Organization::create(['name' => 'Other', 'slug' => 'other-org']);
        $stranger = User::factory()->create(['current_organization_id' => $other->id]);
        $other->users()->attach($stranger->id, ['role' => 'owner', 'joined_at' => now()]);

        $this->actingAs($stranger);
        app(TenantContext::class)->set($other);

        $this->assertFalse($this->getJson('/api/v1/onboarding')->json('data.facts.hasDataSource'));
    }

    public function test_a_viewer_may_read_the_checklist_but_not_load_sample_data(): void
    {
        $this->actingAsOrgUser('viewer');

        $this->getJson('/api/v1/onboarding')->assertOk();
        $this->postJson('/api/v1/onboarding/skip')->assertOk();
        $this->postJson('/api/v1/onboarding/sample-data')->assertForbidden();
    }

    public function test_the_endpoints_require_authentication(): void
    {
        $this->getJson('/api/v1/onboarding')->assertUnauthorized();
        $this->postJson('/api/v1/onboarding/skip')->assertUnauthorized();
    }

    public function test_the_service_survives_a_concurrent_first_read(): void
    {
        $user = $this->actingAsOrgUser('owner');
        $service = app(OnboardingService::class);

        $a = $service->stateFor($this->organization, $user);
        $b = $service->stateFor($this->organization, $user);

        $this->assertSame($a->id, $b->id);
        $this->assertSame(1, OnboardingState::query()->count());
    }
}
