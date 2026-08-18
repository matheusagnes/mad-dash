<?php

namespace App\Services\Semantic\Dialects;

use App\Support\Timezone;
use InvalidArgumentException;

final class MysqlDialect implements Dialect
{
    use QuotesTimezone;

    public function name(): string
    {
        return 'mysql';
    }

    public function dateTrunc(string $expr, string $unit, ?string $timezone = null): string
    {
        if ($timezone !== null) {
            $expr = $this->atTimeZone($expr, $timezone);
        }

        // DATE()/WEEKDAY()/DATE_FORMAT()/MAKEDATE()+QUARTER() keep every
        // bucket a real DATE at the bucket start. WEEKDAY() is 0 = Monday,
        // so subtracting it lands on the ISO week start.
        return match ($unit) {
            'day' => 'date('.$expr.')',
            'week' => 'date_sub(date('.$expr.'), interval weekday('.$expr.') day)',
            'month' => "date(date_format($expr, '%Y-%m-01'))",
            'quarter' => 'date_add(makedate(year('.$expr.'), 1), interval (quarter('.$expr.') - 1) quarter)',
            'year' => 'makedate(year('.$expr.'), 1)',
            default => throw new InvalidArgumentException("Unknown date bucket unit [$unit]."),
        };
    }

    public function safeDivide(string $left, string $right): string
    {
        return 'case when '.$right.' = 0 then null else ('.$left.' / '.$right.') end';
    }

    public function likeOperator(bool $caseInsensitive): string
    {
        return 'like'; // mysql LIKE is case-insensitive for ASCII by default
    }

    public function atTimeZone(string $expr, string $timezone): string
    {
        // CONVERT_TZ with a NAMED zone is DST-correct but returns NULL unless
        // the server has the timezone tables loaded (`mysql_tzinfo_to_sql`),
        // which many installs skip. COALESCE falls back to the zone's CURRENT
        // fixed offset so an unloaded server still buckets in roughly the
        // right local time instead of turning every date column into NULL.
        // The fallback does not follow DST transitions — documented in
        // docs/semantic-layer.md (Organization timezone).
        return 'coalesce('
            .'convert_tz('.$expr.", 'UTC', ".$this->quoteZone($timezone).'), '
            .'convert_tz('.$expr.", '+00:00', ".$this->quoteZone(Timezone::offset($timezone)).')'
            .')';
    }

    public function castSql(string $expr, string $type): string
    {
        // Bare CAST(x AS DECIMAL) is DECIMAL(10,0) on mysql and would drop
        // decimals, hence the explicit precision.
        return match ($type) {
            'number' => 'cast('.$expr.' as decimal(32, 8))',
            'text' => 'cast('.$expr.' as char)',
            'date' => 'cast('.$expr.' as date)',
            default => throw new InvalidArgumentException("Unknown cast type [$type]."),
        };
    }

    public function extractSql(string $unit, string $expr): string
    {
        return match ($unit) {
            'year', 'quarter', 'month', 'day', 'hour', 'minute', 'second' => 'extract('.$unit.' from '.$expr.')',
            default => throw new InvalidArgumentException("Unknown extract unit [$unit]."),
        };
    }

    public function dateDiffSql(string $unit, string $a, string $b): string
    {
        return match ($unit) {
            'day' => 'datediff('.$a.', '.$b.')',
            'month' => '((year('.$a.') - year('.$b.')) * 12 + (month('.$a.') - month('.$b.')))',
            'year' => '(year('.$a.') - year('.$b.'))',
            default => throw new InvalidArgumentException("Unknown date_diff unit [$unit]."),
        };
    }

    public function concatSql(array $parts): string
    {
        return 'concat('.implode(', ', $parts).')';
    }

    public function rowNumberOver(array $partitionBy): string
    {
        return 'row_number() over (partition by '.implode(', ', $partitionBy).')';
    }
}
