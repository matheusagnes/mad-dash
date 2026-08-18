<?php

namespace Tests\Feature;

use App\Models\Collection;
use App\Models\Dashboard;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\Organization;
use App\Models\UsageEvent;
use App\Models\User;
use App\Models\Widget;
use App\Services\Governance\PinService;
use App\Support\TenantContext;
use Illuminate\Support\Facades\DB;
use Laravel\Sanctum\Sanctum;
use Tests\ClientDatabaseTestCase;

/**
 * Navigation and trust at scale: favorites (private), pins (shared), recents
 * (derived from `usage_events`) and verified content (audited, and expiring).
 *
 * The two properties worth pinning hardest, because breaking either turns the
 * feature into a lie:
 *  - a VERIFIED badge expires the moment the content moves (a new published
 *    dashboard version, an edited model definition) — never on a rename;
 *  - RECENTS and every governance section are permission-filtered at READ
 *    time, so losing access to something removes even its NAME from your
 *    history.
 */
class GovernanceTest extends ClientDatabaseTestCase
{
    private User $owner;

    protected function setUp(): void
    {
        parent::setUp();

        $this->seedSales();
        $this->owner = $this->actingAsOrgUser('owner');
    }

    // ── Fixtures ─────────────────────────────────────────────────────────

    private function member(string $role): User
    {
        $user = User::factory()->create(['current_organization_id' => $this->organization->id]);
        $this->organization->users()->attach($user->id, ['role' => $role, 'joined_at' => now()]);

        return $user;
    }

    private function signIn(User $user): User
    {
        Sanctum::actingAs($user);
        app(TenantContext::class)->set($this->organization);
        $this->user = $user;

        return $user;
    }

    private function dash(string $name = 'Vendas', array $attributes = []): Dashboard
    {
        return Dashboard::create(array_merge([
            'name' => $name,
            'slug' => strtolower($name).'-'.fake()->unique()->lexify('?????'),
        ], $attributes));
    }

    private function widget(DataSource $dataSource, string $name = 'Receita'): Widget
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

    private function salesDefinition(array $overrides = []): array
    {
        return array_merge([
            'primary' => 'o',
            'tables' => [['alias' => 'o', 'name' => 'orders']],
            'joins' => [],
            'fields' => [
                ['name' => 'status', 'label' => 'Status', 'type' => 'string', 'table' => 'o', 'column' => 'status'],
                ['name' => 'total', 'label' => 'Total', 'type' => 'number', 'table' => 'o', 'column' => 'total'],
            ],
            'metrics' => [['name' => 'revenue', 'label' => 'Revenue', 'agg' => 'sum', 'field' => 'total']],
        ], $overrides);
    }

    private function dataset(DataSource $dataSource, string $name = 'Pedidos'): Dataset
    {
        return Dataset::create([
            'data_source_id' => $dataSource->id,
            'name' => $name,
            'slug' => strtolower($name).'-'.fake()->unique()->lexify('?????'),
            'definition' => $this->salesDefinition(),
        ]);
    }

    /** A dashboard carrying one widget, ready to publish. */
    private function publishable(DataSource $dataSource, string $name = 'Vendas'): Dashboard
    {
        $widget = $this->widget($dataSource, $name.' widget');

        return $this->dash($name, [
            'layout_json' => [['widget' => $widget->ulid, 'x' => 0, 'y' => 0, 'w' => 6, 'h' => 4]],
        ]);
    }

    // ── Favorites ────────────────────────────────────────────────────────

    public function test_star_is_idempotent_and_travels_with_the_list(): void
    {
        $dashboard = $this->dash();

        $this->getJson('/api/v1/dashboards')
            ->assertOk()
            ->assertJsonPath('data.0.favorite', false)
            ->assertJsonPath('data.0.pinned', false);

        $this->putJson("/api/v1/governance/favorites/dashboard/{$dashboard->ulid}")
            ->assertOk()
            ->assertJsonPath('data.favorite', true)
            ->assertJsonPath('data.type', 'dashboard')
            ->assertJsonPath('data.name', 'Vendas');

        // PUT states the DESIRED state: a retry is a no-op, never a toggle.
        $this->putJson("/api/v1/governance/favorites/dashboard/{$dashboard->ulid}")->assertOk();
        $this->assertDatabaseCount('favorites', 1);

        $this->getJson('/api/v1/dashboards')->assertJsonPath('data.0.favorite', true);
        $this->getJson("/api/v1/dashboards/{$dashboard->ulid}")->assertJsonPath('data.favorite', true);

        $this->deleteJson("/api/v1/governance/favorites/dashboard/{$dashboard->ulid}")
            ->assertOk()
            ->assertJsonPath('data.favorite', false);

        $this->assertDatabaseCount('favorites', 0);
    }

    public function test_every_domain_can_be_starred_and_the_filter_narrows_each_list(): void
    {
        $dataSource = $this->dataSource();
        $dashboard = $this->dash();
        $this->dash('Outro');
        $widget = $this->widget($dataSource);
        $this->widget($dataSource, 'Outro widget');
        $dataset = $this->dataset($dataSource);
        $this->dataset($dataSource, 'Outro modelo');
        $collection = Collection::create(['name' => 'Financeiro', 'slug' => 'financeiro']);

        foreach ([
            "dashboard/{$dashboard->ulid}",
            "widget/{$widget->ulid}",
            "dataset/{$dataset->ulid}",
            "collection/{$collection->ulid}",
        ] as $path) {
            $this->putJson("/api/v1/governance/favorites/{$path}")->assertOk();
        }

        $this->getJson('/api/v1/dashboards?favorite=1')
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.ulid', $dashboard->ulid);

        $this->getJson('/api/v1/widgets?favorite=1')
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.ulid', $widget->ulid);

        $this->getJson('/api/v1/datasets?favorite=1')
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.ulid', $dataset->ulid);

        // The section itself: four cards, one per domain, newest first.
        $favorites = $this->getJson('/api/v1/governance/favorites')->assertOk()->json('data');
        $this->assertCount(4, $favorites);
        $this->assertSame('collection', $favorites[0]['type']);

        $this->getJson('/api/v1/governance/favorites?type=dashboard')
            ->assertOk()
            ->assertJsonCount(1, 'data');
    }

    public function test_a_star_is_private_to_the_user_who_placed_it(): void
    {
        $dashboard = $this->dash();
        $this->putJson("/api/v1/governance/favorites/dashboard/{$dashboard->ulid}")->assertOk();

        $this->signIn($this->member('editor'));

        $this->getJson('/api/v1/governance/favorites')->assertOk()->assertJsonCount(0, 'data');
        $this->getJson('/api/v1/dashboards')->assertJsonPath('data.0.favorite', false);
    }

    public function test_starring_across_tenants_is_a_404(): void
    {
        $other = Organization::create(['name' => 'Other', 'slug' => 'other-'.fake()->unique()->lexify('????')]);
        $stranger = $this->actingAsOrgUser('owner', $other);
        $foreign = $this->dash('Alheio');

        $this->signIn($this->owner);

        $this->putJson("/api/v1/governance/favorites/dashboard/{$foreign->ulid}")->assertStatus(404);
        $this->assertNotNull($stranger);
    }

    public function test_a_star_on_a_restricted_folder_stops_being_readable(): void
    {
        $collection = Collection::create(['name' => 'Financeiro', 'slug' => 'financeiro']);
        $dashboard = $this->dash('Sigiloso', ['collection_id' => $collection->id]);

        $editor = $this->member('editor');
        $this->signIn($editor);
        $this->putJson("/api/v1/governance/favorites/dashboard/{$dashboard->ulid}")->assertOk();

        $this->signIn($this->owner);
        $this->putJson("/api/v1/collections/{$collection->ulid}/access", [
            'restricted' => true, 'userIds' => [],
        ])->assertOk();

        // The row survives; the NAME must not come back.
        $this->signIn($editor);
        $this->assertDatabaseCount('favorites', 1);
        $this->getJson('/api/v1/governance/favorites')->assertOk()->assertJsonCount(0, 'data');
    }

    // ── Pins ─────────────────────────────────────────────────────────────

    public function test_pinning_needs_editor_and_is_visible_to_every_member(): void
    {
        $dashboard = $this->dash();

        $viewer = $this->signIn($this->member('viewer'));
        $this->putJson("/api/v1/governance/pins/dashboard/{$dashboard->ulid}")->assertStatus(403);

        $this->signIn($this->member('editor'));
        $this->putJson("/api/v1/governance/pins/dashboard/{$dashboard->ulid}")
            ->assertOk()
            ->assertJsonPath('data.pinned', true);

        // Shared, unlike a star: the viewer sees the same strip.
        $this->signIn($viewer);
        $this->getJson('/api/v1/governance/pins')
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.ulid', $dashboard->ulid);

        $this->getJson('/api/v1/dashboards')->assertJsonPath('data.0.pinned', true);
    }

    public function test_pins_are_scoped_to_home_or_to_one_collection(): void
    {
        $collection = Collection::create(['name' => 'Financeiro', 'slug' => 'financeiro']);
        $home = $this->dash('Home dash');
        $filed = $this->dash('Filed dash', ['collection_id' => $collection->id]);

        $this->putJson("/api/v1/governance/pins/dashboard/{$home->ulid}")->assertOk();
        $this->putJson("/api/v1/governance/pins/dashboard/{$filed->ulid}", [
            'collectionUlid' => $collection->ulid,
        ])->assertOk();

        $this->getJson('/api/v1/governance/pins')
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.ulid', $home->ulid);

        $this->getJson("/api/v1/governance/pins?collection={$collection->ulid}")
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.ulid', $filed->ulid);

        // Re-pinning MOVES it: one subject is pinned in exactly one place.
        $this->putJson("/api/v1/governance/pins/dashboard/{$home->ulid}", [
            'collectionUlid' => $collection->ulid,
        ])->assertOk();

        $this->getJson('/api/v1/governance/pins')->assertOk()->assertJsonCount(0, 'data');
        $this->getJson("/api/v1/governance/pins?collection={$collection->ulid}")
            ->assertOk()
            ->assertJsonCount(2, 'data');
    }

    public function test_drag_order_is_explicit_and_unpinning_renumbers(): void
    {
        $a = $this->dash('A');
        $b = $this->dash('B');
        $c = $this->dash('C');

        foreach ([$a, $b, $c] as $dashboard) {
            $this->putJson("/api/v1/governance/pins/dashboard/{$dashboard->ulid}")->assertOk();
        }

        $this->getJson('/api/v1/governance/pins')->assertJsonPath('data.0.ulid', $a->ulid);

        $this->postJson('/api/v1/governance/pins/order', ['items' => [
            ['type' => 'dashboard', 'ulid' => $c->ulid],
            ['type' => 'dashboard', 'ulid' => $a->ulid],
            ['type' => 'dashboard', 'ulid' => $b->ulid],
        ]])
            ->assertOk()
            ->assertJsonPath('data.0.ulid', $c->ulid)
            ->assertJsonPath('data.1.ulid', $a->ulid)
            ->assertJsonPath('data.2.ulid', $b->ulid);

        $this->deleteJson("/api/v1/governance/pins/dashboard/{$a->ulid}")->assertOk();

        $this->assertSame([0, 1], DB::table('pinned_items')->orderBy('position')->pluck('position')->all());
    }

    public function test_a_scope_refuses_more_pins_than_it_can_show(): void
    {
        for ($i = 0; $i < PinService::MAX_PER_SCOPE; $i++) {
            $dashboard = $this->dash('Dash '.$i);
            $this->putJson("/api/v1/governance/pins/dashboard/{$dashboard->ulid}")->assertOk();
        }

        $overflow = $this->dash('Overflow');
        $this->putJson("/api/v1/governance/pins/dashboard/{$overflow->ulid}")->assertStatus(422);

        // Re-pinning something already in the scope is a no-op, not a 13th pin.
        $first = $this->getJson('/api/v1/governance/pins')->json('data.0.ulid');
        $this->putJson("/api/v1/governance/pins/dashboard/{$first}")->assertOk();
    }

    // ── Verification ─────────────────────────────────────────────────────

    public function test_verifying_needs_admin_and_writes_an_audit_row(): void
    {
        $dashboard = $this->dash();

        $this->signIn($this->member('editor'));
        $this->putJson("/api/v1/governance/verifications/dashboard/{$dashboard->ulid}")
            ->assertStatus(403);

        $this->signIn($this->owner);
        $this->putJson("/api/v1/governance/verifications/dashboard/{$dashboard->ulid}", [
            'note' => 'Números conferidos com o financeiro',
        ])
            ->assertOk()
            ->assertJsonPath('data.verification.state', 'verified')
            ->assertJsonPath('data.verification.verifiedBy', $this->owner->name)
            ->assertJsonPath('data.verification.note', 'Números conferidos com o financeiro');

        // Any member may interrogate the badge — that is what makes it trusted.
        $this->signIn($this->member('viewer'));
        $this->getJson("/api/v1/governance/verifications/dashboard/{$dashboard->ulid}")
            ->assertOk()
            ->assertJsonPath('data.verification.state', 'verified')
            ->assertJsonPath('data.events.0.action', 'verified')
            ->assertJsonPath('data.events.0.actor', $this->owner->name);

        $this->getJson('/api/v1/dashboards?verified=1')
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.verification.state', 'verified');
    }

    public function test_a_widget_cannot_be_verified(): void
    {
        $widget = $this->widget($this->dataSource());

        $this->putJson("/api/v1/governance/verifications/widget/{$widget->ulid}")->assertStatus(422);
    }

    public function test_publishing_a_new_version_expires_the_badge_without_erasing_it(): void
    {
        $dataSource = $this->dataSource();
        $dashboard = $this->publishable($dataSource);

        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/publish")->assertOk();
        $this->putJson("/api/v1/governance/verifications/dashboard/{$dashboard->ulid}")->assertOk();

        // Republishing the SAME content dedups — no new version, no expiry.
        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/publish")
            ->assertOk()
            ->assertJsonPath('meta.deduped', true);
        $this->getJson("/api/v1/dashboards/{$dashboard->ulid}")
            ->assertJsonPath('data.verification.state', 'verified');

        // A real change, published: the badge stops asserting anything, but
        // says WHEN it was verified so the reader can judge.
        $second = $this->widget($dataSource, 'Segundo');
        $this->patchJson("/api/v1/dashboards/{$dashboard->ulid}", ['layout' => [
            ['widget' => $dashboard->widgetUlids()[0], 'x' => 0, 'y' => 0, 'w' => 6, 'h' => 4],
            ['widget' => $second->ulid, 'x' => 6, 'y' => 0, 'w' => 6, 'h' => 4],
        ]])->assertOk();
        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/publish")
            ->assertOk()
            ->assertJsonPath('meta.deduped', false);

        $response = $this->getJson("/api/v1/dashboards/{$dashboard->ulid}")->assertOk();
        $response->assertJsonPath('data.verification.state', 'stale')
            ->assertJsonPath('data.verification.reason', 'dashboard_published');
        $this->assertNotNull($response->json('data.verification.verifiedAt'));
        $this->assertNotNull($response->json('data.verification.staleSince'));

        // A stale badge is not a verified one.
        $this->getJson('/api/v1/dashboards?verified=1')->assertOk()->assertJsonCount(0, 'data');

        $this->getJson("/api/v1/governance/verifications/dashboard/{$dashboard->ulid}")
            ->assertJsonPath('data.events.0.action', 'expired')
            ->assertJsonPath('data.events.0.reason', 'dashboard_published')
            ->assertJsonPath('data.events.0.actor', null);

        // Re-verifying clears the staleness.
        $this->putJson("/api/v1/governance/verifications/dashboard/{$dashboard->ulid}")
            ->assertOk()
            ->assertJsonPath('data.verification.state', 'verified')
            ->assertJsonPath('data.verification.staleSince', null);
    }

    public function test_editing_a_model_definition_expires_the_badge_but_a_rename_does_not(): void
    {
        $dataset = $this->dataset($this->dataSource());

        $this->putJson("/api/v1/governance/verifications/dataset/{$dataset->ulid}")
            ->assertOk()
            ->assertJsonPath('data.verification.state', 'verified');

        // Cosmetic edit: the definition hash does not move, so the review holds.
        $this->patchJson("/api/v1/datasets/{$dataset->ulid}", ['name' => 'Pedidos (oficial)'])
            ->assertOk()
            ->assertJsonPath('data.verification.state', 'verified');

        // Definition edit: the reviewed thing is gone.
        $this->patchJson("/api/v1/datasets/{$dataset->ulid}", [
            'definition' => $this->salesDefinition([
                'metrics' => [
                    ['name' => 'revenue', 'label' => 'Revenue', 'agg' => 'avg', 'field' => 'total'],
                ],
            ]),
        ])
            ->assertOk()
            ->assertJsonPath('data.verification.state', 'stale')
            ->assertJsonPath('data.verification.reason', 'model_changed');

        $this->getJson('/api/v1/datasets?verified=1')->assertOk()->assertJsonCount(0, 'data');

        $this->getJson("/api/v1/governance/verifications/dataset/{$dataset->ulid}")
            ->assertJsonPath('data.events.0.action', 'expired')
            ->assertJsonPath('data.events.0.reason', 'model_changed');
    }

    public function test_unverifying_erases_the_state_entirely(): void
    {
        $dashboard = $this->dash();

        $this->putJson("/api/v1/governance/verifications/dashboard/{$dashboard->ulid}")->assertOk();
        $this->deleteJson("/api/v1/governance/verifications/dashboard/{$dashboard->ulid}")
            ->assertOk()
            ->assertJsonPath('data.verification', null);

        $this->getJson("/api/v1/governance/verifications/dashboard/{$dashboard->ulid}")
            ->assertJsonPath('data.verification', null)
            ->assertJsonPath('data.events.0.action', 'unverified');
    }

    // ── Recents ──────────────────────────────────────────────────────────

    /** Writes a raw usage fact — the same shape UsageRecorder flushes. */
    private function viewed(Dashboard $dashboard, User $user, string $ago = '-1 minute'): void
    {
        UsageEvent::create([
            'organization_id' => $this->organization->id,
            'user_id' => $user->id,
            'channel' => UsageEvent::CHANNEL_STUDIO,
            'kind' => UsageEvent::KIND_DASHBOARD_VIEW,
            'subject_type' => UsageEvent::SUBJECT_DASHBOARD,
            'subject_id' => $dashboard->id,
            'occurred_at' => now()->parse($ago),
        ]);
    }

    public function test_recents_are_derived_deduped_and_ordered_by_last_view(): void
    {
        $old = $this->dash('Antigo');
        $fresh = $this->dash('Recente');

        $this->viewed($old, $this->owner, '-2 hours');
        $this->viewed($fresh, $this->owner, '-30 minutes');
        $this->viewed($fresh, $this->owner, '-10 minutes');
        $this->viewed($fresh, $this->owner, '-1 minute');

        $recents = $this->getJson('/api/v1/governance/recents')->assertOk()->json('data');

        $this->assertCount(2, $recents, 'four views of two dashboards are two cards');
        $this->assertSame($fresh->ulid, $recents[0]['ulid']);
        $this->assertSame($old->ulid, $recents[1]['ulid']);
        $this->assertNotNull($recents[0]['lastSeenAt']);
    }

    public function test_recents_are_capped_and_per_user(): void
    {
        for ($i = 0; $i < 12; $i++) {
            $this->viewed($this->dash('Dash '.$i), $this->owner, '-'.($i + 1).' minutes');
        }

        $this->getJson('/api/v1/governance/recents?limit=5')->assertOk()->assertJsonCount(5, 'data');
        $this->getJson('/api/v1/governance/recents')->assertOk()->assertJsonCount(8, 'data');

        // Somebody else's history is not mine.
        $this->signIn($this->member('editor'));
        $this->getJson('/api/v1/governance/recents')->assertOk()->assertJsonCount(0, 'data');
    }

    public function test_recents_never_name_something_the_user_lost_access_to(): void
    {
        $collection = Collection::create(['name' => 'Financeiro', 'slug' => 'financeiro']);
        $secret = $this->dash('Folha de pagamento', ['collection_id' => $collection->id]);
        $open = $this->dash('Aberto');

        $editor = $this->member('editor');
        $this->viewed($secret, $editor, '-5 minutes');
        $this->viewed($open, $editor, '-6 minutes');

        $this->signIn($editor);
        $this->getJson('/api/v1/governance/recents')->assertOk()->assertJsonCount(2, 'data');

        $this->signIn($this->owner);
        $this->putJson("/api/v1/collections/{$collection->ulid}/access", [
            'restricted' => true, 'userIds' => [],
        ])->assertOk();

        $this->signIn($editor);
        $recents = $this->getJson('/api/v1/governance/recents')->assertOk()->json('data');
        $this->assertCount(1, $recents);
        $this->assertSame($open->ulid, $recents[0]['ulid']);

        // A deleted dashboard leaves the history too.
        $this->viewed($this->dash('Some'), $editor);
        $this->signIn($this->owner);
        $open->delete();
        $this->signIn($editor);
        $this->assertNotContains(
            $open->ulid,
            array_column($this->getJson('/api/v1/governance/recents')->json('data'), 'ulid'),
        );
    }

    public function test_the_home_endpoint_answers_all_three_sections_at_once(): void
    {
        $dashboard = $this->dash();
        $this->putJson("/api/v1/governance/favorites/dashboard/{$dashboard->ulid}")->assertOk();
        $this->putJson("/api/v1/governance/pins/dashboard/{$dashboard->ulid}")->assertOk();
        $this->viewed($dashboard, $this->owner);

        $this->getJson('/api/v1/governance/home')
            ->assertOk()
            ->assertJsonCount(1, 'data.pinned')
            ->assertJsonCount(1, 'data.favorites')
            ->assertJsonCount(1, 'data.recents')
            ->assertJsonPath('data.pinned.0.favorite', true)
            ->assertJsonPath('data.favorites.0.pinned', true);
    }

    public function test_empty_sections_are_empty_lists_never_missing_keys(): void
    {
        $this->getJson('/api/v1/governance/home')
            ->assertOk()
            ->assertExactJson(['data' => ['pinned' => [], 'favorites' => [], 'recents' => []]]);
    }

    // ── Search ranking ───────────────────────────────────────────────────

    public function test_verified_items_rank_above_unverified_in_search(): void
    {
        $alpha = $this->dash('Vendas alpha');
        $this->dash('Vendas beta');
        $this->dash('Vendas gamma');

        // Alphabetically last, so a naive order would put it third.
        $official = $this->dash('Vendas zeta');
        $this->putJson("/api/v1/governance/verifications/dashboard/{$official->ulid}")->assertOk();

        $hits = $this->getJson('/api/v1/search?q=Vendas')->assertOk()->json('data.dashboards');

        $this->assertSame($official->ulid, $hits[0]['ulid']);
        $this->assertTrue($hits[0]['extra']['verified']);
        $this->assertSame($alpha->ulid, $hits[1]['ulid']);
        $this->assertFalse($hits[1]['extra']['verified']);
    }

    public function test_a_stale_badge_does_not_win_the_ranking(): void
    {
        $dataSource = $this->dataSource();
        $stale = $this->publishable($dataSource, 'Vendas zeta');
        $this->dash('Vendas alpha');

        $this->putJson("/api/v1/governance/verifications/dashboard/{$stale->ulid}")->assertOk();
        $this->postJson("/api/v1/dashboards/{$stale->ulid}/publish")->assertOk();

        $hits = $this->getJson('/api/v1/search?q=Vendas')->assertOk()->json('data.dashboards');

        $this->assertSame('Vendas alpha', $hits[0]['name']);
        $this->assertFalse($hits[1]['extra']['verified']);
    }

    // ── Performance ──────────────────────────────────────────────────────

    /**
     * The whole feature is only worth having if it is free on a list page: the
     * star/pin/verified state must ride along with the list, not cost a query
     * per card. These assertions are what stops a future refactor from
     * quietly reintroducing the N+1 — the query count must NOT grow with the
     * number of rows.
     */
    public function test_list_pages_do_not_issue_a_query_per_card(): void
    {
        $dataSource = $this->dataSource();
        $collection = Collection::create(['name' => 'Financeiro', 'slug' => 'financeiro']);

        for ($i = 0; $i < 3; $i++) {
            $dashboard = $this->dash('Dash '.$i, ['collection_id' => $collection->id]);
            $this->putJson("/api/v1/governance/favorites/dashboard/{$dashboard->ulid}")->assertOk();
            $this->putJson("/api/v1/governance/verifications/dashboard/{$dashboard->ulid}")->assertOk();

            $widget = $this->widget($dataSource, 'Widget '.$i);
            $this->putJson("/api/v1/governance/favorites/widget/{$widget->ulid}")->assertOk();

            $dataset = $this->dataset($dataSource, 'Modelo '.$i);
            $this->putJson("/api/v1/governance/favorites/dataset/{$dataset->ulid}")->assertOk();
        }

        $small = $this->countQueries(fn () => $this->getJson('/api/v1/dashboards?perPage=1')->assertOk());
        $large = $this->countQueries(fn () => $this->getJson('/api/v1/dashboards')->assertOk());
        $this->assertSame($small, $large, 'dashboards: query count must not grow with the page');

        $this->assertSame(
            $this->countQueries(fn () => $this->getJson('/api/v1/widgets?perPage=1')->assertOk()),
            $this->countQueries(fn () => $this->getJson('/api/v1/widgets')->assertOk()),
            'widgets: query count must not grow with the page',
        );

        $this->assertSame(
            $this->countQueries(fn () => $this->getJson('/api/v1/datasets?perPage=1')->assertOk()),
            $this->countQueries(fn () => $this->getJson('/api/v1/datasets')->assertOk()),
            'models: query count must not grow with the page',
        );

        // The three home sections together stay a small constant.
        $this->assertLessThan(
            16,
            $this->countQueries(fn () => $this->getJson('/api/v1/governance/home')->assertOk()),
        );
    }

    private function countQueries(callable $callback): int
    {
        DB::flushQueryLog();
        DB::enableQueryLog();

        try {
            $callback();

            return count(DB::getQueryLog());
        } finally {
            DB::disableQueryLog();
        }
    }
}
