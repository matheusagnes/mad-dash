<?php

namespace App\Services\Semantic;

/**
 * Prunes and orders the dataset's join tree for one query, and reports which
 * table aliases the surviving joins MULTIPLY (the fan-out analysis).
 *
 * The join graph is a tree rooted at `primary` (DatasetValidator enforces
 * connected + acyclic), so each alias has exactly one path from the root:
 * BFS discovers parents, every touched alias marks its path, and joins are
 * emitted in BFS discovery order — which IS a topological order (a table is
 * always joined after the table it hangs off).
 *
 * FAN-OUT ANALYSIS
 * ----------------
 * `joins[].cardinality` declares how many rows of the join's RIGHT alias
 * exist per row of its LEFT alias:
 *
 *  - 'one'   → the edge never multiplies rows.
 *  - 'many'  → the edge multiplies rows (declared 1:N).
 *  - absent  → treated as 'many', but LEGACY: the compiler stays lenient
 *              (see below), because every dataset written before this
 *              metadata existed omits it.
 *
 * An edge is only trusted in its DECLARED direction. The BFS may walk an
 * edge backwards (when `primary` sits on its right side); the reverse
 * cardinality of a 1:N relationship is not implied by the forward one, so a
 * backwards-walked edge is conservatively 'many'. Over-declaring an edge as
 * to-many never produces a wrong number — it only costs the dedup subquery,
 * which is a no-op on rows that were not actually duplicated.
 *
 * An alias A is MULTIPLIED when the pruned plan contains a to-many edge
 * (parent → child) whose child is NOT on the path from `primary` to A: those
 * edges add rows *beside* A, so each row of A repeats once per match. A
 * to-many edge on A's own path does not multiply A — it selects A's rows,
 * one ancestry each. (Encoded assumption: a to-many join is the relational
 * 1:N — one parent per child. A genuine M:N relationship must be modelled
 * through its bridge table, which is exactly how it is stored.)
 *
 * The result feeds SqlBuilder: metrics reading a multiplied alias aggregate
 * over deduplicated rows (`tables[].key` + ROW_NUMBER) instead of raw ones.
 *
 * LEGACY LENIENCY: when a to-many edge was never declared, a missing key is
 * NOT an error — the query compiles exactly as it did before this analysis
 * existed and carries the 'fanout' advisory. Once the edge is explicitly
 * declared 'many', a missing key becomes semantic.fanout_key_missing: the
 * user stated the shape of the data, so silently returning an inflated
 * number is no longer acceptable.
 */
final class JoinPlanner
{
    /** Cardinality used for a join that declares none. */
    public const DEFAULT_CARDINALITY = 'many';

    /**
     * @param  list<string>  $touchedAliases  aliases referenced by resolved fragments
     * @return array{
     *     joins: list<array{alias: string, join: array, cardinality: string, declared: bool}>,
     *     multipliedBy: array<string, list<string>>,
     * }
     *   `multipliedBy` maps every alias of the plan to the child aliases of
     *   the to-many edges that multiply its rows (empty list = safe grain).
     */
    public function plan(CompiledDataset $dataset, array $touchedAliases): array
    {
        // SQL-based datasets have no join graph — the base subquery is the
        // entire relation, so there is nothing to prune and fanout n/a.
        if ($dataset->isSqlBased()) {
            return ['joins' => [], 'multipliedBy' => [$dataset->primary => []]];
        }

        // BFS from primary: discovery order + the edge that introduced each alias.
        $adjacency = [];
        foreach ($dataset->joins as $index => $join) {
            $adjacency[$join['left']][] = $index;
            $adjacency[$join['right']][] = $index;
        }

        $parentEdge = [];  // alias => join index that discovered it
        $parentOf = [];    // alias => parent alias
        $order = [];       // BFS discovery order (excludes primary)
        $visited = [$dataset->primary => true];
        $queue = [$dataset->primary];

        while ($queue !== []) {
            $current = array_shift($queue);
            foreach ($adjacency[$current] ?? [] as $index) {
                $join = $dataset->joins[$index];
                $next = $join['left'] === $current ? $join['right'] : $join['left'];
                if (isset($visited[$next])) {
                    continue;
                }
                $visited[$next] = true;
                $parentEdge[$next] = $index;
                $parentOf[$next] = $current;
                $order[] = $next;
                $queue[] = $next;
            }
        }

        // Mark every alias on a path from primary to a touched alias.
        $needed = [];
        foreach ($touchedAliases as $alias) {
            while ($alias !== $dataset->primary && isset($parentOf[$alias]) && ! isset($needed[$alias])) {
                $needed[$alias] = true;
                $alias = $parentOf[$alias];
            }
        }

        $joins = [];
        $manyChildren = [];
        foreach ($order as $alias) {
            if (! isset($needed[$alias])) {
                continue;
            }
            $join = $dataset->joins[$parentEdge[$alias]];
            // Only the declared direction is trusted (see the class doc).
            $forward = $join['right'] === $alias;
            $declared = $forward && array_key_exists('cardinality', $join);
            $cardinality = $declared ? $join['cardinality'] : self::DEFAULT_CARDINALITY;

            $joins[] = [
                'alias' => $alias,
                'join' => $join,
                'cardinality' => $cardinality,
                'declared' => $declared,
            ];
            if ($cardinality === self::DEFAULT_CARDINALITY) {
                $manyChildren[$alias] = $declared;
            }
        }

        // path(primary → A) for every alias of the plan, A included.
        $inPlan = [$dataset->primary => true];
        foreach ($joins as $planned) {
            $inPlan[$planned['alias']] = true;
        }

        $multipliedBy = [];
        foreach (array_keys($inPlan) as $alias) {
            $path = [$alias => true];
            $walk = $alias;
            while ($walk !== $dataset->primary && isset($parentOf[$walk])) {
                $walk = $parentOf[$walk];
                $path[$walk] = true;
            }
            $multipliedBy[$alias] = array_values(array_filter(
                array_keys($manyChildren),
                fn (string $child) => ! isset($path[$child]),
            ));
        }

        return ['joins' => $joins, 'multipliedBy' => $multipliedBy];
    }

    /**
     * True when the to-many edge introducing $childAlias was explicitly
     * declared (as opposed to defaulted) — the strictness switch.
     *
     * @param  list<array{alias: string, join: array, cardinality: string, declared: bool}>  $joins
     */
    public static function isDeclaredMany(array $joins, string $childAlias): bool
    {
        foreach ($joins as $planned) {
            if ($planned['alias'] === $childAlias) {
                return $planned['declared'] && $planned['cardinality'] === self::DEFAULT_CARDINALITY;
            }
        }

        return false;
    }
}
