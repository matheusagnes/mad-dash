<?php

namespace Tests\Feature;

use App\Jobs\CheckWidgetAlert;
use App\Jobs\SendDashboardSubscription;
use App\Mail\DashboardSubscriptionMail;
use App\Mail\NotificationTestMail;
use App\Mail\WidgetAlertMail;
use App\Models\Dashboard;
use App\Models\DashboardSubscription;
use App\Models\DataSource;
use App\Models\NotificationChannel;
use App\Models\Widget;
use App\Models\WidgetAlert;
use App\Services\Dashboards\SpecSourceResolver;
use App\Services\Notifications\AlertEvaluator;
use App\Services\Notifications\BlockTabulator;
use App\Services\Notifications\WebhookPayload;
use App\Services\Widgets\WidgetRenderer;
use App\Support\ErrorCodes;
use App\Support\TenantContext;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Mail;
use Illuminate\Support\Sleep;
use Tests\ClientDatabaseTestCase;

/**
 * End to end: a real dashboard render fanned out to email + Slack + webhook,
 * and the same for a threshold alert.
 *
 * What these tests protect:
 *  - the pre-channel path is untouched (plain recipients still get their mail);
 *  - a subscription may have NO recipients at all and live entirely on
 *    channels;
 *  - attachments are built once, attached to the email deliveries, and
 *    degrade to a note when they do not fit;
 *  - a dead channel costs its own delivery and nothing else — the watermark
 *    still moves, so tomorrow's digest is not sent twice.
 */
class NotificationFanOutTest extends ClientDatabaseTestCase
{
    private const SLACK_URL = 'https://hooks.slack.com/services/T000/B000/abcdefghijklmnop';

    private const HOOK_URL = 'https://ops.example.com/hooks/mad-dash';

    protected function setUp(): void
    {
        parent::setUp();
        Sleep::fake();
    }

    private function revenueWidget(DataSource $dataSource): Widget
    {
        return Widget::create([
            'data_source_id' => $dataSource->id,
            'kind' => 'sql',
            'name' => 'Receita por país',
            'spec' => [
                'sql' => 'SELECT c.country AS country, SUM(o.total) AS revenue '
                    .'FROM orders o JOIN customers c ON c.id = o.customer_id GROUP BY c.country ORDER BY revenue DESC',
                'params' => [],
                'map' => ['columns' => [['key' => 'country', 'label' => 'País'], ['key' => 'revenue', 'label' => 'Receita']]],
                'display' => ['type' => 'table'],
            ],
        ]);
    }

    private function publishedDashboard(Widget $widget): Dashboard
    {
        $dashboard = Dashboard::create([
            'name' => 'Vendas',
            'slug' => 'vendas-'.fake()->unique()->lexify('????'),
            'layout_json' => [['widget' => $widget->ulid, 'x' => 0, 'y' => 0, 'w' => 6, 'h' => 4]],
        ]);

        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/publish")->assertOk();

        return $dashboard->refresh();
    }

    private function subscription(Dashboard $dashboard, array $overrides = []): DashboardSubscription
    {
        return DashboardSubscription::create(array_merge([
            'dashboard_id' => $dashboard->id,
            'recipients' => ['ana@example.com'],
            'schedule_kind' => 'daily',
            'hour' => 8,
            'timezone' => 'UTC',
            'enabled' => true,
        ], $overrides));
    }

    private function slackChannel(): NotificationChannel
    {
        return NotificationChannel::create([
            'type' => 'slack', 'name' => '#vendas', 'config' => ['url' => self::SLACK_URL],
        ]);
    }

    private function webhookChannel(): NotificationChannel
    {
        return NotificationChannel::create([
            'type' => 'webhook', 'name' => 'Ops',
            'config' => ['url' => self::HOOK_URL, 'secret' => 'a-real-signing-secret'],
        ]);
    }

    private function runSubscription(DashboardSubscription $subscription): void
    {
        (new SendDashboardSubscription($subscription->id))->handle(
            app(WidgetRenderer::class),
            app(SpecSourceResolver::class),
            app(BlockTabulator::class),
            app(TenantContext::class),
        );
    }

    private function runAlert(WidgetAlert $alert): void
    {
        (new CheckWidgetAlert($alert->id))->handle(
            app(WidgetRenderer::class),
            app(AlertEvaluator::class),
            app(BlockTabulator::class),
            app(TenantContext::class),
        );
    }

    /** @return array{0: Widget, 1: Dashboard} */
    private function scenario(): array
    {
        $this->seedSales();
        $widget = $this->revenueWidget($this->dataSource());

        return [$widget, $this->publishedDashboard($widget)];
    }

    // ---- subscriptions ---------------------------------------------------

    public function test_a_digest_reaches_recipients_slack_and_a_webhook_at_once(): void
    {
        Mail::fake();
        Http::fake([self::SLACK_URL => Http::response('ok', 200), self::HOOK_URL => Http::response('', 204)]);

        [, $dashboard] = $this->scenario();
        $subscription = $this->subscription($dashboard, ['recipients' => ['ana@example.com', 'bruno@example.com']]);
        $subscription->channels()->sync([$this->slackChannel()->id, $this->webhookChannel()->id]);

        $this->runSubscription($subscription);

        Mail::assertSent(DashboardSubscriptionMail::class, 2);

        Http::assertSent(function ($request) {
            if ($request->url() !== self::SLACK_URL) {
                return false;
            }
            $body = $request->data();
            $encoded = json_encode($body);
            $this->assertSame('header', $body['blocks'][0]['type']);
            $this->assertStringContainsString('Vendas', (string) $encoded);
            // The KPI values come from the render, through BlockMetrics.
            $this->assertStringContainsString('Receita', (string) $encoded);

            return true;
        });

        Http::assertSent(function ($request) {
            if ($request->url() !== self::HOOK_URL) {
                return false;
            }
            $body = json_decode($request->body(), true);
            $this->assertSame('subscription.delivered', $body['event']);
            $this->assertSame('Vendas', $body['data']['title']);
            $this->assertNotEmpty($body['data']['dashboard']['ulid']);
            $this->assertNotEmpty($body['data']['subscription']['ulid']);
            $this->assertNotEmpty($body['data']['tables'][0]['rows']);
            $this->assertTrue(WebhookPayload::verify(
                $request->body(),
                $request->header(WebhookPayload::SIGNATURE_HEADER)[0],
                $request->header(WebhookPayload::TIMESTAMP_HEADER)[0],
                'a-real-signing-secret',
            ));

            return true;
        });

        $this->assertNotNull($subscription->fresh()->last_sent_at);
    }

    public function test_a_subscription_can_live_entirely_on_channels(): void
    {
        Mail::fake();
        Http::fake([self::SLACK_URL => Http::response('ok', 200)]);

        [, $dashboard] = $this->scenario();
        $subscription = $this->subscription($dashboard, ['recipients' => []]);
        $subscription->channels()->sync([$this->slackChannel()->id]);

        $this->runSubscription($subscription);

        Mail::assertNothingSent();
        Http::assertSentCount(1);
        $this->assertNotNull($subscription->fresh()->last_sent_at);
    }

    public function test_a_subscription_with_no_destination_at_all_delivers_nothing(): void
    {
        Mail::fake();
        Http::fake();

        [, $dashboard] = $this->scenario();
        $subscription = $this->subscription($dashboard, ['recipients' => []]);

        $this->runSubscription($subscription);

        Mail::assertNothingSent();
        Http::assertNothingSent();
        $this->assertNull($subscription->fresh()->last_sent_at);
        $this->assertSame('skipped', $subscription->fresh()->toApiArray()['delivery']['status']);
        $this->assertSame('no_destination', $subscription->fresh()->toApiArray()['delivery']['reason']);
    }

    public function test_attachments_are_generated_and_attached_to_the_email(): void
    {
        Mail::fake();

        [, $dashboard] = $this->scenario();
        $subscription = $this->subscription($dashboard, ['attachments' => ['csv', 'xlsx']]);

        $this->runSubscription($subscription);

        Mail::assertSent(DashboardSubscriptionMail::class, function (DashboardSubscriptionMail $mail) {
            // One workbook + one csv for the single widget.
            $this->assertCount(2, $mail->files);
            $names = array_column($mail->files, 'filename');
            $this->assertTrue((bool) preg_grep('~^Vendas-\d{4}-\d{2}-\d{2}\.xlsx$~', $names));
            $this->assertTrue((bool) preg_grep('~^Vendas-Receita-por-país-\d{4}-\d{2}-\d{2}\.csv$~', $names));
            $this->assertSame([], $mail->notes);
            // The mailable really exposes them to the mailer.
            $this->assertCount(2, $mail->attachments());

            $csv = array_values(array_filter($mail->files, fn (array $f) => str_ends_with($f['filename'], '.csv')))[0];
            $this->assertStringContainsString('País,Receita', $csv['contents']);
            $this->assertStringContainsString('BR', $csv['contents']);

            return true;
        });
    }

    public function test_an_oversized_attachment_becomes_a_note_with_the_link(): void
    {
        Mail::fake();
        Http::fake([self::HOOK_URL => Http::response('', 204)]);
        config()->set('mad-dash.notifications.max_attachment_kb', 1);
        config()->set('mad-dash.notifications.studio_url', 'https://studio.example.com');

        [, $dashboard] = $this->scenario();
        $subscription = $this->subscription($dashboard, ['attachments' => ['xlsx']]);
        $subscription->channels()->sync([$this->webhookChannel()->id]);

        $this->runSubscription($subscription);

        Mail::assertSent(DashboardSubscriptionMail::class, function (DashboardSubscriptionMail $mail) {
            $this->assertSame([], $mail->files);
            $this->assertCount(1, $mail->notes);
            $this->assertStringContainsString('attachment limit', $mail->notes[0]);
            $this->assertStringContainsString('https://studio.example.com/dashboards/', $mail->notes[0]);

            return true;
        });

        // The note travels to machine consumers too — a webhook receiver that
        // expected a file has to be able to tell that one was dropped.
        Http::assertSent(function ($request) {
            $body = json_decode($request->body(), true);
            $this->assertStringContainsString('attachment limit', $body['data']['notes'][0]);

            return true;
        });
    }

    public function test_a_dead_channel_costs_only_its_own_delivery(): void
    {
        Mail::fake();
        config()->set('mad-dash.notifications.delivery.attempts', 1);
        Http::fake([self::SLACK_URL => Http::response('no_service', 404), self::HOOK_URL => Http::response('', 204)]);

        [, $dashboard] = $this->scenario();
        $slack = $this->slackChannel();
        $hook = $this->webhookChannel();
        $subscription = $this->subscription($dashboard);
        $subscription->channels()->sync([$slack->id, $hook->id]);

        $this->runSubscription($subscription);

        Mail::assertSent(DashboardSubscriptionMail::class, 1);
        $this->assertSame('HTTP 404: no_service', $slack->fresh()->last_error);
        $this->assertNotNull($hook->fresh()->last_delivery_at);
        // The watermark still moves: a broken channel must not cause a resend.
        $this->assertNotNull($subscription->fresh()->last_sent_at);
    }

    // ---- alerts ----------------------------------------------------------

    public function test_a_triggered_alert_reaches_email_slack_and_a_webhook(): void
    {
        Mail::fake();
        Http::fake([self::SLACK_URL => Http::response('ok', 200), self::HOOK_URL => Http::response('', 204)]);

        [$widget] = $this->scenario();

        $alert = WidgetAlert::create([
            'widget_id' => $widget->id,
            'metric_path' => 'revenue',
            'operator' => 'gt',
            'threshold' => 100,
            'aggregation' => 'max',
            'recipients' => ['ops@example.com'],
            'cooldown_minutes' => 60,
            'enabled' => true,
        ]);
        $alert->channels()->sync([$this->slackChannel()->id, $this->webhookChannel()->id]);

        $this->runAlert($alert);

        Mail::assertSent(WidgetAlertMail::class, 1);

        Http::assertSent(function ($request) {
            if ($request->url() !== self::SLACK_URL) {
                return false;
            }
            $encoded = (string) json_encode($request->data(), JSON_UNESCAPED_UNICODE);
            $this->assertStringContainsString('Receita por país', $encoded);
            // The threshold that fired must be visible in the chat message.
            $this->assertStringContainsString('Threshold:', $encoded);
            $this->assertStringContainsString('revenue', $encoded);

            return true;
        });

        Http::assertSent(function ($request) {
            if ($request->url() !== self::HOOK_URL) {
                return false;
            }
            $body = json_decode($request->body(), true);
            $this->assertSame('alert.triggered', $body['event']);
            $this->assertSame('gt', $body['data']['condition']['operator']);
            $this->assertEqualsWithDelta(100.0, $body['data']['condition']['threshold'], 1e-9);
            $this->assertGreaterThan(100, $body['data']['condition']['value']);
            $this->assertNotEmpty($body['data']['alert']['ulid']);
            $this->assertSame('revenue', $body['data']['metrics'][0]['label']);

            return true;
        });

        $this->assertNotNull($alert->fresh()->last_triggered_at);
    }

    public function test_an_alert_can_target_channels_without_any_recipient(): void
    {
        Mail::fake();
        Http::fake([self::SLACK_URL => Http::response('ok', 200)]);

        [$widget] = $this->scenario();

        $alert = WidgetAlert::create([
            'widget_id' => $widget->id,
            'metric_path' => 'revenue',
            'operator' => 'gt',
            'threshold' => 100,
            'aggregation' => 'max',
            'recipients' => [],
            'cooldown_minutes' => 60,
            'enabled' => true,
        ]);
        $alert->channels()->sync([$this->slackChannel()->id]);

        $this->runAlert($alert);

        Mail::assertNothingSent();
        Http::assertSentCount(1);
        $this->assertNotNull($alert->fresh()->last_triggered_at);
    }

    // ---- templates -------------------------------------------------------

    /**
     * Mail::fake() never renders a view, so every branch the new fields added
     * to the Blade templates needs an explicit render or it ships broken.
     */
    public function test_the_digest_template_renders_attachments_and_notes(): void
    {
        config()->set('mad-dash.notifications.studio_url', 'https://studio.example.com');

        $html = (new DashboardSubscriptionMail(
            dashboardName: 'Vendas',
            dashboardUrl: SendDashboardSubscription::studioUrl('/dashboards/abc'),
            widgets: [[
                'name' => 'Receita', 'headers' => ['País'], 'rows' => [['BR']],
                'total' => 1, 'truncated' => false, 'error' => null,
            ]],
            generatedAt: 'Mon, Aug 17, 2026 9:00 AM UTC',
            files: [['filename' => 'vendas-2026-08-17.xlsx', 'mime' => 'application/x', 'contents' => 'x']],
            notes: ['vendas.csv (7 MB) exceeds the 5 MB attachment limit and was not attached.'],
        ))->render();

        $this->assertStringContainsString('vendas-2026-08-17.xlsx', $html);
        $this->assertStringContainsString('exceeds the 5 MB attachment limit', $html);
        $this->assertStringContainsString('https://studio.example.com/dashboards/abc', $html);
    }

    public function test_the_test_mail_template_renders(): void
    {
        $html = (new NotificationTestMail(
            url: 'https://studio.example.com/settings',
            generatedAt: 'Mon, Aug 17, 2026 9:00 AM UTC',
        ))->render();

        $this->assertStringContainsString('Test notification', $html);
        $this->assertStringContainsString('https://studio.example.com/settings', $html);
    }

    // ---- the API surface -------------------------------------------------

    public function test_the_api_stores_channels_and_attachments_on_a_subscription(): void
    {
        [, $dashboard] = $this->scenario();
        $slack = $this->slackChannel();

        $created = $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/subscriptions", [
            'recipients' => ['ana@example.com'],
            'channels' => [$slack->ulid],
            'attachments' => ['xlsx'],
            'scheduleKind' => 'daily',
            'hour' => 8,
            'timezone' => 'UTC',
        ])
            ->assertCreated()
            ->assertJsonPath('data.channels', [$slack->ulid])
            ->assertJsonPath('data.attachments', ['xlsx']);

        $ulid = $created->json('data.ulid');

        $this->getJson("/api/v1/dashboards/{$dashboard->ulid}/subscriptions")
            ->assertOk()
            ->assertJsonPath('data.0.channels', [$slack->ulid]);

        // Channels can be dropped again as long as a recipient remains.
        $this->patchJson("/api/v1/dashboards/{$dashboard->ulid}/subscriptions/{$ulid}", ['channels' => []])
            ->assertOk()
            ->assertJsonPath('data.channels', []);
    }

    public function test_a_subscription_without_any_destination_is_rejected(): void
    {
        [, $dashboard] = $this->scenario();

        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/subscriptions", [
            'recipients' => [],
            'channels' => [],
            'scheduleKind' => 'daily',
            'hour' => 8,
        ])
            ->assertStatus(422)
            ->assertJsonPath('error.code', ErrorCodes::NOTIFICATION_NO_DESTINATION);

        // …and a channel-only subscription is fine.
        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/subscriptions", [
            'recipients' => [],
            'channels' => [$this->slackChannel()->ulid],
            'scheduleKind' => 'daily',
            'hour' => 8,
        ])->assertCreated();
    }

    public function test_an_unknown_channel_is_a_404(): void
    {
        [, $dashboard] = $this->scenario();

        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/subscriptions", [
            'recipients' => ['ana@example.com'],
            'channels' => ['01hzzzzzzzzzzzzzzzzzzzzzzz'],
            'scheduleKind' => 'daily',
            'hour' => 8,
        ])
            ->assertStatus(404)
            ->assertJsonPath('error.code', ErrorCodes::RESOURCE_NOT_FOUND);
    }

    public function test_the_api_stores_channels_on_an_alert(): void
    {
        [$widget] = $this->scenario();
        $slack = $this->slackChannel();

        $created = $this->postJson("/api/v1/widgets/{$widget->ulid}/alerts", [
            'metricPath' => 'revenue',
            'operator' => 'gt',
            'threshold' => 100,
            'aggregation' => 'max',
            'recipients' => [],
            'channels' => [$slack->ulid],
            'cooldownMinutes' => 60,
        ])
            ->assertCreated()
            ->assertJsonPath('data.channels', [$slack->ulid])
            ->assertJsonPath('data.recipients', []);

        $ulid = $created->json('data.ulid');

        $this->patchJson("/api/v1/widgets/{$widget->ulid}/alerts/{$ulid}", ['channels' => []])
            ->assertStatus(422)
            ->assertJsonPath('error.code', ErrorCodes::NOTIFICATION_NO_DESTINATION);
    }
}
