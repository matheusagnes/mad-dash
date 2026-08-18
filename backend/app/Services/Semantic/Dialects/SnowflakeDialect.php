<?php

namespace App\Services\Semantic\Dialects;

use InvalidArgumentException;

/**
 * Snowflake fragment vocabulary.
 *
 * Snowflake's date functions are close to PostgreSQL's, with one trap that
 * shapes this whole class:
 *
 *  - `DATE_TRUNC('WEEK', x)` DEPENDS ON A SESSION PARAMETER. `WEEK_START`
 *    decides which day a week begins on, it is an account/user/session setting
 *    somebody else may have changed, and its default (0) means "legacy
 *    Snowflake semantics" rather than a fixed day. A dashboard whose week
 *    buckets move because a DBA changed an account parameter is not
 *    acceptable, so the week bucket is computed with DAYOFWEEKISO arithmetic
 *    instead: DAYOFWEEKISO is defined as 1=Monday … 7=Sunday and is explicitly
 *    IMMUNE to WEEK_START. The transport also pins the session parameters it
 *    needs, but the dialect does not depend on that — the fragment is correct
 *    on its own, including for SQL a user writes by hand.
 *    (Note the week branch splices $expr three times; callers duplicate
 *    bindings in occurrence order — ExpressionCompiler::spliceThrough.)
 *  - Timezones are first-class: CONVERT_TIMEZONE(from, to, ts) needs no server
 *    configuration at all — no Windows name map (sqlsrv), no tz tables to load
 *    (mysql), no giving up (sqlite).
 *  - There is no NULL-safe division helper. DIV0/DIV0NULL return ZERO for a
 *    zero divisor, not NULL, so they are NOT used — the CASE guard is what
 *    keeps "no denominator" meaning "no answer" like it does everywhere else.
 */
final class SnowflakeDialect implements Dialect
{
    use QuotesTimezone;

    public function name(): string
    {
        return 'snowflake';
    }

    public function dateTrunc(string $expr, string $unit, ?string $timezone = null): string
    {
        if ($timezone !== null) {
            $expr = $this->atTimeZone($expr, $timezone);
        }

        // Every branch returns a DATE (the bucket start), per the interface
        // contract: DATE_TRUNC is type-directed and would hand back a TIMESTAMP
        // for a TIMESTAMP input, which would serialize as
        // '2025-01-13 00:00:00.000' while the other engines emit '2025-01-13'.
        $date = 'to_date('.$expr.')';

        return match ($unit) {
            'day' => $date,
            // Monday-start, computed rather than configured — see the class
            // docblock. DAYOFWEEKISO is 1 on Monday, so subtracting (n - 1)
            // days always lands on that week's Monday.
            'week' => 'dateadd(day, -(dayofweekiso(to_date('.$expr.')) - 1), to_date('.$expr.'))',
            'month' => "to_date(date_trunc('month', ".$date.'))',
            'quarter' => "to_date(date_trunc('quarter', ".$date.'))',
            'year' => "to_date(date_trunc('year', ".$date.'))',
            default => throw new InvalidArgumentException("Unknown date bucket unit [$unit]."),
        };
    }

    public function safeDivide(string $left, string $right): string
    {
        // NOT DIV0/DIV0NULL: those answer 0 for a zero divisor, which would
        // silently report "zero conversion" where every other engine reports
        // "unknown".
        return 'case when '.$right.' = 0 then null else ('.$left.' / '.$right.') end';
    }

    public function likeOperator(bool $caseInsensitive): string
    {
        // Snowflake LIKE is case-SENSITIVE and ships a real ILIKE, so the
        // mapping is the pgsql one.
        return $caseInsensitive ? 'ilike' : 'like';
    }

    public function atTimeZone(string $expr, string $timezone): string
    {
        // TO_TIMESTAMP_NTZ() first: it makes the fragment work for DATE columns
        // too (midnight) and pins the encoded assumption that stored values are
        // UTC. CONVERT_TIMEZONE('UTC', zone, ntz) then re-renders that wall
        // clock in the organization's zone — DST-correct from Snowflake's own
        // tz database — and returns a TIMESTAMP_NTZ, so nothing downstream has
        // to reason about offsets.
        return 'convert_timezone(\'UTC\', '.$this->quoteZone($timezone).', to_timestamp_ntz('.$expr.'))';
    }

    public function castSql(string $expr, string $type): string
    {
        return match ($type) {
            // Explicit precision like mysql/sqlsrv/clickhouse: a bare NUMBER
            // means NUMBER(38, 0), which would silently truncate every decimal.
            'number' => 'cast('.$expr.' as number(38, 8))',
            'text' => 'cast('.$expr.' as varchar)',
            'date' => 'cast('.$expr.' as date)',
            default => throw new InvalidArgumentException("Unknown cast type [$type]."),
        };
    }

    public function extractSql(string $unit, string $expr): string
    {
        // EXTRACT(part FROM x) is supported for every part used here; DATE_PART
        // is its alias. Note that `quarter` works on DATE and TIMESTAMP alike.
        return match ($unit) {
            'year', 'quarter', 'month', 'day', 'hour', 'minute', 'second' => 'extract('.$unit.' from '.$expr.')',
            default => throw new InvalidArgumentException("Unknown extract unit [$unit]."),
        };
    }

    public function dateDiffSql(string $unit, string $a, string $b): string
    {
        // DATEDIFF(part, start, end) counts CROSSED CALENDAR BOUNDARIES, which
        // is exactly the cross-engine contract — so unlike mysql/pgsql/sqlsrv
        // the month and year cases need no hand-rolled arithmetic.
        // `a - b` means start = b, end = a.
        return match ($unit) {
            'day', 'month', 'year' => "datediff('".$unit."', ".$b.', '.$a.')',
            default => throw new InvalidArgumentException("Unknown date_diff unit [$unit]."),
        };
    }

    public function concatSql(array $parts): string
    {
        // Snowflake CONCAT propagates NULL through its arguments (it is not
        // special-cased the way SQL Server's CONCAT() is), so it honors the
        // "NULL in, NULL out" contract directly.
        return 'concat('.implode(', ', $parts).')';
    }

    public function rowNumberOver(array $partitionBy): string
    {
        return 'row_number() over (partition by '.implode(', ', $partitionBy).')';
    }
}
