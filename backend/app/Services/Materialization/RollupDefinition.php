<?php

namespace App\Services\Materialization;

use App\Exceptions\ApiException;
use App\Support\ErrorCodes;
use App\Support\ScheduleDoc;

/**
 * The CONFIG half of a rollup: what it stores.
 *
 *   {dimensions: ["country"], timeDimension: {field: "order_date", grain: "month"},
 *    metrics: ["revenue", "orders"], filters: [{field, op, value}]}
 *
 * Two doors, exactly like {@see ScheduleDoc}: {@see parse()} is
 * lenient (a stored document must degrade, never break a scheduler sweep) and
 * {@see validate()} is strict (the caller is a form someone is looking at, so
 * every problem is a 422 naming the field).
 *
 * The GRAIN LATTICE below is the only piece of BI theory in this class, and it
 * is deliberately conservative:
 *
 *   day     → day, week, month, quarter, year
 *   week    → week
 *   month   → month, quarter, year
 *   quarter → quarter, year
 *   year    → year
 *
 * Weeks are the interesting row. An ISO week straddles month, quarter and year
 * boundaries (2025-12-29 through 2026-01-04 is one week in two years), so
 * summing weekly buckets into a month is wrong for at least one month a year —
 * wrong by a little, which is the worst kind of wrong. A weekly rollup
 * therefore answers weekly questions and nothing else.
 */
final class RollupDefinition
{
    /** Buckets a time dimension may be stored at — SqlBuilder::BUCKETS. */
    public const GRAINS = ['day', 'week', 'month', 'quarter', 'year'];

    /** grain stored → buckets that can be re-derived from it, safely. */
    public const COARSENING = [
        'day' => ['day', 'week', 'month', 'quarter', 'year'],
        'week' => ['week'],
        'month' => ['month', 'quarter', 'year'],
        'quarter' => ['quarter', 'year'],
        'year' => ['year'],
    ];

    /** Aggregations whose group values can be re-aggregated as-is. */
    public const ADDITIVE_AGGS = ['sum', 'count', 'min', 'max'];

    /** Re-derived from a stored sum/count pair rather than stored directly. */
    public const DERIVED_AGGS = ['avg'];

    public const MAX_DIMENSIONS = 12;

    public const MAX_METRICS = 20;

    public const MAX_FILTERS = 20;

    /**
     * @param  list<string>  $dimensions  field names stored verbatim
     * @param  array{field: string, grain: string}|null  $timeDimension
     * @param  list<string>  $metrics  metric names of the dataset
     * @param  list<array<string, mixed>>  $filters  baked-in filter specs
     */
    public function __construct(
        public readonly array $dimensions,
        public readonly ?array $timeDimension,
        public readonly array $metrics,
        public readonly array $filters,
    ) {}

    /** Lenient read of a stored document. */
    public static function parse(mixed $stored): self
    {
        if (! is_array($stored)) {
            return new self([], null, [], []);
        }

        return new self(
            self::stringList($stored['dimensions'] ?? null),
            self::parseTimeDimension($stored['timeDimension'] ?? null),
            self::stringList($stored['metrics'] ?? null),
            self::filterList($stored['filters'] ?? null),
        );
    }

    /**
     * Strict read of an API payload. Only SHAPE is checked here — whether the
     * named fields and metrics exist, and whether the model can be aggregated
     * safely at all, is decided by {@see RollupBuilder} against the compiled
     * dataset, because only there is the definition available.
     *
     * @param  array<string, mixed>  $payload
     */
    public static function validate(mixed $payload): self
    {
        if (! is_array($payload)) {
            self::fail('definition', 'A rollup definition is required.');
        }

        $dimensions = self::stringList($payload['dimensions'] ?? null);
        if (count($dimensions) !== count(array_unique($dimensions))) {
            self::fail('dimensions', 'A dimension may only be listed once.');
        }
        if (count($dimensions) > self::MAX_DIMENSIONS) {
            self::fail('dimensions', 'A rollup may store at most '.self::MAX_DIMENSIONS.' dimensions.');
        }

        $time = null;
        if (($payload['timeDimension'] ?? null) !== null) {
            $raw = $payload['timeDimension'];
            if (! is_array($raw) || ! is_string($raw['field'] ?? null) || ($raw['field'] ?? '') === '') {
                self::fail('timeDimension.field', 'The time dimension needs a field.');
            }
            if (! is_string($raw['grain'] ?? null) || ! in_array($raw['grain'], self::GRAINS, true)) {
                self::fail(
                    'timeDimension.grain',
                    'The time grain must be one of: '.implode(', ', self::GRAINS).'.',
                );
            }
            if (in_array($raw['field'], $dimensions, true)) {
                self::fail(
                    'timeDimension.field',
                    'The time dimension cannot also be listed as a plain dimension.',
                );
            }
            $time = ['field' => $raw['field'], 'grain' => $raw['grain']];
        }

        $metrics = self::stringList($payload['metrics'] ?? null);
        if ($metrics === []) {
            self::fail('metrics', 'A rollup must store at least one metric.');
        }
        if (count($metrics) !== count(array_unique($metrics))) {
            self::fail('metrics', 'A metric may only be listed once.');
        }
        if (count($metrics) > self::MAX_METRICS) {
            self::fail('metrics', 'A rollup may store at most '.self::MAX_METRICS.' metrics.');
        }

        if ($dimensions === [] && $time === null) {
            // A rollup with no grouping at all is one row: legal, but it can
            // only ever answer the grand total, and the user almost certainly
            // meant to pick a dimension. Refusing beats silently building a
            // pre-aggregation that never matches anything.
            self::fail('dimensions', 'A rollup needs at least one dimension or a time dimension.');
        }

        $filters = self::filterList($payload['filters'] ?? null);
        if (count($filters) > self::MAX_FILTERS) {
            self::fail('filters', 'A rollup may bake in at most '.self::MAX_FILTERS.' filters.');
        }
        foreach ($filters as $i => $filter) {
            if (! is_string($filter['field'] ?? null) || ($filter['field'] ?? '') === '') {
                self::fail("filters.$i.field", 'Every baked-in filter needs a field.');
            }
            if (! is_string($filter['op'] ?? null) || ($filter['op'] ?? '') === '') {
                self::fail("filters.$i.op", 'Every baked-in filter needs an operator.');
            }
        }

        return new self($dimensions, $time, $metrics, $filters);
    }

    /** The stored document (also the wire shape — nothing here is private). */
    public function toArray(): array
    {
        return [
            'dimensions' => $this->dimensions,
            'timeDimension' => $this->timeDimension,
            'metrics' => $this->metrics,
            'filters' => $this->filters,
        ];
    }

    /** Every field this rollup groups by, time dimension last. */
    public function groupFields(): array
    {
        return $this->timeDimension === null
            ? $this->dimensions
            : [...$this->dimensions, $this->timeDimension['field']];
    }

    /** @return list<string> */
    private static function stringList(mixed $value): array
    {
        if (! is_array($value)) {
            return [];
        }

        $list = [];
        foreach ($value as $entry) {
            if (is_string($entry) && $entry !== '') {
                $list[] = $entry;
            }
        }

        return $list;
    }

    /** @return list<array<string, mixed>> */
    private static function filterList(mixed $value): array
    {
        if (! is_array($value)) {
            return [];
        }

        $list = [];
        foreach ($value as $entry) {
            if (is_array($entry)) {
                $list[] = $entry;
            }
        }

        return $list;
    }

    /** @return array{field: string, grain: string}|null */
    private static function parseTimeDimension(mixed $value): ?array
    {
        if (! is_array($value)) {
            return null;
        }

        $field = $value['field'] ?? null;
        $grain = $value['grain'] ?? null;

        if (! is_string($field) || $field === '' || ! is_string($grain) || ! in_array($grain, self::GRAINS, true)) {
            return null;
        }

        return ['field' => $field, 'grain' => $grain];
    }

    private static function fail(string $field, string $message): never
    {
        throw new ApiException(ErrorCodes::ROLLUP_INVALID, $message, 422, ['field' => $field]);
    }
}
