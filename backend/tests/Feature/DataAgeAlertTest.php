<?php

namespace Tests\Feature;

use App\Exceptions\ApiException;
use App\Jobs\CheckWidgetAlert;
use App\Mail\WidgetAlertMail;
use App\Models\Widget;
use App\Models\WidgetAlert;
use App\Services\Notifications\AlertEvaluator;
use App\Services\Notifications\BlockTabulator;
use App\Services\Widgets\WidgetRenderer;
use App\Support\TenantContext;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Mail;
use Tests\ClientDatabaseTestCase;

class DataAgeAlertTest extends ClientDatabaseTestCase
{
    private function widget(): Widget
    {
        $source = $this->dataSource();
        $this->clientPdo->exec("CREATE TABLE readings (updated_at TEXT, value REAL);
            INSERT INTO readings VALUES ('2026-09-08 06:00:00', 10), ('2026-09-07 12:00:00', 20)");

        return Widget::create(['data_source_id' => $source->id, 'kind' => 'sql', 'name' => 'Data freshness', 'spec' => [
            'sql' => 'SELECT updated_at, value FROM readings', 'params' => [],
            'map' => ['columns' => [['key' => 'updated_at', 'label' => 'Updated at'], ['key' => 'value', 'label' => 'Value']]],
            'display' => ['type' => 'table'],
        ]]);
    }

    private function condition(): array
    {
        return ['metricPath' => 'updated_at', 'aggregation' => 'age_hours', 'operator' => 'gt', 'threshold' => 24];
    }

    private function runAlert(WidgetAlert $alert): void
    {
        (new CheckWidgetAlert($alert->id))->handle(app(WidgetRenderer::class), new AlertEvaluator, new BlockTabulator, app(TenantContext::class));
    }

    public function test_real_discovery_preview_and_scheduled_delivery_agree_and_a_fresh_record_recovers_after_a_warm_cache(): void
    {
        $this->travelTo(now()->setDateTime(2026, 9, 9, 12, 0, 0));
        Mail::fake();
        Http::preventStrayRequests();
        $widget = $this->widget();
        $url = "/api/v1/widgets/{$widget->ulid}/alerts";
        $this->postJson($url.'/preview', [])->assertOk()->assertJsonPath('data.dateMetrics', ['updated_at'])
            ->assertJsonPath('data.metrics', ['value']);
        $response = $this->postJson($url.'/preview', $this->condition())->assertOk()
            ->assertJsonPath('data.conditionMet', true)->assertJsonPath('data.freshness.latestAt', '2026-09-08T06:00:00.000000Z');
        $this->assertEquals(30, $response->json('data.value'));
        $this->assertDatabaseCount('widget_alerts', 0);
        Mail::assertNothingSent();

        $created = $this->postJson($url, $this->condition() + ['recipients' => ['ops@example.com']])->assertCreated();
        $alert = WidgetAlert::where('ulid', $created->json('data.ulid'))->firstOrFail();
        $this->runAlert($alert);
        $this->assertSame(30.0, $alert->fresh()->last_value);
        Mail::assertSent(WidgetAlertMail::class, function (WidgetAlertMail $mail): bool {
            $this->assertSame('30 h', $mail->value);
            $this->assertSame('30 h > 24 h (latest date: 2026-09-08T06:00:00.000000Z)', $mail->condition);
            $this->assertStringContainsString('hours since the latest date in the result', $mail->render());

            return true;
        });
        $this->runAlert($alert);
        Mail::assertSentCount(1);
        $this->travel(61)->minutes();
        $this->clientPdo->exec("INSERT INTO readings VALUES ('2026-09-09 13:00:00', 30)");
        $this->runAlert($alert);
        $this->assertEqualsWithDelta(1 / 60, $alert->fresh()->last_value, 0.00001);
        Mail::assertSentCount(1);
        Http::assertNothingSent();
    }

    public function test_bad_dates_and_future_dates_are_actionable_and_never_send_or_replace_prior_readings(): void
    {
        $this->travelTo(now()->setDateTime(2026, 9, 9, 12, 0, 0));
        Mail::fake();
        $widget = $this->widget();
        $url = "/api/v1/widgets/{$widget->ulid}/alerts";
        $created = $this->postJson($url, $this->condition() + ['recipients' => ['ops@example.com']])->assertCreated();
        $alert = WidgetAlert::where('ulid', $created->json('data.ulid'))->firstOrFail();
        foreach (['bad date' => 'data_age_unavailable', '2026-09-10' => 'data_age_future'] as $date => $reason) {
            $this->clientPdo->exec("UPDATE readings SET updated_at = '$date'");
            $this->postJson($url.'/preview', $this->condition())->assertOk()->assertJsonPath('data.status', 'unavailable')
                ->assertJsonPath('data.reason', $reason)->assertJsonMissingPath('data.value');
            try {
                $this->runAlert($alert);
                $this->fail('A bad date cannot trigger a freshness alert.');
            } catch (ApiException $error) {
                $this->assertSame($reason, $error->details['reason']);
            }
        }
        $this->assertNull($alert->fresh()->last_value);
        $this->assertNull($alert->fresh()->last_triggered_at);
        Mail::assertNothingSent();
    }

    public function test_effective_partial_conditions_reject_negative_age_and_nonfinite_limits(): void
    {
        $widget = $this->widget();
        $url = "/api/v1/widgets/{$widget->ulid}/alerts";
        $this->postJson($url.'/preview', array_replace($this->condition(), ['threshold' => -1]))->assertUnprocessable();
        foreach ([-1, '1e999'] as $threshold) {
            $this->postJson($url, array_replace($this->condition(), ['threshold' => $threshold, 'recipients' => ['ops@example.com']]))->assertUnprocessable();
        }
        $created = $this->postJson($url, $this->condition() + ['recipients' => ['ops@example.com']])->assertCreated();
        $id = $created->json('data.ulid');
        $this->patchJson($url.'/'.$id, ['threshold' => -1])->assertUnprocessable();
        $this->patchJson($url.'/'.$id, ['aggregation' => 'sum', 'threshold' => -1])->assertOk();
        $this->patchJson($url.'/'.$id, ['aggregation' => 'age_hours'])->assertUnprocessable();
        $this->patchJson($url.'/'.$id, ['aggregation' => 'age_hours', 'threshold' => 48])->assertOk();
    }

    public function test_real_render_truncation_refuses_to_guess_and_discovery_remains_tenant_and_role_scoped(): void
    {
        $widget = $this->widget();
        $url = "/api/v1/widgets/{$widget->ulid}/alerts/preview";
        config(['mad-dash.limits.render_rows' => 1]);
        $this->postJson($url, $this->condition())->assertOk()->assertJsonPath('data.truncated', true)
            ->assertJsonPath('data.status', 'unavailable')->assertJsonPath('data.reason', 'data_age_truncated')
            ->assertJsonMissingPath('data.value');
        $this->actingAsOrgUser('viewer', $this->organization);
        $this->postJson($url, [])->assertForbidden();
        $this->actingAsOrgUser('owner');
        $this->postJson($url, [])->assertNotFound();
    }

    public function test_rollback_refuses_to_narrow_a_column_containing_date_age_alerts(): void
    {
        $widget = $this->widget();
        $this->postJson("/api/v1/widgets/{$widget->ulid}/alerts", $this->condition() + ['recipients' => ['ops@example.com']])->assertCreated();
        $migration = require database_path('migrations/2026_09_09_110000_expand_alert_aggregation.php');
        $this->expectException(\RuntimeException::class);
        $this->expectExceptionMessage('date-age alerts');
        $migration->down();
    }
}
