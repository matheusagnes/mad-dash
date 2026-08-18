<?php

namespace Tests\Unit\Materialization;

use App\Services\Materialization\RollupMatch;
use App\Services\Materialization\RollupMatcher;
use PHPUnit\Framework\Attributes\DataProvider;
use PHPUnit\Framework\TestCase;
use ReflectionClass;

/**
 * The matching rules, one case per rule and — more importantly — one case per
 * NEAR MISS.
 *
 * A pre-aggregation that refuses too often costs a slow query nobody notices.
 * One that accepts once too often returns a number that is wrong and
 * plausible, which is the failure this whole feature is designed around. So
 * the table below is written from the wrong-answer side: for every accepted
 * shape there is the neighbouring shape that must be refused, and the reason
 * it must be refused by.
 */
class RollupMatcherTest extends TestCase
{
    private const HASH = 'abc123';

    /**
     * A daily rollup of revenue (sum), orders (count), ticket (avg), first
     * (min) and last (max) by country and status, over `order_date` (a DATE).
     *
     * @param  array<string, mixed>  $overrides
     * @return array<string, mixed>
     */
    private function rollup(array $overrides = []): array
    {
        return array_merge([
            'dimensions' => ['country', 'status'],
            'timeDimension' => ['field' => 'order_date', 'grain' => 'day', 'type' => 'date'],
            'metrics' => ['revenue', 'orders', 'ticket', 'first_sale', 'last_sale'],
            'filters' => [],
            'fresh' => true,
            'definitionHash' => self::HASH,
        ], $overrides);
    }

    /**
     * @param  array<string, mixed>  $overrides
     * @return array<string, mixed>
     */
    private function query(array $overrides = []): array
    {
        return array_merge([
            'dimensions' => [['field' => 'country', 'bucket' => null]],
            'metrics' => ['revenue'],
            'filters' => [],
            'orderBy' => [],
            'catalog' => [
                'revenue' => ['agg' => 'sum'],
                'orders' => ['agg' => 'count'],
                'ticket' => ['agg' => 'avg'],
                'first_sale' => ['agg' => 'min'],
                'last_sale' => ['agg' => 'max'],
                'buyers' => ['agg' => 'countDistinct'],
            ],
            'definitionHash' => self::HASH,
        ], $overrides);
    }

    private function match(array $rollup = [], array $query = []): RollupMatch
    {
        return (new RollupMatcher)->match($this->rollup($rollup), $this->query($query));
    }

    // ---- usability --------------------------------------------------------

    public function test_a_stale_rollup_is_refused(): void
    {
        $match = $this->match(['fresh' => false]);

        $this->assertFalse($match->matched);
        $this->assertSame(RollupMatcher::REASON_STALE, $match->reason);
    }

    public function test_a_rollup_built_under_another_definition_is_refused(): void
    {
        // A metric can keep its NAME while changing what it aggregates, so the
        // stored numbers would answer the new question with the old answer.
        $match = $this->match(['definitionHash' => 'older']);

        $this->assertFalse($match->matched);
        $this->assertSame(RollupMatcher::REASON_DEFINITION_CHANGED, $match->reason);
    }

    // ---- dimensions -------------------------------------------------------

    public function test_a_stored_dimension_matches(): void
    {
        $this->assertTrue($this->match()->matched);
    }

    public function test_a_subset_of_the_stored_dimensions_matches(): void
    {
        // Fewer dimensions than the rollup stores is the whole point: the
        // stored groups are summed into coarser ones.
        $this->assertTrue($this->match(query: ['dimensions' => []])->matched);
    }

    public function test_a_dimension_the_rollup_does_not_store_is_refused(): void
    {
        $match = $this->match(query: ['dimensions' => [['field' => 'product', 'bucket' => null]]]);

        $this->assertFalse($match->matched);
        $this->assertSame(RollupMatcher::REASON_DIMENSION_MISSING, $match->reason);
    }

    /**
     * The grain lattice, both directions. Coarser is derivable; finer never
     * is; and a week rolls up into nothing at all, because an ISO week
     * straddles month, quarter and year boundaries.
     */
    #[DataProvider('grainCases')]
    public function test_the_grain_lattice(string $grain, string $bucket, bool $expected): void
    {
        $match = $this->match(
            ['timeDimension' => ['field' => 'order_date', 'grain' => $grain, 'type' => 'datetime']],
            ['dimensions' => [['field' => 'order_date', 'bucket' => $bucket]]],
        );

        $this->assertSame($expected, $match->matched, "$grain → $bucket");
        if (! $expected) {
            $this->assertSame(RollupMatcher::REASON_BUCKET_NOT_DERIVABLE, $match->reason);
        }
    }

    /** @return list<array{0: string, 1: string, 2: bool}> */
    public static function grainCases(): array
    {
        return [
            ['day', 'day', true],
            ['day', 'week', true],
            ['day', 'month', true],
            ['day', 'quarter', true],
            ['day', 'year', true],
            ['week', 'week', true],
            ['week', 'day', false],
            ['week', 'month', false],
            ['week', 'quarter', false],
            ['week', 'year', false],
            ['month', 'month', true],
            ['month', 'quarter', true],
            ['month', 'year', true],
            ['month', 'day', false],
            ['month', 'week', false],
            ['quarter', 'quarter', true],
            ['quarter', 'year', true],
            ['quarter', 'month', false],
            ['year', 'year', true],
            ['year', 'quarter', false],
        ];
    }

    public function test_a_raw_time_dimension_is_refused_when_truncation_lost_something(): void
    {
        $match = $this->match(
            ['timeDimension' => ['field' => 'order_date', 'grain' => 'month', 'type' => 'date']],
            ['dimensions' => [['field' => 'order_date', 'bucket' => null]]],
        );

        $this->assertFalse($match->matched);
        $this->assertSame(RollupMatcher::REASON_TIME_DIMENSION_RAW, $match->reason);
    }

    public function test_a_raw_time_dimension_matches_when_truncation_was_a_no_op(): void
    {
        // A DATE column truncated to the day is itself.
        $this->assertTrue($this->match(query: [
            'dimensions' => [['field' => 'order_date', 'bucket' => null]],
        ])->matched);
    }

    public function test_a_datetime_stored_at_day_grain_is_not_an_identity(): void
    {
        // Its time-of-day is gone, so the raw value cannot be handed back.
        $match = $this->match(
            ['timeDimension' => ['field' => 'order_date', 'grain' => 'day', 'type' => 'datetime']],
            ['dimensions' => [['field' => 'order_date', 'bucket' => null]]],
        );

        $this->assertFalse($match->matched);
        $this->assertSame(RollupMatcher::REASON_TIME_DIMENSION_RAW, $match->reason);
    }

    public function test_bucketing_a_plain_stored_dimension_is_refused(): void
    {
        // The raw value IS stored, but re-truncating happens in the managed
        // store — SQLite, with no timezone database — so an organization with
        // a timezone would bucket in the wrong zone.
        $match = $this->match(
            ['dimensions' => ['country', 'signed_up_at']],
            ['dimensions' => [['field' => 'signed_up_at', 'bucket' => 'month']]],
        );

        $this->assertFalse($match->matched);
        $this->assertSame(RollupMatcher::REASON_BUCKET_ON_PLAIN_DIMENSION, $match->reason);
    }

    public function test_a_bucket_without_a_time_dimension_is_refused(): void
    {
        $match = $this->match(
            ['timeDimension' => null],
            ['dimensions' => [['field' => 'order_date', 'bucket' => 'month']]],
        );

        $this->assertFalse($match->matched);
        $this->assertSame(RollupMatcher::REASON_DIMENSION_MISSING, $match->reason);
    }

    // ---- metrics ----------------------------------------------------------

    /** @param 'direct'|'avg'|null $derive */
    #[DataProvider('metricCases')]
    public function test_metric_additivity(string $metric, bool $expected, ?string $derive): void
    {
        $match = $this->match(query: ['metrics' => [$metric]]);

        $this->assertSame($expected, $match->matched, $metric);
        if ($expected) {
            $this->assertSame([['ref' => $metric, 'derive' => $derive]], $match->metrics);
        }
    }

    /** @return list<array{0: string, 1: bool, 2: ?string}> */
    public static function metricCases(): array
    {
        return [
            // The sum of sums is the sum; the sum of counts is the count.
            ['revenue', true, RollupMatch::DERIVE_DIRECT],
            ['orders', true, RollupMatch::DERIVE_DIRECT],
            // The min of minima is the min.
            ['first_sale', true, RollupMatch::DERIVE_DIRECT],
            ['last_sale', true, RollupMatch::DERIVE_DIRECT],
            // The average of averages is NOT the average — but the stored
            // sum/count pair recovers it exactly.
            ['ticket', true, RollupMatch::DERIVE_AVG],
        ];
    }

    public function test_count_distinct_is_refused(): void
    {
        // Two stored groups may share the same customer; no amount of stored
        // aggregate can tell.
        $match = $this->match(
            ['metrics' => ['revenue', 'buyers']],
            ['metrics' => ['buyers']],
        );

        $this->assertFalse($match->matched);
        $this->assertSame(RollupMatcher::REASON_METRIC_NOT_ADDITIVE, $match->reason);
    }

    public function test_a_metric_the_rollup_did_not_store_is_refused(): void
    {
        $match = $this->match(['metrics' => ['revenue']], ['metrics' => ['orders']]);

        $this->assertFalse($match->matched);
        $this->assertSame(RollupMatcher::REASON_METRIC_MISSING, $match->reason);
    }

    public function test_a_metric_the_model_does_not_define_is_refused(): void
    {
        $match = $this->match(query: ['metrics' => ['ghost']]);

        $this->assertFalse($match->matched);
        $this->assertSame(RollupMatcher::REASON_METRIC_UNKNOWN, $match->reason);
    }

    public function test_a_query_with_no_metric_at_all_matches(): void
    {
        // Distinct dimension values: the stored groups already are them.
        $this->assertTrue($this->match(query: ['metrics' => []])->matched);
    }

    // ---- filters ----------------------------------------------------------

    public function test_a_filter_on_a_stored_dimension_is_kept(): void
    {
        $filter = ['field' => 'status', 'op' => '=', 'value' => 'paid'];
        $match = $this->match(query: ['filters' => [$filter]]);

        $this->assertTrue($match->matched);
        $this->assertSame([$filter], $match->filters);
    }

    public function test_a_filter_on_a_field_the_rollup_does_not_store_is_refused(): void
    {
        $match = $this->match(query: ['filters' => [['field' => 'product', 'op' => '=', 'value' => 'x']]]);

        $this->assertFalse($match->matched);
        $this->assertSame(RollupMatcher::REASON_FILTER_NOT_COVERED, $match->reason);
    }

    public function test_a_baked_in_filter_is_dropped_from_the_rewritten_query(): void
    {
        // It was applied when the rollup was built; keeping it would require
        // the field to be stored, which a baked-in filter does not need.
        $baked = ['field' => 'deleted', 'op' => '=', 'value' => false];
        $match = $this->match(['filters' => [$baked]], ['filters' => [$baked]]);

        $this->assertTrue($match->matched);
        $this->assertSame([], $match->filters);
    }

    public function test_a_baked_in_filter_matches_through_cosmetic_keys(): void
    {
        $match = $this->match(
            ['filters' => [['field' => 'status', 'op' => '=', 'value' => 'paid']]],
            ['filters' => [['field' => 'status', 'op' => '=', 'value' => 'paid', 'label' => 'Pagos']]],
        );

        $this->assertTrue($match->matched);
    }

    public function test_a_query_that_does_not_repeat_the_baked_in_filter_is_refused(): void
    {
        // The rollup only covers the matching rows; the query is asking a
        // strictly wider question.
        $match = $this->match(['filters' => [['field' => 'status', 'op' => '=', 'value' => 'paid']]]);

        $this->assertFalse($match->matched);
        $this->assertSame(RollupMatcher::REASON_ROLLUP_FILTER_NOT_APPLIED, $match->reason);
    }

    public function test_a_filter_on_a_metric_is_refused(): void
    {
        $match = $this->match(query: ['filters' => [['field' => 'revenue', 'op' => '>', 'value' => 100]]]);

        $this->assertFalse($match->matched);
        $this->assertSame(RollupMatcher::REASON_METRIC_FILTER, $match->reason);
    }

    /**
     * Time filters against a MONTHLY rollup of a DATE column. Everything here
     * is about whether the boundary falls where a stored bucket does.
     */
    #[DataProvider('monthlyTimeFilterCases')]
    public function test_time_filters_against_a_monthly_rollup(array $filter, bool $expected): void
    {
        $match = $this->match(
            ['timeDimension' => ['field' => 'order_date', 'grain' => 'month', 'type' => 'date']],
            ['dimensions' => [['field' => 'order_date', 'bucket' => 'month']], 'filters' => [$filter]],
        );

        $this->assertSame($expected, $match->matched, json_encode($filter));
        if (! $expected) {
            $this->assertSame(RollupMatcher::REASON_FILTER_TIME_UNALIGNED, $match->reason);
        }
    }

    /** @return list<array{0: array<string, mixed>, 1: bool}> */
    public static function monthlyTimeFilterCases(): array
    {
        $f = fn (string $op, mixed $value) => ['field' => 'order_date', 'op' => $op, 'value' => $value];

        return [
            // A lower bound on a bucket start: every row of a bucket starting
            // at or after B is at or after B.
            [$f('>=', '2026-03-01'), true],
            // …and one that is not is a lie about a partial March.
            [$f('>=', '2026-03-15'), false],
            // An exclusive upper bound on a bucket start.
            [$f('<', '2026-04-01'), true],
            [$f('<', '2026-04-15'), false],
            // An INCLUSIVE upper bound works on a date column when it names
            // the last day of its bucket…
            [$f('<=', '2026-03-31'), true],
            // …and quietly keeps the whole of March when it does not.
            [$f('<=', '2026-03-15'), false],
            // The classic dashboard range.
            [$f('between', ['2026-01-01', '2026-03-31']), true],
            [$f('between', ['2026-01-15', '2026-03-31']), false],
            [$f('between', ['2026-01-01', '2026-03-30']), false],
            [$f('between', '2026-01-01'), false],
            // `>` would drop the whole of March, not just its first day.
            [$f('>', '2026-03-01'), false],
            // `=` compares a day against a bucket start.
            [$f('=', '2026-03-01'), false],
            [$f('in', ['2026-03-01', '2026-04-01']), false],
            [$f('!=', '2026-03-01'), false],
            // Truncating NULL yields NULL, so null-ness always survives.
            [$f('is_null', null), true],
            [$f('is_not_null', null), true],
            // A datetime bound cuts inside a bucket the rollup cannot cut.
            [$f('>=', '2026-03-01 09:00:00'), false],
            // Midnight is the bucket start spelled the long way.
            [$f('>=', '2026-03-01 00:00:00'), true],
            // Not a date at all.
            [$f('>=', 'yesterday'), false],
            [$f('>=', 20260301), false],
            // Impossible dates never align to anything.
            [$f('>=', '2026-02-30'), false],
        ];
    }

    #[DataProvider('weeklyBoundaryCases')]
    public function test_weekly_boundaries_are_mondays(string $value, bool $expected): void
    {
        $match = $this->match(
            ['timeDimension' => ['field' => 'order_date', 'grain' => 'week', 'type' => 'date']],
            [
                'dimensions' => [['field' => 'order_date', 'bucket' => 'week']],
                'filters' => [['field' => 'order_date', 'op' => '>=', 'value' => $value]],
            ],
        );

        $this->assertSame($expected, $match->matched, $value);
    }

    /** @return list<array{0: string, 1: bool}> */
    public static function weeklyBoundaryCases(): array
    {
        return [
            ['2026-03-02', true],   // Monday
            ['2026-03-01', false],  // Sunday — the ISO week has not started
            ['2026-03-03', false],  // Tuesday
        ];
    }

    public function test_any_filter_is_exact_on_a_day_grain_date_column(): void
    {
        // Truncating a DATE to the day changes nothing, so the stored column
        // IS the source column and every operator survives.
        foreach ([
            ['field' => 'order_date', 'op' => '=', 'value' => '2026-03-15'],
            ['field' => 'order_date', 'op' => 'between', 'value' => ['2026-03-15', '2026-04-02']],
            ['field' => 'order_date', 'op' => 'in', 'value' => ['2026-03-15']],
        ] as $filter) {
            $this->assertTrue($this->match(query: ['filters' => [$filter]])->matched, json_encode($filter));
        }
    }

    public function test_a_time_filter_aligns_to_the_stored_grain_not_the_requested_bucket(): void
    {
        // Daily rollup, monthly question, mid-month lower bound: the filter is
        // applied to the stored DAYS, so a partial month is exactly right.
        $this->assertTrue($this->match(query: [
            'dimensions' => [['field' => 'order_date', 'bucket' => 'month']],
            'filters' => [['field' => 'order_date', 'op' => '>=', 'value' => '2026-03-15']],
        ])->matched);
    }

    // ---- ordering ---------------------------------------------------------

    public function test_ordering_by_a_stored_metric_is_fine(): void
    {
        $this->assertTrue($this->match(query: [
            'metrics' => ['revenue'],
            'orderBy' => [['ref' => 'revenue', 'dir' => 'desc']],
        ])->matched);
    }

    public function test_ordering_by_a_re_derived_average_is_refused(): void
    {
        // It is two columns until the renderer folds them, so the ordering
        // cannot be pushed into SQL.
        $match = $this->match(query: [
            'metrics' => ['ticket'],
            'orderBy' => [['ref' => 'ticket', 'dir' => 'desc']],
        ]);

        $this->assertFalse($match->matched);
        $this->assertSame(RollupMatcher::REASON_ORDER_BY_DERIVED, $match->reason);
    }

    // ---- combinations -----------------------------------------------------

    public function test_the_canonical_case_monthly_revenue_by_country(): void
    {
        $match = $this->match(query: [
            'dimensions' => [
                ['field' => 'country', 'bucket' => null],
                ['field' => 'order_date', 'bucket' => 'month'],
            ],
            'metrics' => ['revenue', 'orders', 'ticket'],
            'filters' => [
                ['field' => 'status', 'op' => '=', 'value' => 'paid'],
                ['field' => 'order_date', 'op' => '>=', 'value' => '2026-01-01'],
            ],
            'orderBy' => [['ref' => 'revenue', 'dir' => 'desc']],
        ]);

        $this->assertTrue($match->matched);
        $this->assertSame(
            [
                ['ref' => 'revenue', 'derive' => RollupMatch::DERIVE_DIRECT],
                ['ref' => 'orders', 'derive' => RollupMatch::DERIVE_DIRECT],
                ['ref' => 'ticket', 'derive' => RollupMatch::DERIVE_AVG],
            ],
            $match->metrics,
        );
        $this->assertCount(2, $match->filters);
        $this->assertTrue($match->derives());
    }

    public function test_one_wrong_ingredient_refuses_the_whole_query(): void
    {
        // Everything above, plus one dimension the rollup does not store.
        $match = $this->match(query: [
            'dimensions' => [
                ['field' => 'country', 'bucket' => null],
                ['field' => 'product', 'bucket' => null],
            ],
            'metrics' => ['revenue'],
        ]);

        $this->assertFalse($match->matched);
    }

    // ---- the vocabulary is a contract --------------------------------------

    public function test_every_reason_is_declared_in_the_canonical_list(): void
    {
        // REASONS is what callers rank by and what the client translates, so a
        // reason that exists only as a constant would surface as a raw wire
        // string in the rollup panel.
        $declared = [];

        foreach ((new ReflectionClass(RollupMatcher::class))->getConstants() as $name => $value) {
            if (str_starts_with($name, 'REASON_')) {
                $declared[] = $value;
            }
        }

        sort($declared);
        $listed = RollupMatcher::REASONS;
        sort($listed);

        $this->assertSame($declared, $listed);
    }

    public function test_every_reason_reads_as_a_sentence_in_all_three_languages(): void
    {
        // The panel prints "não usada porque " + this string. An untranslated
        // reason would print `bucket_not_derivable` at a human, so the
        // catalogs are part of the matcher's contract, not a nicety.
        foreach (['pt-BR', 'en', 'es'] as $locale) {
            $path = __DIR__."/../../../../frontend/src/app/i18n/{$locale}.json";
            $this->assertFileExists($path, $locale);

            $catalog = json_decode((string) file_get_contents($path), true, 512, JSON_THROW_ON_ERROR);
            $reasons = $catalog['rollups']['reasons'] ?? [];

            foreach (RollupMatcher::REASONS as $reason) {
                $this->assertArrayHasKey($reason, $reasons, "{$locale}: rollups.reasons.{$reason}");
                $this->assertNotSame('', trim((string) $reasons[$reason]), $reason);
            }

            // …plus the fallback the client uses for a reason it has never
            // heard of (an old studio against a newer server).
            $this->assertArrayHasKey('unknown', $reasons, $locale);
        }
    }
}
