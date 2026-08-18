<?php

namespace App\Services\Materialization;

/**
 * The verdict of {@see RollupMatcher}: may this rollup answer this query, and
 * if so, what does the rewritten query look like?
 *
 * A refusal always carries a REASON. Nothing user-facing depends on it — a
 * refusal is silent, the query simply takes the normal path — but it is what
 * the tests assert against, what the panel shows an editor asking "why is my
 * pre-aggregation not being used?", and what makes a wrong match debuggable.
 */
final class RollupMatch
{
    /** Metric answered by reading one stored column and re-aggregating it. */
    public const DERIVE_DIRECT = 'direct';

    /** Metric re-derived from the stored sum/count pair (avg). */
    public const DERIVE_AVG = 'avg';

    /**
     * @param  list<array{ref: string, derive: string}>  $metrics  in query order
     * @param  list<array<string, mixed>>  $filters  the filters the rewritten
     *                                               query keeps. A filter the
     *                                               rollup already baked in is
     *                                               DROPPED: it was applied at
     *                                               build time, and its field
     *                                               is not necessarily stored.
     */
    private function __construct(
        public readonly bool $matched,
        public readonly ?string $reason,
        public readonly array $metrics = [],
        public readonly array $filters = [],
    ) {}

    public static function refuse(string $reason): self
    {
        return new self(false, $reason);
    }

    /**
     * @param  list<array{ref: string, derive: string}>  $metrics
     * @param  list<array<string, mixed>>  $filters
     */
    public static function accept(array $metrics, array $filters): self
    {
        return new self(true, null, $metrics, $filters);
    }

    /** True when at least one metric needs the sum/count re-derivation. */
    public function derives(): bool
    {
        foreach ($this->metrics as $metric) {
            if ($metric['derive'] === self::DERIVE_AVG) {
                return true;
            }
        }

        return false;
    }
}
