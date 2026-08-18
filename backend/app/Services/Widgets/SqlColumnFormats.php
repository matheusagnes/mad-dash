<?php

namespace App\Services\Widgets;

use App\Services\Browse\ColumnTypes;
use App\Services\Semantic\DatasetValidator;
use App\Services\Semantic\SemanticFormat;

/**
 * PRESENTATION INTENT for the columns of a kind=sql widget.
 *
 * A model widget inherits its formatting from the dataset field it selects
 * (`semanticType` → SemanticFormat), which is what makes a KPI over a curated
 * model read `R$ 116.952,36`. A SQL widget has no dataset, so the same number
 * used to reach the client as the canonical string `116952.36` and stay that
 * way: `Kpis.tsx` only re-renders a value when the block carries a `format`
 * descriptor. The result was a pt-BR dashboard showing an unformatted KPI
 * next to a table showing `3.604,54`.
 *
 * This class closes that gap WITHOUT the obvious mistake. Blind localization
 * would turn a KPI reading `2026` (a year) into `2.026` and an order number
 * into `4.587`, which is worse than the bug it fixes. So a descriptor is only
 * emitted for a column that is PROVABLY a measure:
 *
 *   1. the normalized column type is `number` (ResultNormalizer's verdict,
 *      driver metadata first, sampled values only as a fallback);
 *   2. the name is not identifier-shaped — `id`, `*_id`, `code`, `cpf`,
 *      `cnpj`, `cep`, `phone`… (ColumnTypes::isIdentifierLike);
 *   3. the name is not calendar-shaped — `year`, `ano`, `mes`, `quarter`,
 *      `*_year`, `*_month`… A `strftime('%Y', …) AS year` is a number and
 *      never a quantity;
 *   4. AND one of:
 *      a. every sampled value has a FRACTIONAL part. A fraction can not be a
 *         year, an id or a row count — the shape alone proves it is a
 *         measure. This is the rule that fixes `116952.36` and `216.58`;
 *      b. the name matches the measure/money vocabulary the model path
 *         already uses (ColumnTypes::measureScore / ::isMoney) AND the values
 *         are not all integers inside the calendar-year window (1000-9999),
 *         so a column called `total` holding `2026` is still left alone.
 *
 * An integer with a neutral name (`paid_orders`, `540`) therefore keeps its
 * canonical rendering: under-formatting costs a thousands separator,
 * over-formatting prints a wrong-looking number.
 *
 * The descriptor itself is whatever ColumnTypes::semanticFor() would produce
 * for a MODEL field of the same name, so one column formats identically
 * whether it is reached through the semantic layer or through SQL. And the
 * inference is only ever a DEFAULT: `spec.display.style.format` — the format
 * control the builder's preferences panel already writes — still wins in
 * BlockBuilder.
 */
final class SqlColumnFormats
{
    /** How many non-null values per column feed the shape test. */
    private const SAMPLE = 200;

    /** Whole names that are a calendar bucket rather than a measure. */
    private const CALENDAR_NAMES = '/^(year|years|ano|anos|anio|yr|month|months|mes|meses|day|days|dia|dias|week|weeks|semana|semanas|quarter|quarters|trimestre|semester|semestre|hour|hours|hora|horas|minute|minuto|second|segundo|weekday|dow|doy|period|periodo)$/iu';

    /** …and the suffixes that mean the same thing on a qualified name. */
    private const CALENDAR_SUFFIX = '/(_year|_ano|_month|_mes|_day|_dia|_week|_semana|_quarter|_trimestre|_hour|_hora|_period|_periodo)$/iu';

    /** Integers in this window are indistinguishable from a calendar year. */
    private const YEAR_MIN = 1000;

    private const YEAR_MAX = 9999;

    /**
     * The normalized columns with a `format` descriptor added wherever the
     * rules above prove one. Never overwrites a descriptor a caller already
     * attached, and never touches the row data.
     *
     * @param  list<array{name: string, type: string, format?: array}>  $columns
     * @param  list<list<mixed>>  $rows  normalized row tuples, in column order
     * @return list<array<string, mixed>>
     */
    public function decorate(array $columns, array $rows, ?string $currency = null): array
    {
        foreach ($columns as $index => $column) {
            if (($column['type'] ?? null) !== 'number' || isset($column['format'])) {
                continue;
            }

            $name = is_string($column['name'] ?? null) ? $column['name'] : '';
            if ($name === '') {
                continue;
            }

            $format = $this->formatFor($name, $this->sample($rows, $index), $currency);
            if ($format !== null) {
                $columns[$index]['format'] = $format;
            }
        }

        return $columns;
    }

    /**
     * The deployment-wide currency, or null when none is configured. Null is a
     * first-class answer: an inferred money column still groups its digits,
     * and inventing "R$" over dollars would be worse than the bug this fixes.
     */
    public static function configuredCurrency(): ?string
    {
        $code = config('mad-dash.browse.currency');

        return is_string($code) && in_array($code, DatasetValidator::CURRENCIES, true) ? $code : null;
    }

    /**
     * Descriptor for one column, or null when nothing proves it is a measure.
     *
     * @param  list<float>  $sample
     * @return array<string, mixed>|null
     */
    private function formatFor(string $name, array $sample, ?string $currency): ?array
    {
        if ($sample === []) {
            return null;
        }

        if (ColumnTypes::isIdentifierLike($name) || $this->isCalendarName($name)) {
            return null;
        }

        $fractional = $this->allFractional($sample);

        if (! $fractional) {
            $named = ColumnTypes::measureScore($name) > 0 || ColumnTypes::isMoney($name);

            if (! $named || $this->looksLikeYears($sample)) {
                return null;
            }
        }

        // Same rule the model path uses, so the same column name formats the
        // same way whichever kind of widget asks for it. `min`/`max` are the
        // proof `percent` needs before it may multiply a ratio by 100.
        $field = ColumnTypes::semanticFor(
            $name,
            'number',
            null,
            ['min' => min($sample), 'max' => max($sample)],
            $currency,
        );

        return $field === [] ? null : SemanticFormat::forField($field);
    }

    /**
     * Up to SAMPLE numeric values of column `$index`. Non-numeric cells (a
     * binary marker array, a string that stayed a string because it would
     * have lost precision) are skipped rather than coerced.
     *
     * @param  list<list<mixed>>  $rows
     * @return list<float>
     */
    private function sample(array $rows, int $index): array
    {
        $values = [];

        foreach ($rows as $row) {
            $cell = is_array($row) ? ($row[$index] ?? null) : null;

            if (is_int($cell) || is_float($cell)) {
                $values[] = (float) $cell;
            }

            if (count($values) >= self::SAMPLE) {
                break;
            }
        }

        return $values;
    }

    /** @param  list<float>  $sample */
    private function allFractional(array $sample): bool
    {
        foreach ($sample as $value) {
            if (floor($value) === $value) {
                return false;
            }
        }

        return true;
    }

    /** @param  list<float>  $sample */
    private function looksLikeYears(array $sample): bool
    {
        foreach ($sample as $value) {
            if ($value < self::YEAR_MIN || $value > self::YEAR_MAX) {
                return false;
            }
        }

        return true;
    }

    private function isCalendarName(string $name): bool
    {
        return preg_match(self::CALENDAR_NAMES, $name) === 1
            || preg_match(self::CALENDAR_SUFFIX, $name) === 1;
    }
}
