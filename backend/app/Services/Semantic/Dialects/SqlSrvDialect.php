<?php

namespace App\Services\Semantic\Dialects;

use App\Support\Timezone;
use Illuminate\Support\Facades\Log;
use InvalidArgumentException;

final class SqlSrvDialect implements Dialect
{
    use QuotesTimezone;

    public function name(): string
    {
        return 'sqlsrv';
    }

    public function dateTrunc(string $expr, string $unit, ?string $timezone = null): string
    {
        if ($timezone !== null) {
            $expr = $this->atTimeZone($expr, $timezone);
        }

        // DATEFROMPARTS() keeps every bucket a real DATE at the bucket start
        // (SQL Server has no date_trunc). The week formula deliberately avoids
        // DATEPART(weekday, …), which depends on the session's @@DATEFIRST:
        // 1900-01-01 was a Monday, so `datediff(day, '19000101', X) % 7` is a
        // Monday-based offset on every server, whatever the session settings.
        // Note week/month/quarter splice $expr more than once — callers
        // duplicate bindings in occurrence order (spliceThrough).
        return match ($unit) {
            'day' => 'cast('.$expr.' as date)',
            'week' => 'dateadd(day, -(datediff(day, \'19000101\', '.$expr.') % 7), cast('.$expr.' as date))',
            'month' => 'datefromparts(year('.$expr.'), month('.$expr.'), 1)',
            'quarter' => 'datefromparts(year('.$expr.'), (datepart(quarter, '.$expr.') - 1) * 3 + 1, 1)',
            'year' => 'datefromparts(year('.$expr.'), 1, 1)',
            default => throw new InvalidArgumentException("Unknown date bucket unit [$unit]."),
        };
    }

    public function safeDivide(string $left, string $right): string
    {
        return 'case when '.$right.' = 0 then null else ('.$left.' / '.$right.') end';
    }

    public function likeOperator(bool $caseInsensitive): string
    {
        // SQL Server has no ILIKE; case sensitivity is a COLLATION property
        // and the shipped defaults (…_CI_AS) are case-insensitive.
        return 'like';
    }

    public function atTimeZone(string $expr, string $timezone): string
    {
        // AT TIME ZONE only accepts the names in sys.time_zone_info — Windows
        // style, on Linux builds too — so the IANA identifier is mapped first.
        // An UNMAPPED zone degrades to no conversion (UTC buckets) with a
        // notice: an invalid name makes SQL Server raise, which would take
        // every dated widget down at once instead of shifting some buckets.
        $windows = Timezone::toWindows($timezone);

        if ($windows === null) {
            Log::notice('mad-dash: no SQL Server timezone mapping, bucketing in UTC', [
                'timezone' => $timezone,
            ]);

            return $expr;
        }

        // The cast pins datetime2: AT TIME ZONE refuses `date` and silently
        // loses precision on `datetime`'s rounding.
        return '(cast('.$expr." as datetime2) at time zone 'UTC' at time zone ".$this->quoteZone($windows).')';
    }

    public function castSql(string $expr, string $type): string
    {
        return match ($type) {
            // Bare CAST(x AS DECIMAL) is DECIMAL(18,0) on SQL Server and would
            // drop decimals, hence the explicit precision (max is 38).
            'number' => 'cast('.$expr.' as decimal(32, 8))',
            'text' => 'cast('.$expr.' as nvarchar(max))',
            'date' => 'cast('.$expr.' as date)',
            default => throw new InvalidArgumentException("Unknown cast type [$type]."),
        };
    }

    public function extractSql(string $unit, string $expr): string
    {
        return match ($unit) {
            'year', 'quarter', 'month', 'day', 'hour', 'minute', 'second' => 'datepart('.$unit.', '.$expr.')',
            default => throw new InvalidArgumentException("Unknown extract unit [$unit]."),
        };
    }

    public function dateDiffSql(string $unit, string $a, string $b): string
    {
        return match ($unit) {
            // DATEDIFF(part, start, end) — `a - b` means start=b, end=a.
            'day' => 'datediff(day, '.$b.', '.$a.')',
            'month' => '((year('.$a.') - year('.$b.')) * 12 + (month('.$a.') - month('.$b.')))',
            'year' => '(year('.$a.') - year('.$b.'))',
            default => throw new InvalidArgumentException("Unknown date_diff unit [$unit]."),
        };
    }

    public function concatSql(array $parts): string
    {
        // NOT CONCAT(): SQL Server's CONCAT() coerces NULL to '' , which would
        // break the interface contract (NULL input yields NULL on every
        // engine). The `+` operator propagates NULL under the default
        // CONCAT_NULL_YIELDS_NULL setting, like `||` elsewhere.
        return '('.implode(' + ', $parts).')';
    }

    public function rowNumberOver(array $partitionBy): string
    {
        // SQL Server is the only supported engine that REFUSES a bare
        // OVER(PARTITION BY …) for ROW_NUMBER — the ORDER BY is mandatory.
        // `(select null)` is the canonical "no meaningful order" spelling and
        // costs nothing: every row of a partition is a duplicate of the same
        // source row, so any order picks an equivalent winner.
        return 'row_number() over (partition by '.implode(', ', $partitionBy).' order by (select null))';
    }
}
