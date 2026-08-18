<?php

namespace App\Services\Notifications;

use App\Models\NotificationChannel;
use Illuminate\Support\Str;

/**
 * NotificationMessage → the JSON body posted to a generic webhook, and the
 * signature headers that prove it came from this install.
 *
 * PAYLOAD — a stable, documented contract (docs/notifications.md). The rules
 * it is built under:
 *  - `event` is the routing key and never changes meaning; new event types
 *    are new strings, never a new shape under an old string;
 *  - every object is addressed by its ULID, so a receiver can call back;
 *  - `timestamp` (RFC 3339) and `sentAt` (unix seconds) are BOTH in the body,
 *    and `sentAt` is mirrored in the X-MadDash-Timestamp header. Because the
 *    signature covers the body, a replayed request cannot have its timestamp
 *    rewritten — the freshness check is therefore trustworthy;
 *  - `data` never contains SQL, credentials or connection details. Blocks are
 *    already-rendered numbers and strings.
 *
 * SIGNATURE — `X-MadDash-Signature: sha256=<hex>` where hex is
 * HMAC-SHA256(raw request body, channel secret). Verification MUST compare in
 * constant time against the RAW body (not a re-serialization: key order and
 * escaping would differ), and MUST reject a request whose timestamp is older
 * than the tolerance. Without a secret configured no signature header is sent
 * at all — an unsigned webhook is honest about being unsigned, which is safer
 * than a header the receiver cannot verify.
 */
class WebhookPayload
{
    public const SIGNATURE_HEADER = 'X-MadDash-Signature';

    public const TIMESTAMP_HEADER = 'X-MadDash-Timestamp';

    public const EVENT_HEADER = 'X-MadDash-Event';

    public const DELIVERY_HEADER = 'X-MadDash-Delivery';

    /** Payload version — bumped only on a breaking shape change. */
    public const VERSION = 1;

    /**
     * The body, as an array. `$deliveryId` identifies THIS delivery (stable
     * across retries, so a receiver can deduplicate).
     *
     * @return array<string, mixed>
     */
    public function body(NotificationChannel $channel, NotificationMessage $message, string $deliveryId, int $sentAt): array
    {
        return [
            'version' => self::VERSION,
            'event' => $message->event(),
            'deliveryId' => $deliveryId,
            'timestamp' => gmdate('c', $sentAt),
            'sentAt' => $sentAt,
            'channel' => ['ulid' => $channel->ulid, 'name' => (string) $channel->name],
            'data' => array_merge([
                'title' => $message->title,
                'url' => $message->url,
                'generatedAt' => $message->generatedAtIso,
                'metrics' => array_map(static fn (array $metric) => [
                    'label' => $metric['label'],
                    'value' => $metric['value'],
                    'display' => $metric['display'],
                    'aggregate' => $metric['aggregate'],
                ], $message->metrics),
                'condition' => $message->condition,
                'tables' => array_map(static fn (array $table) => [
                    'name' => (string) ($table['name'] ?? ''),
                    'headers' => array_values((array) ($table['headers'] ?? [])),
                    'rows' => array_values((array) ($table['rows'] ?? [])),
                    'total' => (int) ($table['total'] ?? 0),
                    'truncated' => (bool) ($table['truncated'] ?? false),
                    'error' => $table['error'] ?? null,
                ], $message->tables),
                'notes' => array_values($message->notes),
                // Insight subscriptions only. Absent (null) on every other
                // kind, so an existing receiver's shape is unchanged: the
                // findings are additive data under a new event name.
                'insights' => $message->insights?->toArray(),
            ], $message->context),
        ];
    }

    /** Canonical JSON: unescaped slashes and unicode keep it readable. */
    public function encode(array $body): string
    {
        return (string) json_encode($body, JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE);
    }

    /** `sha256=<hex>` over the RAW body. Empty secret → no signature. */
    public function sign(string $rawBody, string $secret): ?string
    {
        return $secret === '' ? null : 'sha256='.hash_hmac('sha256', $rawBody, $secret);
    }

    /**
     * Headers for one POST. Content-Type is set by the HTTP client alongside
     * the raw body, so it is deliberately absent here.
     *
     * @return array<string, string>
     */
    public function headers(NotificationMessage $message, string $rawBody, string $secret, string $deliveryId, int $sentAt): array
    {
        $headers = [
            self::EVENT_HEADER => $message->event(),
            self::DELIVERY_HEADER => $deliveryId,
            self::TIMESTAMP_HEADER => (string) $sentAt,
            'User-Agent' => 'mad-dash-webhook/'.self::VERSION,
        ];

        $signature = $this->sign($rawBody, $secret);

        if ($signature !== null) {
            $headers[self::SIGNATURE_HEADER] = $signature;
        }

        return $headers;
    }

    /**
     * The reference verification, used by the tests and quoted verbatim in
     * docs/notifications.md.
     *
     * Order matters. The signature is checked FIRST, in constant time, over
     * the raw body — everything else is only trustworthy once it holds. The
     * freshness check then reads `sentAt` FROM THE SIGNED BODY, not from the
     * header: the header is unsigned and a replayer can rewrite it at will,
     * so trusting it would leave the replay window wide open. The header is
     * accepted as a cheap pre-filter and must simply agree with the body.
     *
     * `$toleranceSeconds = 0` disables the freshness window — never do that
     * in production.
     */
    public static function verify(
        string $rawBody,
        string $signatureHeader,
        string $timestampHeader,
        string $secret,
        int $toleranceSeconds = 300,
        ?int $now = null,
    ): bool {
        if ($secret === '' || $signatureHeader === '') {
            return false;
        }

        $expected = 'sha256='.hash_hmac('sha256', $rawBody, $secret);

        if (! hash_equals($expected, $signatureHeader)) {
            return false;
        }

        if ($toleranceSeconds <= 0) {
            return true;
        }

        $body = json_decode($rawBody, true);
        $sentAt = is_array($body) ? (int) ($body['sentAt'] ?? 0) : 0;

        if ($sentAt <= 0 || (int) $timestampHeader !== $sentAt) {
            return false;
        }

        return abs(($now ?? time()) - $sentAt) <= $toleranceSeconds;
    }

    public static function deliveryId(): string
    {
        return strtolower((string) Str::ulid());
    }
}
