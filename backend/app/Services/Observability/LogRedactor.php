<?php

namespace App\Services\Observability;

use App\Logging\RedactSensitiveData;

/**
 * The last line of defence before anything reaches a log file, a log
 * aggregator, or an operator's screen.
 *
 * WHY IT HAS TO EXIST AT THIS LAYER. Most sensitive strings in a BI tool are
 * not written by us — they arrive inside exception messages produced by
 * somebody else's driver:
 *
 *  - `Illuminate\Database\QueryException::getMessage()` appends
 *    `(Connection: pgsql, SQL: select … where email = 'ana@acme.com')` — the
 *    statement WITH its bindings interpolated. Every `$e->getMessage()` on a
 *    database failure is therefore a PII disclosure waiting for a log reader.
 *  - Guzzle appends `for {uri}` to connection errors, redacting only
 *    `user:pass@` — not the query string. The ClickHouse transport passes
 *    bind values as `param_x=…` URL parameters, so a ClickHouse outage would
 *    otherwise log the filter values a viewer typed.
 *  - Symfony Mailer spells out recipient addresses and the SMTP username in
 *    its transport exceptions.
 *
 * Auditing every call site catches today's leaks and none of tomorrow's, so
 * the scrub is applied centrally by {@see RedactSensitiveData},
 * tapped onto the shipped log channels. Call sites stay readable; the
 * guarantee is structural.
 *
 * WHAT IS DELIBERATELY KEPT. Hostnames, IP addresses, HTTP status codes,
 * driver error codes and exception class names all survive — they are what
 * makes an incident diagnosable and none of them is a credential. What goes
 * is: SQL text, URL query strings and userinfo, e-mail addresses, JWTs, and
 * any value sitting under a secret-shaped key.
 */
final class LogRedactor
{
    public const MASK = '[redacted]';

    /** Context keys whose VALUE is never safe to write down. */
    private const SECRET_KEYS = '/(^|_)(pass|passwd|password|secret|token|credential|credentials|authorization|cookie|api_?key|private_?key|ssh_?key|dsn|bindings|sql|payload)($|_)/i';

    private const MAX_DEPTH = 6;

    /** Scrub one free-form string (an exception message, a log message). */
    public static function text(string $value): string
    {
        if ($value === '') {
            return $value;
        }

        // 1. Laravel's QueryException tail: the statement AND its bindings.
        $value = (string) preg_replace(
            '/\s*\(Connection:\s*[^,]*,\s*SQL:.*$/is',
            ' ('.self::MASK.' SQL)',
            $value,
        );
        $value = (string) preg_replace('/\bSQL:\s*(select|insert|update|delete|with)\b.*$/is', 'SQL: '.self::MASK, $value);

        // 2. URL userinfo, then the whole query string — bind values, signed
        //    URLs and webhook secrets all live in there.
        $value = (string) preg_replace('~([a-z][a-z0-9+.-]*://)[^/@\s]+:[^/@\s]+@~i', '$1'.self::MASK.'@', $value);
        $value = (string) preg_replace('~(\b[a-z][a-z0-9+.-]*://[^\s?#]+)\?[^\s]*~i', '$1?'.self::MASK, $value);

        // 3. key=value / key: value / "key":"value" pairs with a secret name.
        $value = (string) preg_replace(
            '/\b(pass(?:word|wd)?|secret|token|api[_-]?key|authorization|bearer)\b\s*[:=]\s*"?\'?[^\s,;"\'&)]+/i',
            '$1='.self::MASK,
            $value,
        );

        // 4. JWTs (embed tokens, OIDC id_tokens) and long opaque secrets.
        $value = (string) preg_replace('/\beyJ[A-Za-z0-9_-]{6,}\.[A-Za-z0-9_-]{6,}\.[A-Za-z0-9_-]{6,}/', self::MASK, $value);
        $value = (string) preg_replace('/\b[A-Za-z0-9_-]{40,}\b/', self::MASK, $value);

        // 5. E-mail addresses: subscriber lists, SMTP usernames, the "Access
        //    denied for user" family.
        $value = (string) preg_replace('/[\p{L}0-9._%+-]+@[\p{L}0-9.-]+\.[\p{L}]{2,}/u', '[email]', $value);

        return $value;
    }

    /**
     * Scrub a log context array: secret-shaped keys lose their value
     * entirely, every remaining string goes through {@see text()}.
     *
     * @param  array<array-key, mixed>  $context
     * @return array<array-key, mixed>
     */
    public static function context(array $context, int $depth = 0): array
    {
        if ($depth > self::MAX_DEPTH) {
            return [self::MASK => true];
        }

        $out = [];

        foreach ($context as $key => $value) {
            if (is_string($key) && preg_match(self::SECRET_KEYS, $key) === 1) {
                $out[$key] = self::MASK;

                continue;
            }

            $out[$key] = match (true) {
                is_string($value) => self::text($value),
                is_array($value) => self::context($value, $depth + 1),
                default => $value,
            };
        }

        return $out;
    }
}
