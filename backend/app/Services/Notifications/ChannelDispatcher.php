<?php

namespace App\Services\Notifications;

use App\Mail\DashboardSubscriptionMail;
use App\Mail\NotificationTestMail;
use App\Mail\WidgetAlertMail;
use App\Models\NotificationChannel;
use App\Services\Observability\ExceptionSummary;
use Illuminate\Http\Client\ConnectionException;
use Illuminate\Http\Client\Response;
use Illuminate\Mail\Mailable;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Log;
use Illuminate\Support\Facades\Mail;
use Illuminate\Support\Sleep;
use Throwable;

/**
 * Delivers one NotificationMessage to one channel — the only place in the
 * product that knows how a destination is actually reached.
 *
 * THREE GUARANTEES, in the order they matter:
 *
 * 1. **Isolation.** Nothing here throws at the caller. A scheduler tick fans a
 *    digest out to every channel of a subscription; if a Slack workspace
 *    revoked its webhook, the email recipients must still get their digest and
 *    the next subscription must still be processed. Every failure — HTTP,
 *    SMTP, a malformed config, a bug — becomes a DeliveryResult.
 *
 * 2. **Retry only what retrying can fix.** A connection reset, a 429 or a 5xx
 *    is transient and gets `attempts` tries with exponential backoff. A 4xx is
 *    the receiver saying "this request is wrong" — retrying it is just three
 *    times the load and the same failure, so it stops immediately. The last
 *    error is written to the channel row, which is what the settings screen
 *    shows: a channel that quietly stopped working is the classic way this
 *    feature rots.
 *
 * 3. **No secrets in the logs.** An incoming-webhook URL *is* the credential,
 *    and HTTP client exceptions love to quote the URL they called. Everything
 *    logged or persisted goes through SecretRedactor first, and log context
 *    carries the channel ULID + host, never the target.
 *
 * Backoff uses Illuminate\Support\Sleep so tests can assert the schedule
 * without actually waiting.
 */
class ChannelDispatcher
{
    public function __construct(
        private readonly SlackMessage $slack = new SlackMessage,
        private readonly WebhookPayload $webhook = new WebhookPayload,
    ) {}

    /**
     * Deliver to every channel, in order, collecting one result each.
     * `$force` also delivers through disabled channels (the test button).
     *
     * @param  iterable<NotificationChannel>  $channels
     * @return list<DeliveryResult>
     */
    public function fanOut(iterable $channels, NotificationMessage $message, bool $force = false): array
    {
        $results = [];

        foreach ($channels as $channel) {
            $results[] = $this->deliver($channel, $message, $force);
        }

        return $results;
    }

    /**
     * Deliver to ONE channel. Never throws — see the class docblock.
     *
     * `$maxAttempts` overrides the configured retry budget; the "Enviar teste"
     * button passes 1, because a human is watching a spinner and would rather
     * see the failure than wait out an exponential backoff.
     */
    public function deliver(
        NotificationChannel $channel,
        NotificationMessage $message,
        bool $force = false,
        ?int $maxAttempts = null,
    ): DeliveryResult {
        if (! $channel->enabled && ! $force) {
            return DeliveryResult::skipped($channel, 'Channel is disabled.');
        }

        $maxAttempts = max(1, $maxAttempts ?? (int) config('mad-dash.notifications.delivery.attempts', 3));
        $backoffMs = max(0, (int) config('mad-dash.notifications.delivery.backoff_ms', 500));

        $attempt = 0;
        $error = 'Delivery failed.';

        while ($attempt < $maxAttempts) {
            $attempt++;

            try {
                $failure = $this->attempt($channel, $message);
            } catch (Throwable $exception) {
                // Anything the transports did not anticipate (a broken config,
                // a serialization bug) — never retried, always reported.
                $failure = ['retryable' => false, 'message' => SecretRedactor::text($exception->getMessage())];
            }

            if ($failure === null) {
                $this->stamp($channel, fn () => $channel->markDelivered());

                return DeliveryResult::success($channel, $attempt);
            }

            $error = $failure['message'];

            if (! $failure['retryable'] || $attempt >= $maxAttempts) {
                break;
            }

            // 500ms, 1s, 2s … — enough for a rate limit window to move on,
            // short enough that a queue worker is not parked for a minute.
            Sleep::for($backoffMs * (2 ** ($attempt - 1)))->milliseconds();
        }

        $this->stamp($channel, fn () => $channel->markFailed($error));

        Log::warning('mad-dash: notification channel delivery failed', [
            'channel' => $channel->ulid,
            'type' => $channel->type,
            'host' => $channel->type === NotificationChannel::TYPE_EMAIL ? null : SecretRedactor::host($channel->url()),
            'attempts' => $attempt,
            'error' => $error,
        ]);

        return DeliveryResult::failure($channel, $attempt, $error);
    }

    /**
     * Send the message by email to explicit addresses — the pre-channel path,
     * still used by a subscription's own `recipients` list. One message per
     * recipient: a shared To: header would disclose the distribution list.
     *
     * @param  list<string>  $recipients
     */
    public function mailTo(array $recipients, NotificationMessage $message): void
    {
        $mailable = $this->mailable($message);

        foreach ($recipients as $recipient) {
            Mail::to($recipient)->send($mailable);
        }
    }

    /**
     * One delivery attempt.
     *
     * @return array{retryable: bool, message: string}|null null on success
     */
    private function attempt(NotificationChannel $channel, NotificationMessage $message): ?array
    {
        return match ($channel->type) {
            NotificationChannel::TYPE_EMAIL => $this->sendEmail($channel, $message),
            NotificationChannel::TYPE_SLACK => $this->sendSlack($channel, $message),
            NotificationChannel::TYPE_WEBHOOK => $this->sendWebhook($channel, $message),
            default => ['retryable' => false, 'message' => 'Unsupported channel type.'],
        };
    }

    private function sendEmail(NotificationChannel $channel, NotificationMessage $message): ?array
    {
        $recipients = $channel->recipients();

        if ($recipients === []) {
            return ['retryable' => false, 'message' => 'This email channel has no recipients.'];
        }

        try {
            $this->mailTo($recipients, $message);
        } catch (Throwable $exception) {
            // SMTP failures are transient far more often than not (greylisting,
            // a restarting relay), so they are worth a retry.
            return ['retryable' => true, 'message' => SecretRedactor::text($exception->getMessage())];
        }

        return null;
    }

    private function sendSlack(NotificationChannel $channel, NotificationMessage $message): ?array
    {
        $url = $channel->url();

        if ($url === '') {
            return ['retryable' => false, 'message' => 'This Slack channel has no incoming-webhook URL.'];
        }

        try {
            $response = Http::timeout($this->timeout())
                ->withHeaders(['Content-Type' => 'application/json'])
                ->post($url, $this->slack->build($message));
        } catch (ConnectionException $exception) {
            return ['retryable' => true, 'message' => SecretRedactor::text($exception->getMessage())];
        }

        return $this->fromResponse($response);
    }

    private function sendWebhook(NotificationChannel $channel, NotificationMessage $message): ?array
    {
        $url = $channel->url();

        if ($url === '') {
            return ['retryable' => false, 'message' => 'This webhook channel has no target URL.'];
        }

        $deliveryId = WebhookPayload::deliveryId();
        $sentAt = time();
        $raw = $this->webhook->encode($this->webhook->body($channel, $message, $deliveryId, $sentAt));
        $headers = $this->webhook->headers($message, $raw, $channel->secret(), $deliveryId, $sentAt);

        try {
            $response = Http::timeout($this->timeout())
                ->withHeaders($headers)
                ->withBody($raw, 'application/json')
                ->post($url);
        } catch (ConnectionException $exception) {
            return ['retryable' => true, 'message' => SecretRedactor::text($exception->getMessage())];
        }

        return $this->fromResponse($response);
    }

    /**
     * HTTP status → retry decision. 429 and 5xx are the receiver's problem
     * (rate limit, restart, deploy); every other 4xx is ours and will fail
     * identically on the next try.
     *
     * @return array{retryable: bool, message: string}|null
     */
    private function fromResponse(Response $response): ?array
    {
        if ($response->successful()) {
            return null;
        }

        $status = $response->status();
        $body = trim(SecretRedactor::text((string) $response->body()));

        return [
            'retryable' => $status === 429 || $status >= 500,
            'message' => 'HTTP '.$status.($body === '' ? '' : ': '.mb_substr($body, 0, 200)),
        ];
    }

    private function mailable(NotificationMessage $message): Mailable
    {
        $table = $message->tables[0] ?? null;

        return match ($message->kind) {
            NotificationMessage::KIND_ALERT => new WidgetAlertMail(
                widgetName: $message->title,
                widgetUrl: $message->url,
                metricPath: (string) ($message->condition['metric'] ?? ''),
                condition: (string) ($message->condition['text'] ?? ''),
                value: (string) ($message->condition['display'] ?? ''),
                aggregation: (string) ($message->condition['aggregation'] ?? ''),
                table: $table === null ? null : [
                    'headers' => $table['headers'],
                    'rows' => $table['rows'],
                    'total' => $table['total'],
                    'truncated' => $table['truncated'],
                ],
                triggeredAt: $message->generatedAt,
            ),
            NotificationMessage::KIND_TEST => new NotificationTestMail(
                url: $message->url,
                generatedAt: $message->generatedAt,
            ),
            // Subscription and insight share one mailable: an insight digest
            // is the same email with a report on top, and duplicating the
            // template would guarantee the two drift apart. The array (never
            // the InsightReport object) is what crosses into the queue.
            default => new DashboardSubscriptionMail(
                dashboardName: $message->title,
                dashboardUrl: $message->url,
                widgets: $message->tables,
                generatedAt: $message->generatedAt,
                files: $message->attachments,
                notes: $message->notes,
                insights: $message->insights === null ? null : [
                    'summary' => $message->insights->summary(),
                    'narrative' => $message->insights->narrative,
                    'aiUsed' => $message->insights->aiUsed,
                    'lines' => $message->insights->lines(),
                    'drills' => $message->insights->drills,
                ],
            ),
        };
    }

    private function timeout(): int
    {
        return max(1, (int) config('mad-dash.notifications.delivery.timeout', 10));
    }

    /**
     * A health-stamp write must never be what breaks a delivery.
     *
     * The failure here is a write to OUR database, so the throwable is a
     * QueryException — and its message carries the statement with the
     * bindings interpolated, one of which is `last_error`: the redacted but
     * still verbose text of whatever the remote just answered. Guarantee 3
     * of the class docblock applies to this line as much as to the delivery
     * ones, so only the class + SQLSTATE are written, next to the channel
     * identity that says WHICH stamp was lost.
     */
    private function stamp(NotificationChannel $channel, callable $write): void
    {
        try {
            $write();
        } catch (Throwable $exception) {
            Log::warning('mad-dash: could not stamp notification channel health', ExceptionSummary::context($exception) + [
                'channel' => $channel->ulid,
                'type' => $channel->type,
            ]);
        }
    }
}
