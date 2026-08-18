<?php

namespace Tests\Feature;

use App\Mail\NotificationTestMail;
use App\Models\NotificationChannel;
use App\Services\Notifications\ChannelDispatcher;
use App\Services\Notifications\NotificationMessage;
use App\Services\Notifications\SecretRedactor;
use App\Services\Notifications\WebhookPayload;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Http\Client\ConnectionException;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Mail;
use Illuminate\Support\Sleep;
use Tests\TestCase;

/**
 * The delivery layer: what gets retried, what does not, what a failure leaves
 * behind, and the guarantee that one dead channel cannot take the others down
 * with it.
 *
 * The isolation test is the one that matters operationally. A scheduler tick
 * fans a digest out to every channel of every subscription; if a revoked Slack
 * webhook could throw out of the dispatcher, one broken integration in one
 * organization would stop the tick for everybody.
 */
class NotificationDeliveryTest extends TestCase
{
    use RefreshDatabase;

    private const SLACK_URL = 'https://hooks.slack.com/services/T000/B000/abcdefghijklmnop';

    private const HOOK_URL = 'https://ops.example.com/hooks/mad-dash';

    protected function setUp(): void
    {
        parent::setUp();
        $this->actingAsOrgUser('admin');
        // Backoff is real time; faking it keeps the retry assertions honest
        // AND the suite fast.
        Sleep::fake();
    }

    private function dispatcher(): ChannelDispatcher
    {
        return app(ChannelDispatcher::class);
    }

    private function message(): NotificationMessage
    {
        return new NotificationMessage(
            kind: NotificationMessage::KIND_TEST,
            title: 'Acme',
            url: 'https://studio.example.com/settings',
            generatedAt: 'now',
            generatedAtIso: '2026-08-17T09:00:00+00:00',
        );
    }

    private function slack(array $overrides = []): NotificationChannel
    {
        return NotificationChannel::create(array_merge([
            'type' => 'slack', 'name' => '#vendas', 'config' => ['url' => self::SLACK_URL],
        ], $overrides));
    }

    private function webhook(array $config = []): NotificationChannel
    {
        return NotificationChannel::create([
            'type' => 'webhook',
            'name' => 'Ops',
            'config' => array_merge(['url' => self::HOOK_URL, 'secret' => 'a-real-signing-secret'], $config),
        ]);
    }

    // ---- retry / backoff -------------------------------------------------

    public function test_a_transient_failure_is_retried_with_exponential_backoff(): void
    {
        config()->set('mad-dash.notifications.delivery.attempts', 3);
        config()->set('mad-dash.notifications.delivery.backoff_ms', 500);

        Http::fake([self::SLACK_URL => Http::sequence()
            ->push('server error', 500)
            ->push('slow down', 429)
            ->push('ok', 200),
        ]);

        $result = $this->dispatcher()->deliver($this->slack(), $this->message());

        $this->assertTrue($result->ok);
        $this->assertSame(3, $result->attempts);
        Http::assertSentCount(3);
        // 500ms then 1s — the second wait is twice the first.
        Sleep::assertSlept(fn ($duration) => $duration->totalMilliseconds === 500.0, 1);
        Sleep::assertSlept(fn ($duration) => $duration->totalMilliseconds === 1000.0, 1);
    }

    public function test_a_connection_failure_is_transient_too(): void
    {
        config()->set('mad-dash.notifications.delivery.attempts', 2);

        Http::fake(fn () => throw new ConnectionException('cURL error 28: timeout for '.self::SLACK_URL));

        $result = $this->dispatcher()->deliver($this->slack(), $this->message());

        $this->assertFalse($result->ok);
        $this->assertSame(2, $result->attempts);
    }

    public function test_a_client_error_is_never_retried(): void
    {
        config()->set('mad-dash.notifications.delivery.attempts', 3);

        Http::fake([self::SLACK_URL => Http::response('invalid_payload', 400)]);

        $result = $this->dispatcher()->deliver($this->slack(), $this->message());

        $this->assertFalse($result->ok);
        $this->assertSame(1, $result->attempts, 'a 400 will fail identically on every retry');
        Http::assertSentCount(1);
        Sleep::assertNeverSlept();
    }

    public function test_a_hard_failure_is_stored_on_the_channel_and_a_success_clears_it(): void
    {
        config()->set('mad-dash.notifications.delivery.attempts', 1);
        $channel = $this->slack();

        Http::fake([self::SLACK_URL => Http::sequence()
            ->push('no_service', 404)
            ->push('ok', 200),
        ]);

        $this->dispatcher()->deliver($channel, $this->message());
        $channel->refresh();
        $this->assertSame('HTTP 404: no_service', $channel->last_error);
        $this->assertNotNull($channel->last_error_at);
        $this->assertNull($channel->last_delivery_at);

        $this->dispatcher()->deliver($channel, $this->message());
        $channel->refresh();
        $this->assertNull($channel->last_error);
        $this->assertNull($channel->last_error_at);
        $this->assertNotNull($channel->last_delivery_at);
    }

    public function test_a_stored_error_never_carries_the_webhook_url(): void
    {
        config()->set('mad-dash.notifications.delivery.attempts', 1);
        $channel = $this->slack();

        // The classic leak: the client quotes the URL it called.
        Http::fake(fn () => throw new ConnectionException('Failed to connect to '.self::SLACK_URL.' after 10000 ms'));

        $result = $this->dispatcher()->deliver($channel, $this->message());

        $this->assertStringNotContainsString('abcdefghijklmnop', (string) $result->error);
        $this->assertStringNotContainsString('abcdefghijklmnop', (string) $channel->fresh()->last_error);
        $this->assertStringContainsString('hooks.slack.com', (string) $channel->fresh()->last_error);
    }

    public function test_the_redactor_keeps_the_host_and_drops_everything_else(): void
    {
        $this->assertSame(
            'https://hooks.slack.com/[redacted]',
            SecretRedactor::url(self::SLACK_URL),
        );
        $this->assertSame('hooks.slack.com', SecretRedactor::host(self::SLACK_URL));
        $this->assertStringNotContainsString(
            'abcdefghijklmnop',
            SecretRedactor::text('POST '.self::SLACK_URL.' failed'),
        );
    }

    public function test_a_disabled_channel_is_skipped_rather_than_delivered(): void
    {
        Http::fake();
        $result = $this->dispatcher()->deliver($this->slack(['enabled' => false]), $this->message());

        $this->assertFalse($result->ok);
        $this->assertTrue($result->skipped);
        Http::assertNothingSent();
    }

    public function test_an_email_channel_with_no_recipients_fails_without_retrying(): void
    {
        Mail::fake();
        config()->set('mad-dash.notifications.delivery.attempts', 3);

        $channel = NotificationChannel::create([
            'type' => 'email', 'name' => 'Broken', 'config' => ['recipients' => []],
        ]);

        $result = $this->dispatcher()->deliver($channel, $this->message());

        $this->assertFalse($result->ok);
        $this->assertSame(1, $result->attempts);
        Mail::assertNothingSent();
    }

    // ---- isolation -------------------------------------------------------

    public function test_one_broken_channel_never_stops_the_others(): void
    {
        Mail::fake();
        config()->set('mad-dash.notifications.delivery.attempts', 1);

        $broken = $this->slack();
        $email = NotificationChannel::create([
            'type' => 'email', 'name' => 'Diretoria', 'config' => ['recipients' => ['ana@example.com']],
        ]);
        $hook = $this->webhook();

        Http::fake([
            self::SLACK_URL => Http::response('no_service', 404),
            self::HOOK_URL => Http::response('', 204),
        ]);

        $results = $this->dispatcher()->fanOut([$broken, $email, $hook], $this->message());

        $this->assertSame([false, true, true], array_map(fn ($result) => $result->ok, $results));
        Mail::assertSent(NotificationTestMail::class, 1);
        $this->assertSame('HTTP 404: no_service', $broken->fresh()->last_error);
        $this->assertNotNull($hook->fresh()->last_delivery_at);
    }

    public function test_an_unexpected_exception_is_contained_as_a_failed_result(): void
    {
        config()->set('mad-dash.notifications.delivery.attempts', 2);

        Http::fake(fn () => throw new \RuntimeException('something exploded'));

        $results = $this->dispatcher()->fanOut([$this->slack()], $this->message());

        $this->assertFalse($results[0]->ok);
        // Not retried: an unexpected exception is a bug, not a blip.
        $this->assertSame(1, $results[0]->attempts);
        $this->assertStringContainsString('something exploded', (string) $results[0]->error);
    }

    // ---- the wire --------------------------------------------------------

    public function test_a_webhook_delivery_is_signed_and_verifiable(): void
    {
        Http::fake([self::HOOK_URL => Http::response('', 202)]);
        $channel = $this->webhook();

        $this->dispatcher()->deliver($channel, $this->message());

        Http::assertSent(function ($request) {
            $raw = $request->body();

            $this->assertSame('application/json', $request->header('Content-Type')[0]);
            $this->assertSame('channel.test', $request->header(WebhookPayload::EVENT_HEADER)[0]);
            $this->assertNotEmpty($request->header(WebhookPayload::DELIVERY_HEADER)[0]);

            $this->assertTrue(WebhookPayload::verify(
                $raw,
                $request->header(WebhookPayload::SIGNATURE_HEADER)[0],
                $request->header(WebhookPayload::TIMESTAMP_HEADER)[0],
                'a-real-signing-secret',
            ), 'the receiver must be able to verify what we send');

            $this->assertFalse(WebhookPayload::verify(
                $raw,
                $request->header(WebhookPayload::SIGNATURE_HEADER)[0],
                $request->header(WebhookPayload::TIMESTAMP_HEADER)[0],
                'the-wrong-secret-value',
            ), 'a wrong secret must never verify');

            return true;
        });
    }

    public function test_an_unsigned_webhook_sends_no_signature_header(): void
    {
        Http::fake([self::HOOK_URL => Http::response('', 202)]);

        $this->dispatcher()->deliver($this->webhook(['secret' => '']), $this->message());

        Http::assertSent(fn ($request) => $request->header(WebhookPayload::SIGNATURE_HEADER) === []);
    }
}
