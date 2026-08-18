<?php

namespace App\Services\Materialization;

use App\Services\Query\NamedParamBinder;
use App\Services\Query\ResultLimiter;
use App\Services\Semantic\CompiledDataset;
use App\Services\Semantic\ExpressionCompiler;
use App\Services\Semantic\HeadlessConnectionFactory;
use App\Services\Semantic\JoinPlanner;
use Illuminate\Database\Query\Builder;
use Illuminate\Database\Query\JoinClause;

/**
 * Compiles a dataset's PROJECTION — every declared field, one column each, at
 * ROW GRAIN — which is exactly what gets written into the materialized table.
 *
 * Why not reuse SqlBuilder: SqlBuilder always GROUPs BY its dimensions, which
 * is right for a widget query and wrong here. Materializing
 * `SELECT … GROUP BY every field` would silently deduplicate the source rows,
 * and every `sum`/`count` metric computed over the table afterwards would be
 * quietly wrong. The materialized table has to be a faithful row-grain copy of
 * the dataset's relation; metrics are then computed over it at query time
 * exactly as they were over the source.
 *
 * Everything else is deliberately identical to SqlBuilder's assembly, and for
 * the same reasons: refs resolve ONLY through CompiledDataset::resolveField
 * (the model path's whole injection defense), joins come from JoinPlanner's
 * BFS pruning, and every raw fragment enters through the matching *Raw()
 * method so Illuminate's per-clause binding buckets flatten in SQL text order.
 *
 * COLUMN NAMING is the load-bearing detail for routing: each field is aliased
 * to its own field NAME. Field names already satisfy the semantic layer's
 * strict identifier regex, so the materialized table can be described back to
 * the compiler as a plain table whose columns are the dataset's fields — which
 * is what makes {@see MaterializationRouter} a definition swap rather than a
 * second query engine.
 */
class ProjectionCompiler
{
    public function __construct(
        private readonly JoinPlanner $joins = new JoinPlanner,
        private readonly NamedParamBinder $binder = new NamedParamBinder,
        private readonly ResultLimiter $limiter = new ResultLimiter,
    ) {}

    /**
     * @param  array<string, mixed>  $baseParams  resolved base params (SQL datasets)
     * @param  string|null  $timezone  the organization's zone. Date and
     *                                 datetime fields are converted to it HERE,
     *                                 at write time, because the store is
     *                                 SQLite and SQLite has no timezone
     *                                 database — the conversion the source
     *                                 engine would do inside `date_trunc` at
     *                                 query time cannot happen there. Storing
     *                                 local wall-clock values instead makes the
     *                                 materialized buckets identical to the
     *                                 source's, and the zone is recorded with
     *                                 the run so a re-timezoned organization
     *                                 falls back to the source until the next
     *                                 refresh.
     * @return array{sql: string, bindings: list<mixed>, columns: list<array{name: string, type: string}>}
     */
    public function compile(
        CompiledDataset $dataset,
        string $engine,
        ?string $serverVersion,
        int $limit,
        array $baseParams = [],
        ?string $timezone = null,
    ): array {
        $connection = HeadlessConnectionFactory::for($engine, $serverVersion);
        $dialect = HeadlessConnectionFactory::dialect($engine);
        $grammar = $connection->getQueryGrammar();

        if ($dataset->isSqlBased()) {
            // Same derived-table shape as SqlBuilder: `:name` placeholders
            // rewrite to `?` (values never touch the SQL text) and the newline
            // guards a trailing `-- comment` in the user SQL from swallowing
            // the closing parenthesis.
            [$baseSql, $baseBindings] = $this->binder->bind(
                $this->limiter->stripTrailingSemicolon(trim((string) $dataset->baseSql)),
                $baseParams,
                $engine,
            );
            $builder = $connection->query()->fromRaw(
                '('.$baseSql."\n".') as '.$grammar->wrap(CompiledDataset::BASE_ALIAS),
                $baseBindings,
            );
        } else {
            $builder = $connection->query()->from($this->tableExpression($dataset->tables[$dataset->primary]));
        }

        $touched = [$dataset->primary => true];
        $columns = [];

        foreach ($dataset->fieldNames() as $name) {
            $resolved = $dataset->resolveField($name, $connection, $dialect);
            foreach ($resolved['aliases'] as $alias) {
                $touched[$alias] = true;
            }

            $type = (string) $dataset->field($name)['type'];

            if ($timezone !== null && in_array($type, ['date', 'datetime'], true)) {
                // The dialect may splice the expression more than once (mysql
                // does); bindings are duplicated in occurrence order.
                $resolved = ExpressionCompiler::spliceThrough(
                    fn (string $expression) => $dialect->atTimeZone($expression, $timezone),
                    [['sql' => $resolved['sql'], 'bindings' => $resolved['bindings']]],
                );
            }

            $builder->selectRaw($resolved['sql'].' as '.$grammar->wrap($name), $resolved['bindings']);
            $columns[] = ['name' => $name, 'type' => $type];
        }

        // A projection has no metrics, so the planner's fan-out analysis has
        // nothing to guard here: row multiplication from a to-many join is
        // faithfully copied into the table — the same rows the source would
        // have returned, which is the point. Aggregating over the projection
        // later goes through SqlBuilder, which applies the dedup guard.
        $plan = $this->joins->plan($dataset, array_keys($touched));
        foreach ($plan['joins'] as $planned) {
            $this->applyJoin($builder, $dataset, $planned);
        }

        // limit+1 is the truncation sentinel, exactly like every other read
        // path: the caller sees one row over the cap and refuses the run
        // rather than persisting a silently truncated table.
        $builder->limit(max(1, $limit) + 1);

        return [
            'sql' => $builder->toSql(),
            'bindings' => $builder->getBindings(),
            'columns' => $columns,
        ];
    }

    /** @param array{alias: string, join: array} $planned */
    private function applyJoin(Builder $builder, CompiledDataset $dataset, array $planned): void
    {
        $join = $planned['join'];
        $table = $this->tableExpression($dataset->tables[$planned['alias']]);
        $method = ($join['type'] ?? 'left') === 'inner' ? 'join' : 'leftJoin';

        $builder->{$method}($table, function (JoinClause $clause) use ($join): void {
            foreach ($join['on'] as $pair) {
                $clause->on($join['left'].'.'.$pair['left'], '=', $join['right'].'.'.$pair['right']);
            }
        });
    }

    /** @param array{alias: string, name: string, schema: ?string} $table */
    private function tableExpression(array $table): string
    {
        $name = ($table['schema'] ?? null) !== null ? $table['schema'].'.'.$table['name'] : $table['name'];

        return $name.' as '.$table['alias'];
    }
}
