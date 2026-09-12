<?php

namespace Tests\Feature;

use App\Models\AccessGrant;
use App\Models\Collection;
use App\Models\Dashboard;
use App\Models\DashboardSubscription;
use App\Models\Dataset;
use App\Models\Organization;
use App\Models\User;
use App\Models\Widget;
use App\Models\WidgetAlert;
use App\Services\Auth\Deprovisioner;
use Carbon\CarbonImmutable;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Queue;
use Laravel\Sanctum\Sanctum;
use Tests\ClientDatabaseTestCase;

class OperationalMonitoringTest extends ClientDatabaseTestCase
{
    private User $owner;

    protected function setUp(): void
    {
        parent::setUp();
        $this->owner = $this->actingAsOrgUser();
    }

    private function member(): User
    {
        $user = User::factory()->create(['current_organization_id' => $this->organization->id]);
        $this->organization->users()->attach($user->id, ['role' => 'viewer']);

        return $user;
    }

    private function grant(User $user, bool $enabled = true): void
    {
        $this->putJson("/api/v1/organizations/members/{$user->ulid}/operational-monitoring", ['enabled' => $enabled])
            ->assertOk()->assertJsonPath('data.operationalMonitoring', $enabled);
    }

    public function test_even_owners_opt_in_and_delegation_exposes_only_aggregate_metadata(): void
    {
        $this->getJson('/api/v1/operations/organizations')->assertOk()->assertJsonPath('data', []);
        $member = $this->member();
        $this->dataSource(['name' => 'Private customer source', 'status' => 'offline', 'password' => 'secret']);
        $this->grant($member);
        Sanctum::actingAs($member);
        $response = $this->getJson('/api/v1/operations/organizations')->assertOk()
            ->assertJsonCount(1, 'data')->assertJsonPath('data.0.connections.failed', 1)
            ->assertJsonPath('data.0.status', 'attention');
        $this->assertStringNotContainsString('Private customer source', $response->getContent());
        $this->assertStringNotContainsString('secret', $response->getContent());
        $this->assertStringNotContainsString('password', $response->getContent());
        $this->assertSame('viewer', $member->roleIn($this->organization));
    }

    public function test_members_cannot_self_grant_and_foreign_or_inactive_targets_are_rejected(): void
    {
        $member = $this->member();
        Sanctum::actingAs($member);
        $this->putJson("/api/v1/organizations/members/{$member->ulid}/operational-monitoring", ['enabled' => true])->assertForbidden();
        Sanctum::actingAs($this->owner);
        $foreign = User::factory()->create();
        $this->putJson("/api/v1/organizations/members/{$foreign->ulid}/operational-monitoring", ['enabled' => true])->assertNotFound();
        $this->organization->users()->updateExistingPivot($member->id, ['deactivated_at' => now()]);
        $this->putJson("/api/v1/organizations/members/{$member->ulid}/operational-monitoring", ['enabled' => true])->assertNotFound();
    }

    public function test_revocation_and_deprovisioning_remove_the_organization_without_reactivation_restoring_the_grant(): void
    {
        $member = $this->member();
        $this->grant($member);
        $this->grant($member, false);
        Sanctum::actingAs($member);
        $this->getJson('/api/v1/operations/organizations')->assertJsonPath('data', []);
        Sanctum::actingAs($this->owner);
        $this->grant($member);
        app(Deprovisioner::class)->deactivate($this->organization, $member);
        app(Deprovisioner::class)->reactivate($this->organization, $member);
        Sanctum::actingAs($member->fresh());
        $this->getJson('/api/v1/operations/organizations')->assertJsonPath('data', []);
        $this->assertDatabaseHas('organization_user', ['user_id' => $member->id, 'operational_monitoring' => false, 'monitoring_granted_at' => null]);
    }

    public function test_organization_ids_in_headers_and_search_do_not_expand_monitoring_access(): void
    {
        $other = Organization::create(['name' => 'Private organization', 'slug' => 'private-org']);
        $this->owner->organizations()->attach($other->id, ['role' => 'owner']);
        $this->grant($this->owner);
        $this->getJson('/api/v1/operations/organizations', ['X-Organization' => $other->ulid])
            ->assertJsonCount(1, 'data')->assertJsonPath('data.0.ulid', $this->organization->ulid);
        $this->getJson('/api/v1/operations/organizations?search=Private')->assertJsonPath('data', []);
        $this->getJson('/api/v1/operations/organizations?search=%25')->assertJsonPath('data', []);
    }

    public function test_no_measurements_and_old_successful_connection_checks_are_not_reported_as_healthy(): void
    {
        $this->grant($this->owner);
        $this->getJson('/api/v1/operations/organizations')->assertJsonPath('data.0.status', 'unverified');
        $source = $this->dataSource(['status' => 'online', 'last_checked_at' => now()->subDays(2)]);
        $this->getJson('/api/v1/operations/organizations')->assertJsonPath('data.0.connections.unverified', 1);
        $source->update(['last_checked_at' => now()]);
        $this->getJson('/api/v1/operations/organizations')->assertJsonPath('data.0.status', 'recorded_ok');
    }

    public function test_deleted_organizations_and_inactive_accounts_cannot_monitor(): void
    {
        $this->grant($this->owner);
        $this->organization->delete();
        $this->getJson('/api/v1/operations/organizations')->assertJsonPath('data', []);
        $this->owner->forceFill(['deactivated_at' => now()])->save();
        $this->getJson('/api/v1/operations/organizations')->assertUnauthorized();
    }

    public function test_membership_removal_does_not_preserve_monitoring_when_readded(): void
    {
        $member = $this->member();
        $this->grant($member);
        $this->deleteJson("/api/v1/organizations/members/{$member->ulid}")->assertNoContent();
        $this->postJson('/api/v1/organizations/members', ['email' => $member->email, 'role' => 'viewer'])->assertCreated();
        $this->assertFalse((bool) DB::table('organization_user')->where('user_id', $member->id)->value('operational_monitoring'));
    }

    public function test_stale_local_updates_and_latest_delivery_attempts_are_counted_without_readings(): void
    {
        $source = $this->dataSource();
        $dataset = Dataset::create(['name' => 'Private model', 'slug' => 'private-model', 'data_source_id' => $source->id, 'definition' => []]);
        $dataset->forceFill(['materialization' => ['mode' => 'table', 'status' => 'ok', 'last_run_at' => now()->subDays(2)->toIso8601String(), 'last_row_count' => 999999]])->save();
        $widget = Widget::create(['name' => 'Secret reading', 'kind' => 'sql', 'data_source_id' => $source->id, 'spec' => ['sql' => 'SELECT 98765']]);
        $alert = WidgetAlert::create(['widget_id' => $widget->id, 'metric_path' => 'private_amount', 'threshold' => 98765, 'operator' => 'gt', 'enabled' => true, 'recipients' => []]);
        $alert->forceFill(['last_evaluation' => ['status' => 'failed', 'reason' => 'query', 'startedAt' => now()->toIso8601String()]])->save();
        $dashboard = Dashboard::create(['name' => 'Private board', 'slug' => 'private-board', 'layout_json' => []]);
        $report = DashboardSubscription::create(['dashboard_id' => $dashboard->id, 'schedule_kind' => 'daily', 'hour' => 8, 'timezone' => 'UTC', 'enabled' => true, 'recipients' => []]);
        $report->forceFill(['last_delivery' => ['status' => 'partial', 'accepted' => 1, 'failed' => 1]])->save();
        $this->grant($this->owner);
        $response = $this->getJson('/api/v1/operations/organizations')->assertOk()
            ->assertJsonPath('data.0.localUpdates.stale', 1)->assertJsonPath('data.0.alerts.needsReview', 1)
            ->assertJsonPath('data.0.reports.needsReview', 1)->assertJsonPath('data.0.issues', 3);
        foreach (['Private model', 'private_amount', '98765', '999999', 'SELECT'] as $private) {
            $this->assertStringNotContainsString($private, $response->getContent());
        }
        $report->update(['enabled' => false]);
        $alert->forceFill(['last_evaluation' => ['status' => 'started', 'startedAt' => now()->subMinutes(16)->toIso8601String()]])->save();
        $this->getJson('/api/v1/operations/organizations')->assertJsonPath('data.0.reports.total', 0)->assertJsonPath('data.0.alerts.needsReview', 1);
        $alert->forceFill(['last_evaluation' => ['status' => 'started', 'startedAt' => now()->toIso8601String()]])->save();
        $this->getJson('/api/v1/operations/organizations')->assertJsonPath('data.0.alerts.running', 1)->assertJsonPath('data.0.alerts.needsReview', 0);
        $widget->delete();
        $this->getJson('/api/v1/operations/organizations')->assertJsonPath('data.0.alerts.total', 0);
    }

    public function test_tab_scoped_membership_does_not_change_the_account_default_or_other_requests(): void
    {
        $other = Organization::create(['name' => 'Second client', 'slug' => 'second-client']);
        $this->owner->organizations()->attach($other->id, ['role' => 'viewer']);
        $response = $this->getJson('/api/v1/auth/me', ['X-Organization' => $other->ulid])->assertOk();
        $current = collect($response->json('data.organizations'))->firstWhere('current', true);
        $this->assertSame($other->ulid, $current['ulid']);
        $this->assertSame('viewer', $current['role']);
        $this->assertSame($this->organization->id, $this->owner->fresh()->current_organization_id);
        $current = collect($this->getJson('/api/v1/auth/me')->json('data.organizations'))->firstWhere('current', true);
        $this->assertSame($this->organization->ulid, $current['ulid']);
        $this->owner->organizations()->updateExistingPivot($other->id, ['deactivated_at' => now()]);
        $this->getJson('/api/v1/auth/me', ['X-Organization' => $other->ulid])->assertNotFound();
        $this->postJson('/api/v1/organizations/switch', ['organization' => $other->ulid])->assertNotFound();
    }

    public function test_missed_routines_appear_in_both_portfolio_and_diagnostics_without_running_jobs(): void
    {
        $this->travelTo(CarbonImmutable::parse('2026-09-09T12:31:00Z'));
        Queue::fake();
        $this->grant($this->owner);
        $source = $this->dataSource();
        $widget = Widget::create(['name' => 'Overdue alert', 'kind' => 'sql', 'data_source_id' => $source->id, 'spec' => []]);
        $alert = WidgetAlert::create(['widget_id' => $widget->id, 'metric_path' => 'amount', 'threshold' => 100, 'operator' => 'gt', 'enabled' => true, 'recipients' => []]);
        $alert->forceFill(['last_evaluation' => ['status' => 'quiet', 'finishedAt' => '2026-09-09T11:00:00Z']])->save();
        $dashboard = Dashboard::create(['name' => 'Overdue report', 'slug' => 'overdue-report', 'layout_json' => []]);
        $report = DashboardSubscription::create(['dashboard_id' => $dashboard->id, 'schedule_kind' => 'daily', 'hour' => 9, 'timezone' => 'America/Sao_Paulo', 'enabled' => true, 'recipients' => []]);
        $report->timestamps = false;
        $report->forceFill(['created_at' => '2026-09-08 00:00:00', 'updated_at' => '2026-09-08 12:10:00',
            'last_sent_at' => '2026-09-08 12:10:00', 'last_delivery' => ['status' => 'accepted', 'finishedAt' => '2026-09-08T12:10:00Z']])->save();
        $base = '/api/v1/organizations/current/operational-diagnostics?category=';
        $this->getJson('/api/v1/operations/organizations')->assertJsonPath('data.0.alerts.needsReview', 1)->assertJsonPath('data.0.reports.needsReview', 1);
        $this->getJson($base.'alerts')->assertJsonPath('data.0.code', 'alert_overdue')->assertJsonPath('data.0.checkedAt', '2026-09-09T11:00:00+00:00');
        $this->getJson($base.'reports')->assertJsonPath('data.0.code', 'report_overdue');

        $alert->forceFill(['last_triggered_at' => now()->subMinutes(90), 'cooldown_minutes' => 120])->save();
        $this->getJson('/api/v1/operations/organizations')->assertJsonPath('data.0.alerts.needsReview', 0);
        $this->getJson($base.'alerts&state=recorded_ok')->assertJsonPath('data.0.code', 'delivery_quiet');
        $alert->forceFill(['last_triggered_at' => null])->save();

        // Aggregate authorization must not undo the existing row-security redaction.
        $source->forceFill(['row_security_enabled' => true])->save();
        $this->getJson($base.'alerts&state=all')->assertJsonPath('data.0.code', 'delivery_unverified')->assertJsonPath('data.0.checkedAt', null);
        $this->getJson($base.'reports&state=all')->assertJsonPath('data.0.code', 'delivery_unverified')->assertJsonPath('data.0.checkedAt', null);
        $this->getJson('/api/v1/operations/organizations')->assertJsonPath('data.0.alerts.needsReview', 1)->assertJsonPath('data.0.reports.needsReview', 1);
        $source->forceFill(['row_security_enabled' => false])->save();

        $alert->forceFill(['last_evaluation' => ['status' => 'quiet', 'finishedAt' => now()->toIso8601String()]])->save();
        $report->forceFill(['last_sent_at' => now(), 'updated_at' => now(), 'last_delivery' => ['status' => 'accepted', 'finishedAt' => now()->toIso8601String()]])->save();
        $this->getJson('/api/v1/operations/organizations')->assertJsonPath('data.0.alerts.needsReview', 0)->assertJsonPath('data.0.reports.needsReview', 0);
        $this->getJson($base.'alerts')->assertJsonPath('data', []);
        $this->getJson($base.'reports')->assertJsonPath('data', []);
        $alert->update(['enabled' => false]);
        $report->update(['enabled' => false]);
        $this->getJson('/api/v1/operations/organizations')->assertJsonPath('data.0.alerts.total', 0)->assertJsonPath('data.0.reports.total', 0);
        Queue::assertNothingPushed();
    }

    public function test_pagination_counts_only_explicitly_authorized_active_organizations(): void
    {
        $this->grant($this->owner);
        for ($i = 0; $i < 25; $i++) {
            $organization = Organization::create(['name' => 'Client '.$i, 'slug' => 'client-'.$i]);
            $organization->users()->attach($this->owner->id, ['role' => 'viewer', 'operational_monitoring' => true]);
        }
        $hidden = Organization::create(['name' => 'Hidden', 'slug' => 'hidden']);
        $hidden->users()->attach($this->owner->id, ['role' => 'owner']);
        $this->getJson('/api/v1/operations/organizations')->assertJsonCount(25, 'data')->assertJsonPath('meta.total', 26);
        $this->getJson('/api/v1/operations/organizations?page=2')->assertJsonCount(1, 'data')->assertJsonPath('meta.page', 2);
    }

    public function test_diagnostics_require_monitoring_and_resource_access_separately(): void
    {
        $source = $this->dataSource(['name' => 'Private connection', 'status' => 'offline', 'password' => 'never-show-this']);
        $source->forceFill(['restricted' => true])->save();
        $member = $this->member();
        $url = '/api/v1/organizations/current/operational-diagnostics?category=connections';
        $this->getJson($url)->assertNotFound();
        $this->grant($member);
        Sanctum::actingAs($member);
        $this->getJson('/api/v1/operations/organizations')->assertJsonPath('data.0.connections.failed', 1);
        $this->getJson($url)->assertOk()->assertJsonPath('data', [])->assertJsonPath('meta.total', 0);
        AccessGrant::create(['subject_type' => 'datasource', 'subject_id' => $source->id, 'user_id' => $member->id, 'permission' => 'view']);
        $response = $this->getJson($url)->assertOk()->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.name', 'Private connection')->assertJsonPath('data.0.canEdit', false)
            ->assertJsonPath('data.0.code', 'connection_failed');
        $this->assertStringNotContainsString('never-show-this', $response->getContent());
        $this->assertArrayNotHasKey('host', $response->json('data.0'));
        Sanctum::actingAs($this->owner);
        $this->grant($member, false);
        Sanctum::actingAs($member);
        $this->getJson($url)->assertNotFound();
    }

    public function test_diagnostics_paginate_filtered_visible_records_and_do_not_switch_tenants(): void
    {
        $this->grant($this->owner);
        for ($i = 0; $i < 26; $i++) {
            $this->dataSource(['name' => sprintf('Broken %02d', $i), 'status' => 'offline']);
        }
        $this->dataSource(['name' => 'Healthy', 'status' => 'online', 'last_checked_at' => now()]);
        $url = '/api/v1/organizations/current/operational-diagnostics?category=connections';
        $this->getJson($url)->assertJsonCount(25, 'data')->assertJsonPath('meta.total', 26);
        $this->getJson($url.'&page=2')->assertJsonCount(1, 'data')->assertJsonPath('data.0.name', 'Broken 25');
        $this->getJson($url.'&search=broken%2003')->assertJsonCount(1, 'data')->assertJsonPath('data.0.name', 'Broken 03');
        $this->getJson($url.'&search=%25')->assertJsonPath('meta.total', 0);
        $this->getJson($url.'&state=recorded_ok')->assertJsonCount(1, 'data')->assertJsonPath('data.0.name', 'Healthy');
        $other = Organization::create(['name' => 'Other tenant', 'slug' => 'other-diagnostic']);
        $this->getJson($url, ['X-Organization' => $other->ulid])->assertNotFound();
        $this->getJson($url)->assertJsonPath('meta.organization.ulid', $this->organization->ulid);
        $this->getJson($url.'&state=unsupported')->assertUnprocessable();
    }

    public function test_diagnostics_hide_restricted_collections_and_never_return_local_errors_or_delivery_readings(): void
    {
        $source = $this->dataSource();
        $collection = Collection::create(['name' => 'Private', 'slug' => 'private-diag']);
        $collection->forceFill(['restricted' => true])->save();
        $dataset = Dataset::create(['name' => 'Stale copy', 'slug' => 'stale-copy', 'data_source_id' => $source->id, 'definition' => []]);
        $dataset->forceFill(['materialization' => ['mode' => 'table', 'status' => 'error', 'error' => 'SECRET SQL VALUE', 'last_row_count' => 987654]])->save();
        $widget = Widget::create(['name' => 'Restricted analysis', 'kind' => 'sql', 'data_source_id' => $source->id, 'collection_id' => $collection->id, 'spec' => []]);
        $alert = WidgetAlert::create(['widget_id' => $widget->id, 'metric_path' => 'amount', 'threshold' => 100, 'operator' => 'gt', 'enabled' => true, 'recipients' => ['private@example.test']]);
        $alert->forceFill(['last_evaluation' => ['status' => 'failed', 'reason' => 'SECRET SQL VALUE', 'finishedAt' => now()->toIso8601String()]])->save();
        $dashboard = Dashboard::create(['name' => 'Restricted dashboard', 'slug' => 'restricted-diag', 'collection_id' => $collection->id, 'layout_json' => []]);
        DashboardSubscription::create(['dashboard_id' => $dashboard->id, 'schedule_kind' => 'daily', 'hour' => 8, 'timezone' => 'UTC', 'recipients' => [], 'enabled' => true]);
        $member = $this->member();
        $this->grant($member);
        Sanctum::actingAs($member);
        $base = '/api/v1/organizations/current/operational-diagnostics?state=all&category=';
        $this->getJson($base.'alerts')->assertJsonPath('data', []);
        $this->getJson($base.'reports')->assertJsonPath('data', []);
        $response = $this->getJson($base.'localUpdates')->assertJsonPath('data.0.code', 'local_failed');
        $this->assertStringNotContainsString('SECRET SQL VALUE', $response->getContent());
        $this->assertStringNotContainsString('987654', $response->getContent());
        Sanctum::actingAs($this->owner);
        $this->grant($this->owner);
        $response = $this->getJson($base.'alerts')->assertJsonPath('data.0.code', 'delivery_failed')->assertJsonPath('data.0.canEdit', true);
        $this->assertStringNotContainsString('SECRET SQL VALUE', $response->getContent());
        $this->assertStringNotContainsString('private@example.test', $response->getContent());
        $source->forceFill(['row_security_enabled' => true])->save();
        $this->getJson($base.'alerts')->assertJsonPath('data.0.code', 'delivery_unverified')->assertJsonPath('data.0.checkedAt', null);
        $this->getJson('/api/v1/operations/organizations')->assertJsonPath('data.0.alerts.needsReview', 1);
        $widget->delete();
        $this->getJson($base.'alerts')->assertJsonPath('data', []);
        $dashboard->delete();
        $this->getJson($base.'reports')->assertJsonPath('data', []);
    }
}
