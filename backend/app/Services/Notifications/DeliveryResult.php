<?php

namespace App\Services\Notifications;

use App\Models\NotificationChannel;

/**
 * The outcome of delivering one message to one channel.
 *
 * A value object rather than an exception because failure is NORMAL here: a
 * scheduler tick fans one digest out to four channels and the third one being
 * down must not cost the other three their delivery. The caller collects
 * results, the channel row carries the error for the UI, and nothing throws.
 */
final class DeliveryResult
{
    private function __construct(
        public readonly string $channelUlid,
        public readonly string $channelName,
        public readonly string $channelType,
        public readonly bool $ok,
        public readonly bool $skipped,
        public readonly int $attempts,
        public readonly ?string $error,
    ) {}

    public static function success(NotificationChannel $channel, int $attempts): self
    {
        return new self((string) $channel->ulid, (string) $channel->name, (string) $channel->type, true, false, $attempts, null);
    }

    public static function failure(NotificationChannel $channel, int $attempts, string $error): self
    {
        return new self((string) $channel->ulid, (string) $channel->name, (string) $channel->type, false, false, $attempts, $error);
    }

    /** A disabled channel: not an error, simply not delivered. */
    public static function skipped(NotificationChannel $channel, string $reason): self
    {
        return new self((string) $channel->ulid, (string) $channel->name, (string) $channel->type, false, true, 0, $reason);
    }

    /** @return array<string, mixed> */
    public function toApiArray(): array
    {
        return [
            'channel' => $this->channelUlid,
            'ok' => $this->ok,
            'skipped' => $this->skipped,
            'attempts' => $this->attempts,
            'error' => $this->error,
        ];
    }
}
