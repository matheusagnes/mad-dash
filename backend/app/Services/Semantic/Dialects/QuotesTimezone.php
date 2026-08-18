<?php

namespace App\Services\Semantic\Dialects;

use InvalidArgumentException;

/**
 * Timezone names are the ONE class of value a dialect inlines into SQL text.
 *
 * They can be: no user input ever reaches here unfiltered — the organization's
 * timezone is validated against `DateTimeZone::listIdentifiers()` at save time
 * (see App\Support\Timezone) and SQL Server's Windows names come from a fixed
 * constant map. The guard below is defense in depth: the shape allows exactly
 * what the three sources produce — IANA identifiers, Windows names (spaces and
 * parentheses, as in "Central Standard Time (Mexico)") and the `+HH:MM` fixed
 * offsets mysql falls back to — and nothing that could close a string literal
 * or start a statement.
 */
trait QuotesTimezone
{
    /** Shapes IANA identifiers, Windows names and `+HH:MM` offsets all fit inside. */
    private const TIMEZONE_PATTERN = '/^[A-Za-z0-9_\/+\-.: ()]{1,64}$/';

    /** Single-quoted SQL literal for a timezone name. */
    private function quoteZone(string $timezone): string
    {
        if (! preg_match(self::TIMEZONE_PATTERN, $timezone)) {
            throw new InvalidArgumentException("Refusing to inline timezone [$timezone].");
        }

        return "'".$timezone."'";
    }
}
