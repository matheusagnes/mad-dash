<?php

namespace App\Services\Semantic\Dialects;

use InvalidArgumentException;

/**
 * BigQuery fragment vocabulary.
 *
 * BigQuery's date vocabulary is rich and explicit, so the bucket formulas need
 * none of the arithmetic tricks the mysql/sqlite/sqlsrv week shifts need. Four
 * BigQuery specifics are worth knowing:
 *
 *  - `DATE_TRUNC(x, WEEK(MONDAY))` — the week part takes an explicit start day.
 *    The bare `WEEK` starts on SUNDAY, so the argument is mandatory, never
 *    optional (`ISOWEEK` would also work; `WEEK(MONDAY)` says it out loud).
 *  - The input is wrapped in `DATE()` first: DATE_TRUNC is overloaded per type
 *    and returns whatever it was given, so truncating a TIMESTAMP would return
 *    a TIMESTAMP ('2025-01-13 00:00:00+00') while the other engines emit a DATE
 *    ('2025-01-13'). The Dialect contract says DATE, so DATE() is what makes
 *    the five engines agree.
 *  - Timezones are first-class but type-directed: a TIMESTAMP is an absolute
 *    instant and `DATETIME(t, zone)` renders it as local wall-clock time in any
 *    IANA zone, with no server configuration at all — no Windows name map
 *    (sqlsrv), no tz tables to load (mysql), no giving up (sqlite).
 *  - `SAFE_DIVIDE` is a native NULL-on-zero division, so the guard needs no
 *    CASE at all.
 *
 * ONE DIVERGENCE, DELIBERATE AND DOCUMENTED: BigQuery has no ILIKE. A
 * case-insensitive filter therefore compiles to a plain LIKE and matches
 * case-SENSITIVELY. Emitting `LOWER(col) LIKE LOWER(?)` instead is not
 * possible through this seam (likeOperator returns an OPERATOR, not a
 * fragment) and would defeat every partition/cluster prune on the column,
 * turning a filtered dashboard into a full-table scan — which on BigQuery is a
 * bill, not just a slow query. See docs/connectors.md.
 */
final class BigQueryDialect implements Dialect
{
    use QuotesTimezone;

    public function name(): string
    {
        return 'bigquery';
    }

    public function dateTrunc(string $expr, string $unit, ?string $timezone = null): string
    {
        if ($timezone !== null) {
            $expr = $this->atTimeZone($expr, $timezone);
        }

        // DATE() first (see the class docblock): every branch must return a
        // DATE, not "whatever type came in".
        $date = 'date('.$expr.')';

        return match ($unit) {
            'day' => $date,
            // WEEK(MONDAY), never the bare WEEK — that one starts on Sunday.
            'week' => 'date_trunc('.$date.', week(monday))',
            'month' => 'date_trunc('.$date.', month)',
            'quarter' => 'date_trunc('.$date.', quarter)',
            'year' => 'date_trunc('.$date.', year)',
            default => throw new InvalidArgumentException("Unknown date bucket unit [$unit]."),
        };
    }

    public function safeDivide(string $left, string $right): string
    {
        // Native: SAFE_DIVIDE returns NULL when the divisor is zero (and for
        // the overflow cases too), which is exactly the cross-engine contract.
        // Unlike the CASE form it references each side ONCE, so callers bind
        // one copy of each operand.
        return 'safe_divide('.$left.', '.$right.')';
    }

    public function likeOperator(bool $caseInsensitive): string
    {
        // BigQuery has no ILIKE — see the class docblock for why this is not
        // worked around here.
        return 'like';
    }

    public function atTimeZone(string $expr, string $timezone): string
    {
        // TIMESTAMP(x) first: it makes the fragment work for DATE and DATETIME
        // columns too (interpreted at midnight UTC) and pins the encoded
        // assumption that stored values are UTC. DATETIME(instant, zone) then
        // renders that instant as local wall-clock time — DST-correct from
        // BigQuery's own tz database.
        return 'datetime(timestamp('.$expr.'), '.$this->quoteZone($timezone).')';
    }

    public function castSql(string $expr, string $type): string
    {
        return match ($type) {
            // NUMERIC is BigQuery's exact decimal (38 digits, scale 9); it is
            // the type that keeps money arithmetic honest, and unlike mysql's
            // DECIMAL it needs no precision arguments.
            'number' => 'cast('.$expr.' as numeric)',
            'text' => 'cast('.$expr.' as string)',
            'date' => 'cast('.$expr.' as date)',
            default => throw new InvalidArgumentException("Unknown cast type [$type]."),
        };
    }

    public function extractSql(string $unit, string $expr): string
    {
        // EXTRACT(part FROM x) is the documented spelling here (there are no
        // to*() helpers as in ClickHouse), and it accepts DATE, DATETIME and
        // TIMESTAMP alike.
        return match ($unit) {
            'year', 'quarter', 'month', 'day', 'hour', 'minute', 'second' => 'extract('.$unit.' from '.$expr.')',
            default => throw new InvalidArgumentException("Unknown extract unit [$unit]."),
        };
    }

    public function dateDiffSql(string $unit, string $a, string $b): string
    {
        // DATE_DIFF(end, start, part) counts CROSSED CALENDAR BOUNDARIES, which
        // is exactly the cross-engine contract — so unlike mysql/pgsql/sqlsrv
        // the month and year cases need no hand-rolled arithmetic.
        // `a - b` means end = a, start = b. Both sides go through DATE() so the
        // part is calendar-based even for TIMESTAMP inputs.
        return match ($unit) {
            'day', 'month', 'year' => 'date_diff(date('.$a.'), date('.$b.'), '.$unit.')',
            default => throw new InvalidArgumentException("Unknown date_diff unit [$unit]."),
        };
    }

    public function concatSql(array $parts): string
    {
        // BigQuery CONCAT propagates NULL through its arguments (it is not
        // special-cased the way SQL Server's CONCAT() is), so it honors the
        // "NULL in, NULL out" contract directly.
        return 'concat('.implode(', ', $parts).')';
    }

    public function rowNumberOver(array $partitionBy): string
    {
        return 'row_number() over (partition by '.implode(', ', $partitionBy).')';
    }
}
