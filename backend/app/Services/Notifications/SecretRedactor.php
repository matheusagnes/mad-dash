<?php

namespace App\Services\Notifications;

/**
 * Keeps channel credentials out of logs, stored errors and API responses.
 *
 * The threat here is mundane and real: an incoming-webhook URL IS the
 * credential, and the natural thing for an HTTP client to put in an exception
 * message is the full URL it just called. One `Log::error($e->getMessage())`
 * and the Slack webhook of every customer is in the log file — which is
 * exactly the file people paste into an issue.
 *
 * Two rules, applied to every message before it is logged or persisted:
 *  - a URL keeps its scheme + host and loses path, query and fragment;
 *  - any remaining long opaque token (20+ chars of base64/hex alphabet)
 *    is masked, which covers a secret quoted on its own.
 */
class SecretRedactor
{
    private const MASK = '[redacted]';

    /** `https://hooks.slack.com/services/T00/B00/xxxx` → `https://hooks.slack.com/[redacted]` */
    public static function url(string $url): string
    {
        $parts = parse_url($url);

        if (! is_array($parts) || ! isset($parts['host'])) {
            return self::MASK;
        }

        $scheme = isset($parts['scheme']) ? $parts['scheme'].'://' : '';
        $path = ($parts['path'] ?? '') !== '' && $parts['path'] !== '/' ? '/'.self::MASK : '';

        return $scheme.$parts['host'].(isset($parts['port']) ? ':'.$parts['port'] : '').$path;
    }

    /** Redacts every URL in a free-form message, then any leftover token. */
    public static function text(string $message): string
    {
        $message = (string) preg_replace_callback(
            '~\bhttps?://[^\s"\'<>]+~i',
            static fn (array $m) => self::url($m[0]),
            $message,
        );

        // A bare secret quoted in a driver message ("invalid token abc123…").
        return (string) preg_replace('~\b[A-Za-z0-9_\-]{24,}\b~', self::MASK, $message);
    }

    /** Log context for a channel: never the URL, only where it points. */
    public static function host(string $url): string
    {
        $host = parse_url($url, PHP_URL_HOST);

        return is_string($host) ? $host : 'unknown';
    }
}
