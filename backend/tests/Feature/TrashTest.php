<?php

namespace Tests\Feature;

use App\Models\Collection;
use App\Models\Dashboard;
use App\Models\DashboardSubscription;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\NotificationChannel;
use App\Models\Organization;
use App\Models\SqlSnippet;
use App\Models\User;
use App\Models\Widget;
use App\Models\WidgetAlert;
use App\Services\Widgets\WidgetWriter;
use App\Support\TenantContext;
use Carbon\CarbonImmutable;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Laravel\Sanctum\Sanctum;
use Tests\TestCase;

/**
 * The trash end to end: the listing (scoping, filtering, attribution), the
 * restore semantics of each type, permanent delete, and the retention sweep.
 *
 * The fixtures go through the REAL delete paths (the HTTP endpoints and
 * WidgetWriter) rather than calling `$model->delete()` directly, because the
 * interesting behaviour is precisely what those paths do on the way out — the
 * widget pruned from every draft, the collection that uncollects its items,
 * the access grants purged with the connector. A test that soft-deleted the
 * rows by hand would assert a restore that never has to repair anything.
 */
class TrashTest extends TestCase
{
    use RefreshDatabase;

    private DataSource $dataSource;

    protected function setUp(): void
    {
        parent::setUp();

        $this->actingAsOrgUser('owner');

        $this->dataSource = DataSource::create([
            'name' => 'Sales DB',
            'engine' => 'sqlite',
            'database' => '/tmp/does-not-need-to-exist.sqlite',
        ]);
    }

    private function widget(string $name = 'Revenue'): Widget
    {
        return Widget::create([
            'data_source_id' => $this->dataSource->id,
            'kind' => 'sql',
            'name' => $name,
            'spec' => [
                'sql' => 'SELECT 1 AS one',
                'params' => [],
                'map' => ['labelCol' => 'one', 'valueCol' => 'one'],
                'display' => ['type' => 'table'],
            ],
        ]);
    }

    private function dashboardWith(Widget ...$widgets): Dashboard
    {
        return Dashboard::create([
            'name' => 'Executive',
            'slug' => 'executive-'.fake()->unique()->lexify('????'),
            'layout_json' => array_map(
                fn (Widget $widget, int $index) => [
                    'widget' => $widget->ulid, 'x' => 0, 'y' => $index, 'w' => 12, 'h' => 4,
                ],
                $widgets,
                array_keys($widgets),
            ),
        ]);
    }

    // ---------------------------------------------------------------- listing

    public function test_listing_groups_every_type_and_reports_who_deleted_it(): void
    {
        $widget = $this->widget();
        $snippet = SqlSnippet::create(['name' => 'Last 30 days', 'sql' => 'WHERE 1 = 1']);

        $this->deleteJson("/api/v1/widgets/{$widget->ulid}")->assertNoContent();
        $this->deleteJson("/api/v1/snippets/{$snippet->ulid}")->assertNoContent();

        $response = $this->getJson('/api/v1/trash')->assertOk();

        $this->assertSame(2, $response->json('meta.total'));
        $this->assertSame(30, $response->json('meta.retentionDays'));
        $this->assertContains('dashboard', $response->json('meta.types'));

        $types = collect($response->json('data'))->pluck('type')->all();
        $this->assertEqualsCanonicalizing(['widget', 'snippet'], $types);

        $row = collect($response->json('data'))->firstWhere('type', 'widget');
        $this->assertSame('Revenue', $row['name']);
        $this->assertSame($this->user->ulid, $row['deletedBy']['ulid']);
        $this->assertNotNull($row['deletedAt']);
        // deletedAt + retention window, so the studio can count down per row.
        $this->assertNotNull($row['expiresAt']);
        $this->assertTrue(
            CarbonImmutable::parse($row['expiresAt'])->greaterThan(CarbonImmutable::parse($row['deletedAt'])),
        );
    }

    public function test_listing_filters_by_type_and_searches_by_name(): void
    {
        $widget = $this->widget('Revenue by country');
        $other = $this->widget('Churn');
        $snippet = SqlSnippet::create(['name' => 'Last 30 days', 'sql' => 'WHERE 1 = 1']);

        $this->deleteJson("/api/v1/widgets/{$widget->ulid}");
        $this->deleteJson("/api/v1/widgets/{$other->ulid}");
        $this->deleteJson("/api/v1/snippets/{$snippet->ulid}");

        $this->getJson('/api/v1/trash?type=snippet')
            ->assertOk()
            ->assertJsonPath('meta.total', 1)
            ->assertJsonPath('data.0.type', 'snippet');

        $this->getJson('/api/v1/trash?search=Revenue')
            ->assertOk()
            ->assertJsonPath('meta.total', 1)
            ->assertJsonPath('data.0.name', 'Revenue by country');

        $this->getJson('/api/v1/trash?type=nonsense')->assertStatus(422);
    }

    public function test_listing_paginates(): void
    {
        foreach (range(1, 5) as $index) {
            $widget = $this->widget("Widget {$index}");
            $this->deleteJson("/api/v1/widgets/{$widget->ulid}");
        }

        $page = $this->getJson('/api/v1/trash?perPage=2')->assertOk();

        $this->assertCount(2, $page->json('data'));
        $this->assertSame(5, $page->json('meta.total'));
        $this->assertSame(2, $page->json('meta.perPage'));

        $second = $this->getJson('/api/v1/trash?perPage=2&page=2')->assertOk();
        $this->assertCount(2, $second->json('data'));
        $this->assertNotEquals(
            collect($page->json('data'))->pluck('ulid')->all(),
            collect($second->json('data'))->pluck('ulid')->all(),
        );
    }

    public function test_trash_never_crosses_tenants(): void
    {
        $widget = $this->widget();
        $this->deleteJson("/api/v1/widgets/{$widget->ulid}");

        $other = Organization::create(['name' => 'Other', 'slug' => 'other-'.fake()->unique()->lexify('????')]);
        $this->actingAsOrgUser('owner', $other);

        $this->getJson('/api/v1/trash')->assertOk()->assertJsonPath('meta.total', 0);
        $this->postJson("/api/v1/trash/widget/{$widget->ulid}/restore")->assertNotFound();
    }

    public function test_restricted_connector_is_admin_only_in_the_trash(): void
    {
        $this->dataSource->restricted = true;
        $this->dataSource->save();

        $this->deleteJson("/api/v1/datasources/{$this->dataSource->ulid}")->assertNoContent();

        // The owner who deleted it still sees it.
        $this->getJson('/api/v1/trash?type=datasource')->assertOk()->assertJsonPath('meta.total', 1);

        $viewer = $this->memberOfCurrentOrganization('editor');
        Sanctum::actingAs($viewer);

        // The grants were purged with the delete — an editor cannot prove
        // access any more, so the row is simply absent (never a 403).
        $this->getJson('/api/v1/trash?type=datasource')->assertOk()->assertJsonPath('meta.total', 0);
        $this->postJson("/api/v1/trash/datasource/{$this->dataSource->ulid}/restore")->assertNotFound();
    }

    public function test_editor_cannot_restore_a_type_only_admins_may_delete(): void
    {
        $dashboard = $this->dashboardWith();
        $this->deleteJson("/api/v1/dashboards/{$dashboard->ulid}")->assertNoContent();

        $editor = $this->memberOfCurrentOrganization('editor');
        Sanctum::actingAs($editor);

        // Visible (an editor could see the dashboard before)…
        $this->getJson('/api/v1/trash?type=dashboard')->assertOk()->assertJsonPath('meta.total', 1);

        // …but restoring mirrors the DELETE endpoint's own admin gate.
        $this->postJson("/api/v1/trash/dashboard/{$dashboard->ulid}/restore")
            ->assertStatus(403)
            ->assertJsonPath('error.code', 'auth.forbidden');
    }

    // ---------------------------------------------------------------- restore

    public function test_restoring_a_widget_reports_that_it_must_be_re_added(): void
    {
        $widget = $this->widget();
        $dashboard = $this->dashboardWith($widget);

        // The real delete path prunes the widget out of every draft.
        app(WidgetWriter::class)->delete($widget);
        $this->assertSame([], $dashboard->fresh()->widgetUlids());

        $response = $this->postJson("/api/v1/trash/widget/{$widget->ulid}/restore")->assertOk();

        $this->assertNull(Widget::withTrashed()->find($widget->id)->deleted_at);
        $this->assertSame('widget.reattach', $response->json('data.notes.0.key'));
        // The reference really is gone — the note is not cosmetic.
        $this->assertSame([], $dashboard->fresh()->widgetUlids());
    }

    public function test_restoring_a_widget_still_referenced_reports_where_it_returns(): void
    {
        $widget = $this->widget();
        $dashboard = $this->dashboardWith($widget);

        // A soft delete that did NOT prune (e.g. a cascade elsewhere): the
        // draft still points at the widget, so the restore really does put the
        // cell back and the studio must say so instead of "re-add it".
        $widget->delete();

        $response = $this->postJson("/api/v1/trash/widget/{$widget->ulid}/restore")->assertOk();

        $this->assertSame('widget.returns', $response->json('data.notes.0.key'));
        $this->assertSame(1, $response->json('data.notes.0.count'));
        $this->assertSame([$widget->ulid], $dashboard->fresh()->widgetUlids());
    }

    public function test_restoring_a_dataset_reenables_its_widgets(): void
    {
        $dataset = Dataset::create([
            'data_source_id' => $this->dataSource->id,
            'name' => 'Orders',
            'slug' => 'orders',
            'definition' => ['tables' => [], 'fields' => []],
        ]);

        $widget = $this->widget();
        $widget->dataset_id = $dataset->id;
        $widget->save();

        $this->deleteJson("/api/v1/datasets/{$dataset->ulid}")->assertNoContent();

        // The widget keeps its pointer across a soft delete…
        $this->assertSame($dataset->id, $widget->fresh()->dataset_id);

        $response = $this->postJson("/api/v1/trash/dataset/{$dataset->ulid}/restore")->assertOk();

        $this->assertNull($dataset->fresh()->deleted_at);
        $this->assertSame('dataset.reenabled', $response->json('data.notes.0.key'));
        $this->assertSame(1, $response->json('data.notes.0.count'));
    }

    public function test_restoring_a_collection_says_it_comes_back_empty(): void
    {
        $collection = Collection::create(['name' => 'Finance', 'slug' => 'finance']);
        $dashboard = $this->dashboardWith();
        $dashboard->collection_id = $collection->id;
        $dashboard->save();

        $this->deleteJson("/api/v1/collections/{$collection->ulid}")->assertNoContent();
        $this->assertNull($dashboard->fresh()->collection_id);

        $response = $this->postJson("/api/v1/trash/collection/{$collection->ulid}/restore")->assertOk();

        $this->assertSame('collection.uncollected', $response->json('data.notes.0.key'));
        $this->assertNull($dashboard->fresh()->collection_id);
    }

    public function test_restoring_a_dashboard_reports_widgets_still_in_the_trash(): void
    {
        $widget = $this->widget();
        $dashboard = $this->dashboardWith($widget);

        $this->deleteJson("/api/v1/dashboards/{$dashboard->ulid}")->assertNoContent();
        $widget->delete();

        $response = $this->postJson("/api/v1/trash/dashboard/{$dashboard->ulid}/restore")->assertOk();

        $this->assertSame('dashboard.trashedWidgets', $response->json('data.notes.0.key'));
        $this->assertSame(1, $response->json('data.notes.0.count'));
    }

    public function test_an_alert_cannot_be_restored_while_its_widget_is_trashed(): void
    {
        $widget = $this->widget();
        $alert = WidgetAlert::create([
            'widget_id' => $widget->id,
            'metric_path' => 'revenue',
            'operator' => 'gt',
            'threshold' => 100,
            'recipients' => ['ops@example.com'],
        ]);

        $alert->delete();
        $widget->delete();

        $this->postJson("/api/v1/trash/alert/{$alert->ulid}/restore")
            ->assertStatus(409)
            ->assertJsonPath('error.code', 'trash.restore_blocked');

        $this->postJson("/api/v1/trash/widget/{$widget->ulid}/restore")->assertOk();
        $this->postJson("/api/v1/trash/alert/{$alert->ulid}/restore")->assertOk();

        $this->assertNull($alert->fresh()->deleted_at);
    }

    public function test_a_subscription_borrows_its_dashboard_name_in_the_listing(): void
    {
        $dashboard = $this->dashboardWith();
        $subscription = DashboardSubscription::create([
            'dashboard_id' => $dashboard->id,
            'recipients' => ['cfo@example.com'],
            'schedule_kind' => 'daily',
            'hour' => 8,
            'timezone' => 'UTC',
        ]);

        $subscription->delete();

        $this->getJson('/api/v1/trash?type=subscription')
            ->assertOk()
            ->assertJsonPath('data.0.name', 'Executive');
    }

    public function test_a_notification_channel_is_restorable_and_says_what_it_lost(): void
    {
        $channel = NotificationChannel::create([
            'type' => 'slack',
            'name' => 'Ops',
            'config' => ['url' => 'https://hooks.slack.com/services/T000/B000/abcdefghijklmnop'],
        ]);

        $dashboard = $this->dashboardWith();
        $subscription = DashboardSubscription::create([
            'dashboard_id' => $dashboard->id,
            'recipients' => ['ana@example.com'],
            'schedule_kind' => 'daily', 'hour' => 8, 'timezone' => 'UTC', 'enabled' => true,
        ]);
        $subscription->channels()->sync([$channel->id]);

        $this->deleteJson("/api/v1/notification-channels/{$channel->ulid}")->assertNoContent();

        // A channel carries a credential the product never shows back, so it
        // belongs in the trash rather than lingering invisibly for 30 days.
        $row = collect($this->getJson('/api/v1/trash')->assertOk()->json('data'))
            ->firstWhere('type', 'channel');

        $this->assertNotNull($row);
        $this->assertSame('Ops', $row['name']);
        $this->assertSame($this->user->ulid, $row['deletedBy']['ulid']);
        $this->assertSame([['key' => 'channel.detached']], $row['impact']);

        $this->postJson("/api/v1/trash/channel/{$channel->ulid}/restore")
            ->assertOk()
            ->assertJsonPath('data.name', 'Ops')
            ->assertJsonPath('data.notes', [['key' => 'channel.detached']]);

        // Back in the picker with its URL intact…
        $this->getJson('/api/v1/notification-channels')->assertOk()->assertJsonCount(1, 'data');
        $this->assertSame(
            'https://hooks.slack.com/services/T000/B000/abcdefghijklmnop',
            NotificationChannel::query()->whereKey($channel->id)->firstOrFail()->url(),
        );
        // …and wired to nothing, which is exactly what the note warned about:
        // a digest must never silently regain a destination someone removed.
        $this->assertSame([], $subscription->fresh()->channels()->pluck('ulid')->all());
    }

    public function test_an_editor_cannot_restore_a_notification_channel(): void
    {
        $channel = NotificationChannel::create([
            'type' => 'email', 'name' => 'Diretoria',
            'config' => ['recipients' => ['ana@example.com']],
        ]);
        $this->deleteJson("/api/v1/notification-channels/{$channel->ulid}")->assertNoContent();

        Sanctum::actingAs($this->memberOfCurrentOrganization('editor'));

        // Deleting one is admin-only, so restoring one must be too.
        $this->postJson("/api/v1/trash/channel/{$channel->ulid}/restore")
            ->assertStatus(403)
            ->assertJsonPath('error.code', 'auth.forbidden');
    }

    public function test_the_sweep_destroys_an_expired_notification_channel(): void
    {
        $channel = NotificationChannel::create([
            'type' => 'email', 'name' => 'Diretoria',
            'config' => ['recipients' => ['ana@example.com']],
        ]);
        $this->deleteJson("/api/v1/notification-channels/{$channel->ulid}")->assertNoContent();

        NotificationChannel::withTrashed()->whereKey($channel->id)
            ->update(['deleted_at' => CarbonImmutable::now()->subDays(40)]);

        $this->artisan('mad-dash:prune-trash')->assertExitCode(0);

        // The encrypted webhook config goes with it — the window is what makes
        // "deleted" eventually mean deleted for a credential too.
        $this->assertNull(NotificationChannel::withTrashed()->find($channel->id));
    }

    public function test_restore_clears_the_deleted_by_attribution(): void
    {
        $snippet = SqlSnippet::create(['name' => 'Last 30 days', 'sql' => 'WHERE 1 = 1']);
        $this->deleteJson("/api/v1/snippets/{$snippet->ulid}")->assertNoContent();

        $this->assertSame($this->user->id, SqlSnippet::withTrashed()->find($snippet->id)->deleted_by);

        $this->postJson("/api/v1/trash/snippet/{$snippet->ulid}/restore")->assertOk();

        $restored = SqlSnippet::find($snippet->id);
        $this->assertNotNull($restored);
        $this->assertNull($restored->deleted_by);
    }

    // ------------------------------------------------------- permanent delete

    public function test_permanent_delete_is_admin_only_and_irreversible(): void
    {
        $widget = $this->widget();
        $this->deleteJson("/api/v1/widgets/{$widget->ulid}")->assertNoContent();

        $editor = $this->memberOfCurrentOrganization('editor');
        Sanctum::actingAs($editor);

        $this->deleteJson("/api/v1/trash/widget/{$widget->ulid}")
            ->assertStatus(403)
            ->assertJsonPath('error.code', 'auth.forbidden');

        Sanctum::actingAs($this->user);
        $this->deleteJson("/api/v1/trash/widget/{$widget->ulid}")->assertNoContent();

        $this->assertNull(Widget::withTrashed()->find($widget->id));
        $this->getJson('/api/v1/trash')->assertOk()->assertJsonPath('meta.total', 0);
    }

    // -------------------------------------------------------------- retention

    public function test_prune_command_respects_the_retention_window(): void
    {
        $recent = $this->widget('Recent');
        $old = $this->widget('Old');

        $recent->delete();
        $old->delete();

        // Backdate one deletion past the window without touching the other.
        Widget::withTrashed()->whereKey($old->id)->update([
            'deleted_at' => CarbonImmutable::now()->subDays(40),
        ]);

        $this->artisan('mad-dash:prune-trash', ['--dry-run' => true])
            ->expectsOutputToContain('Would destroy 1')
            ->assertExitCode(0);

        // A dry run destroys nothing.
        $this->assertNotNull(Widget::withTrashed()->find($old->id));

        $this->artisan('mad-dash:prune-trash')->assertExitCode(0);

        $this->assertNull(Widget::withTrashed()->find($old->id));
        $this->assertNotNull(Widget::withTrashed()->find($recent->id));
    }

    public function test_prune_honours_an_explicit_window_and_sweeps_every_organization(): void
    {
        $mine = $this->widget('Mine');
        $mine->delete();

        $other = Organization::create(['name' => 'Other', 'slug' => 'other-'.fake()->unique()->lexify('????')]);
        app(TenantContext::class)->set($other);
        $theirSource = DataSource::create([
            'name' => 'Theirs', 'engine' => 'sqlite', 'database' => '/tmp/theirs.sqlite',
        ]);
        $theirs = Widget::create([
            'data_source_id' => $theirSource->id,
            'kind' => 'sql',
            'name' => 'Theirs',
            'spec' => ['sql' => 'SELECT 1 AS one', 'params' => [], 'map' => [], 'display' => ['type' => 'table']],
        ]);
        $theirs->delete();
        app(TenantContext::class)->set($this->organization);

        Widget::withTrashed()->withoutGlobalScope('organization')
            ->whereIn('id', [$mine->id, $theirs->id])
            ->update(['deleted_at' => CarbonImmutable::now()->subDays(3)]);

        // Nothing is two days old yet…
        $this->artisan('mad-dash:prune-trash', ['--days' => 5])->assertExitCode(0);
        $this->assertNotNull(Widget::withTrashed()->find($mine->id));

        // …and a two-day window takes both tenants' rows.
        $this->artisan('mad-dash:prune-trash', ['--days' => 2])->assertExitCode(0);

        $this->assertNull(Widget::withTrashed()->find($mine->id));
        $this->assertNull(
            Widget::withTrashed()->withoutGlobalScope('organization')->find($theirs->id),
        );
    }

    public function test_prune_rejects_a_zero_day_window(): void
    {
        $this->artisan('mad-dash:prune-trash', ['--days' => 0])->assertExitCode(1);
    }

    /** A second member of the organization the test is currently acting in. */
    private function memberOfCurrentOrganization(string $role): User
    {
        $user = User::factory()->create(['current_organization_id' => $this->organization->id]);
        $this->organization->users()->attach($user->id, ['role' => $role, 'joined_at' => now()]);

        return $user;
    }
}
