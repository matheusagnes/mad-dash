<?php

namespace App\Services\Semantic;

use App\Exceptions\ApiException;
use App\Support\ErrorCodes;

/**
 * Decides, per aggregate of one query, whether it must be computed over
 * DEDUPLICATED rows because the join plan multiplies the table it reads.
 *
 * The problem: `orders` joined 1:N to `order_items` repeats every order once
 * per item, so a plain `sum(orders.total)` over that row set counts each
 * order as many times as it has items — the classic fan-out error, silent
 * and always wrong upwards.
 *
 * The fix: a metric whose source alias is multiplied is guarded by
 * `CASE WHEN <row_number over (partition by <dimensions>, <alias key>)> = 1
 * THEN <expr> END`, so exactly one copy of each source row reaches the
 * aggregate. Deduplication is IDEMPOTENT — on a row set that was never
 * duplicated every partition holds a single row, so wrapping can only ever
 * cost a subquery, never change a correct number.
 *
 * Only the aggregates that inflate under duplication are wrapped:
 * `count(distinct …)`, `min` and `max` are duplication-immune by definition
 * and stay untouched, and so does any metric reading only aliases that sit
 * at the query grain (typically the to-many side itself).
 *
 * A metric reading SEVERAL multiplied aliases is deduplicated by all of
 * their keys at once (one partition, every key column in it). A metric that
 * mixes grains — reading a multiplied alias and an unmultiplied finer one in
 * the same expression, e.g. `sum(orders.total - items.qty)` — is ill-defined
 * whatever a compiler does with it; here it deduplicates at the multiplied
 * alias, which keeps the coarse half honest. Express such a thing as two
 * metrics instead.
 *
 * Missing key: an alias that must be deduplicated but declares no
 * `tables[].key` cannot be. When the to-many edge was explicitly declared,
 * that is a hard 422 (semantic.fanout_key_missing) naming the alias — the
 * user described the data, so returning an inflated number instead would be
 * a lie. When nothing was declared (a dataset written before this metadata
 * existed) the query keeps the historical shape and reports the `fanout`
 * advisory plus `fanoutSafe: false`.
 */
final class FanoutPlanner
{
    /** Aggregations whose value inflates when rows are duplicated. */
    public const VULNERABLE_AGGS = ['sum', 'avg', 'count'];

    public const WARNING = 'fanout';

    /**
     * @param  list<array{alias: string, join: array, cardinality: string, declared: bool}>  $planJoins
     * @param  array<string, list<string>>  $multipliedBy  alias => to-many children multiplying it
     * @param  list<array{agg: string, aliases: list<string>}>  $slots  one per compiled aggregate
     * @return array{
     *     partitions: array<int, list<string>>,
     *     deduplicated: list<string>,
     *     safe: bool,
     *     warnings: list<string>,
     * }
     *
     * @throws ApiException when a declared to-many join leaves an alias
     *                      un-deduplicable (semantic.fanout_key_missing)
     */
    public function plan(CompiledDataset $dataset, array $planJoins, array $multipliedBy, array $slots): array
    {
        $partitions = [];
        $deduplicated = [];
        $safe = true;

        foreach ($slots as $index => $slot) {
            if (! in_array($slot['agg'], self::VULNERABLE_AGGS, true)) {
                continue;
            }

            $atRisk = array_values(array_filter(
                $slot['aliases'],
                fn (string $alias) => ($multipliedBy[$alias] ?? []) !== [],
            ));
            if ($atRisk === []) {
                continue;
            }

            sort($atRisk);
            $keyed = true;
            foreach ($atRisk as $alias) {
                if ($this->keyOf($dataset, $alias) !== null) {
                    continue;
                }
                $keyed = false;
                $this->assertLenient($dataset, $planJoins, $multipliedBy, $alias);
            }

            if (! $keyed) {
                $safe = false;

                continue;
            }

            $partitions[$index] = $atRisk;
            $deduplicated = [...$deduplicated, ...$atRisk];
        }

        return [
            'partitions' => $partitions,
            'deduplicated' => array_values(array_unique($deduplicated)),
            'safe' => $safe,
            'warnings' => $safe ? [] : [self::WARNING],
        ];
    }

    /** The declared uniqueness key of an alias, or null when it has none. */
    public function keyOf(CompiledDataset $dataset, string $alias): ?array
    {
        $key = $dataset->tables[$alias]['key'] ?? null;

        return is_array($key) && $key !== [] ? $key : null;
    }

    /**
     * A keyless alias is tolerated only while every edge multiplying it was
     * left undeclared (legacy datasets); an explicit `cardinality: 'many'`
     * turns it into an actionable 422.
     *
     * @param  list<array{alias: string, join: array, cardinality: string, declared: bool}>  $planJoins
     * @param  array<string, list<string>>  $multipliedBy
     */
    private function assertLenient(
        CompiledDataset $dataset,
        array $planJoins,
        array $multipliedBy,
        string $alias,
    ): void {
        $declared = array_values(array_filter(
            $multipliedBy[$alias] ?? [],
            fn (string $child) => JoinPlanner::isDeclaredMany($planJoins, $child),
        ));

        if ($declared === []) {
            return;
        }

        throw new ApiException(
            ErrorCodes::SEMANTIC_FANOUT_KEY_MISSING,
            "Table alias '$alias' needs a key to be aggregated safely: the join to '"
                .implode("', '", $declared)."' repeats its rows. Declare tables[].key on '$alias' "
                .'(the column, or columns, that uniquely identify one of its rows).',
            422,
            [
                'alias' => $alias,
                'table' => $dataset->tables[$alias]['name'] ?? $alias,
                'fannedBy' => $declared,
            ],
        );
    }
}
