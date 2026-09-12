<?php

namespace Tests\Feature;

use App\Exceptions\ApiException;
use App\Jobs\CheckWidgetAlert;
use App\Models\NotificationChannel;
use App\Models\Widget;
use App\Models\WidgetAlert;
use App\Services\Notifications\AlertEvaluation;
use App\Services\Notifications\AlertEvaluator;
use App\Services\Notifications\BlockTabulator;
use App\Services\Notifications\DeliveryAccess;
use App\Services\Widgets\WidgetRenderer;
use App\Support\TenantContext;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Mail;
use Tests\ClientDatabaseTestCase;

class AlertEvaluationTest extends ClientDatabaseTestCase
{
    private function rule(array $overrides = []): WidgetAlert
    {
        $source = $this->dataSource();
        $widget = Widget::create(['data_source_id' => $source->id, 'kind' => 'sql', 'name' => 'Orders', 'spec' => [
            'sql' => 'SELECT 12 AS orders', 'params' => [], 'display' => ['type' => 'table'],
            'map' => ['columns' => [['key' => 'orders', 'label' => 'Orders']]],
        ]]);
        $response = $this->postJson("/api/v1/widgets/{$widget->ulid}/alerts", array_replace([
            'metricPath' => 'orders', 'aggregation' => 'sum', 'operator' => 'gt', 'threshold' => 10,
            'recipients' => ['ops@example.com'],
        ], $overrides))->assertCreated();

        return WidgetAlert::where('ulid', $response->json('data.ulid'))->firstOrFail();
    }

    private function runRule(WidgetAlert $alert): void
    {
        (new CheckWidgetAlert($alert->id))->handle(app(WidgetRenderer::class), new AlertEvaluator, new BlockTabulator, app(TenantContext::class));
    }

    public function test_quiet_and_accepted_attempts_have_real_timestamps_and_cooldown_does_not_invent_a_new_check(): void
    {
        Mail::fake();
        $alert = $this->rule(['threshold' => 20]);
        $this->assertNull($alert->toApiArray()['evaluation']);
        $this->runRule($alert);
        $state = $alert->fresh()->toApiArray()['evaluation'];
        $this->assertSame('quiet', $state['status']);
        $this->assertNotEmpty($state['finishedAt']);
        $this->assertArrayNotHasKey('scopeHash', $state);
        $this->assertArrayNotHasKey('runId', $state);
        Mail::assertNothingSent();

        $alert->update(['threshold' => 10]);
        $this->runRule($alert);
        $state = $alert->fresh()->toApiArray()['evaluation'];
        $this->assertSame('accepted', $state['status']);
        $this->assertSame(1, $state['accepted']);
        $this->assertSame(0, $state['failed']);
        $this->assertArrayNotHasKey('configurationHash', $state);
        $this->runRule($alert);
        $this->assertSame($state, $alert->fresh()->toApiArray()['evaluation']);
        Mail::assertSentCount(1);
    }

    public function test_partial_failure_and_disabled_channels_are_not_reported_as_complete_delivery(): void
    {
        Mail::fake();
        Http::fake(['https://hooks.example.com/*' => Http::response('private response content', 400)]);
        $alert = $this->rule();
        $broken = NotificationChannel::create(['name' => 'Ops', 'type' => 'webhook', 'config' => ['url' => 'https://hooks.example.com/credential', 'secret' => 'private-signing-secret']]);
        $disabled = NotificationChannel::create(['name' => 'Paused', 'type' => 'email', 'enabled' => false, 'config' => ['recipients' => ['team@example.com']]]);
        $alert->channels()->sync([$broken->id, $disabled->id]);
        $this->runRule($alert);
        $state = $alert->fresh()->toApiArray()['evaluation'];
        $this->assertSame('partial', $state['status']);
        $this->assertSame([1, 1, 1], [$state['accepted'], $state['failed'], $state['skipped']]);
        $serialized = json_encode($alert->fresh()->last_evaluation);
        foreach (['credential', 'private response', 'signing-secret', 'ops@example.com'] as $secret) {
            $this->assertStringNotContainsString($secret, $serialized);
        }
        Http::assertSentCount(1);
        Mail::assertSentCount(1);
        $alert = $alert->fresh();
        $alert->forceFill(['last_triggered_at' => null, 'recipients' => []])->save();
        $alert->channels()->sync([$disabled->id]);
        $this->runRule($alert);
        $this->assertSame('skipped', $alert->fresh()->toApiArray()['evaluation']['status']);
    }

    public function test_unavailable_metric_and_query_failure_record_only_safe_reasons_and_can_recover(): void
    {
        Mail::fake();
        $alert = $this->rule(['metricPath' => 'removed']);
        try {
            $this->runRule($alert);
            $this->fail('Unknown metrics must fail evaluation.');
        } catch (ApiException) {
            $this->assertSame('unavailable', $alert->fresh()->toApiArray()['evaluation']['status']);
            $this->assertSame('metric_unavailable', $alert->fresh()->toApiArray()['evaluation']['reason']);
        }
        $widget = $alert->widget;
        $spec = $widget->spec;
        $widget->update(['spec' => array_replace($spec, ['sql' => 'SELECT private_secret FROM missing_private_table'])]);
        try {
            $this->runRule($alert);
            $this->fail('Missing source table must fail evaluation.');
        } catch (ApiException) {
            $state = $alert->fresh()->toApiArray()['evaluation'];
            $this->assertSame('failed', $state['status']);
            $this->assertSame('query', $state['reason']);
            $this->assertStringNotContainsString('private_secret', json_encode($alert->fresh()->last_evaluation));
        }
        $widget->update(['spec' => $spec]);
        $alert->update(['metric_path' => 'orders']);
        $this->runRule($alert);
        $state = $alert->fresh()->toApiArray()['evaluation'];
        $this->assertSame('accepted', $state['status']);
        $this->assertArrayNotHasKey('reason', $state);
    }

    public function test_interrupted_inline_mail_keeps_retry_behavior_and_never_persists_smtp_details(): void
    {
        $alert = $this->rule();
        Mail::shouldReceive('to')->once()->andThrow(new \RuntimeException('smtp password=private-secret ops@example.com'));
        try {
            $this->runRule($alert);
            $this->fail('The existing job retry path must receive the transport failure.');
        } catch (\RuntimeException) {
            $state = $alert->fresh()->toApiArray()['evaluation'];
            $this->assertSame('transport', $state['reason']);
            $this->assertSame('failed', $state['status']);
            $this->assertArrayNotHasKey('accepted', $state);
            $this->assertStringNotContainsString('private-secret', json_encode($alert->fresh()->last_evaluation));
            $this->assertNull($alert->fresh()->last_triggered_at);
        }
    }

    public function test_a_late_attempt_cannot_replace_a_newer_attempt_or_a_saved_configuration(): void
    {
        $alert = $this->rule();
        $service = new AlertEvaluation;
        $permit = app(DeliveryAccess::class)->capture($alert);
        $old = $service->begin($alert);
        $new = $service->begin($alert);
        $service->finish($alert, $new, 'quiet', $permit);
        $service->finish($alert, $old, 'failed', $permit, ['reason' => 'query']);
        $this->assertSame('quiet', $alert->fresh()->toApiArray()['evaluation']['status']);
        $url = "/api/v1/widgets/{$alert->widget->ulid}/alerts/{$alert->ulid}";
        $this->patchJson($url, ['threshold' => 30, 'evaluation' => ['status' => 'accepted']])->assertOk()->assertJsonPath('data.evaluation', null);
        $service->finish($alert, $new, 'accepted', $permit);
        $this->assertNull($alert->fresh()->toApiArray()['evaluation']);
    }

    public function test_overlapping_queue_attempts_wait_for_the_existing_lock_before_evaluating(): void
    {
        Mail::fake();
        $alert = $this->rule();
        $job = new CheckWidgetAlert($alert->id);
        $middleware = $job->middleware()[0];
        $lock = Cache::lock($middleware->getLockKey($job), 360);
        $this->assertTrue($lock->get());
        try {
            $middleware->handle($job, fn () => $this->runRule($alert));
            $this->assertNull($alert->fresh()->last_evaluation);
            Mail::assertNothingSent();
        } finally {
            $lock->release();
        }
        $middleware->handle($job, fn () => $this->runRule($alert));
        $this->assertSame('accepted', $alert->fresh()->toApiArray()['evaluation']['status']);
        Mail::assertSentCount(1);
    }

    public function test_status_migration_can_be_rolled_back_and_reapplied_without_changing_the_rule(): void
    {
        Mail::fake();
        $alert = $this->rule();
        $this->runRule($alert);
        $before = $alert->fresh()->getAttributes();
        unset($before['last_evaluation']);
        $migration = require database_path('migrations/2026_09_09_120000_add_alert_evaluation_status.php');
        $migration->down();
        $this->assertSame($before, $alert->fresh()->getAttributes());
        $migration->up();
        $this->assertNull($alert->fresh()->last_evaluation);
        $after = $alert->fresh()->getAttributes();
        unset($after['last_evaluation']);
        $this->assertSame($before, $after);
    }
}
