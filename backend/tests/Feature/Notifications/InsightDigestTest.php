<?php

namespace Tests\Feature\Notifications;

use App\Ai\Insights\InsightAgent;
use App\Jobs\SendDashboardSubscription;
use App\Mail\DashboardSubscriptionMail;
use App\Models\AiUsageCounter;
use App\Models\Dashboard;
use App\Models\DashboardSubscription;
use App\Models\NotificationChannel;
use App\Models\Widget;
use App\Services\Ai\OrgLlmKeyService;
use App\Services\Dashboards\SpecSourceResolver;
use App\Services\Notifications\BlockTabulator;
use App\Services\Notifications\WebhookPayload;
use App\Services\Widgets\WidgetRenderer;
use App\Support\TenantContext;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Mail;
use Illuminate\Support\Sleep;
use Laravel\Ai\Ai;
use Tests\ClientDatabaseTestCase;

/**
 * The scheduled INSIGHT digest, end to end.
 *
 * The behaviour under test is the product promise: the deterministic detector
 * runs first and always, the LLM only narrates what it flagged, and removing
 * the LLM removes prose rather than information. So every assertion here is
 * either about NUMBERS reaching the reader, or about the digest staying
 * correct with the AI switched off.
 *
 * The fixture is a purpose-built daily table (three regions, three flat weeks,
 * one region collapsing on the last day) because the shared sales fixture has
 * six orders and no anomaly can honestly be found in six orders.
 */
class InsightDigestTest extends ClientDatabaseTestCase
{
    private const SLACK_URL = 'https://hooks.slack.com/services/T000/B000/insightdigest01';

    private const HOOK_URL = 'https://ops.example.com/hooks/insights';

    private Dashboard $dashboard;

    private Widget $widget;

    protected function setUp(): void
    {
        parent::setUp();
        Sleep::fake();
    }

    /**
     * 21 consecutive days x 3 regions at 100/day. When `$collapse` is true the
     * last day of "sul" drops to 5, which is the anomaly every test below is
     * either finding or (in the flat case) correctly not finding.
     */
    private function seedDaily(bool $collapse): void
    {
        $pdo = $this->clientPdo;
        $pdo->exec('CREATE TABLE daily (d TEXT NOT NULL, region TEXT NOT NULL, amount REAL NOT NULL)');

        $start = new \DateTimeImmutable('2026-07-01');
        $regions = ['norte', 'sul', 'leste'];

        for ($day = 0; $day < 21; $day++) {
            $date = $start->modify("+{$day} days")->format('Y-m-d');
            foreach ($regions as $region) {
                $amount = ($collapse && $day === 20 && $region === 'sul') ? 5.0 : 100.0;
                $pdo->exec("INSERT INTO daily (d, region, amount) VALUES ('{$date}', '{$region}', {$amount})");
            }
        }
    }

    /** A daily revenue line chart, filterable by region — one series. */
    private function setupPublished(bool $collapse = true): void
    {
        $this->seedDaily($collapse);

        $this->widget = Widget::create([
            'data_source_id' => $this->dataSource()->id,
            'kind' => 'sql',
            'name' => 'Receita diária',
            'spec' => [
                'sql' => 'SELECT d AS dia, SUM(amount) AS receita FROM daily '
                    .'WHERE (:region IS NULL OR region = :region) GROUP BY d ORDER BY d',
                'params' => [[
                    'name' => 'region', 'label' => 'Região',
                    'kind' => 'search', 'type' => 'string', 'default' => '',
                ]],
                'map' => ['xCol' => 'dia', 'series' => [['name' => 'receita', 'col' => 'receita']]],
                'display' => ['type' => 'line'],
            ],
        ]);

        $this->dashboard = Dashboard::create([
            'name' => 'Receita',
            'slug' => 'receita-'.fake()->unique()->lexify('????'),
            'layout_json' => [['widget' => $this->widget->ulid, 'x' => 0, 'y' => 0, 'w' => 12, 'h' => 6]],
            'filters_json' => [[
                'key' => 'region', 'label' => 'Região', 'type' => 'select',
                'options' => [
                    ['value' => 'norte', 'label' => 'Norte'],
                    ['value' => 'sul', 'label' => 'Sul'],
                    ['value' => 'leste', 'label' => 'Leste'],
                ],
            ]],
        ]);

        $this->postJson("/api/v1/dashboards/{$this->dashboard->ulid}/publish")->assertOk();
        $this->dashboard->refresh();
    }

    private function subscription(array $overrides = []): DashboardSubscription
    {
        return DashboardSubscription::create(array_merge([
            'dashboard_id' => $this->dashboard->id,
            'mode' => DashboardSubscription::MODE_INSIGHT,
            'insight_json' => ['drill' => true],
            'recipients' => ['ana@example.com'],
            'schedule_kind' => 'daily',
            'hour' => 8,
            'timezone' => 'UTC',
            'enabled' => true,
        ], $overrides));
    }

    private function deliver(DashboardSubscription $subscription): void
    {
        (new SendDashboardSubscription($subscription->id))->handle(
            app(WidgetRenderer::class),
            app(SpecSourceResolver::class),
            app(BlockTabulator::class),
            app(TenantContext::class),
        );
    }

    private function withOrgKey(): void
    {
        app(OrgLlmKeyService::class)->set($this->organization, 'openrouter', 'sk-or-v1-org-key-digest');
    }

    private function fakeNarrator(string $text = 'A receita caiu 31,7% em 2026-07-21, puxada pela região sul.'): void
    {
        Ai::fakeAgent(InsightAgent::class, [$text]);
    }

    // ---- the deterministic half stands on its own ------------------------

    public function test_without_any_llm_key_the_digest_still_reports_the_findings(): void
    {
        Mail::fake();
        $this->setupPublished();

        $this->deliver($this->subscription());

        Mail::assertSent(DashboardSubscriptionMail::class, function (DashboardSubscriptionMail $mail): bool {
            $this->assertNotNull($mail->insights);
            $this->assertFalse($mail->insights['aiUsed'], 'No key means no narrative — and no pretending.');
            $this->assertSame('', $mail->insights['narrative']);
            $this->assertNotEmpty($mail->insights['lines'], 'The findings must ship without the AI.');
            $this->assertStringContainsString('anomalia', $mail->insights['summary']);

            return true;
        });

        // Nothing was spent.
        $this->assertDatabaseCount('ai_usage_counters', 0);
    }

    public function test_the_findings_carry_the_numbers_they_came_from(): void
    {
        Mail::fake();
        $this->setupPublished();

        $this->deliver($this->subscription());

        Mail::assertSent(DashboardSubscriptionMail::class, function (DashboardSubscriptionMail $mail): bool {
            $line = implode(' | ', $mail->insights['lines']);

            // The collapse: 300/day for three weeks, 205 on the last day.
            $this->assertStringContainsString('205', $line);
            $this->assertStringContainsString('2026-07-21', $line);
            $this->assertStringContainsString('Receita diária', $line);

            return true;
        });
    }

    public function test_a_dashboard_with_nothing_wrong_says_so_instead_of_inventing_a_story(): void
    {
        Mail::fake();
        $this->setupPublished(collapse: false);
        $this->withOrgKey();
        // The narrator is available — and must not be called at all.
        $this->fakeNarrator('NUNCA DEVERIA APARECER');

        $this->deliver($this->subscription());

        Mail::assertSent(DashboardSubscriptionMail::class, function (DashboardSubscriptionMail $mail): bool {
            $this->assertSame('Nenhuma anomalia relevante nas séries analisadas.', $mail->insights['summary']);
            $this->assertSame('', $mail->insights['narrative']);
            $this->assertSame([], $mail->insights['lines']);

            return true;
        });

        // No findings means no narration and no spend.
        $this->assertDatabaseCount('ai_usage_counters', 0);
    }

    // ---- the AI half, when it is there -----------------------------------

    public function test_with_an_organization_key_the_narrative_rides_along_with_the_numbers(): void
    {
        Mail::fake();
        $this->setupPublished();
        $this->withOrgKey();
        $this->fakeNarrator();

        $this->deliver($this->subscription());

        Mail::assertSent(DashboardSubscriptionMail::class, function (DashboardSubscriptionMail $mail): bool {
            $this->assertTrue($mail->insights['aiUsed']);
            $this->assertStringContainsString('região sul', $mail->insights['narrative']);
            // The narrative NEVER replaces the findings — falsifiability.
            $this->assertNotEmpty($mail->insights['lines']);

            return true;
        });

        $this->assertDatabaseHas('ai_usage_counters', [
            'organization_id' => $this->organization->id,
            'surface' => AiUsageCounter::SURFACE_DIGEST,
            'questions' => 1,
        ]);
    }

    public function test_a_plain_digest_subscription_is_completely_untouched(): void
    {
        Mail::fake();
        $this->setupPublished();
        $this->withOrgKey();
        $this->fakeNarrator();

        $this->deliver($this->subscription(['mode' => DashboardSubscription::MODE_DIGEST]));

        Mail::assertSent(DashboardSubscriptionMail::class, function (DashboardSubscriptionMail $mail): bool {
            $this->assertNull($mail->insights);

            return true;
        });

        $this->assertDatabaseCount('ai_usage_counters', 0);
    }

    // ---- root cause by drilling, bounded ---------------------------------

    public function test_the_drill_names_the_segment_that_moved(): void
    {
        Mail::fake();
        $this->setupPublished();

        $this->deliver($this->subscription());

        Mail::assertSent(DashboardSubscriptionMail::class, function (DashboardSubscriptionMail $mail): bool {
            $drills = $mail->insights['drills'];

            $this->assertNotEmpty($drills, 'A single-series widget must drill through the dashboard filters.');
            $this->assertSame('Região', $drills[0]['dimension']);
            $this->assertSame('sul', $drills[0]['leader']);

            $sul = $drills[0]['segments'][0];
            $this->assertSame(5.0, $sul['current']);
            $this->assertSame(100.0, $sul['baseline']);
            $this->assertSame(-95.0, $sul['delta']);

            return true;
        });
    }

    public function test_the_drill_respects_its_render_budget(): void
    {
        Mail::fake();
        config(['mad-dash.ai.digest.max_drills' => 2]);
        $this->setupPublished();

        $this->deliver($this->subscription());

        Mail::assertSent(DashboardSubscriptionMail::class, function (DashboardSubscriptionMail $mail): bool {
            $drills = $mail->insights['drills'];

            $this->assertCount(1, $drills, 'One metric, one drill.');
            $this->assertLessThanOrEqual(2, $drills[0]['renders']);
            $this->assertLessThanOrEqual(2, count($drills[0]['segments']));

            return true;
        });
    }

    public function test_the_drill_can_be_switched_off_per_subscription(): void
    {
        Mail::fake();
        $this->setupPublished();

        $this->deliver($this->subscription(['insight_json' => ['drill' => false]]));

        Mail::assertSent(DashboardSubscriptionMail::class, function (DashboardSubscriptionMail $mail): bool {
            $this->assertSame([], $mail->insights['drills']);
            // The findings themselves are unaffected.
            $this->assertNotEmpty($mail->insights['lines']);

            return true;
        });
    }

    public function test_a_zero_budget_disables_drilling_entirely(): void
    {
        Mail::fake();
        config(['mad-dash.ai.digest.max_drills' => 0]);
        $this->setupPublished();

        $this->deliver($this->subscription());

        Mail::assertSent(DashboardSubscriptionMail::class, function (DashboardSubscriptionMail $mail): bool {
            $this->assertSame([], $mail->insights['drills']);

            return true;
        });
    }

    // ---- delivery through every existing channel -------------------------

    public function test_the_insight_report_reaches_email_slack_and_a_webhook(): void
    {
        Mail::fake();
        Http::fake([self::SLACK_URL => Http::response('ok', 200), self::HOOK_URL => Http::response('', 204)]);

        $this->setupPublished();
        $this->withOrgKey();
        $this->fakeNarrator();

        $subscription = $this->subscription();
        $subscription->channels()->sync([
            NotificationChannel::create([
                'type' => 'slack', 'name' => '#dados', 'config' => ['url' => self::SLACK_URL],
            ])->id,
            NotificationChannel::create([
                'type' => 'webhook', 'name' => 'Ops',
                'config' => ['url' => self::HOOK_URL, 'secret' => 'a-real-signing-secret'],
            ])->id,
        ]);

        $this->deliver($subscription);

        Mail::assertSent(DashboardSubscriptionMail::class, 1);

        Http::assertSent(function ($request): bool {
            if ($request->url() !== self::SLACK_URL) {
                return false;
            }

            $encoded = (string) json_encode($request->data(), JSON_UNESCAPED_UNICODE);
            $this->assertStringContainsString('anomalia', $encoded);
            $this->assertStringContainsString('região sul', $encoded);
            $this->assertStringContainsString('205', $encoded);

            return true;
        });

        Http::assertSent(function ($request): bool {
            if ($request->url() !== self::HOOK_URL) {
                return false;
            }

            $body = json_decode($request->body(), true);
            $this->assertSame('insight.delivered', $body['event']);
            $this->assertTrue($body['data']['insights']['aiUsed']);
            $this->assertNotEmpty($body['data']['insights']['findings']);
            $this->assertNotEmpty($body['data']['insights']['drills']);
            // The webhook is a machine contract: numbers, never SQL.
            $this->assertStringNotContainsStringIgnoringCase('select', $request->body());
            $this->assertTrue(WebhookPayload::verify(
                $request->body(),
                $request->header(WebhookPayload::SIGNATURE_HEADER)[0],
                $request->header(WebhookPayload::TIMESTAMP_HEADER)[0],
                'a-real-signing-secret',
            ));

            return true;
        });
    }

    public function test_a_plain_digest_keeps_its_own_webhook_event_name(): void
    {
        Mail::fake();
        Http::fake([self::HOOK_URL => Http::response('', 204)]);

        $this->setupPublished();

        $subscription = $this->subscription(['mode' => DashboardSubscription::MODE_DIGEST, 'recipients' => []]);
        $subscription->channels()->sync([
            NotificationChannel::create([
                'type' => 'webhook', 'name' => 'Ops', 'config' => ['url' => self::HOOK_URL],
            ])->id,
        ]);

        $this->deliver($subscription);

        Http::assertSent(function ($request): bool {
            $body = json_decode($request->body(), true);
            $this->assertSame('subscription.delivered', $body['event']);
            $this->assertNull($body['data']['insights']);

            return true;
        });
    }

    public function test_the_subject_carries_the_verdict(): void
    {
        Mail::fake();
        $this->setupPublished(collapse: false);

        $this->deliver($this->subscription());

        Mail::assertSent(DashboardSubscriptionMail::class, function (DashboardSubscriptionMail $mail): bool {
            $this->assertStringContainsString(
                'Nenhuma anomalia relevante',
                (string) $mail->envelope()->subject,
            );

            return true;
        });
    }

    public function test_the_scheduling_watermark_moves_exactly_as_for_a_plain_digest(): void
    {
        Mail::fake();
        $this->setupPublished();

        $subscription = $this->subscription();
        $this->assertNull($subscription->last_sent_at);

        $this->deliver($subscription);

        $this->assertNotNull($subscription->refresh()->last_sent_at);
    }

    // ---- the API surface -------------------------------------------------

    public function test_the_subscription_endpoint_round_trips_the_mode(): void
    {
        $this->setupPublished();

        $created = $this->postJson("/api/v1/dashboards/{$this->dashboard->ulid}/subscriptions", [
            'recipients' => ['ana@example.com'],
            'scheduleKind' => 'daily',
            'hour' => 8,
            'mode' => 'insight',
            'insight' => ['drill' => false],
        ]);

        $created->assertCreated()
            ->assertJsonPath('data.mode', 'insight')
            ->assertJsonPath('data.insight.drill', false);

        $this->patchJson(
            "/api/v1/dashboards/{$this->dashboard->ulid}/subscriptions/{$created->json('data.ulid')}",
            ['mode' => 'digest'],
        )->assertOk()
            ->assertJsonPath('data.mode', 'digest')
            // The drill choice survives a round trip through the other mode.
            ->assertJsonPath('data.insight.drill', false);
    }

    public function test_an_existing_subscription_defaults_to_the_plain_digest(): void
    {
        $this->setupPublished();

        $created = $this->postJson("/api/v1/dashboards/{$this->dashboard->ulid}/subscriptions", [
            'recipients' => ['ana@example.com'],
            'scheduleKind' => 'daily',
            'hour' => 8,
        ]);

        $created->assertCreated()->assertJsonPath('data.mode', 'digest');
    }
}
