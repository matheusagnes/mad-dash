<?php

namespace App\Services\Notifications;

use App\Exceptions\ApiException;
use App\Models\NotificationChannel;
use App\Support\ErrorCodes;

/**
 * Validates and normalizes a channel's `config` before it is encrypted.
 *
 * The shapes have nothing in common, so this is one place with three branches
 * rather than three request classes: what an email channel calls a recipient
 * list, a Slack channel calls a URL, and the failure the user needs to see is
 * always the same sentence — "this destination cannot work, here is the field".
 * Hence one domain error (`notification.channel_invalid`) carrying `details
 * .field`, instead of validation rule keys the UI would have to map per type.
 *
 * The Slack branch insists on a `hooks.slack.com` https URL. That is not
 * gatekeeping: a Block Kit body posted at anything else silently does nothing,
 * and the generic `webhook` type exists precisely for every other receiver.
 *
 * SSRF — when `mad-dash.security.block_private_networks` is on (the hardening
 * flag a SaaS install sets), a webhook target that resolves into a private,
 * loopback or link-local range is rejected: an organization admin must not be
 * able to point the delivery worker at the instance metadata endpoint.
 */
class ChannelConfigValidator
{
    private const SLACK_HOST = 'hooks.slack.com';

    /** Generated secrets are 32 bytes of entropy, hex-encoded. */
    private const SECRET_BYTES = 32;

    private const MIN_SECRET_LENGTH = 16;

    /**
     * @param  array<string, mixed>  $input  the request's `config` object
     * @param  array<string, mixed>  $existing  the stored config (PATCH keeps what is not sent)
     * @return array{config: array<string, mixed>, secret: string|null} `secret` is set only when generated
     */
    public function validate(string $type, array $input, array $existing = []): array
    {
        return match ($type) {
            NotificationChannel::TYPE_EMAIL => ['config' => ['recipients' => $this->recipients($input, $existing)], 'secret' => null],
            NotificationChannel::TYPE_SLACK => ['config' => ['url' => $this->slackUrl($input, $existing)], 'secret' => null],
            NotificationChannel::TYPE_WEBHOOK => $this->webhook($input, $existing),
            default => throw $this->invalid('type', 'Unknown channel type "'.$type.'".'),
        };
    }

    /** @return list<string> */
    private function recipients(array $input, array $existing): array
    {
        $raw = array_key_exists('recipients', $input)
            ? $input['recipients']
            : ($existing['recipients'] ?? []);

        if (! is_array($raw)) {
            throw $this->invalid('recipients', 'Recipients must be a list of email addresses.');
        }

        $recipients = [];

        foreach ($raw as $one) {
            $address = is_string($one) ? trim($one) : '';

            if ($address === '') {
                continue;
            }
            if (filter_var($address, FILTER_VALIDATE_EMAIL) === false) {
                throw $this->invalid('recipients', '"'.$address.'" is not a valid email address.');
            }
            if (! in_array($address, $recipients, true)) {
                $recipients[] = $address;
            }
        }

        if ($recipients === []) {
            throw $this->invalid('recipients', 'An email channel needs at least one recipient.');
        }

        if (count($recipients) > NotificationChannel::MAX_RECIPIENTS) {
            throw $this->invalid('recipients', 'At most '.NotificationChannel::MAX_RECIPIENTS.' recipients per channel.');
        }

        return $recipients;
    }

    private function slackUrl(array $input, array $existing): string
    {
        $url = $this->url($input, $existing, 'A Slack channel needs its incoming-webhook URL.');

        if (parse_url($url, PHP_URL_SCHEME) !== 'https' || parse_url($url, PHP_URL_HOST) !== self::SLACK_HOST) {
            throw $this->invalid('url', 'A Slack incoming webhook looks like https://'.self::SLACK_HOST.'/services/… — use a "webhook" channel for any other receiver.');
        }

        return $url;
    }

    /** @return array{config: array<string, mixed>, secret: string|null} */
    private function webhook(array $input, array $existing): array
    {
        $url = $this->url($input, $existing, 'A webhook channel needs a target URL.');
        $scheme = parse_url($url, PHP_URL_SCHEME);

        if (! in_array($scheme, ['http', 'https'], true)) {
            throw $this->invalid('url', 'The target URL must be http:// or https://.');
        }

        if (config('mad-dash.security.block_private_networks')) {
            if ($scheme !== 'https') {
                throw $this->invalid('url', 'This instance requires https:// webhook targets.');
            }
            $this->assertPublicHost((string) parse_url($url, PHP_URL_HOST));
        }

        // A rotation is an explicit act; an omitted secret on PATCH keeps the
        // stored one, and a brand-new channel gets a strong generated secret
        // (returned ONCE by the API — it can never be read back).
        $generated = null;
        $rotate = (bool) ($input['rotateSecret'] ?? false);
        $sent = array_key_exists('secret', $input) ? trim((string) $input['secret']) : null;

        if ($sent !== null && $sent !== '') {
            if (mb_strlen($sent) < self::MIN_SECRET_LENGTH) {
                throw $this->invalid('secret', 'The signing secret must be at least '.self::MIN_SECRET_LENGTH.' characters.');
            }
            $secret = $sent;
        } elseif ($rotate || ($existing['secret'] ?? '') === '') {
            $secret = $generated = bin2hex(random_bytes(self::SECRET_BYTES));
        } else {
            $secret = (string) $existing['secret'];
        }

        return ['config' => ['url' => $url, 'secret' => $secret], 'secret' => $generated];
    }

    private function url(array $input, array $existing, string $missingMessage): string
    {
        $url = array_key_exists('url', $input)
            ? trim((string) $input['url'])
            : trim((string) ($existing['url'] ?? ''));

        if ($url === '') {
            throw $this->invalid('url', $missingMessage);
        }

        if (filter_var($url, FILTER_VALIDATE_URL) === false || parse_url($url, PHP_URL_HOST) === null) {
            throw $this->invalid('url', 'That does not look like a URL.');
        }

        if (mb_strlen($url) > 2048) {
            throw $this->invalid('url', 'The URL is too long.');
        }

        return $url;
    }

    /** Rejects private/loopback/link-local targets (see the class docblock). */
    private function assertPublicHost(string $host): void
    {
        if ($host === '') {
            return;
        }

        $ip = filter_var($host, FILTER_VALIDATE_IP) ? $host : @gethostbyname($host);

        if (! is_string($ip) || filter_var($ip, FILTER_VALIDATE_IP) === false) {
            return; // unresolvable — it simply will not deliver
        }

        $public = filter_var(
            $ip,
            FILTER_VALIDATE_IP,
            FILTER_FLAG_NO_PRIV_RANGE | FILTER_FLAG_NO_RES_RANGE,
        );

        if ($public === false) {
            throw $this->invalid('url', 'The target resolves to a private or reserved network address.');
        }
    }

    private function invalid(string $field, string $message): ApiException
    {
        return new ApiException(
            ErrorCodes::NOTIFICATION_CHANNEL_INVALID,
            $message,
            422,
            ['field' => $field],
        );
    }
}
