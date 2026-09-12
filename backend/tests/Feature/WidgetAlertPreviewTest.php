<?php

namespace Tests\Feature;

use App\Models\Widget;
use App\Models\WidgetAlert;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Mail;
use Illuminate\Support\Facades\Queue;
use Tests\ClientDatabaseTestCase;

class WidgetAlertPreviewTest extends ClientDatabaseTestCase
{
    private function widget(): Widget
    {
        return Widget::create([
            'data_source_id' => $this->dataSource()->id, 'kind' => 'sql', 'name' => 'Monthly revenue',
            'spec' => [
                'sql' => "SELECT '2026-07' AS month, 100 AS revenue UNION ALL SELECT '2026-08' AS month, :current AS revenue ORDER BY month",
                'params' => [['name' => 'current', 'type' => 'number', 'default' => 75]],
                'map' => ['xCol' => 'month', 'series' => [['name' => 'Sales revenue', 'col' => 'revenue']]],
                'display' => ['type' => 'line'],
            ],
        ]);
    }

    private function condition(array $overrides = []): array
    {
        return array_replace(['metricPath' => 'Sales revenue', 'aggregation' => 'percent_change', 'operator' => 'lt', 'threshold' => -10], $overrides);
    }

    public function test_discovers_rendered_metric_names_and_tests_the_saved_default_scope_without_delivery_or_alert_writes(): void
    {
        Mail::fake();
        Queue::fake();
        Http::preventStrayRequests();
        $widget = $this->widget();
        $url = "/api/v1/widgets/{$widget->ulid}/alerts/preview";
        $this->postJson($url, [])->assertOk()->assertJsonPath('data.metrics', ['Sales revenue'])->assertJsonPath('data.status', 'metrics');
        $alert = WidgetAlert::create(['widget_id' => $widget->id, 'metric_path' => 'Sales revenue', 'operator' => 'lt',
            'threshold' => -10, 'aggregation' => 'percent_change', 'recipients' => ['ops@example.com'], 'cooldown_minutes' => 60]);
        $alert->forceFill(['last_value' => -15, 'last_triggered_at' => now()])->save();
        $before = $alert->fresh()->getAttributes();

        $response = $this->postJson($url, $this->condition() + [
            'params' => ['current' => 200], 'dashboard_filter_values' => ['current' => 200],
            'block' => ['value' => 999], 'run_as_user_id' => 999,
        ])->assertOk()->assertJsonPath('data.status', 'ready')
            ->assertJsonPath('data.metrics', ['Sales revenue'])->assertJsonPath('data.conditionMet', true)
            ->assertJsonPath('data.comparison.from', '2026-07')->assertJsonPath('data.comparison.to', '2026-08');
        $this->assertEquals(-25, $response->json('data.value'));
        $this->assertEquals(100, $response->json('data.comparison.previous'));
        $this->assertEquals(75, $response->json('data.comparison.current'));
        $this->assertNotEmpty($response->json('data.generatedAt'));
        $this->assertSame($before, $alert->fresh()->getAttributes());
        $this->assertDatabaseCount('widget_alerts', 1);
        $this->assertArrayNotHasKey('block', $response->json('data'));
        $this->assertArrayNotHasKey('sql', $response->json('data'));
        Mail::assertNothingSent();
        Queue::assertNothingPushed();
        Http::assertNothingSent();
    }

    public function test_unknown_column_name_and_incomparable_periods_return_actionable_outcomes(): void
    {
        $widget = $this->widget();
        $url = "/api/v1/widgets/{$widget->ulid}/alerts/preview";
        $this->postJson($url, $this->condition(['metricPath' => 'revenue', 'aggregation' => 'sum']))->assertOk()
            ->assertJsonPath('data.status', 'unavailable')->assertJsonPath('data.reason', 'metric_unavailable')
            ->assertJsonPath('data.metrics', ['Sales revenue'])->assertJsonMissingPath('data.value');
        $spec = $widget->spec;
        $spec['sql'] = "SELECT '2026-06' AS month, 100 AS revenue UNION ALL SELECT '2026-08' AS month, 75 AS revenue ORDER BY month";
        $widget->update(['spec' => $spec]);
        $this->postJson($url, $this->condition())->assertOk()
            ->assertJsonPath('data.status', 'unavailable')->assertJsonPath('data.reason', 'percent_change_unavailable')
            ->assertJsonMissingPath('data.conditionMet');
    }

    public function test_refreshes_a_warm_result_when_the_underlying_values_change(): void
    {
        $this->seedSales();
        $widget = $this->widget();
        $spec = $widget->spec;
        $spec['sql'] = 'SELECT order_date AS month, total AS revenue FROM orders WHERE customer_id = 1 ORDER BY order_date';
        $widget->update(['spec' => $spec]);
        $url = "/api/v1/widgets/{$widget->ulid}/alerts/preview";
        $this->postJson($url, [])->assertOk();
        $this->clientPdo->exec('UPDATE orders SET total = 300 WHERE customer_id = 1');
        $response = $this->postJson($url, $this->condition(['aggregation' => 'sum', 'operator' => 'gt', 'threshold' => 500]))
            ->assertOk()->assertJsonPath('data.status', 'ready')->assertJsonPath('data.conditionMet', true);
        $this->assertEquals(600, $response->json('data.value'));
        $this->postJson($url, $this->condition(['aggregation' => 'sum', 'operator' => 'gt', 'threshold' => 700]))
            ->assertOk()->assertJsonPath('data.conditionMet', false);
    }

    public function test_incomplete_or_nonfinite_conditions_are_rejected_before_rendering(): void
    {
        $widget = $this->widget();
        $url = "/api/v1/widgets/{$widget->ulid}/alerts/preview";
        $this->postJson($url, ['metricPath' => 'Sales revenue'])->assertUnprocessable();
        $this->postJson($url, $this->condition(['threshold' => '1e999']))->assertUnprocessable();
        $this->postJson($url, $this->condition(['aggregation' => 'made_up']))->assertUnprocessable();
    }

    public function test_viewers_and_other_organizations_cannot_preview(): void
    {
        $widget = $this->widget();
        $url = "/api/v1/widgets/{$widget->ulid}/alerts/preview";
        $this->actingAsOrgUser('viewer', $this->organization);
        $this->postJson($url, [])->assertForbidden();
        $this->actingAsOrgUser('owner');
        $this->postJson($url, [])->assertNotFound();
    }
}
