<?php

namespace Tests\Feature;

use App\Exceptions\ApiException;
use App\Jobs\CheckWidgetAlert;
use App\Mail\WidgetAlertMail;
use App\Models\DataSource;
use App\Models\Widget;
use App\Models\WidgetAlert;
use App\Services\Notifications\AlertEvaluator;
use App\Services\Notifications\BlockTabulator;
use App\Services\Widgets\WidgetRenderer;
use App\Support\ErrorCodes;
use App\Support\TenantContext;
use Carbon\CarbonImmutable;
use Illuminate\Support\Facades\Mail;
use Illuminate\Support\Facades\Queue;
use Tests\ClientDatabaseTestCase;

/**
 * Widget threshold alerts: CRUD + validation, the scheduler's cooldown filter,
 * and the evaluation job — trigger, no-retrigger inside the cooldown, quiet
 * when the condition is false, and tenant isolation.
 *
 * The fixture's paid revenue by country is BR 200.5, JP 300.75, DE 99.9 and a
 * NULL-country group at 42 — so `max(revenue) = 300.75` and `sum = 643.15`.
 */
class WidgetAlertTest extends ClientDatabaseTestCase
{
    private function revenueWidget(DataSource $dataSource, string $name = 'Revenue by country'): Widget
    {
        return Widget::create([
            'data_source_id' => $dataSource->id,
            'kind' => 'sql',
            'name' => $name,
            'spec' => [
                'sql' => 'SELECT c.country AS country, SUM(o.total) AS revenue '
                    .'FROM orders o JOIN customers c ON c.id = o.customer_id '
                    .'GROUP BY c.country ORDER BY revenue DESC',
                'params' => [],
                'map' => ['columns' => [['key' => 'country', 'label' => 'Country'], ['key' => 'revenue', 'label' => 'Revenue']]],
                'display' => ['type' => 'table'],
            ],
        ]);
    }

    private function payload(array $overrides = []): array
    {
        return array_merge([
            'metricPath' => 'revenue',
            'operator' => 'gt',
            'threshold' => 100,
            'aggregation' => 'max',
            'recipients' => ['ops@example.com'],
            'cooldownMinutes' => 60,
        ], $overrides);
    }

    private function alert(Widget $widget, array $overrides = []): WidgetAlert
    {
        return WidgetAlert::create(array_merge([
            'widget_id' => $widget->id,
            'metric_path' => 'revenue',
            'operator' => 'gt',
            'threshold' => 100,
            'aggregation' => 'max',
            'recipients' => ['ops@example.com'],
            'cooldown_minutes' => 60,
            'enabled' => true,
        ], $overrides));
    }

    private function runJob(WidgetAlert $alert): void
    {
        (new CheckWidgetAlert($alert->id))->handle(
            app(WidgetRenderer::class),
            app(AlertEvaluator::class),
            app(BlockTabulator::class),
            app(TenantContext::class),
        );
    }

    // ---- CRUD ------------------------------------------------------------

    public function test_editor_creates_an_alert(): void
    {
        $this->seedSales();
        $widget = $this->revenueWidget($this->dataSource());

        $response = $this->postJson("/api/v1/widgets/{$widget->ulid}/alerts", $this->payload())
            ->assertCreated()
            ->assertJsonPath('data.metricPath', 'revenue')
            ->assertJsonPath('data.operator', 'gt')
            ->assertJsonPath('data.aggregation', 'max')
            ->assertJsonPath('data.cooldownMinutes', 60)
            ->assertJsonPath('data.enabled', true)
            ->assertJsonPath('data.lastTriggeredAt', null)
            ->assertJsonPath('data.lastValue', null);

        $this->assertSame(100.0, (float) $response->json('data.threshold'));

        $this->assertDatabaseHas('widget_alerts', [
            'widget_id' => $widget->id,
            'organization_id' => $this->organization->id,
        ]);
    }

    public function test_aggregation_defaults_to_first(): void
    {
        $this->seedSales();
        $widget = $this->revenueWidget($this->dataSource());
        $payload = $this->payload();
        unset($payload['aggregation']);

        $this->postJson("/api/v1/widgets/{$widget->ulid}/alerts", $payload)
            ->assertCreated()
            ->assertJsonPath('data.aggregation', 'first');
    }

    public function test_index_patch_and_delete(): void
    {
        $this->seedSales();
        $widget = $this->revenueWidget($this->dataSource());
        $ulid = $this->postJson("/api/v1/widgets/{$widget->ulid}/alerts", $this->payload())->json('data.ulid');

        $this->getJson("/api/v1/widgets/{$widget->ulid}/alerts")->assertOk()->assertJsonCount(1, 'data');

        $patched = $this->patchJson("/api/v1/widgets/{$widget->ulid}/alerts/{$ulid}", ['threshold' => 500, 'enabled' => false])
            ->assertOk()
            ->assertJsonPath('data.enabled', false)
            // untouched by the partial patch
            ->assertJsonPath('data.operator', 'gt');

        $this->assertSame(500.0, (float) $patched->json('data.threshold'));

        $this->deleteJson("/api/v1/widgets/{$widget->ulid}/alerts/{$ulid}")->assertNoContent();
        $this->getJson("/api/v1/widgets/{$widget->ulid}/alerts")->assertOk()->assertJsonCount(0, 'data');
    }

    public function test_bad_operator_aggregation_and_emails_are_rejected(): void
    {
        $this->seedSales();
        $widget = $this->revenueWidget($this->dataSource());
        $url = "/api/v1/widgets/{$widget->ulid}/alerts";

        $this->postJson($url, $this->payload(['operator' => 'between']))
            ->assertStatus(422)
            ->assertJsonPath('error.code', ErrorCodes::VALIDATION_FAILED);

        $this->postJson($url, $this->payload(['aggregation' => 'median']))->assertStatus(422);
        $this->postJson($url, $this->payload(['threshold' => 'lots']))->assertStatus(422);
        $this->postJson($url, $this->payload(['recipients' => ['nope']]))->assertStatus(422);
        $this->postJson($url, $this->payload(['recipients' => []]))->assertStatus(422);
        $this->postJson($url, $this->payload(['cooldownMinutes' => -1]))->assertStatus(422);
    }

    public function test_a_viewer_may_list_but_not_write(): void
    {
        $this->seedSales();
        $widget = $this->revenueWidget($this->dataSource());

        $this->actingAsOrgUser('viewer', $this->organization);

        $this->getJson("/api/v1/widgets/{$widget->ulid}/alerts")->assertOk();
        $this->postJson("/api/v1/widgets/{$widget->ulid}/alerts", $this->payload())
            ->assertStatus(403)
            ->assertJsonPath('error.code', ErrorCodes::AUTH_FORBIDDEN);
    }

    public function test_another_organizations_widget_is_a_404(): void
    {
        $this->seedSales();
        $widget = $this->revenueWidget($this->dataSource());

        $this->actingAsOrgUser('owner');
        $this->getJson("/api/v1/widgets/{$widget->ulid}/alerts")
            ->assertStatus(404)
            ->assertJsonPath('error.code', ErrorCodes::RESOURCE_NOT_FOUND);
    }

    // ---- scheduler dispatch ---------------------------------------------

    public function test_the_command_queues_enabled_alerts_past_their_cooldown(): void
    {
        Queue::fake();
        $this->travelTo(CarbonImmutable::parse('2026-03-10T12:00:00Z'));

        $this->seedSales();
        $widget = $this->revenueWidget($this->dataSource());

        $ready = $this->alert($widget);
        $this->alert($widget, ['enabled' => false]);
        $cooling = $this->alert($widget);
        $cooling->forceFill(['last_triggered_at' => now()->subMinutes(10)])->save();

        $this->artisan('mad-dash:check-alerts')->assertExitCode(0);

        Queue::assertPushed(CheckWidgetAlert::class, 1);
        Queue::assertPushed(CheckWidgetAlert::class, fn (CheckWidgetAlert $job) => $job->alertId === $ready->id);
    }

    // ---- the job ---------------------------------------------------------

    public function test_a_crossed_threshold_mails_and_records_the_trigger(): void
    {
        Mail::fake();
        $this->seedSales();
        $alert = $this->alert($this->revenueWidget($this->dataSource()));

        $this->runJob($alert);

        Mail::assertSent(WidgetAlertMail::class, 1);
        Mail::assertSent(WidgetAlertMail::class, function (WidgetAlertMail $mail) {
            $this->assertSame('Revenue by country', $mail->widgetName);
            $this->assertSame('revenue', $mail->metricPath);
            $this->assertSame('300.75', $mail->value);
            $this->assertSame('300.75 > 100', $mail->condition);
            $this->assertNotNull($mail->table);
            $this->assertSame(['Country', 'Revenue'], $mail->table['headers']);

            return true;
        });

        $alert->refresh();
        $this->assertNotNull($alert->last_triggered_at);
        $this->assertEqualsWithDelta(300.75, $alert->last_value, 0.0001);
    }

    public function test_a_condition_that_does_not_hold_stays_quiet_but_records_the_reading(): void
    {
        Mail::fake();
        $this->seedSales();
        $alert = $this->alert($this->revenueWidget($this->dataSource()), ['threshold' => 10000]);

        $this->runJob($alert);

        Mail::assertNothingSent();

        $alert->refresh();
        $this->assertNull($alert->last_triggered_at);
        $this->assertEqualsWithDelta(300.75, $alert->last_value, 0.0001);
    }

    /**
     * The cooldown is what turns a persistently-true condition into ONE email
     * per window — a re-run inside it must not mail again, and the recorded
     * trigger time must not move.
     */
    public function test_the_cooldown_suppresses_a_retrigger_and_then_releases(): void
    {
        Mail::fake();
        $this->travelTo(CarbonImmutable::parse('2026-03-10T12:00:00Z'));

        $this->seedSales();
        $alert = $this->alert($this->revenueWidget($this->dataSource()), ['cooldown_minutes' => 60]);

        $this->runJob($alert);
        Mail::assertSent(WidgetAlertMail::class, 1);
        $firstTrigger = $alert->refresh()->last_triggered_at;

        // …30 minutes later the condition is still true — still quiet.
        $this->travelTo(CarbonImmutable::parse('2026-03-10T12:30:00Z'));
        $this->runJob($alert->refresh());
        Mail::assertSent(WidgetAlertMail::class, 1);
        $this->assertEquals($firstTrigger, $alert->refresh()->last_triggered_at);

        // …past the window it fires again.
        $this->travelTo(CarbonImmutable::parse('2026-03-10T13:05:00Z'));
        $this->runJob($alert->refresh());
        Mail::assertSent(WidgetAlertMail::class, 2);
        $this->assertTrue($alert->refresh()->last_triggered_at->greaterThan($firstTrigger));
    }

    public function test_an_unknown_metric_path_names_the_ones_that_exist(): void
    {
        $this->seedSales();
        $alert = $this->alert($this->revenueWidget($this->dataSource()), ['metric_path' => 'profit']);

        try {
            $this->runJob($alert);
            $this->fail('Expected the evaluation to refuse an unknown metric path.');
        } catch (ApiException $exception) {
            $this->assertSame(ErrorCodes::ALERT_METRIC_UNAVAILABLE, $exception->errorCode);
            $this->assertSame(['revenue'], $exception->details['available']);
        }
    }

    public function test_a_disabled_alert_is_a_no_op(): void
    {
        Mail::fake();
        $this->seedSales();
        $alert = $this->alert($this->revenueWidget($this->dataSource()), ['enabled' => false]);

        $this->runJob($alert);

        Mail::assertNothingSent();
        $this->assertNull($alert->refresh()->last_triggered_at);
    }

    /** Mail::fake() never renders the view — this is the template's own gate. */
    public function test_the_alert_template_renders_the_condition_and_the_deep_link(): void
    {
        config()->set('mad-dash.notifications.studio_url', 'https://studio.example.com');

        $mail = new WidgetAlertMail(
            widgetName: 'Receita por país',
            widgetUrl: 'https://studio.example.com/widgets/abc',
            metricPath: 'revenue',
            condition: '300.75 > 100',
            value: '300.75',
            aggregation: 'max',
            table: ['headers' => ['Country'], 'rows' => [['BR']], 'total' => 1, 'truncated' => false],
            triggeredAt: 'Mon, Mar 10, 2026 12:00 PM UTC',
        );

        $this->assertSame(
            'Alert: Receita por país reached 300.75 (300.75 > 100)',
            $mail->envelope()->subject,
        );

        $html = $mail->render();

        $this->assertStringContainsString('Receita por país reached 300.75', $html);
        $this->assertStringContainsString('300.75 &gt; 100', $html);
        $this->assertStringContainsString('revenue', $html);
        $this->assertStringContainsString('https://studio.example.com/widgets/abc', $html);
        $this->assertStringNotContainsString('<img', $html);
    }

    /** Same tenancy contract as the digest job — see its counterpart test. */
    public function test_a_job_never_evaluates_across_organizations(): void
    {
        Mail::fake();
        $this->seedSales();

        $this->actingAsOrgUser('owner');
        $orgA = $this->organization;
        $alertA = $this->alert($this->revenueWidget($this->dataSource(), 'A widget'));

        $this->actingAsOrgUser('owner');
        $orgB = $this->organization;
        $alertB = $this->alert($this->revenueWidget($this->dataSource(), 'B widget'));

        // Ambient context belongs to org A; the job must re-prime it.
        app(TenantContext::class)->set($orgA);
        $this->runJob($alertB);

        Mail::assertSent(WidgetAlertMail::class, fn (WidgetAlertMail $mail) => $mail->widgetName === 'B widget');
        $this->assertSame($orgB->id, app(TenantContext::class)->organizationId());
        $this->assertNotNull($alertB->refresh()->last_triggered_at);

        app(TenantContext::class)->set($orgA);
        $this->assertNull($alertA->refresh()->last_triggered_at);
    }

    public function test_percentage_drop_uses_a_real_render_and_includes_comparison_in_delivery(): void
    {
        Mail::fake();
        $this->seedSales();
        $widget = $this->revenueWidget($this->dataSource());
        $spec = $widget->spec;
        $spec['sql'] = "SELECT '2026-07' AS country, 100 AS revenue UNION ALL SELECT '2026-08' AS country, 75 AS revenue ORDER BY country";
        $widget->update(['spec' => $spec]);
        $created = $this->postJson("/api/v1/widgets/{$widget->ulid}/alerts", $this->payload([
            'aggregation' => 'percent_change', 'operator' => 'lt', 'threshold' => -10,
        ]))->assertCreated()->assertJsonPath('data.aggregation', 'percent_change');
        $alert = WidgetAlert::where('ulid', $created->json('data.ulid'))->firstOrFail();
        $this->runJob($alert);
        $this->assertSame(-25.0, $alert->fresh()->last_value);
        Mail::assertSent(WidgetAlertMail::class, function (WidgetAlertMail $mail): bool {
            $this->assertSame('-25%', $mail->value);
            $this->assertSame('-25% < -10% (2026-07: 100 -> 2026-08: 75)', $mail->condition);
            $this->assertStringContainsString('change between two consecutive dated points', $mail->render());

            return true;
        });
        $this->runJob($alert);
        Mail::assertSentCount(1);

        $this->patchJson("/api/v1/widgets/{$widget->ulid}/alerts/{$alert->ulid}", ['aggregation' => 'sum'])
            ->assertOk()->assertJsonPath('data.lastValue', null)->assertJsonPath('data.lastTriggeredAt', null);
    }

    public function test_percentage_alert_does_not_send_when_two_periods_are_not_comparable(): void
    {
        Mail::fake();
        $this->seedSales();
        $widget = $this->revenueWidget($this->dataSource());
        $created = $this->postJson("/api/v1/widgets/{$widget->ulid}/alerts", $this->payload([
            'aggregation' => 'percent_change', 'operator' => 'lt', 'threshold' => -10,
        ]))->assertCreated();
        $alert = WidgetAlert::where('ulid', $created->json('data.ulid'))->firstOrFail();
        try {
            $this->runJob($alert);
            $this->fail('Country categories cannot stand in for dated periods.');
        } catch (ApiException $error) {
            $this->assertSame('percent_change_unavailable', $error->details['reason']);
        }
        Mail::assertNothingSent();
        $this->assertNull($alert->fresh()->last_value);
        $this->assertNull($alert->fresh()->last_triggered_at);
    }

    public function test_rollback_refuses_to_truncate_percentage_alert_configuration(): void
    {
        $this->seedSales();
        $widget = $this->revenueWidget($this->dataSource());
        $this->alert($widget, ['aggregation' => 'percent_change']);
        $migration = require database_path('migrations/2026_09_09_110000_expand_alert_aggregation.php');
        $this->expectException(\RuntimeException::class);
        $this->expectExceptionMessage('Convert or remove percentage-change alerts');
        $migration->down();
    }
}
