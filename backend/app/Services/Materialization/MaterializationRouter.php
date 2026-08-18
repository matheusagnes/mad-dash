<?php

namespace App\Services\Materialization;

use App\Models\Dataset;
use App\Models\DataSource;
use App\Services\Semantic\CompiledDataset;
use App\Services\Semantic\DatasetCompiler;
use App\Services\Semantic\FanoutPlanner;
use App\Services\Semantic\JoinPlanner;
use App\Services\Semantic\SqlBuilder;
use Throwable;

/**
 * Decides, per render, whether a dataset's query executes against its
 * materialized table or against the source database.
 *
 * The rule is deliberately BLUNT — all or nothing, per dataset:
 *
 *   materialized AND fresh AND same timezone AND default params
 *       → every query compiles against `mat_{ulid}` in the managed store
 *   otherwise
 *       → every query compiles against the source, exactly as before
 *
 * No aggregate awareness here, deliberately: matching an individual query
 * against a smaller stored aggregate is {@see RollupRouter}'s job, and it is
 * tried BEFORE this class on every render. What it refuses lands here, and
 * what this class refuses lands on the source. Keeping the two apart is what
 * lets this one stay a blunt, obviously-correct rule while the interesting
 * (and dangerous) matching lives in one pure, exhaustively-tested function.
 *
 * The six conditions that make routing safe, and what each protects:
 *
 *  1. `mode = table` and the last run SUCCEEDED — a failed run leaves the old
 *     table in place, but the freshness badge says so and the router refuses
 *     it rather than silently answering from a table nobody vouches for.
 *  2. Not older than `materialize.max_age_s` — a scheduler that stopped
 *     running degrades to live queries instead of serving month-old numbers.
 *  3. The store file exists — a wiped volume must not turn into "no such
 *     table" on a customer's dashboard.
 *  4. The ORG TIMEZONE matches the one the table was built under. Date columns
 *     are materialized already converted (SQLite has no tzdata), so a
 *     re-timezoned organization would otherwise bucket against the old zone.
 *  5. The dataset's base params resolve to their DEFAULTS. A SQL-based dataset
 *     with parameters produces a different relation per value; the table holds
 *     exactly one of them, so a request that asks for another goes to the
 *     source. (A REQUIRED param is refused at configuration time — there is no
 *     default it could ever have been built with.)
 *  6. The source compile DEDUPLICATES NOTHING. The stored table is a flat
 *     row-grain copy carrying neither the join nor `tables[].key`, so an
 *     aggregate that FanoutPlanner guards on the source — `sum(orders.total)`
 *     across a 1:N join to `order_items` — would count every parent row once
 *     per child over the copy. See {@see deduplicates()}.
 *
 * Every one of these fails CLOSED, to the source. There is no state of the
 * world in which this class can make a query wrong; the worst it can do is
 * make it slow.
 */
class MaterializationRouter
{
    /** FROM alias of the materialized table in the derived definition. */
    private const ALIAS = 'm';

    public function __construct(
        private readonly MaterializedStore $store = new MaterializedStore,
        private readonly DatasetCompiler $compiler = new DatasetCompiler,
        private readonly SqlBuilder $sqlBuilder = new SqlBuilder,
        private readonly JoinPlanner $joins = new JoinPlanner,
    ) {}

    /**
     * @param  CompiledDataset  $compiled  the dataset compiled against its SOURCE
     * @param  array<string, mixed>  $requestParams  raw request params
     */
    public function route(
        Dataset $dataset,
        DataSource $source,
        CompiledDataset $compiled,
        array $requestParams = [],
        ?string $timezone = null,
    ): ?RoutedDataset {
        $state = DatasetMaterialization::of($dataset);

        if (! $state->isFresh() || $state->timezone !== $timezone) {
            return null;
        }

        if (! $this->paramsAreDefault($compiled, $requestParams)) {
            return null;
        }

        if ($this->deduplicates($compiled)) {
            return null;
        }

        try {
            if (! $this->store->fileExists($dataset)) {
                return null;
            }

            return new RoutedDataset(
                $this->store->dataSource($dataset),
                $this->compiler->compile($this->derive($dataset, $compiled), 'sqlite'),
                $state->lastRunAt,
                (string) $state->token,
            );
        } catch (Throwable) {
            // Anything at all — a store that cannot be opened, a definition
            // the compiler refuses — falls back to the source. Routing is an
            // optimization and must never be able to break a render.
            return null;
        }
    }

    /**
     * The derived definition: the SAME fields and metrics, re-pointed at the
     * materialized table.
     *
     * Every field becomes a plain column of `mat_{ulid}` named after the field
     * itself — calculated expressions included, because their values were
     * computed once at write time. Metrics are copied VERBATIM: they address
     * fields by name, those names still resolve, so `revenue = sum(total)
     * where status = 'paid'` compiles to the same aggregate over the local
     * table. That is what "the dataset's fields/metrics must resolve
     * identically" means in practice — there is no second mapping to drift.
     *
     * `semanticType` / `formatOptions` ride along so the emitted blocks carry
     * the same currency/percent formatting as an un-materialized render.
     */
    private function derive(Dataset $dataset, CompiledDataset $compiled): array
    {
        $definition = $compiled->definition;

        $fields = [];
        foreach ($definition['fields'] ?? [] as $field) {
            $derived = [
                'name' => $field['name'],
                'label' => $field['label'] ?? $field['name'],
                'type' => $field['type'],
                'table' => self::ALIAS,
                'column' => $field['name'],
            ];

            foreach (['semanticType', 'formatOptions'] as $key) {
                if (($field[$key] ?? null) !== null) {
                    $derived[$key] = $field[$key];
                }
            }

            $fields[] = $derived;
        }

        return [
            'primary' => self::ALIAS,
            'tables' => [['alias' => self::ALIAS, 'name' => MaterializedStore::tableFor($dataset)]],
            'joins' => [],
            'fields' => $fields,
            'metrics' => array_values($definition['metrics'] ?? []),
        ];
    }

    /**
     * True when the SOURCE compile is CAPABLE of deduplicating an aggregate —
     * a to-many join multiplies an alias that declares `tables[].key`.
     *
     * The materialized table is a faithful ROW-GRAIN copy of the joined
     * relation, so the parent row of a 1:N join is stored once per child. Over
     * the source, {@see FanoutPlanner} wraps every
     * vulnerable aggregate in a ROW_NUMBER guard keyed on `tables[].key`; over
     * the copy there is no join and no key to guard with, and the same metric
     * silently returns the inflated number. Routing is an optimization, so the
     * doubt is resolved the only way it can be: back to the source.
     *
     * Checked against ALL aliases (rather than the ones one query happens to
     * touch) to keep this class the blunt, all-or-nothing rule it is meant to
     * be. Legacy models — a to-many join whose parent declares no key — are
     * NOT caught here, deliberately: neither path can deduplicate them, so
     * both inflate identically and the stored table changes no number.
     */
    private function deduplicates(CompiledDataset $compiled): bool
    {
        if ($compiled->isSqlBased() || $compiled->joins === []) {
            return false;
        }

        $plan = $this->joins->plan($compiled, array_keys($compiled->tables));

        foreach ($plan['multipliedBy'] as $alias => $children) {
            if ($children !== [] && ($compiled->tables[$alias]['key'] ?? []) !== []) {
                return true;
            }
        }

        return false;
    }

    /**
     * True when this request would produce exactly the relation that was
     * materialized — i.e. every declared base param resolves to the same value
     * it had when the table was built (its default).
     *
     * Table-based datasets have no base params at all, so this is trivially
     * true for them; the comparison only ever runs for SQL-based ones.
     *
     * @param  array<string, mixed>  $requestParams
     */
    private function paramsAreDefault(CompiledDataset $compiled, array $requestParams): bool
    {
        if ($compiled->baseParams === []) {
            return true;
        }

        try {
            return $this->sqlBuilder->resolveBaseParams($compiled, $requestParams)
                === $this->sqlBuilder->resolveBaseParams($compiled, []);
        } catch (Throwable) {
            // A param that fails to resolve is the source path's problem to
            // report, with its own error message — not a routing decision.
            return false;
        }
    }
}
