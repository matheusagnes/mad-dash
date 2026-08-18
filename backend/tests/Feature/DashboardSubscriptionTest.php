<?php

namespace Tests\Feature;

use App\Jobs\SendDashboardSubscription;
use App\Mail\DashboardSubscriptionMail;
use App\Models\Dashboard;
use App\Models\DashboardSubscription;
use App\Models\DataSource;
use App\Models\Organization;
use App\Models\Widget;
use App\Services\Dashboards\SpecSourceResolver;
use App\Services\Notifications\BlockTabulator;
use App\Services\Widgets\WidgetRenderer;
use App\Support\ErrorCodes;
use App\Support\TenantContext;
use Carbon\CarbonImmutable;
use Illuminate\Support\Facades\Mail;
use Illuminate\Support\Facades\Queue;
use Tests\ClientDatabaseTestCase;

/**
 * Dashboard email subscriptions end to end: CRUD + validation, the scheduler's
 * dispatch decision, and the job's two hard guarantees — it reports the
 * PUBLISHED snapshot only, and it never reads across organizations.
 */
class DashboardSubscriptionTest extends ClientDatabaseTestCase
{
    private function revenueWidget(DataSource $dataSource, string $name = 'Revenue by country'): Widget
    {
        return Widget::create([
            'data_source_id' => $dataSource->id,
            'kind' => 'sql',
            'name' => $name,
            'spec' => [
                'sql' => 'SELECT c.country AS country, SUM(o.total) AS revenue '
                    .'FROM orders o JOIN customers c ON c.id = o.customer_id GROUP BY c.country',
                'params' => [],
                'map' => ['columns' => [['key' => 'country', 'label' => 'Country'], ['key' => 'revenue', 'label' => 'Revenue']]],
                'display' => ['type' => 'table'],
            ],
        ]);
    }

    private function dashboardWith(Widget ...$widgets): Dashboard
    {
        return Dashboard::create([
            'name' => 'Sales',
            'slug' => 'sales-'.fake()->unique()->lexify('????'),
            'layout_json' => array_map(fn (Widget $w, int $i) => [
                'widget' => $w->ulid, 'x' => 0, 'y' => $i * 4, 'w' => 6, 'h' => 4,
            ], $widgets, array_keys($widgets)),
        ]);
    }

    private function payload(array $overrides = []): array
    {
        return array_merge([
            'recipients' => ['ana@example.com', 'bruno@example.com'],
            'scheduleKind' => 'daily',
            'hour' => 8,
            'timezone' => 'America/Sao_Paulo',
        ], $overrides);
    }

    // ---- CRUD ------------------------------------------------------------

    public function test_editor_creates_a_daily_subscription_and_gets_the_next_run(): void
    {
        $this->seedSales();
        $dashboard = $this->dashboardWith($this->revenueWidget($this->dataSource()));

        $response = $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/subscriptions", $this->payload());

        $response->assertCreated()
            ->assertJsonPath('data.scheduleKind', 'daily')
            ->assertJsonPath('data.hour', 8)
            ->assertJsonPath('data.timezone', 'America/Sao_Paulo')
            ->assertJsonPath('data.enabled', true)
            ->assertJsonPath('data.lastSentAt', null);

        $this->assertSame(['ana@example.com', 'bruno@example.com'], $response->json('data.recipients'));
        $this->assertNotNull($response->json('data.nextRunAt'));

        $this->assertDatabaseHas('dashboard_subscriptions', [
            'dashboard_id' => $dashboard->id,
            'organization_id' => $this->organization->id,
            'schedule_kind' => 'daily',
        ]);
    }

    public function test_monthday_beyond_28_is_clamped_on_write(): void
    {
        $this->seedSales();
        $dashboard = $this->dashboardWith($this->revenueWidget($this->dataSource()));

        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/subscriptions", $this->payload([
            'scheduleKind' => 'monthly',
            'monthday' => 31,
        ]))->assertCreated()->assertJsonPath('data.monthday', 28);
    }

    public function test_switching_the_kind_clears_the_parts_that_no_longer_apply(): void
    {
        $this->seedSales();
        $dashboard = $this->dashboardWith($this->revenueWidget($this->dataSource()));

        $ulid = $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/subscriptions", $this->payload([
            'scheduleKind' => 'weekly',
            'weekday' => 3,
        ]))->assertCreated()->json('data.ulid');

        $this->patchJson("/api/v1/dashboards/{$dashboard->ulid}/subscriptions/{$ulid}", ['scheduleKind' => 'daily'])
            ->assertOk()
            ->assertJsonPath('data.scheduleKind', 'daily')
            ->assertJsonPath('data.weekday', null);
    }

    public function test_patch_can_disable_and_replace_recipients(): void
    {
        $this->seedSales();
        $dashboard = $this->dashboardWith($this->revenueWidget($this->dataSource()));
        $ulid = $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/subscriptions", $this->payload())
            ->json('data.ulid');

        $this->patchJson("/api/v1/dashboards/{$dashboard->ulid}/subscriptions/{$ulid}", [
            'enabled' => false,
            'recipients' => ['carla@example.com'],
        ])
            ->assertOk()
            ->assertJsonPath('data.enabled', false)
            ->assertJsonPath('data.recipients', ['carla@example.com'])
            // untouched fields survive a partial patch
            ->assertJsonPath('data.hour', 8);
    }

    public function test_index_lists_and_delete_removes(): void
    {
        $this->seedSales();
        $dashboard = $this->dashboardWith($this->revenueWidget($this->dataSource()));
        $ulid = $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/subscriptions", $this->payload())
            ->json('data.ulid');

        $this->getJson("/api/v1/dashboards/{$dashboard->ulid}/subscriptions")
            ->assertOk()
            ->assertJsonCount(1, 'data');

        $this->deleteJson("/api/v1/dashboards/{$dashboard->ulid}/subscriptions/{$ulid}")->assertNoContent();

        $this->getJson("/api/v1/dashboards/{$dashboard->ulid}/subscriptions")
            ->assertOk()
            ->assertJsonCount(0, 'data');
    }

    public function test_bad_emails_and_oversized_lists_are_rejected(): void
    {
        $this->seedSales();
        $dashboard = $this->dashboardWith($this->revenueWidget($this->dataSource()));

        $response = $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/subscriptions", $this->payload([
            'recipients' => ['ana@example.com', 'not-an-email'],
        ]))->assertStatus(422)->assertJsonPath('error.code', ErrorCodes::VALIDATION_FAILED);

        // Only the offending entry is reported, by index, as rule keys.
        $this->assertSame(['recipients.1' => ['email:rfc']], $response->json('error.details'));

        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/subscriptions", $this->payload([
            'recipients' => array_map(fn (int $i) => "u{$i}@example.com", range(1, 21)),
        ]))->assertStatus(422)->assertJsonPath('error.code', ErrorCodes::VALIDATION_FAILED);

        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/subscriptions", $this->payload([
            'scheduleKind' => 'yearly',
        ]))->assertStatus(422)->assertJsonPath('error.code', ErrorCodes::VALIDATION_FAILED);

        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/subscriptions", $this->payload([
            'hour' => 24,
        ]))->assertStatus(422)->assertJsonPath('error.code', ErrorCodes::VALIDATION_FAILED);
    }

    public function test_inconsistent_cadences_report_the_offending_field(): void
    {
        $this->seedSales();
        $dashboard = $this->dashboardWith($this->revenueWidget($this->dataSource()));

        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/subscriptions", $this->payload([
            'scheduleKind' => 'weekly',
        ]))
            ->assertStatus(422)
            ->assertJsonPath('error.code', ErrorCodes::SUBSCRIPTION_SCHEDULE_INVALID)
            ->assertJsonPath('error.details.field', 'weekday');

        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/subscriptions", $this->payload([
            'scheduleKind' => 'monthly',
        ]))
            ->assertStatus(422)
            ->assertJsonPath('error.details.field', 'monthday');

        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/subscriptions", $this->payload([
            'timezone' => 'Mars/Olympus_Mons',
        ]))
            ->assertStatus(422)
            ->assertJsonPath('error.code', ErrorCodes::SUBSCRIPTION_SCHEDULE_INVALID)
            ->assertJsonPath('error.details.field', 'timezone');
    }

    public function test_a_viewer_may_list_but_not_write(): void
    {
        $this->seedSales();
        $dashboard = $this->dashboardWith($this->revenueWidget($this->dataSource()));

        $this->actingAsOrgUser('viewer', $this->organization);

        $this->getJson("/api/v1/dashboards/{$dashboard->ulid}/subscriptions")->assertOk();
        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/subscriptions", $this->payload())
            ->assertStatus(403)
            ->assertJsonPath('error.code', ErrorCodes::AUTH_FORBIDDEN);
    }

    public function test_another_organizations_dashboard_is_a_404(): void
    {
        $this->seedSales();
        $dashboard = $this->dashboardWith($this->revenueWidget($this->dataSource()));

        $this->actingAsOrgUser('owner'); // brand new organization
        $this->getJson("/api/v1/dashboards/{$dashboard->ulid}/subscriptions")
            ->assertStatus(404)
            ->assertJsonPath('error.code', ErrorCodes::RESOURCE_NOT_FOUND);
    }

    // ---- scheduler dispatch ---------------------------------------------

    public function test_the_command_queues_only_due_published_subscriptions(): void
    {
        Queue::fake();
        $this->travelTo(CarbonImmutable::parse('2026-03-10T09:00:00Z'));

        $this->seedSales();
        $dashboard = $this->dashboardWith($this->revenueWidget($this->dataSource()));
        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/publish")->assertOk();

        // Owed: 08:00 today has passed and the watermark predates it.
        $due = $this->subscription($dashboard, ['hour' => 8], createdAt: '2026-03-09T00:00:00Z');
        // Not owed: its last occurrence (yesterday 23:00) predates creation.
        $this->subscription($dashboard, ['hour' => 23], createdAt: '2026-03-10T00:00:00Z');
        // Owed by cadence, but switched off.
        $this->subscription($dashboard, ['hour' => 8, 'enabled' => false], createdAt: '2026-03-09T00:00:00Z');

        $this->artisan('mad-dash:send-subscriptions')->assertExitCode(0);

        Queue::assertPushed(SendDashboardSubscription::class, 1);
        Queue::assertPushed(
            SendDashboardSubscription::class,
            fn (SendDashboardSubscription $job) => $job->subscriptionId === $due->id,
        );
    }

    public function test_an_unpublished_dashboard_is_never_dispatched(): void
    {
        Queue::fake();
        $this->travelTo(CarbonImmutable::parse('2026-03-10T09:00:00Z'));

        $this->seedSales();
        $dashboard = $this->dashboardWith($this->revenueWidget($this->dataSource()));
        $this->subscription($dashboard, ['hour' => 8], createdAt: '2026-03-09T00:00:00Z');

        $this->artisan('mad-dash:send-subscriptions')->assertExitCode(0);

        Queue::assertNothingPushed();
    }

    // ---- the job ---------------------------------------------------------

    public function test_the_job_mails_the_published_snapshot_and_stamps_the_watermark(): void
    {
        Mail::fake();
        $this->seedSales();
        $widget = $this->revenueWidget($this->dataSource());
        $dashboard = $this->dashboardWith($widget);
        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/publish")->assertOk();

        // The DRAFT is renamed after publishing — the digest must not see it.
        $widget->update(['name' => 'Draft-only name']);

        $subscription = $this->subscription($dashboard, ['hour' => 8]);

        $this->runJob($subscription);

        Mail::assertSent(DashboardSubscriptionMail::class, 2); // one per recipient
        Mail::assertSent(DashboardSubscriptionMail::class, function (DashboardSubscriptionMail $mail) {
            $this->assertSame('Sales', $mail->dashboardName);
            $this->assertCount(1, $mail->widgets);
            $this->assertSame('Revenue by country', $mail->widgets[0]['name']);
            // Real rows from the sales fixture, tabulated.
            $this->assertSame(['Country', 'Revenue'], $mail->widgets[0]['headers']);
            $this->assertNotEmpty($mail->widgets[0]['rows']);
            $this->assertNull($mail->widgets[0]['error']);

            return true;
        });

        $this->assertNotNull($subscription->refresh()->last_sent_at);
    }

    public function test_the_job_skips_an_unpublished_dashboard_without_mailing(): void
    {
        Mail::fake();
        $this->seedSales();
        $dashboard = $this->dashboardWith($this->revenueWidget($this->dataSource()));
        $subscription = $this->subscription($dashboard, ['hour' => 8]);

        $this->runJob($subscription);

        Mail::assertNothingSent();
        $this->assertNull($subscription->refresh()->last_sent_at);
    }

    /**
     * Tenancy is the one thing a queued job cannot inherit from a request: the
     * global scope is inert in a worker until TenantContext is primed. Here org
     * B's job runs while org A's context is still the ambient one — it must
     * still render org B's dashboard, and org A's subscription must be
     * untouched.
     */
    public function test_a_job_never_renders_across_organizations(): void
    {
        Mail::fake();
        $this->seedSales();

        // --- organization A -------------------------------------------------
        $this->actingAsOrgUser('owner');
        $orgA = $this->organization;
        $dashboardA = $this->dashboardWith($this->revenueWidget($this->dataSource(), 'A widget'));
        $this->postJson("/api/v1/dashboards/{$dashboardA->ulid}/publish")->assertOk();
        $subscriptionA = $this->subscription($dashboardA, ['hour' => 8]);

        // --- organization B -------------------------------------------------
        $this->actingAsOrgUser('owner');
        $orgB = $this->organization;
        $this->assertNotSame($orgA->id, $orgB->id);
        $dashboardB = $this->dashboardWith($this->revenueWidget($this->dataSource(), 'B widget'));
        $this->postJson("/api/v1/dashboards/{$dashboardB->ulid}/publish")->assertOk();
        $subscriptionB = $this->subscription($dashboardB, ['hour' => 8]);

        // Ambient context is org A's, mirroring a worker that just finished an
        // org-A job. The job must overwrite it, not inherit it.
        app(TenantContext::class)->set($orgA);
        $this->runJob($subscriptionB);

        Mail::assertSent(DashboardSubscriptionMail::class, function (DashboardSubscriptionMail $mail) {
            return $mail->widgets !== [] && $mail->widgets[0]['name'] === 'B widget';
        });

        // The job re-primed the context to its own organization…
        $this->assertSame($orgB->id, app(TenantContext::class)->organizationId());
        $this->assertNotNull($subscriptionB->refresh()->last_sent_at);

        // …and org A's subscription was not touched.
        app(TenantContext::class)->set($orgA);
        $this->assertNull($subscriptionA->refresh()->last_sent_at);
    }

    public function test_a_widget_that_fails_to_render_degrades_to_a_note(): void
    {
        Mail::fake();
        $this->seedSales();
        $good = $this->revenueWidget($this->dataSource(), 'Good');
        $broken = Widget::create([
            'data_source_id' => $good->data_source_id,
            'kind' => 'sql',
            'name' => 'Broken',
            'spec' => [
                'sql' => 'SELECT * FROM table_that_does_not_exist',
                'params' => [],
                'map' => [],
                'display' => ['type' => 'table'],
            ],
        ]);
        $dashboard = $this->dashboardWith($good, $broken);
        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/publish")->assertOk();

        $this->runJob($this->subscription($dashboard, ['hour' => 8]));

        Mail::assertSent(DashboardSubscriptionMail::class, function (DashboardSubscriptionMail $mail) {
            $this->assertCount(2, $mail->widgets);
            $this->assertNull($mail->widgets[0]['error']);
            $this->assertNotNull($mail->widgets[1]['error']);

            return true;
        });
    }

    public function test_the_digest_caps_the_rows_it_emails(): void
    {
        Mail::fake();
        config()->set('mad-dash.notifications.max_rows', 2);
        $this->seedSales();
        $dashboard = $this->dashboardWith($this->revenueWidget($this->dataSource()));
        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/publish")->assertOk();

        $this->runJob($this->subscription($dashboard, ['hour' => 8]));

        Mail::assertSent(DashboardSubscriptionMail::class, function (DashboardSubscriptionMail $mail) {
            $this->assertCount(2, $mail->widgets[0]['rows']);
            $this->assertSame(4, $mail->widgets[0]['total']);
            $this->assertTrue($mail->widgets[0]['truncated']);

            return true;
        });
    }

    // ---- helpers ---------------------------------------------------------

    private function subscription(Dashboard $dashboard, array $overrides = [], ?string $createdAt = null): DashboardSubscription
    {
        $subscription = DashboardSubscription::create(array_merge([
            'dashboard_id' => $dashboard->id,
            'recipients' => ['ana@example.com', 'bruno@example.com'],
            'schedule_kind' => 'daily',
            'hour' => 8,
            'timezone' => 'UTC',
            'enabled' => true,
        ], $overrides));

        if ($createdAt !== null) {
            $subscription->forceFill(['created_at' => CarbonImmutable::parse($createdAt)])->save();
        }

        return $subscription->refresh();
    }

    private function runJob(DashboardSubscription $subscription): void
    {
        (new SendDashboardSubscription($subscription->id))->handle(
            app(WidgetRenderer::class),
            app(SpecSourceResolver::class),
            app(BlockTabulator::class),
            app(TenantContext::class),
        );
    }

    /**
     * Mail::fake() never renders the view, so the Blade template would ship
     * broken without this: build the mailable the job builds and render it.
     */
    public function test_the_digest_template_renders_the_tables_and_the_deep_link(): void
    {
        config()->set('mad-dash.notifications.studio_url', 'https://studio.example.com');

        $html = (new DashboardSubscriptionMail(
            dashboardName: 'Vendas',
            dashboardUrl: SendDashboardSubscription::studioUrl('/dashboards/abc'),
            widgets: [
                [
                    'name' => 'Receita por país',
                    'headers' => ['País', 'Receita'],
                    'rows' => [['BR', '200.5']],
                    'total' => 4,
                    'truncated' => true,
                    'error' => null,
                ],
                [
                    'name' => 'Quebrado',
                    'headers' => [],
                    'rows' => [],
                    'total' => 0,
                    'truncated' => false,
                    'error' => 'This widget could not be rendered.',
                ],
            ],
            generatedAt: 'Mon, Mar 10, 2026 9:00 AM UTC',
        ))->render();

        $this->assertStringContainsString('Vendas', $html);
        $this->assertStringContainsString('Receita por país', $html);
        $this->assertStringContainsString('<td style=', $html);
        $this->assertStringContainsString('200.5', $html);
        // Truncation offers the way to the rest…
        $this->assertStringContainsString('Showing 1 of 4 rows', $html);
        $this->assertStringContainsString('https://studio.example.com/dashboards/abc', $html);
        // …and a failed cell degrades to a note rather than breaking the mail.
        $this->assertStringContainsString('This widget could not be rendered.', $html);
        // v1 sends no images at all.
        $this->assertStringNotContainsString('<img', $html);
    }

    public function test_organization_relation_is_populated_from_the_tenant_context(): void
    {
        $this->seedSales();
        $dashboard = $this->dashboardWith($this->revenueWidget($this->dataSource()));
        $subscription = $this->subscription($dashboard);

        $this->assertInstanceOf(Organization::class, $subscription->organization);
        $this->assertSame($this->organization->id, $subscription->organization_id);
    }
}
