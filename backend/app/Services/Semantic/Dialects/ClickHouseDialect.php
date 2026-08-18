<?php

namespace App\Services\Semantic\Dialects;

use InvalidArgumentException;

/**
 * ClickHouse fragment vocabulary.
 *
 * ClickHouse has a rich, NATIVE date vocabulary (toStartOf*), so the bucket
 * formulas are the shortest of any engine here — no arithmetic tricks like the
 * mysql/sqlite/sqlsrv week shifts. Two ClickHouse specifics are worth knowing:
 *
 *  - `toStartOfWeek(x, 1)` — mode 1 is the Monday-start ISO week and returns a
 *    Date, matching the Dialect contract. The default mode (0) starts on
 *    SUNDAY, so the argument is mandatory, never optional.
 *  - Timezones are first-class: a `DateTime` column stores an absolute instant
 *    (a Unix timestamp) and its declared zone is presentation only, so
 *    `toTimeZone()` renders that instant in any IANA zone with no server
 *    configuration at all — no Windows name map (sqlsrv), no tz tables to load
 *    (mysql), no giving up (sqlite).
 */
final class ClickHouseDialect implements Dialect
{
    use QuotesTimezone;

    public function name(): string
    {
        return 'clickhouse';
    }

    public function dateTrunc(string $expr, string $unit, ?string $timezone = null): string
    {
        if ($timezone !== null) {
            $expr = $this->atTimeZone($expr, $timezone);
        }

        // Every branch returns a Date (the bucket start), per the interface
        // contract. `toDate()` — NOT `toStartOfDay()` — is used for the day
        // bucket precisely because toStartOfDay() returns a DateTime at
        // midnight, which would serialize as '2025-01-13 00:00:00' while the
        // other four engines emit '2025-01-13'.
        // Each fragment splices $expr exactly once (no binding duplication).
        return match ($unit) {
            'day' => 'toDate('.$expr.')',
            // Mode 1 = weeks start on Monday (mode 0 would start on Sunday).
            'week' => 'toStartOfWeek('.$expr.', 1)',
            'month' => 'toStartOfMonth('.$expr.')',
            'quarter' => 'toStartOfQuarter('.$expr.')',
            'year' => 'toStartOfYear('.$expr.')',
            default => throw new InvalidArgumentException("Unknown date bucket unit [$unit]."),
        };
    }

    public function safeDivide(string $left, string $right): string
    {
        // ClickHouse only RAISES on integer division by zero (float division
        // yields inf/nan), so the guard is about producing the same NULL every
        // other engine produces, not only about avoiding the error.
        return 'case when '.$right.' = 0 then null else ('.$left.' / '.$right.') end';
    }

    public function likeOperator(bool $caseInsensitive): string
    {
        // ClickHouse LIKE is case-SENSITIVE (unlike mysql's default collation)
        // and ships a real ILIKE, so the mapping is the pgsql one.
        return $caseInsensitive ? 'ilike' : 'like';
    }

    public function atTimeZone(string $expr, string $timezone): string
    {
        // toDateTime(x, 'UTC') first: it makes the fragment work for Date
        // columns too (midnight UTC) and pins the encoded assumption that
        // stored values are UTC, without moving the instant of a DateTime
        // (whose declared zone is display metadata, not storage).
        // toTimeZone() then renders that instant in the organization's zone —
        // DST-correct from ClickHouse's own embedded tzdata.
        return 'toTimeZone(toDateTime('.$expr.", 'UTC'), ".$this->quoteZone($timezone).')';
    }

    public function castSql(string $expr, string $type): string
    {
        return match ($type) {
            // Explicit precision like mysql/sqlsrv: ClickHouse's bare Decimal
            // is not a valid type name, a precision/scale pair is required.
            'number' => 'cast('.$expr.' as Decimal(32, 8))',
            'text' => 'cast('.$expr.' as String)',
            'date' => 'cast('.$expr.' as Date)',
            default => throw new InvalidArgumentException("Unknown cast type [$type]."),
        };
    }

    public function extractSql(string $unit, string $expr): string
    {
        // The native to* functions rather than `EXTRACT(part FROM x)`: they are
        // the documented spelling and avoid ClickHouse's parser special-casing
        // of the EXTRACT keyword form.
        return match ($unit) {
            'year' => 'toYear('.$expr.')',
            'quarter' => 'toQuarter('.$expr.')',
            'month' => 'toMonth('.$expr.')',
            'day' => 'toDayOfMonth('.$expr.')',
            'hour' => 'toHour('.$expr.')',
            'minute' => 'toMinute('.$expr.')',
            'second' => 'toSecond('.$expr.')',
            default => throw new InvalidArgumentException("Unknown extract unit [$unit]."),
        };
    }

    public function dateDiffSql(string $unit, string $a, string $b): string
    {
        // dateDiff(unit, start, end) counts CROSSED CALENDAR BOUNDARIES, which
        // is exactly the cross-engine contract — so unlike mysql/pgsql/sqlsrv
        // the month and year cases need no hand-rolled arithmetic.
        // `a - b` means start = b, end = a.
        return match ($unit) {
            'day', 'month', 'year' => "dateDiff('".$unit."', ".$b.', '.$a.')',
            default => throw new InvalidArgumentException("Unknown date_diff unit [$unit]."),
        };
    }

    public function concatSql(array $parts): string
    {
        // ClickHouse concat() propagates NULL through Nullable arguments (it
        // is not special-cased the way SQL Server's CONCAT() is), so it honors
        // the "NULL in, NULL out" contract directly.
        return 'concat('.implode(', ', $parts).')';
    }

    public function rowNumberOver(array $partitionBy): string
    {
        return 'row_number() over (partition by '.implode(', ', $partitionBy).')';
    }
}
