<?php

namespace App\Services\Semantic\Dialects;

use InvalidArgumentException;

final class PgsqlDialect implements Dialect
{
    use QuotesTimezone;

    public function name(): string
    {
        return 'pgsql';
    }

    public function dateTrunc(string $expr, string $unit, ?string $timezone = null): string
    {
        if ($timezone !== null) {
            $expr = $this->atTimeZone($expr, $timezone);
        }

        // date_trunc() returns a timestamp; the outer cast normalizes every
        // bucket to a DATE so all three engines emit byte-identical values.
        // date_trunc('week', …) is ISO — weeks start on Monday.
        return match ($unit) {
            'day', 'week', 'month', 'quarter', 'year' => "cast(date_trunc('$unit', $expr) as date)",
            default => throw new InvalidArgumentException("Unknown date bucket unit [$unit]."),
        };
    }

    public function safeDivide(string $left, string $right): string
    {
        return 'case when '.$right.' = 0 then null else ('.$left.' / '.$right.') end';
    }

    public function likeOperator(bool $caseInsensitive): string
    {
        return $caseInsensitive ? 'ilike' : 'like';
    }

    public function atTimeZone(string $expr, string $timezone): string
    {
        // The first AT TIME ZONE reads a naive `timestamp` AS UTC (yielding a
        // timestamptz); the second renders it in the target zone as a naive
        // local timestamp. pgsql resolves the zone through its own tzdata, so
        // this is DST-correct with no server configuration.
        return '(('.$expr." at time zone 'UTC') at time zone ".$this->quoteZone($timezone).')';
    }

    public function castSql(string $expr, string $type): string
    {
        return match ($type) {
            'number' => 'cast('.$expr.' as numeric)',
            'text' => 'cast('.$expr.' as text)',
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
            // date - date is an integer day count on pgsql.
            'day' => '(cast('.$a.' as date) - cast('.$b.' as date))',
            'month' => '((extract(year from '.$a.') - extract(year from '.$b.')) * 12'
                .' + (extract(month from '.$a.') - extract(month from '.$b.')))',
            'year' => '(extract(year from '.$a.') - extract(year from '.$b.'))',
            default => throw new InvalidArgumentException("Unknown date_diff unit [$unit]."),
        };
    }

    public function concatSql(array $parts): string
    {
        return '('.implode(' || ', $parts).')';
    }

    public function rowNumberOver(array $partitionBy): string
    {
        return 'row_number() over (partition by '.implode(', ', $partitionBy).')';
    }
}
