<?php

namespace App\Services\Semantic;

use App\Services\Semantic\Dialects\Dialect;
use Illuminate\Database\Connection;

/**
 * Compiles a named metric into an aggregated SQL fragment.
 *
 * Filtered metrics use PORTABLE conditional aggregation — `AGG(CASE WHEN
 * cond THEN expr END)` — never `FILTER (WHERE …)`, which mysql/sqlite lack.
 * The unmatched CASE branch yields NULL, which every aggregate ignores, so
 * the filter behaves exactly like a per-metric WHERE. countDistinct compiles
 * to COUNT(DISTINCT …) with the CASE inside the DISTINCT when filtered.
 *
 * Binding order inside a fragment is [filter-condition bindings, expression
 * bindings] — matching their textual positions in the CASE.
 */
final class MetricCompiler
{
    private FilterCompiler $filters;

    public function __construct(?FilterCompiler $filters = null)
    {
        $this->filters = $filters ?? new FilterCompiler;
    }

    /**
     * @return array{sql: string, bindings: list<mixed>, aliases: list<string>}
     */
    public function compile(string $name, CompiledDataset $dataset, Connection $connection, Dialect $dialect): array
    {
        $parts = $this->parts($name, $dataset, $connection, $dialect);

        return [
            'sql' => self::assemble($parts['agg'], $parts['argument']),
            'bindings' => $parts['bindings'],
            'aliases' => $parts['aliases'],
        ];
    }

    /**
     * The same fragment split in two: the aggregate NAME and the text inside
     * its parentheses. SqlBuilder's fan-out-safe shape selects the argument
     * inside a derived table and applies the aggregate one level up, guarded
     * by the dedup row number — which is only expressible with the two halves
     * apart. compile() is exactly assemble() over these parts.
     *
     * `argument` is '*' for an unfiltered `count(*)`; starSafeArgument()
     * turns it into a selectable expression when it has to be projected.
     *
     * @return array{agg: string, argument: string, bindings: list<mixed>, aliases: list<string>}
     */
    public function parts(string $name, CompiledDataset $dataset, Connection $connection, Dialect $dialect): array
    {
        $metric = $dataset->metric($name);

        // Metric filter → one AND-joined condition group (validator has
        // already vetted fields/ops; values are coerced here).
        $condition = null;
        $conditionBindings = [];
        $aliases = [];
        if ($metric['filter'] !== []) {
            $parts = [];
            foreach ($metric['filter'] as $filter) {
                $part = $this->filters->condition($filter, $dataset, $connection, $dialect);
                $parts[] = $part['sql'];
                $conditionBindings = [...$conditionBindings, ...$part['bindings']];
                $aliases = [...$aliases, ...$part['aliases']];
            }
            $condition = implode(' and ', $parts);
        }

        $expression = null;
        $expressionBindings = [];
        if ($metric['field'] !== '*') {
            $resolved = $dataset->resolveField($metric['field'], $connection, $dialect);
            $expression = $resolved['sql'];
            $expressionBindings = $resolved['bindings'];
            $aliases = [...$aliases, ...$resolved['aliases']];
        }

        return [
            'agg' => $metric['agg'],
            'argument' => self::argument($expression, $condition),
            'bindings' => [...$conditionBindings, ...$expressionBindings],
            'aliases' => array_values(array_unique($aliases)),
        ];
    }

    /**
     * The text inside the aggregate's parentheses. The `1` of the filtered
     * count branch is compiler-generated, not a user literal — inline by
     * design.
     */
    private static function argument(?string $expression, ?string $condition): string
    {
        if ($condition === null) {
            return $expression ?? '*';
        }

        return 'case when '.$condition.' then '.($expression ?? '1').' end';
    }

    /**
     * `agg` + argument → the aggregated fragment. `countDistinct` is the only
     * aggregate whose spelling is not `name(argument)`.
     */
    public static function assemble(string $agg, string $argument): string
    {
        return match ($agg) {
            'count' => 'count('.$argument.')',
            'countDistinct' => 'count(distinct '.$argument.')',
            default => $agg.'('.$argument.')',
        };
    }

    /**
     * An argument that can be PROJECTED as a derived-table column: `*` is
     * only legal directly inside `count()`, and `count(*)` counts rows — so
     * the projectable stand-in is the constant 1, which `count()` then counts
     * exactly as many of.
     */
    public static function starSafeArgument(string $argument): string
    {
        return $argument === '*' ? '1' : $argument;
    }
}
