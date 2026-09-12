<?php

namespace Tests\Feature;

use App\Ai\Insights\DigestNarrator;
use App\Exceptions\ApiException;
use App\Jobs\CheckWidgetAlert;
use App\Jobs\SendDashboardSubscription;
use App\Mail\DashboardSubscriptionMail;
use App\Mail\WidgetAlertMail;
use App\Models\Dashboard;
use App\Models\DashboardSubscription;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\DataSourceRowGrant;
use App\Models\DataSourceRowRule;
use App\Models\User;
use App\Models\Widget;
use App\Models\WidgetAlert;
use App\Services\Access\RowConnectionPolicy;
use App\Services\Auth\Deprovisioner;
use App\Services\Dashboards\DashboardPublisher;
use App\Services\Notifications\AttachmentBuilder;
use App\Services\Notifications\DeliveryAccess;
use App\Services\Notifications\InsightDriller;
use App\Services\Semantic\DatasetValidator;
use App\Services\Widgets\WidgetRenderer;
use App\Support\TenantContext;
use Illuminate\Database\Eloquent\ModelNotFoundException;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Mail;
use Laravel\Sanctum\Sanctum;
use Tests\ClientDatabaseTestCase;

class ScopedDeliveryTest extends ClientDatabaseTestCase
{
    private User $owner;

    private User $first;

    private User $second;

    private DataSource $source;

    private Dataset $dataset;

    private Widget $widget;

    private Dashboard $dashboard;

    private DataSourceRowRule $rule;

    protected function setUp(): void
    {
        parent::setUp();
        Mail::fake();
        Http::fake();
        $this->owner = $this->actingAsOrgUser();
        $this->first = $this->member();
        $this->second = $this->member();
        $this->seedSales();
        $this->source = $this->dataSource();
        $this->dataset = Dataset::create(['name' => 'Sales', 'slug' => 'sales', 'data_source_id' => $this->source->id,
            'definition' => ['primary' => 'o', 'tables' => [['alias' => 'o', 'name' => 'orders']], 'joins' => [],
                'fields' => [['name' => 'total', 'table' => 'o', 'column' => 'total', 'type' => 'number'],
                    ['name' => 'day', 'table' => 'o', 'column' => 'order_date', 'type' => 'date']],
                'metrics' => [['name' => 'revenue', 'agg' => 'sum', 'field' => 'total']]]]);
        $this->widget = Widget::create(['name' => 'Revenue', 'kind' => 'model', 'data_source_id' => $this->source->id,
            'dataset_id' => $this->dataset->id,
            'spec' => ['query' => ['metrics' => ['revenue']], 'params' => [],
                'map' => ['items' => [['label' => 'Revenue', 'col' => 'revenue']]], 'display' => ['type' => 'kpis']]]);
        $this->dashboard = Dashboard::create(['name' => 'Sales', 'slug' => 'sales',
            'layout_json' => ['tabs' => [['id' => 'overview', 'title' => 'Overview']],
                'items' => [['widget' => $this->widget->ulid, 'x' => 0, 'y' => 0, 'w' => 12, 'h' => 4, 'tabId' => 'overview']]],
            'filters_json' => []]);
        app(DashboardPublisher::class)->publish($this->dashboard, null, $this->owner);
        $this->dashboard->refresh();
        $this->rule = DataSourceRowRule::create(['data_source_id' => $this->source->id, 'table_name' => 'orders',
            'mode' => 'filter', 'column_name' => 'customer_id']);
        $this->grant($this->first, [1]);
        $this->grant($this->second, [2]);
        $this->source->forceFill(['row_security_enabled' => true,
            'row_security_connection_hash' => app(RowConnectionPolicy::class)->fingerprint($this->source)])->save();
    }

    private function member(): User
    {
        $user = User::factory()->create(['current_organization_id' => $this->organization->id]);
        $this->organization->users()->attach($user->id, ['role' => 'editor']);

        return $user;
    }

    private function grant(User $user, array $values): void
    {
        DataSourceRowGrant::updateOrCreate(['row_rule_id' => $this->rule->id, 'user_id' => $user->id], ['allowed_values' => $values]);
    }

    private function alert(User $user): WidgetAlert
    {
        Sanctum::actingAs($user);
        $id = $this->postJson('/api/v1/widgets/'.$this->widget->ulid.'/alerts', [
            'metricPath' => 'Revenue', 'operator' => 'gt', 'threshold' => 0, 'recipients' => ['report@example.com'],
            'cooldownMinutes' => 0, 'run_as_user_id' => $this->owner->id,
        ])->assertCreated()->json('data.ulid');

        return WidgetAlert::where('ulid', $id)->firstOrFail();
    }

    private function subscription(User $user, array $extra = []): DashboardSubscription
    {
        Sanctum::actingAs($user);
        $id = $this->postJson('/api/v1/dashboards/'.$this->dashboard->ulid.'/subscriptions', $extra + [
            'scheduleKind' => 'daily', 'hour' => 8, 'recipients' => ['report@example.com'],
            'attachments' => ['csv', 'xlsx'], 'run_as_user_id' => $this->owner->id,
        ])->assertCreated()->json('data.ulid');

        return DashboardSubscription::where('ulid', $id)->firstOrFail();
    }

    private function runJob(WidgetAlert|DashboardSubscription $record): void
    {
        $this->app['auth']->forgetGuards();
        app(TenantContext::class)->clear();
        try {
            $job = $record instanceof WidgetAlert ? new CheckWidgetAlert($record->id) : new SendDashboardSubscription($record->id);
            app()->call([$job, 'handle']);
        } finally {
            Sanctum::actingAs($this->owner);
            app(TenantContext::class)->set($this->organization);
        }
    }

    private function refused(WidgetAlert|DashboardSubscription $record): void
    {
        Mail::fake();
        try {
            $this->runJob($record);
            $this->fail('The delivery must refuse current authorization.');
        } catch (ApiException|ModelNotFoundException $exception) {
            if ($exception instanceof ApiException) {
                $this->assertSame(403, $exception->status);
            }
        }
        Mail::assertNothingSent();
    }

    public function test_alerts_run_as_the_current_editor_and_never_reuse_an_admin_reading(): void
    {
        $this->getJson('/api/v1/widgets/'.$this->widget->ulid.'/render')->assertOk();
        $a = $this->alert($this->first);
        $b = $this->alert($this->second);
        $this->assertSame($this->first->id, $a->run_as_user_id);
        $this->runJob($a);
        Mail::assertSent(WidgetAlertMail::class, fn ($mail) => (float) $mail->value === 200.5);
        Mail::fake();
        $this->runJob($b);
        Mail::assertSent(WidgetAlertMail::class, fn ($mail) => (float) $mail->value === 99.9);
        $this->grant($this->first, [3]);
        Mail::fake();
        $this->runJob($a);
        Mail::assertSent(WidgetAlertMail::class, fn ($mail) => (float) $mail->value === 300.75);
    }

    public function test_tabbed_published_subscriptions_and_attachments_use_the_saved_principal(): void
    {
        $subscription = $this->subscription($this->first);
        // A kind change in the draft cannot change the published execution.
        $this->widget->kind = 'sql';
        $this->widget->save();
        $this->runJob($subscription);
        Mail::assertSent(DashboardSubscriptionMail::class, function ($mail) {
            $this->assertCount(1, $mail->widgets);
            $this->assertStringContainsString('200.5', json_encode($mail->widgets));
            $this->assertStringNotContainsString('643.15', json_encode($mail->widgets));
            $this->assertCount(2, $mail->files);
            $csv = collect($mail->files)->first(fn ($file) => str_ends_with($file['filename'], '.csv'));
            $this->assertStringContainsString('200.5', $csv['contents']);

            return true;
        });
        $this->assertNotNull($subscription->fresh()->last_sent_at);
        Sanctum::actingAs($this->first);
        $this->assertSame('accepted', $subscription->fresh()->toApiArray()['delivery']['status']);
        Sanctum::actingAs($this->second);
        $this->assertNull($subscription->fresh()->toApiArray()['delivery']);
        Sanctum::actingAs($this->first);
        $this->grant($this->first, [3]);
        $this->assertNull($subscription->fresh()->toApiArray()['delivery']);
    }

    public function test_sql_based_models_refuse_delivery_before_any_render_or_partial_digest(): void
    {
        $alert = $this->alert($this->first);
        $subscription = $this->subscription($this->first);
        Sanctum::actingAs($this->owner);
        $definition = app(DatasetValidator::class)->validate([
            'base' => 'sql', 'sql' => 'SELECT total FROM orders',
            'fields' => [['name' => 'total', 'column' => 'total', 'type' => 'number']],
            'metrics' => [['name' => 'revenue', 'agg' => 'sum', 'field' => 'total']],
        ], 'sqlite');
        $this->dataset->update(['definition' => $definition]);
        app(DashboardPublisher::class)->publish($this->dashboard, null, $this->owner);
        // The ordinary renderer also denies SQL bases. Preflight must deny
        // the whole delivery before the job can turn that error into a row.
        $this->mock(WidgetRenderer::class)->shouldNotReceive('render');
        $this->refused($alert);
        $this->refused($subscription);
    }

    public function test_changing_destinations_transfers_execution_without_rewriting_creator_history(): void
    {
        $alert = $this->alert($this->owner);
        $subscription = $this->subscription($this->owner);
        Sanctum::actingAs($this->first);
        $this->patchJson('/api/v1/widgets/'.$this->widget->ulid.'/alerts/'.$alert->ulid,
            ['recipients' => ['changed@example.com']])->assertOk();
        $this->patchJson('/api/v1/dashboards/'.$this->dashboard->ulid.'/subscriptions/'.$subscription->ulid,
            ['recipients' => ['changed@example.com']])->assertOk();
        foreach ([$alert, $subscription] as $record) {
            $this->assertSame($this->owner->id, $record->fresh()->created_by);
            $this->assertSame($this->first->id, $record->fresh()->run_as_user_id);
            $this->runJob($record);
        }
        Mail::assertSent(WidgetAlertMail::class, fn ($mail) => $mail->hasTo('changed@example.com') && (float) $mail->value === 200.5);
    }

    public function test_offboarding_role_loss_and_deleted_execution_identity_stop_delivery(): void
    {
        $alert = $this->alert($this->first);
        $subscription = $this->subscription($this->first);
        app(Deprovisioner::class)->deactivate($this->organization, $this->first);
        $this->assertTrue($alert->fresh()->toApiArray()['needsAccessReview']);
        $this->assertTrue($subscription->fresh()->toApiArray()['needsAccessReview']);
        $this->refused($alert);
        $this->refused($subscription);
        $this->organization->users()->updateExistingPivot($this->first->id, ['deactivated_at' => null, 'role' => 'viewer']);
        $this->first->forceFill(['deactivated_at' => null])->save();
        $this->refused($alert);
        $this->first->delete();
        $this->source->forceFill(['row_security_enabled' => false])->save();
        $this->organization->forceFill(['row_security_enforced' => false])->save();
        $this->assertNull($alert->fresh()->run_as_user_id);
        $this->refused($alert);
    }

    public function test_resource_access_loss_and_unreviewed_source_changes_stop_both_jobs(): void
    {
        $alert = $this->alert($this->first);
        $subscription = $this->subscription($this->first);
        $this->source->restricted = true;
        $this->source->save();
        $this->refused($alert);
        $this->refused($subscription);
        $this->source->restricted = false;
        $this->source->username = 'changed';
        $this->source->save();
        $this->refused($alert);
        $this->refused($subscription);
    }

    public function test_scope_changes_during_attachment_build_discard_the_finished_message(): void
    {
        $subscription = $this->subscription($this->first);
        $real = app(AttachmentBuilder::class);
        $this->mock(AttachmentBuilder::class)->shouldReceive('build')->once()->andReturnUsing(function (...$args) use ($real) {
            $built = $real->build(...$args);
            $this->grant($this->first, [3]);

            return $built;
        });
        $this->refused($subscription);
        $this->assertNull($subscription->fresh()->last_sent_at);
    }

    public function test_old_readings_are_hidden_from_other_people_and_after_scope_changes(): void
    {
        $alert = $this->alert($this->first);
        $this->runJob($alert);
        $url = '/api/v1/widgets/'.$this->widget->ulid.'/alerts';
        Sanctum::actingAs($this->first);
        $this->getJson($url)->assertOk()->assertJsonPath('data.0.lastValue', 200.5)->assertJsonPath('data.0.evaluation.status', 'accepted');
        Sanctum::actingAs($this->second);
        $this->getJson($url)->assertOk()->assertJsonPath('data.0.lastValue', null)->assertJsonPath('data.0.lastTriggeredAt', null)->assertJsonPath('data.0.evaluation', null);
        Sanctum::actingAs($this->first);
        $this->grant($this->first, [3]);
        $this->getJson($url)->assertOk()->assertJsonPath('data.0.lastValue', null)->assertJsonPath('data.0.lastTriggeredAt', null)->assertJsonPath('data.0.evaluation', null);
    }

    public function test_legacy_schedules_need_resaving_under_row_security(): void
    {
        $alert = $this->alert($this->owner);
        WidgetAlert::whereKey($alert->id)->update(['run_as_user_id' => null, 'execution_bound' => false]);
        $this->refused($alert);
        Sanctum::actingAs($this->first);
        $this->patchJson('/api/v1/widgets/'.$this->widget->ulid.'/alerts/'.$alert->ulid, ['enabled' => true])->assertOk();
        $this->runJob($alert);
        Mail::assertSent(WidgetAlertMail::class, fn ($mail) => (float) $mail->value === 200.5);
    }

    public function test_invalid_channel_updates_do_not_change_destinations_or_execution_identity(): void
    {
        $alert = $this->alert($this->owner);
        $subscription = $this->subscription($this->owner);
        Sanctum::actingAs($this->first);
        $payload = ['recipients' => ['changed@example.com'], 'channels' => [str_repeat('a', 26)]];
        $this->patchJson('/api/v1/widgets/'.$this->widget->ulid.'/alerts/'.$alert->ulid, $payload)->assertNotFound();
        $this->patchJson('/api/v1/dashboards/'.$this->dashboard->ulid.'/subscriptions/'.$subscription->ulid, $payload)->assertNotFound();
        foreach ([$alert, $subscription] as $record) {
            $this->assertSame($this->owner->id, $record->fresh()->run_as_user_id);
            $this->assertSame(['report@example.com'], $record->fresh()->recipients);
        }
    }

    public function test_configuration_changes_during_build_cancel_the_old_delivery(): void
    {
        $subscription = $this->subscription($this->first);
        $this->mock(AttachmentBuilder::class)->shouldReceive('build')->once()->andReturnUsing(function () use ($subscription) {
            $subscription->fresh()->forceFill(['run_as_user_id' => $this->second->id,
                'recipients' => ['changed@example.com']])->save();

            return ['attachments' => [], 'notes' => []];
        });
        $this->refused($subscription);
        $this->assertNull($subscription->fresh()->last_sent_at);
    }

    public function test_stale_job_configuration_widget_and_publication_cannot_be_authorized_as_new_state(): void
    {
        $alert = $this->alert($this->first);
        $subscription = $this->subscription($this->first);
        $loaded = $this->widget->fresh(['dataSource', 'dataset.dataSource']);
        $oldVersion = (int) $this->dashboard->published_version_id;
        $alert->fresh()->forceFill(['threshold' => 100])->save();
        $spec = $this->widget->spec;
        $spec['query']['limit'] = 1;
        $this->widget->spec = $spec;
        $this->widget->save();
        app(DashboardPublisher::class)->publish($this->dashboard, null, $this->first);
        foreach ([
            fn () => app(DeliveryAccess::class)->capture($alert),
            fn () => app(DeliveryAccess::class)->capture($alert->fresh(), expectedWidget: $loaded),
            fn () => app(DeliveryAccess::class)->capture($subscription, expectedVersionId: $oldVersion),
        ] as $capture) {
            try {
                $capture();
                $this->fail('A stale job input must not acquire authorization for new state.');
            } catch (ApiException $exception) {
                $this->assertSame(403, $exception->status);
            }
        }
    }

    public function test_insight_rechecks_authorization_after_drilling_before_narration_or_delivery(): void
    {
        $this->alert($this->first);
        $subscription = $this->subscription($this->first, ['mode' => 'insight']);
        $this->mock(InsightDriller::class)->shouldReceive('drill')->once()->andReturnUsing(function ($version, $findings, $blocks, $filters, $context) {
            $this->assertSame($this->first->id, $context['user']->id);
            $this->assertNotEmpty($findings);
            $this->grant($this->first, [3]);

            return [];
        });
        $this->mock(DigestNarrator::class)->shouldNotReceive('narrate');
        $this->refused($subscription);
    }

    public function test_real_insight_drill_queries_keep_the_saved_principal_scope(): void
    {
        $this->widget->spec = ['query' => ['dimensions' => ['day'], 'metrics' => ['revenue']], 'params' => [],
            'map' => ['xCol' => 'day', 'series' => [['name' => 'revenue', 'col' => 'revenue']]], 'display' => ['type' => 'line']];
        $this->widget->save();
        app(DashboardPublisher::class)->publish($this->dashboard, null, $this->owner);
        $version = $this->dashboard->fresh()->publishedVersion;
        $this->app['auth']->forgetGuards();
        $context = ['user' => $this->first, 'user_id' => $this->first->id];
        $block = app(WidgetRenderer::class)->render($this->widget, [], $context)['block'];
        // Even adjustable presentation choices cannot widen the underlying
        // table policy. Both requests must retain the same two allowed rows.
        $report = app(InsightDriller::class)->drill($version,
            [['kind' => 'pop', 'widgetUlid' => $this->widget->ulid, 'metric' => 'revenue']],
            [$this->widget->ulid => ['name' => 'Revenue', 'block' => $block]],
            [['key' => 'segment', 'label' => 'Segment', 'options' => ['a', 'b']]], $context);
        $this->assertCount(1, $report);
        $this->assertCount(2, $report[0]['segments']);
        foreach ($report[0]['segments'] as $segment) {
            $this->assertEquals(80, $segment['current']);
            $this->assertEquals(120.5, $segment['baseline']);
        }
    }
}
