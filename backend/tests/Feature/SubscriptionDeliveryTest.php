<?php

namespace Tests\Feature;

use App\Exceptions\ApiException;
use App\Jobs\SendDashboardSubscription;
use App\Models\Dashboard;
use App\Models\DashboardSubscription;
use App\Models\NotificationChannel;
use App\Models\Widget;
use App\Services\Notifications\DeliveryAccess;
use App\Services\Notifications\SubscriptionDelivery;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Mail;
use Tests\ClientDatabaseTestCase;

class SubscriptionDeliveryTest extends ClientDatabaseTestCase
{
    private function subscription(array $queries = ['SELECT 12 AS orders']): DashboardSubscription
    {
        $source = $this->dataSource();
        $items = [];
        foreach ($queries as $index => $sql) {
            $widget = Widget::create(['name' => 'Report item '.$index, 'kind' => 'sql', 'data_source_id' => $source->id,
                'spec' => ['sql' => $sql, 'params' => [], 'display' => ['type' => 'table']]]);
            $items[] = ['widget' => $widget->ulid, 'x' => 0, 'y' => $index * 4, 'w' => 12, 'h' => 4];
        }
        $dashboard = Dashboard::create(['name' => 'Report health', 'slug' => 'report-health', 'layout_json' => $items]);
        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/publish")->assertOk();
        $id = $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/subscriptions", [
            'scheduleKind' => 'daily', 'hour' => 8, 'timezone' => 'UTC', 'recipients' => ['ops@example.com'],
        ])->assertCreated()->assertJsonPath('data.delivery', null)->json('data.ulid');

        return DashboardSubscription::where('ulid', $id)->firstOrFail();
    }

    private function runDelivery(DashboardSubscription $subscription): void
    {
        app()->call([new SendDashboardSubscription($subscription->id), 'handle']);
    }

    public function test_accepted_attempt_reports_real_times_counts_and_version_without_destination_or_result_data(): void
    {
        Mail::fake();
        $subscription = $this->subscription();
        $this->runDelivery($subscription);
        $state = $subscription->fresh()->toApiArray()['delivery'];
        $this->assertSame('accepted', $state['status']);
        $this->assertSame([1, 0, 0], [$state['accepted'], $state['failed'], $state['skipped']]);
        $this->assertSame([1, 0, 0, 1], [$state['renderedWidgets'], $state['unavailableWidgets'], $state['omittedWidgets'], $state['version']]);
        $this->assertNotEmpty($state['startedAt']);
        $this->assertNotEmpty($state['finishedAt']);
        $this->assertNotNull($subscription->fresh()->last_sent_at);
        foreach (['runId', 'scopeHash', 'configurationHash', 'value', 'recipients'] as $private) {
            $this->assertArrayNotHasKey($private, $state);
        }
        Mail::assertSentCount(1);
        $subscription->update(['enabled' => false]);
        $this->runDelivery($subscription);
        $this->assertSame($state, $subscription->fresh()->toApiArray()['delivery']);
        Mail::assertSentCount(1);
    }

    public function test_partial_all_failed_and_paused_channels_have_distinct_outcomes_with_the_existing_watermark(): void
    {
        Mail::fake();
        Http::fake(['https://hooks.example.com/*' => Http::response('private recipient and response', 400)]);
        $subscription = $this->subscription();
        $broken = NotificationChannel::create(['name' => 'Ops', 'type' => 'webhook', 'config' => ['url' => 'https://hooks.example.com/private-credential']]);
        $disabled = NotificationChannel::create(['name' => 'Paused', 'type' => 'email', 'enabled' => false, 'config' => ['recipients' => ['private@example.com']]]);
        $subscription->channels()->sync([$broken->id, $disabled->id]);
        $this->runDelivery($subscription);
        $state = $subscription->fresh()->toApiArray()['delivery'];
        $this->assertSame('partial', $state['status']);
        $this->assertSame([1, 1, 1], [$state['accepted'], $state['failed'], $state['skipped']]);
        $this->assertStringNotContainsString('private', json_encode($subscription->fresh()->last_delivery));
        $subscription->update(['recipients' => []]);
        $subscription->channels()->sync([$broken->id]);
        $this->runDelivery($subscription);
        $state = $subscription->fresh()->toApiArray()['delivery'];
        $this->assertSame('failed', $state['status']);
        $this->assertSame(0, $state['accepted']);
        $this->assertNotNull($subscription->fresh()->last_sent_at);
        $subscription->channels()->sync([$disabled->id]);
        $this->runDelivery($subscription);
        $state = $subscription->fresh()->toApiArray()['delivery'];
        $this->assertSame('skipped', $state['status']);
        $this->assertSame('disabled_channels', $state['reason']);
    }

    public function test_report_errors_and_limits_are_visible_even_when_transport_accepts_the_message(): void
    {
        Mail::fake();
        $subscription = $this->subscription(['SELECT 12 AS orders', 'SELECT private_column FROM missing_private_table', 'SELECT 24 AS orders']);
        config()->set('mad-dash.notifications.max_widgets', 2);
        config()->set('mad-dash.notifications.max_attachment_kb', 1);
        $subscription->update(['attachments' => ['xlsx']]);
        $this->runDelivery($subscription);
        $state = $subscription->fresh()->toApiArray()['delivery'];
        $this->assertSame('partial', $state['status']);
        $this->assertSame('content', $state['reason']);
        $this->assertSame([1, 1, 1], [$state['renderedWidgets'], $state['unavailableWidgets'], $state['omittedWidgets']]);
        $this->assertGreaterThan(0, $state['attachmentWarnings']);
        $this->assertSame(1, $state['accepted']);
        $this->assertStringNotContainsString('private', json_encode($subscription->fresh()->last_delivery));
        Mail::assertSentCount(1);
    }

    public function test_inline_transport_failure_keeps_retry_semantics_and_unknown_partial_acceptance(): void
    {
        $subscription = $this->subscription();
        Mail::shouldReceive('to')->once()->andThrow(new \RuntimeException('smtp secret ops@example.com'));
        try {
            $this->runDelivery($subscription);
            $this->fail('The worker must retain the existing retry behavior.');
        } catch (\RuntimeException) {
            $state = $subscription->fresh()->toApiArray()['delivery'];
            $this->assertSame('failed', $state['status']);
            $this->assertSame('transport', $state['reason']);
            $this->assertArrayNotHasKey('accepted', $state);
            $this->assertNull($subscription->fresh()->last_sent_at);
            $this->assertStringNotContainsString('smtp secret', json_encode($subscription->fresh()->last_delivery));
        }
    }

    public function test_completion_write_failure_keeps_known_acceptance_counts_and_its_own_reason(): void
    {
        Mail::fake();
        $subscription = $this->subscription();
        $failOnce = true;
        DashboardSubscription::updating(function ($record) use ($subscription, &$failOnce): void {
            if ($record->id === $subscription->id && $record->isDirty('last_sent_at') && $failOnce) {
                $failOnce = false;
                throw new \RuntimeException('private completion database failure');
            }
        });
        try {
            $this->runDelivery($subscription);
            $this->fail('Existing completion failure still reaches the worker retry path.');
        } catch (\RuntimeException) {
            $state = $subscription->fresh()->toApiArray()['delivery'];
            $this->assertSame('completion', $state['reason']);
            $this->assertSame('failed', $state['status']);
            $this->assertSame(1, $state['accepted']);
            $this->assertNull($subscription->fresh()->last_sent_at);
            $this->assertStringNotContainsString('private completion', json_encode($subscription->fresh()->last_delivery));
            Mail::assertSentCount(1);
        }
    }

    public function test_missing_publication_and_revoked_execution_access_are_explained_without_sending(): void
    {
        Mail::fake();
        $subscription = $this->subscription();
        $subscription->forceFill(['execution_bound' => false, 'run_as_user_id' => null])->saveQuietly();
        try {
            $this->runDelivery($subscription);
            $this->fail('Unbound execution must not send.');
        } catch (ApiException) {
            $this->assertSame('access', $subscription->fresh()->toApiArray()['delivery']['reason']);
        }
        $subscription->dashboard->forceFill(['published_version_id' => null])->save();
        $this->runDelivery($subscription);
        $state = $subscription->fresh()->toApiArray()['delivery'];
        $this->assertSame('skipped', $state['status']);
        $this->assertSame('unpublished', $state['reason']);
        Mail::assertNothingSent();
    }

    public function test_late_jobs_cannot_overwrite_newer_attempts_or_a_saved_configuration(): void
    {
        $subscription = $this->subscription();
        $health = new SubscriptionDelivery;
        $permit = app(DeliveryAccess::class)->capture($subscription);
        $old = $health->begin($subscription);
        $new = $health->begin($subscription);
        $health->finish($subscription, $new, 'accepted', $permit);
        $health->finish($subscription, $old, 'failed', $permit);
        $this->assertSame('accepted', $subscription->fresh()->toApiArray()['delivery']['status']);
        $url = "/api/v1/dashboards/{$subscription->dashboard->ulid}/subscriptions/{$subscription->ulid}";
        $this->patchJson($url, ['hour' => 9, 'delivery' => ['status' => 'accepted']])->assertOk()->assertJsonPath('data.delivery', null);
        $health->finish($subscription, $new, 'failed', $permit);
        $this->assertNull($subscription->fresh()->toApiArray()['delivery']);
    }

    public function test_queue_lock_serializes_attempts_and_status_migration_preserves_subscription_fields(): void
    {
        Mail::fake();
        $subscription = $this->subscription();
        $job = new SendDashboardSubscription($subscription->id);
        $middleware = $job->middleware()[0];
        $lock = Cache::lock($middleware->getLockKey($job), 360);
        $this->assertTrue($lock->get());
        try {
            $middleware->handle($job, fn () => $this->runDelivery($subscription));
            $this->assertNull($subscription->fresh()->last_delivery);
            Mail::assertNothingSent();
        } finally {
            $lock->release();
        }
        $middleware->handle($job, fn () => $this->runDelivery($subscription));
        $this->assertSame('accepted', $subscription->fresh()->toApiArray()['delivery']['status']);
        $before = $subscription->fresh()->getAttributes();
        unset($before['last_delivery']);
        $migration = require database_path('migrations/2026_09_09_130000_add_subscription_delivery_status.php');
        $migration->down();
        $this->assertSame($before, $subscription->fresh()->getAttributes());
        $migration->up();
        $this->assertNull($subscription->fresh()->last_delivery);
        $after = $subscription->fresh()->getAttributes();
        unset($after['last_delivery']);
        $this->assertSame($before, $after);
    }
}
