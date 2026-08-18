<?php

namespace Tests\Unit\Notifications;

use App\Models\NotificationChannel;
use App\Services\Notifications\NotificationMessage;
use App\Services\Notifications\WebhookPayload;
use PHPUnit\Framework\TestCase;

/**
 * The webhook contract: a stable payload shape and a signature a receiver can
 * actually verify.
 *
 * The signature tests are the important half. A webhook whose signature
 * "verifies" against the wrong secret, or that a replayer can resend an hour
 * later, is worse than an unsigned one — it advertises a guarantee it does not
 * provide. Both failure modes are pinned here.
 */
class WebhookPayloadTest extends TestCase
{
    private WebhookPayload $payload;

    protected function setUp(): void
    {
        parent::setUp();
        $this->payload = new WebhookPayload;
    }

    private function channel(): NotificationChannel
    {
        $channel = new NotificationChannel(['type' => 'webhook', 'name' => 'Ops']);
        $channel->ulid = '01hxxxxxxxxxxxxxxxxxxxxxxx';

        return $channel;
    }

    private function message(string $kind = NotificationMessage::KIND_ALERT): NotificationMessage
    {
        return new NotificationMessage(
            kind: $kind,
            title: 'Receita por país',
            url: 'https://studio.example.com/widgets/w1',
            generatedAt: 'Mon, Aug 17, 2026 9:00 AM UTC',
            generatedAtIso: '2026-08-17T09:00:00+00:00',
            metrics: [['label' => 'revenue', 'value' => 1234.5, 'display' => '1234.5', 'aggregate' => 'sum']],
            condition: [
                'metric' => 'revenue', 'operator' => 'gt', 'threshold' => 1000.0,
                'value' => 1234.5, 'display' => '1234.5', 'aggregation' => 'sum',
                'text' => '1234.5 > 1000',
            ],
            tables: [[
                'name' => 'Receita', 'headers' => ['País', 'Receita'],
                'rows' => [['BR', '1234.5']], 'total' => 1, 'truncated' => false, 'error' => null,
            ]],
            context: [
                'widget' => ['ulid' => 'w1', 'name' => 'Receita por país'],
                'alert' => ['ulid' => 'a1'],
                'organization' => ['ulid' => 'o1', 'name' => 'Acme'],
            ],
        );
    }

    // ---- payload shape ---------------------------------------------------

    public function test_the_payload_carries_the_documented_top_level_contract(): void
    {
        $body = $this->payload->body($this->channel(), $this->message(), 'd1', 1_776_000_000);

        $this->assertSame(
            ['version', 'event', 'deliveryId', 'timestamp', 'sentAt', 'channel', 'data'],
            array_keys($body),
        );
        $this->assertSame(1, $body['version']);
        $this->assertSame('alert.triggered', $body['event']);
        $this->assertSame('d1', $body['deliveryId']);
        $this->assertSame(1_776_000_000, $body['sentAt']);
        // The RFC 3339 timestamp and the unix one are the same instant.
        $this->assertSame(1_776_000_000, strtotime((string) $body['timestamp']));
        $this->assertSame('Ops', $body['channel']['name']);
    }

    public function test_every_event_kind_has_its_own_routing_string(): void
    {
        $names = array_map(
            fn (string $kind) => $this->payload->body($this->channel(), $this->message($kind), 'd', 1)['event'],
            [NotificationMessage::KIND_SUBSCRIPTION, NotificationMessage::KIND_ALERT, NotificationMessage::KIND_TEST],
        );

        $this->assertSame(['subscription.delivered', 'alert.triggered', 'channel.test'], $names);
    }

    public function test_data_carries_metrics_condition_tables_and_the_object_ids(): void
    {
        $data = $this->payload->body($this->channel(), $this->message(), 'd1', 1)['data'];

        $this->assertSame('Receita por país', $data['title']);
        $this->assertSame('https://studio.example.com/widgets/w1', $data['url']);
        $this->assertSame('2026-08-17T09:00:00+00:00', $data['generatedAt']);
        $this->assertSame(1234.5, $data['metrics'][0]['value']);
        $this->assertSame('sum', $data['metrics'][0]['aggregate']);
        $this->assertSame('gt', $data['condition']['operator']);
        $this->assertSame(1000.0, $data['condition']['threshold']);
        $this->assertSame([['BR', '1234.5']], $data['tables'][0]['rows']);
        // Context ids are merged in flat, so a receiver reads data.widget.ulid.
        $this->assertSame('w1', $data['widget']['ulid']);
        $this->assertSame('a1', $data['alert']['ulid']);
        $this->assertSame('o1', $data['organization']['ulid']);
    }

    public function test_a_digest_payload_has_a_null_condition(): void
    {
        $body = $this->payload->body(
            $this->channel(),
            new NotificationMessage(
                kind: NotificationMessage::KIND_SUBSCRIPTION,
                title: 'Vendas',
                url: 'https://studio.example.com/dashboards/d1',
                generatedAt: 'now',
                generatedAtIso: '2026-08-17T09:00:00+00:00',
            ),
            'd1',
            1,
        );

        $this->assertNull($body['data']['condition']);
        $this->assertSame([], $body['data']['metrics']);
    }

    public function test_the_json_keeps_slashes_and_accents_readable(): void
    {
        $raw = $this->payload->encode($this->payload->body($this->channel(), $this->message(), 'd1', 1));

        $this->assertStringContainsString('https://studio.example.com', $raw);
        $this->assertStringContainsString('País', $raw);
    }

    // ---- signature -------------------------------------------------------

    public function test_the_signature_is_an_hmac_of_the_raw_body(): void
    {
        $raw = '{"hello":"world"}';

        $this->assertSame(
            'sha256='.hash_hmac('sha256', $raw, 's3cret-s3cret-s3'),
            $this->payload->sign($raw, 's3cret-s3cret-s3'),
        );
    }

    public function test_no_secret_means_no_signature_header_at_all(): void
    {
        $headers = $this->payload->headers($this->message(), '{}', '', 'd1', 1_776_000_000);

        $this->assertArrayNotHasKey(WebhookPayload::SIGNATURE_HEADER, $headers);
        // The routing headers are still there — an unsigned webhook is honest
        // about being unsigned rather than shipping a header nobody can check.
        $this->assertSame('alert.triggered', $headers[WebhookPayload::EVENT_HEADER]);
        $this->assertSame('1776000000', $headers[WebhookPayload::TIMESTAMP_HEADER]);
        $this->assertSame('d1', $headers[WebhookPayload::DELIVERY_HEADER]);
    }

    public function test_verification_accepts_the_signature_we_send(): void
    {
        $secret = 'a-very-real-signing-secret';
        $sentAt = 1_776_000_000;
        $raw = $this->payload->encode($this->payload->body($this->channel(), $this->message(), 'd1', $sentAt));
        $headers = $this->payload->headers($this->message(), $raw, $secret, 'd1', $sentAt);

        $this->assertTrue(WebhookPayload::verify(
            $raw,
            $headers[WebhookPayload::SIGNATURE_HEADER],
            $headers[WebhookPayload::TIMESTAMP_HEADER],
            $secret,
            300,
            $sentAt + 5,
        ));
    }

    public function test_a_wrong_secret_never_verifies(): void
    {
        $sentAt = 1_776_000_000;
        $raw = $this->payload->encode($this->payload->body($this->channel(), $this->message(), 'd1', $sentAt));
        $signature = (string) $this->payload->sign($raw, 'the-right-secret-value');

        $this->assertFalse(WebhookPayload::verify($raw, $signature, (string) $sentAt, 'the-wrong-secret-value', 300, $sentAt));
        $this->assertFalse(WebhookPayload::verify($raw, $signature, (string) $sentAt, '', 300, $sentAt));
        $this->assertFalse(WebhookPayload::verify($raw, '', (string) $sentAt, 'the-right-secret-value', 300, $sentAt));
    }

    public function test_a_tampered_body_never_verifies(): void
    {
        $sentAt = 1_776_000_000;
        $secret = 'the-right-secret-value';
        $raw = $this->payload->encode($this->payload->body($this->channel(), $this->message(), 'd1', $sentAt));
        $signature = (string) $this->payload->sign($raw, $secret);

        $tampered = str_replace('1234.5', '9999.9', $raw);

        $this->assertNotSame($raw, $tampered);
        $this->assertFalse(WebhookPayload::verify($tampered, $signature, (string) $sentAt, $secret, 300, $sentAt));
    }

    public function test_a_replay_outside_the_tolerance_is_rejected(): void
    {
        $sentAt = 1_776_000_000;
        $secret = 'the-right-secret-value';
        $raw = $this->payload->encode($this->payload->body($this->channel(), $this->message(), 'd1', $sentAt));
        $signature = (string) $this->payload->sign($raw, $secret);

        $this->assertTrue(WebhookPayload::verify($raw, $signature, (string) $sentAt, $secret, 300, $sentAt + 299));
        $this->assertFalse(WebhookPayload::verify($raw, $signature, (string) $sentAt, $secret, 300, $sentAt + 301));
    }

    public function test_the_freshness_check_reads_the_signed_body_not_the_header(): void
    {
        // The attack: replay an old, correctly signed body with a fresh
        // (unsigned) timestamp header. Trusting the header would accept it.
        $sentAt = 1_776_000_000;
        $secret = 'the-right-secret-value';
        $raw = $this->payload->encode($this->payload->body($this->channel(), $this->message(), 'd1', $sentAt));
        $signature = (string) $this->payload->sign($raw, $secret);
        $now = $sentAt + 86_400;

        $this->assertFalse(WebhookPayload::verify($raw, $signature, (string) $now, $secret, 300, $now));
    }
}
