<?php

namespace Tests\Feature;

use App\Mail\NotificationTestMail;
use App\Models\Dashboard;
use App\Models\DashboardSubscription;
use App\Models\NotificationChannel;
use App\Models\Organization;
use App\Support\ErrorCodes;
use App\Support\TenantContext;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Mail;
use Tests\TestCase;

/**
 * Notification channel CRUD, the secrecy rules around `config`, and the test
 * button.
 *
 * Two invariants get most of the attention here, because both are the kind
 * that silently stops holding:
 *  - the config is ciphertext at rest and NEVER comes back over the API
 *    (an incoming-webhook URL is a bearer credential);
 *  - a generated signing secret is shown exactly once.
 */
class NotificationChannelTest extends TestCase
{
    use RefreshDatabase;

    private const SLACK_URL = 'https://hooks.slack.com/services/T000/B000/abcdefghijklmnop';

    private function emailPayload(array $overrides = []): array
    {
        return array_merge([
            'type' => 'email',
            'name' => 'Diretoria',
            'config' => ['recipients' => ['ana@example.com', 'bruno@example.com']],
        ], $overrides);
    }

    private function channel(array $attributes = []): NotificationChannel
    {
        return NotificationChannel::create(array_merge([
            'type' => 'email',
            'name' => 'Diretoria',
            'config' => ['recipients' => ['ana@example.com']],
        ], $attributes));
    }

    // ---- CRUD ------------------------------------------------------------

    public function test_an_admin_creates_channels_of_every_type(): void
    {
        $this->actingAsOrgUser('admin');

        $this->postJson('/api/v1/notification-channels', $this->emailPayload())
            ->assertCreated()
            ->assertJsonPath('data.type', 'email')
            ->assertJsonPath('data.name', 'Diretoria')
            ->assertJsonPath('data.enabled', true)
            ->assertJsonPath('data.recipientCount', 2)
            // Addresses come back so the edit form can prefill them; URLs and
            // secrets never do.
            ->assertJsonPath('data.recipients', ['ana@example.com', 'bruno@example.com'])
            ->assertJsonPath('data.summary', 'ana@example.com, bruno@example.com')
            ->assertJsonPath('data.lastDeliveryAt', null)
            ->assertJsonPath('data.lastError', null);

        $this->postJson('/api/v1/notification-channels', [
            'type' => 'slack',
            'name' => '#vendas',
            'config' => ['url' => self::SLACK_URL],
        ])
            ->assertCreated()
            // Only the HOST is echoed — the path is the credential.
            ->assertJsonPath('data.summary', 'hooks.slack.com')
            ->assertJsonPath('data.recipients', [])
            ->assertJsonPath('data.hasSecret', false);

        $this->postJson('/api/v1/notification-channels', [
            'type' => 'webhook',
            'name' => 'Ops',
            'config' => ['url' => 'https://ops.example.com/hooks/mad-dash'],
        ])
            ->assertCreated()
            ->assertJsonPath('data.summary', 'ops.example.com')
            ->assertJsonPath('data.hasSecret', true);

        $this->getJson('/api/v1/notification-channels')->assertOk()->assertJsonCount(3, 'data');
    }

    public function test_the_config_is_encrypted_at_rest_and_never_returned(): void
    {
        $this->actingAsOrgUser('admin');

        $response = $this->postJson('/api/v1/notification-channels', [
            'type' => 'slack',
            'name' => '#vendas',
            'config' => ['url' => self::SLACK_URL],
        ])->assertCreated();

        $this->assertArrayNotHasKey('config', $response->json('data'));

        // Ciphertext in the column, plaintext through the cast.
        $stored = (string) DB::table('notification_channels')->value('config');
        $this->assertNotSame('', $stored);
        $this->assertStringNotContainsString('hooks.slack.com', $stored);
        $this->assertSame(self::SLACK_URL, NotificationChannel::first()->url());

        // …and no listing path leaks it either.
        $list = $this->getJson('/api/v1/notification-channels')->assertOk()->json('data');
        $this->assertArrayNotHasKey('config', $list[0]);
        $this->assertStringNotContainsString('abcdefghijklmnop', json_encode($list));
    }

    public function test_a_generated_webhook_secret_is_returned_exactly_once(): void
    {
        $this->actingAsOrgUser('admin');

        $created = $this->postJson('/api/v1/notification-channels', [
            'type' => 'webhook',
            'name' => 'Ops',
            'config' => ['url' => 'https://ops.example.com/hooks'],
        ])->assertCreated();

        $secret = $created->json('data.secret');
        $this->assertIsString($secret);
        $this->assertSame(64, strlen($secret));

        $ulid = $created->json('data.ulid');

        // Never again: not on read, not on an unrelated update.
        $this->assertArrayNotHasKey('secret', $this->getJson('/api/v1/notification-channels')->json('data.0'));
        $this->assertArrayNotHasKey(
            'secret',
            $this->patchJson("/api/v1/notification-channels/{$ulid}", ['name' => 'Ops 2'])->json('data'),
        );

        // Rotation is explicit and hands over the new value once.
        $rotated = $this->patchJson("/api/v1/notification-channels/{$ulid}", [
            'config' => ['rotateSecret' => true],
        ])->assertOk()->json('data.secret');

        $this->assertIsString($rotated);
        $this->assertNotSame($secret, $rotated);
        $this->assertSame($rotated, NotificationChannel::first()->secret());
    }

    public function test_a_patch_keeps_the_stored_secret_and_url_when_not_sent(): void
    {
        $this->actingAsOrgUser('admin');

        $ulid = $this->postJson('/api/v1/notification-channels', [
            'type' => 'webhook',
            'name' => 'Ops',
            'config' => ['url' => 'https://ops.example.com/hooks', 'secret' => 'a-supplied-secret-value'],
        ])->assertCreated()->json('data.ulid');

        $this->patchJson("/api/v1/notification-channels/{$ulid}", ['enabled' => false])
            ->assertOk()
            ->assertJsonPath('data.enabled', false);

        $channel = NotificationChannel::first();
        $this->assertSame('a-supplied-secret-value', $channel->secret());
        $this->assertSame('https://ops.example.com/hooks', $channel->url());
    }

    public function test_an_email_channels_recipients_can_be_replaced(): void
    {
        $this->actingAsOrgUser('admin');
        $channel = $this->channel();

        $this->patchJson("/api/v1/notification-channels/{$channel->ulid}", [
            'config' => ['recipients' => ['carla@example.com']],
        ])
            ->assertOk()
            ->assertJsonPath('data.recipientCount', 1)
            ->assertJsonPath('data.summary', 'carla@example.com');
    }

    public function test_a_deleted_channel_is_detached_from_every_notification(): void
    {
        $this->actingAsOrgUser('admin');
        $channel = $this->channel();

        $dashboard = Dashboard::create([
            'name' => 'Vendas', 'slug' => 'vendas-'.fake()->unique()->lexify('????'), 'layout_json' => [],
        ]);
        $subscription = DashboardSubscription::create([
            'dashboard_id' => $dashboard->id,
            'recipients' => ['ana@example.com'],
            'schedule_kind' => 'daily', 'hour' => 8, 'timezone' => 'UTC', 'enabled' => true,
        ]);
        $subscription->channels()->sync([$channel->id]);

        $this->deleteJson("/api/v1/notification-channels/{$channel->ulid}")->assertNoContent();

        $this->getJson('/api/v1/notification-channels')->assertOk()->assertJsonCount(0, 'data');
        // The subscription survives, minus that destination.
        $this->assertSame([], $subscription->fresh()->channels()->pluck('ulid')->all());
        $this->assertSame(0, DB::table('dashboard_subscription_channels')->count());
    }

    // ---- validation ------------------------------------------------------

    public function test_each_type_reports_its_own_broken_field(): void
    {
        $this->actingAsOrgUser('admin');

        $this->postJson('/api/v1/notification-channels', $this->emailPayload([
            'config' => ['recipients' => ['not-an-email']],
        ]))
            ->assertStatus(422)
            ->assertJsonPath('error.code', ErrorCodes::NOTIFICATION_CHANNEL_INVALID)
            ->assertJsonPath('error.details.field', 'recipients');

        $this->postJson('/api/v1/notification-channels', $this->emailPayload(['config' => ['recipients' => []]]))
            ->assertStatus(422)
            ->assertJsonPath('error.details.field', 'recipients');

        // A Slack channel must really be a Slack incoming webhook.
        $this->postJson('/api/v1/notification-channels', [
            'type' => 'slack', 'name' => 'x', 'config' => ['url' => 'https://example.com/hook'],
        ])
            ->assertStatus(422)
            ->assertJsonPath('error.code', ErrorCodes::NOTIFICATION_CHANNEL_INVALID)
            ->assertJsonPath('error.details.field', 'url');

        $this->postJson('/api/v1/notification-channels', [
            'type' => 'webhook', 'name' => 'x', 'config' => ['url' => 'not a url'],
        ])
            ->assertStatus(422)
            ->assertJsonPath('error.details.field', 'url');

        $this->postJson('/api/v1/notification-channels', [
            'type' => 'webhook', 'name' => 'x',
            'config' => ['url' => 'https://ops.example.com/hooks', 'secret' => 'short'],
        ])
            ->assertStatus(422)
            ->assertJsonPath('error.details.field', 'secret');

        // Unknown type: plain request validation.
        $this->postJson('/api/v1/notification-channels', ['type' => 'sms', 'name' => 'x', 'config' => []])
            ->assertStatus(422)
            ->assertJsonPath('error.code', ErrorCodes::VALIDATION_FAILED);
    }

    public function test_a_hardened_instance_refuses_private_webhook_targets(): void
    {
        config()->set('mad-dash.security.block_private_networks', true);
        $this->actingAsOrgUser('admin');

        $this->postJson('/api/v1/notification-channels', [
            'type' => 'webhook', 'name' => 'x', 'config' => ['url' => 'https://127.0.0.1/hooks'],
        ])
            ->assertStatus(422)
            ->assertJsonPath('error.details.field', 'url');

        $this->postJson('/api/v1/notification-channels', [
            'type' => 'webhook', 'name' => 'x', 'config' => ['url' => 'http://ops.example.com/hooks'],
        ])
            ->assertStatus(422)
            ->assertJsonPath('error.details.field', 'url');
    }

    // ---- access ----------------------------------------------------------

    public function test_members_may_read_the_list_but_only_admins_write(): void
    {
        $this->actingAsOrgUser('admin');
        $channel = $this->channel();

        // An editor needs the list for the subscription picker…
        $this->actingAsOrgUser('editor', $this->organization);
        $this->getJson('/api/v1/notification-channels')->assertOk()->assertJsonCount(1, 'data');

        // …but may not create, edit, delete or test.
        $this->postJson('/api/v1/notification-channels', $this->emailPayload())
            ->assertStatus(403)->assertJsonPath('error.code', ErrorCodes::AUTH_FORBIDDEN);
        $this->patchJson("/api/v1/notification-channels/{$channel->ulid}", ['name' => 'x'])->assertStatus(403);
        $this->deleteJson("/api/v1/notification-channels/{$channel->ulid}")->assertStatus(403);
        $this->postJson("/api/v1/notification-channels/{$channel->ulid}/test")->assertStatus(403);
    }

    public function test_another_organizations_channel_is_a_404(): void
    {
        $this->actingAsOrgUser('admin');
        $mine = $this->channel();

        $other = Organization::create(['name' => 'Other', 'slug' => 'other-'.fake()->unique()->lexify('????')]);
        $this->actingAsOrgUser('admin', $other);
        app(TenantContext::class)->set($other);

        $this->getJson('/api/v1/notification-channels')->assertOk()->assertJsonCount(0, 'data');
        $this->patchJson("/api/v1/notification-channels/{$mine->ulid}", ['name' => 'x'])->assertStatus(404);
        $this->postJson("/api/v1/notification-channels/{$mine->ulid}/test")->assertStatus(404);
    }

    // ---- the test button -------------------------------------------------

    public function test_testing_an_email_channel_sends_a_real_message_and_reports_success(): void
    {
        Mail::fake();
        $this->actingAsOrgUser('admin');
        $channel = $this->channel(['config' => ['recipients' => ['ana@example.com', 'bruno@example.com']]]);

        $this->postJson("/api/v1/notification-channels/{$channel->ulid}/test")
            ->assertOk()
            ->assertJsonPath('data.ok', true)
            ->assertJsonPath('data.error', null);

        Mail::assertSent(NotificationTestMail::class, 2);
        $this->assertNotNull($channel->fresh()->last_delivery_at);
    }

    public function test_testing_a_slack_channel_posts_block_kit_and_reports_the_failure_inline(): void
    {
        $this->actingAsOrgUser('admin');
        $channel = $this->channel(['type' => 'slack', 'name' => '#vendas', 'config' => ['url' => self::SLACK_URL]]);

        // One stub sequence: the first test succeeds, the second is rejected.
        Http::fake([
            self::SLACK_URL => Http::sequence()
                ->push('ok', 200)
                ->push('no_service', 404),
        ]);

        $this->postJson("/api/v1/notification-channels/{$channel->ulid}/test")
            ->assertOk()
            ->assertJsonPath('data.ok', true)
            ->assertJsonPath('data.channel.lastError', null);

        Http::assertSent(function ($request) {
            $body = $request->data();

            return isset($body['blocks'][0]['type']) && $body['blocks'][0]['type'] === 'header';
        });

        // A rejected webhook is a RESULT, not an HTTP error of our own.
        $this->postJson("/api/v1/notification-channels/{$channel->ulid}/test")
            ->assertOk()
            ->assertJsonPath('data.ok', false)
            ->assertJsonPath('data.error', 'HTTP 404: no_service')
            ->assertJsonPath('data.channel.lastError', 'HTTP 404: no_service');
    }

    public function test_a_disabled_channel_can_still_be_tested(): void
    {
        Mail::fake();
        $this->actingAsOrgUser('admin');
        $channel = $this->channel(['enabled' => false]);

        $this->postJson("/api/v1/notification-channels/{$channel->ulid}/test")
            ->assertOk()
            ->assertJsonPath('data.ok', true);
    }
}
