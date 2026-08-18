<?php

namespace App\Services\Materialization;

use App\Support\Json;
use Carbon\CarbonImmutable;

/**
 * AGGREGATE AWARENESS: may this pre-aggregation answer this query?
 *
 * This class is PURE — plain arrays in, a verdict out. No database, no clock,
 * no configuration, no SQL. That is not tidiness for its own sake: the whole
 * feature stands or falls on this decision being right, and a pure function
 * over plain data is the only kind that can be tested exhaustively (see
 * tests/Unit/RollupMatcherTest.php, one case per rule and per near-miss).
 *
 * THE FAILURE MODE THIS CLASS EXISTS TO PREVENT is a number that is wrong but
 * plausible. A stale dashboard is annoying; a dashboard that says 4.2M when
 * the answer is 4.7M destroys the product's reason to exist. So every rule
 * below is one-sided: when in doubt, REFUSE. A refusal costs a slower query,
 * which the user will never notice.
 *
 * The five questions, in the order they are asked:
 *
 *  1. IS IT USABLE AT ALL? The stored numbers must be fresh (the caller
 *     applies the same staleness policy materialization uses) and must have
 *     been computed under the DATASET DEFINITION the query compiles against —
 *     a metric renamed from `sum(total)` to `sum(net)` keeps its name, so
 *     without the definition hash the router would answer the new question
 *     with the old answer.
 *
 *  2. ARE THE DIMENSIONS THERE? Every requested dimension must be stored
 *     verbatim, or be a COARSER BUCKET of the stored time dimension. Coarser
 *     only, and only along the lattice in {@see RollupDefinition::COARSENING}:
 *     months roll up from days, days never roll down from months, and weeks
 *     roll into nothing at all because an ISO week straddles month and year
 *     boundaries. A bucket on a plain (non-time) dimension is refused even
 *     when the raw value is stored, because re-truncating in the managed
 *     store — SQLite, which has no timezone database — would bucket in the
 *     wrong zone for any organization that set one.
 *
 *  3. ARE THE METRICS ADDITIVE OVER THE STORED GRAIN? `sum`, `count`, `min`
 *     and `max` are: the sum of sums is the sum, the sum of counts is the
 *     count, the min of mins is the min. `avg` is NOT — the average of
 *     averages is a different number — but it is recoverable when the rollup
 *     stored the sum/count pair, which is what {@see RollupMatch::DERIVE_AVG}
 *     asks the compiler to do. `countDistinct` is not recoverable from any
 *     amount of stored aggregate (two groups may share the same customer) and
 *     is refused outright; so is any metric the rollup did not store.
 *
 *  4. ARE THE FILTERS EXPRESSIBLE? A filter must be either (a) exactly one of
 *     the rollup's own baked-in filters — already applied at build time, so it
 *     is dropped from the rewritten query — or (b) on a stored plain
 *     dimension, where filtering the stored rows is identical to filtering the
 *     source rows, or (c) on the time dimension AND ALIGNED TO ITS GRAIN. That
 *     last one is where the subtle wrongness lives: on a monthly rollup
 *     `date <= '2026-03-15'` would keep the whole of March, quietly inflating
 *     it. See {@see timeFilterIsExact()} for exactly which operators survive.
 *     Conversely, every filter the rollup baked in MUST be present in the
 *     query: the stored numbers only cover the matching rows, so a query
 *     without that filter would get a filtered answer.
 *
 *  5. CAN THE RESULT STILL BE ORDERED? A re-derived `avg` is two columns until
 *     the compiler folds them, so ordering by it cannot be pushed into SQL.
 *     Refused rather than approximated.
 *
 * What this class deliberately does NOT do: pick between several matching
 * rollups (that is {@see RollupRouter}'s cost heuristic), decide freshness
 * (policy, and it needs a clock), or emit any SQL (that stays in SqlBuilder,
 * which compiles the REWRITTEN query exactly as it compiles any other).
 */
final class RollupMatcher
{
    public const REASON_STALE = 'stale';

    public const REASON_DEFINITION_CHANGED = 'definition_changed';

    public const REASON_DIMENSION_MISSING = 'dimension_missing';

    public const REASON_BUCKET_NOT_DERIVABLE = 'bucket_not_derivable';

    public const REASON_TIME_DIMENSION_RAW = 'time_dimension_raw';

    public const REASON_BUCKET_ON_PLAIN_DIMENSION = 'bucket_on_plain_dimension';

    public const REASON_METRIC_UNKNOWN = 'metric_unknown';

    public const REASON_METRIC_MISSING = 'metric_missing';

    public const REASON_METRIC_NOT_ADDITIVE = 'metric_not_additive';

    public const REASON_METRIC_FILTER = 'metric_filter';

    public const REASON_FILTER_NOT_COVERED = 'filter_not_covered';

    public const REASON_FILTER_TIME_UNALIGNED = 'filter_time_unaligned';

    public const REASON_ROLLUP_FILTER_NOT_APPLIED = 'rollup_filter_not_applied';

    public const REASON_ORDER_BY_DERIVED = 'order_by_derived';

    /**
     * Every reason this class can emit, in the order it CHECKS them.
     *
     * The order is meaning, not bookkeeping: an earlier check is a more
     * fundamental blocker, so a caller weighing two refusals (the rollup panel
     * does) can rank them by this list. It is also the single source the
     * client's `rollups.reasons.*` catalog answers to — a reason with no
     * translation would surface as a raw wire string.
     *
     * @var list<string>
     */
    public const REASONS = [
        self::REASON_STALE,
        self::REASON_DEFINITION_CHANGED,
        self::REASON_TIME_DIMENSION_RAW,
        self::REASON_DIMENSION_MISSING,
        self::REASON_BUCKET_ON_PLAIN_DIMENSION,
        self::REASON_BUCKET_NOT_DERIVABLE,
        self::REASON_METRIC_UNKNOWN,
        self::REASON_METRIC_MISSING,
        self::REASON_METRIC_NOT_ADDITIVE,
        self::REASON_METRIC_FILTER,
        self::REASON_FILTER_TIME_UNALIGNED,
        self::REASON_FILTER_NOT_COVERED,
        self::REASON_ROLLUP_FILTER_NOT_APPLIED,
        self::REASON_ORDER_BY_DERIVED,
    ];

    /** Operators whose meaning survives a truncated time column, when aligned. */
    private const ALIGNED_LOWER_OPS = ['>='];

    private const ALIGNED_UPPER_OPS = ['<'];

    /** `YYYY-MM-DD`, optionally followed by an all-zero time. */
    private const DATE_AT_MIDNIGHT = '/^(\d{4}-\d{2}-\d{2})(?:[ T]00:00(?::00(?:\.0+)?)?)?$/';

    /**
     * @param  array{
     *     dimensions: list<string>,
     *     timeDimension: array{field: string, grain: string, type: string}|null,
     *     metrics: list<string>,
     *     filters: list<array<string, mixed>>,
     *     fresh: bool,
     *     definitionHash: string,
     * }  $rollup
     * @param  array{
     *     dimensions: list<array{field: string, bucket?: string|null}>,
     *     metrics: list<string>,
     *     filters: list<array<string, mixed>>,
     *     orderBy: list<array{ref?: string}>,
     *     catalog: array<string, array{agg: string}>,
     *     definitionHash: string,
     * }  $query
     */
    public function match(array $rollup, array $query): RollupMatch
    {
        if (($rollup['fresh'] ?? false) !== true) {
            return RollupMatch::refuse(self::REASON_STALE);
        }

        if (($rollup['definitionHash'] ?? null) !== ($query['definitionHash'] ?? false)) {
            return RollupMatch::refuse(self::REASON_DEFINITION_CHANGED);
        }

        $time = $rollup['timeDimension'] ?? null;
        $stored = $rollup['dimensions'] ?? [];

        // ---- 2. dimensions ------------------------------------------------
        foreach ($query['dimensions'] ?? [] as $dimension) {
            $field = (string) ($dimension['field'] ?? '');
            $bucket = $dimension['bucket'] ?? null;

            if ($bucket === null) {
                if (in_array($field, $stored, true)) {
                    continue;
                }

                // The time column holds a TRUNCATED value. Asking for the raw
                // one back is only answerable when truncation was a no-op:
                // a `date` column stored at day grain is itself.
                if ($time !== null && $field === $time['field'] && self::timeIsIdentity($time)) {
                    continue;
                }

                return RollupMatch::refuse(
                    $time !== null && $field === $time['field']
                        ? self::REASON_TIME_DIMENSION_RAW
                        : self::REASON_DIMENSION_MISSING,
                );
            }

            if ($time === null || $field !== $time['field']) {
                return RollupMatch::refuse(
                    in_array($field, $stored, true)
                        ? self::REASON_BUCKET_ON_PLAIN_DIMENSION
                        : self::REASON_DIMENSION_MISSING,
                );
            }

            if (! in_array($bucket, RollupDefinition::COARSENING[$time['grain']] ?? [], true)) {
                return RollupMatch::refuse(self::REASON_BUCKET_NOT_DERIVABLE);
            }
        }

        // ---- 3. metrics ---------------------------------------------------
        $metrics = [];
        foreach ($query['metrics'] ?? [] as $name) {
            $definition = $query['catalog'][$name] ?? null;
            if (! is_array($definition)) {
                // Unknown to the model: the normal path will 422 with a
                // suggestion, and it is not this class's job to pre-empt it.
                return RollupMatch::refuse(self::REASON_METRIC_UNKNOWN);
            }

            if (! in_array($name, $rollup['metrics'] ?? [], true)) {
                return RollupMatch::refuse(self::REASON_METRIC_MISSING);
            }

            $agg = (string) ($definition['agg'] ?? '');

            if (in_array($agg, RollupDefinition::ADDITIVE_AGGS, true)) {
                $metrics[] = ['ref' => $name, 'derive' => RollupMatch::DERIVE_DIRECT];

                continue;
            }

            if (in_array($agg, RollupDefinition::DERIVED_AGGS, true)) {
                $metrics[] = ['ref' => $name, 'derive' => RollupMatch::DERIVE_AVG];

                continue;
            }

            // countDistinct today; median/percentile if they are ever added.
            return RollupMatch::refuse(self::REASON_METRIC_NOT_ADDITIVE);
        }

        // ---- 4. filters ---------------------------------------------------
        $baked = [];
        foreach ($rollup['filters'] ?? [] as $filter) {
            $baked[self::signature($filter)] = true;
        }

        $kept = [];
        foreach ($query['filters'] ?? [] as $filter) {
            $signature = self::signature($filter);
            if (isset($baked[$signature])) {
                // Already applied when the rollup was built. Dropping it (and
                // not merely keeping it) is what lets a rollup bake in a
                // filter on a field it does not store.
                unset($baked[$signature]);

                continue;
            }

            $field = (string) ($filter['field'] ?? '');

            // A condition on a metric is a HAVING over the RE-AGGREGATED
            // value. It would be correct for a plain `sum`, and quietly wrong
            // for a re-derived `avg` — so the whole class is refused rather
            // than split into a safe half and a trap.
            if (isset($query['catalog'][$field])) {
                return RollupMatch::refuse(self::REASON_METRIC_FILTER);
            }

            if (in_array($field, $stored, true)) {
                $kept[] = $filter;

                continue;
            }

            if ($time !== null && $field === $time['field']) {
                if (! self::timeFilterIsExact($filter, $time)) {
                    return RollupMatch::refuse(self::REASON_FILTER_TIME_UNALIGNED);
                }

                $kept[] = $filter;

                continue;
            }

            return RollupMatch::refuse(self::REASON_FILTER_NOT_COVERED);
        }

        if ($baked !== []) {
            // The rollup only covers rows matching its own filters; a query
            // that does not repeat them is asking a strictly wider question.
            return RollupMatch::refuse(self::REASON_ROLLUP_FILTER_NOT_APPLIED);
        }

        // ---- 5. ordering --------------------------------------------------
        $derived = [];
        foreach ($metrics as $metric) {
            if ($metric['derive'] === RollupMatch::DERIVE_AVG) {
                $derived[$metric['ref']] = true;
            }
        }
        foreach ($query['orderBy'] ?? [] as $order) {
            if (isset($derived[(string) ($order['ref'] ?? '')])) {
                return RollupMatch::refuse(self::REASON_ORDER_BY_DERIVED);
            }
        }

        return RollupMatch::accept($metrics, $kept);
    }

    /**
     * The identity of a filter, for "is this the same condition the rollup
     * already baked in?".
     *
     * Only the three keys that CHANGE WHICH ROWS MATCH take part: a client
     * that decorates a filter with a label, a source marker or an id must not
     * make it a different condition, and a condition that differs in any of
     * these three is a different question.
     *
     * @param  array<string, mixed>  $filter
     */
    private static function signature(array $filter): string
    {
        return Json::canonical([
            'field' => $filter['field'] ?? null,
            'op' => $filter['op'] ?? null,
            'value' => $filter['value'] ?? null,
        ]);
    }

    /**
     * True when truncating the time column changed nothing, so the stored
     * value IS the source value: a `date` column at day grain. Such a rollup
     * behaves like any other stored dimension — every operator, every bucket.
     *
     * A `datetime` column is deliberately excluded even at day grain: its
     * time-of-day is gone, so `>= '2026-02-01 09:00'` would keep a whole day
     * the source query would have cut in half.
     *
     * @param  array{field: string, grain: string, type: string}  $time
     */
    private static function timeIsIdentity(array $time): bool
    {
        return $time['grain'] === 'day' && ($time['type'] ?? '') === 'date';
    }

    /**
     * Would this filter select exactly the same source rows when applied to
     * the TRUNCATED column instead of the raw one?
     *
     * The stored value of a row is the start of its bucket, so for a boundary
     * B that falls exactly on a bucket start:
     *
     *   `col >= B`  ⟺  `bucket_start >= B`   every row of a bucket that
     *                                        starts at or after B is >= B
     *   `col <  B`  ⟺  `bucket_start <  B`   and symmetrically below
     *
     * and for a `date` column (no time-of-day to lose) an INCLUSIVE upper
     * bound works too, provided it names the LAST DAY of its bucket:
     *
     *   `col <= 2026-03-31` on a monthly rollup ⟺ `bucket_start <= 2026-03-01`
     *
     * Everything else is refused, and the near-misses are the point:
     * `col <= 2026-03-15` would keep all of March (wrong, and plausibly so),
     * `col > 2026-03-01` would drop all of March (wrong the other way), `=`
     * and `in` compare a day against a bucket start, and a datetime bound with
     * a time-of-day cuts inside a bucket the rollup cannot cut.
     *
     * `is_null` / `is_not_null` always survive: truncating NULL yields NULL.
     *
     * @param  array<string, mixed>  $filter
     * @param  array{field: string, grain: string, type: string}  $time
     */
    private static function timeFilterIsExact(array $filter, array $time): bool
    {
        $op = (string) ($filter['op'] ?? '');

        if ($op === 'is_null' || $op === 'is_not_null') {
            return true;
        }

        if (self::timeIsIdentity($time)) {
            return true;
        }

        $grain = $time['grain'];
        $inclusiveUpperAllowed = ($time['type'] ?? '') === 'date';
        $value = $filter['value'] ?? null;

        if (in_array($op, self::ALIGNED_LOWER_OPS, true)) {
            return self::isBucketStart($value, $grain);
        }

        if (in_array($op, self::ALIGNED_UPPER_OPS, true)) {
            return self::isBucketStart($value, $grain);
        }

        if ($op === '<=') {
            return $inclusiveUpperAllowed && self::isBucketEnd($value, $grain);
        }

        if ($op === 'between') {
            if (! is_array($value) || count($value) !== 2) {
                return false;
            }

            $bounds = array_values($value);

            return self::isBucketStart($bounds[0], $grain)
                && $inclusiveUpperAllowed
                && self::isBucketEnd($bounds[1], $grain);
        }

        return false;
    }

    /** Is `$value` exactly the first instant of a `$grain` bucket? */
    private static function isBucketStart(mixed $value, string $grain): bool
    {
        $date = self::date($value);

        return $date !== null && self::startOf($date, $grain)->equalTo($date);
    }

    /** Is `$value` exactly the last DAY of a `$grain` bucket? */
    private static function isBucketEnd(mixed $value, string $grain): bool
    {
        $date = self::date($value);

        return $date !== null
            && self::startOf($date, $grain)->add(self::interval($grain))->subDay()->equalTo($date);
    }

    /** A midnight-aligned calendar date, or null for anything else. */
    private static function date(mixed $value): ?CarbonImmutable
    {
        if (! is_string($value) || ! preg_match(self::DATE_AT_MIDNIGHT, trim($value), $matches)) {
            return null;
        }

        $date = CarbonImmutable::createFromFormat('!Y-m-d', $matches[1], 'UTC');

        // createFromFormat is lenient about impossible dates (2026-02-30 rolls
        // into March); comparing back catches that.
        return $date !== false && $date->format('Y-m-d') === $matches[1] ? $date : null;
    }

    /**
     * Bucket start, matching the semantic layer's contract exactly: weeks
     * start on MONDAY (ISO) on every engine.
     */
    private static function startOf(CarbonImmutable $date, string $grain): CarbonImmutable
    {
        return match ($grain) {
            'week' => $date->startOfWeek(CarbonImmutable::MONDAY),
            'month' => $date->startOfMonth(),
            'quarter' => $date->startOfQuarter(),
            'year' => $date->startOfYear(),
            default => $date->startOfDay(),
        };
    }

    private static function interval(string $grain): \DateInterval
    {
        return new \DateInterval(match ($grain) {
            'week' => 'P7D',
            'month' => 'P1M',
            'quarter' => 'P3M',
            'year' => 'P1Y',
            default => 'P1D',
        });
    }
}
