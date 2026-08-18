<?php

namespace App\Services\Semantic\Dialects;

use InvalidArgumentException;

final class SqliteDialect implements Dialect
{
    public function name(): string
    {
        return 'sqlite';
    }

    public function dateTrunc(string $expr, string $unit, ?string $timezone = null): string
    {
        // atTimeZone is a no-op on sqlite, so the timezone is deliberately
        // dropped here rather than wrapping the expression in a fragment that
        // changes nothing.
        if ($timezone !== null) {
            $expr = $this->atTimeZone($expr, $timezone);
        }

        // strftime('%w') is 0 = Sunday … 6 = Saturday; (w + 6) % 7 turns it
        // into a Monday-based offset so weeks start on Monday like the other
        // engines. Note week/quarter splice $expr twice — callers duplicate
        // bindings in occurrence order (spliceThrough).
        return match ($unit) {
            'day' => 'date('.$expr.')',
            'week' => 'date('.$expr.", '-' || ((cast(strftime('%w', ".$expr.") as integer) + 6) % 7) || ' days')",
            'month' => 'date('.$expr.", 'start of month')",
            'quarter' => 'date('.$expr.", 'start of month', '-' || ((cast(strftime('%m', ".$expr.") as integer) - 1) % 3) || ' months')",
            'year' => 'date('.$expr.", 'start of year')",
            default => throw new InvalidArgumentException("Unknown date bucket unit [$unit]."),
        };
    }

    public function safeDivide(string $left, string $right): string
    {
        return 'case when '.$right.' = 0 then null else ('.$left.' / '.$right.') end';
    }

    public function likeOperator(bool $caseInsensitive): string
    {
        return 'like'; // sqlite LIKE is case-insensitive for ASCII by default
    }

    public function atTimeZone(string $expr, string $timezone): string
    {
        // DOCUMENTED NO-OP. sqlite ships no timezone database: `datetime(x,
        // 'localtime')` uses the SERVER's zone (not the organization's) and is
        // wrong for historical dates, so converting would trade a known
        // limitation for a silent lie. Org-timezone bucketing simply does not
        // apply to sqlite data sources — see docs/semantic-layer.md (Organization timezone).
        return $expr;
    }

    public function castSql(string $expr, string $type): string
    {
        return match ($type) {
            'number' => 'cast('.$expr.' as numeric)',
            'text' => 'cast('.$expr.' as text)',
            'date' => 'date('.$expr.')', // sqlite has no DATE type; date() normalizes the string
            default => throw new InvalidArgumentException("Unknown cast type [$type]."),
        };
    }

    public function extractSql(string $unit, string $expr): string
    {
        return match ($unit) {
            'year' => "cast(strftime('%Y', ".$expr.') as integer)',
            'quarter' => "((cast(strftime('%m', ".$expr.') as integer) + 2) / 3)',
            'month' => "cast(strftime('%m', ".$expr.') as integer)',
            'day' => "cast(strftime('%d', ".$expr.') as integer)',
            'hour' => "cast(strftime('%H', ".$expr.') as integer)',
            'minute' => "cast(strftime('%M', ".$expr.') as integer)',
            'second' => "cast(strftime('%S', ".$expr.') as integer)',
            default => throw new InvalidArgumentException("Unknown extract unit [$unit]."),
        };
    }

    public function dateDiffSql(string $unit, string $a, string $b): string
    {
        return match ($unit) {
            // date() normalizes datetimes to midnight so julianday diffs are integral.
            'day' => 'cast(julianday(date('.$a.')) - julianday(date('.$b.')) as integer)',
            'month' => "((cast(strftime('%Y', ".$a.") as integer) - cast(strftime('%Y', ".$b.') as integer)) * 12'
                ." + (cast(strftime('%m', ".$a.") as integer) - cast(strftime('%m', ".$b.') as integer)))',
            'year' => "(cast(strftime('%Y', ".$a.") as integer) - cast(strftime('%Y', ".$b.') as integer))',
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
