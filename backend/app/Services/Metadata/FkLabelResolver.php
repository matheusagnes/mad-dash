<?php

namespace App\Services\Metadata;

use App\Models\DataSource;
use App\Models\User;
use App\Services\Access\RowAccessResolver;
use App\Services\Access\RowQueryPermit;
use App\Services\Browse\ColumnTypes;
use App\Services\DatabaseManager\QueryRunner;
use App\Services\Query\ResultLimiter;
use App\Services\Query\ResultNormalizer;
use App\Services\Query\SqlGuard;
use App\Services\Semantic\HeadlessConnectionFactory;
use App\Services\Semantic\ScopedTableCompiler;
use Illuminate\Support\Facades\Log;
use Throwable;

/**
 * FK display remapping: turns `customer_id = 42` into `José Álvarez` in a
 * preview, without changing a single byte of what any saved widget queries.
 *
 * ONE BATCHED LOOKUP, NEVER ONE PER ROW. The naive implementation of this
 * feature ("for each row, select the label") is what makes a 50-row preview
 * issue 50 queries against a customer database. Instead:
 *
 *   1. every FK column of the preview is grouped by its TARGET — the triple
 *      (target table, key column, label column);
 *   2. the distinct raw values of all columns in a group are collected from the
 *      rows already in memory;
 *   3. ONE `SELECT key, label FROM target WHERE key IN (…)` per group resolves
 *      every one of them.
 *
 * So the query count is the number of DISTINCT TARGETS in the preview (one,
 * for the common "several id columns pointing at the same lookup table"), and
 * it does not move when the preview goes from 5 rows to 500. Two id columns
 * pointing at two different tables genuinely need two lookups — a single
 * statement would have to UNION relations whose key types need not match,
 * which no engine here accepts portably. `metadata.fk_max_targets` caps the
 * total either way.
 *
 * PRESENTATION ONLY, AND FAIL-SOFT. A lookup that errors (target dropped,
 * permission revoked, type mismatch) is logged and yields NO labels, so the
 * preview renders the raw ids — the same fallback used for an id whose label
 * row simply does not exist. A remap must never be the reason a table cannot
 * be looked at.
 *
 * SAFETY. Identifiers are re-checked against the semantic layer's identifier
 * rule here even though {@see MetadataWriter} already enforced it, and then
 * quoted by the engine's own grammar; values travel as positional bindings.
 * The statement goes through SqlGuard → ResultLimiter → QueryRunner like every
 * other read, so it is audited and runs on the same read-only session.
 */
class FkLabelResolver
{
    public function __construct(
        private readonly QueryRunner $runner,
        private readonly SqlGuard $guard,
        private readonly ResultLimiter $limiter,
        private readonly ResultNormalizer $normalizer,
    ) {}

    /**
     * Labels for every FK column of one preview.
     *
     * @param  list<array{name: string, type: string}>  $columns  preview result columns, in order
     * @param  list<list<mixed>>  $rows  preview rows, in the same column order
     * @return array<int, array<string, string>> column index → raw value (as string) → label
     */
    public function resolve(
        DataSource $dataSource,
        string $table,
        array $columns,
        array $rows,
        MetadataMap $map,
        ?User $user = null,
    ): array {
        $groups = $this->groups($table, $columns, $map);

        if ($groups === []) {
            return [];
        }

        $maxValues = max(1, (int) config('mad-dash.metadata.fk_max_values', 200));
        $labels = [];

        foreach ($groups as $group) {
            $values = $this->distinctValues($rows, $group['indexes'], $maxValues);

            if ($values === []) {
                continue;
            }

            $resolved = $this->lookup($dataSource, $group['target'], $values, $user);

            if ($resolved === []) {
                continue;
            }

            foreach ($group['indexes'] as $index) {
                $labels[$index] = $resolved;
            }
        }

        return $labels;
    }

    /**
     * The FK targets present in this preview, one entry per distinct target,
     * carrying the column indexes that share it.
     *
     * @param  list<array{name: string, type: string}>  $columns
     * @return list<array{target: array{table: string, keyColumn: string, labelColumn: string}, indexes: list<int>}>
     */
    private function groups(string $table, array $columns, MetadataMap $map): array
    {
        $maxTargets = max(1, (int) config('mad-dash.metadata.fk_max_targets', 8));
        $groups = [];

        foreach (array_values($columns) as $index => $column) {
            $name = (string) ($column['name'] ?? '');

            if ($name === '') {
                continue;
            }

            $target = $map->foreignKey($table, $name);

            if ($target === null) {
                continue;
            }

            // Defense in depth: MetadataWriter already refuses these, but a row
            // written before a rule tightened must not reach the SQL builder.
            if (! ColumnTypes::isSafeTableName($target['table'])
                || ! ColumnTypes::isSafeIdentifier($target['keyColumn'])
                || ! ColumnTypes::isSafeIdentifier($target['labelColumn'])) {
                continue;
            }

            $signature = $target['table'].'|'.$target['keyColumn'].'|'.$target['labelColumn'];

            if (isset($groups[$signature])) {
                $groups[$signature]['indexes'][] = $index;

                continue;
            }

            if (count($groups) >= $maxTargets) {
                continue;
            }

            $groups[$signature] = ['target' => $target, 'indexes' => [$index]];
        }

        return array_values($groups);
    }

    /**
     * Distinct, non-null values of the given column indexes, as strings —
     * engines echo an integer key back as int or string depending on the
     * driver, so both sides of the mapping are normalized the same way.
     *
     * @param  list<list<mixed>>  $rows
     * @param  list<int>  $indexes
     * @return list<string|int|float>
     */
    private function distinctValues(array $rows, array $indexes, int $max): array
    {
        $seen = [];

        foreach ($rows as $row) {
            foreach ($indexes as $index) {
                $value = $row[$index] ?? null;

                if ($value === null || is_array($value) || is_bool($value)) {
                    continue;
                }

                if (! is_scalar($value)) {
                    continue;
                }

                $seen[(string) $value] = $value;

                if (count($seen) >= $max) {
                    return array_values($seen);
                }
            }
        }

        return array_values($seen);
    }

    /**
     * The single batched statement for one target.
     *
     * @param  array{table: string, keyColumn: string, labelColumn: string}  $target
     * @param  list<string|int|float>  $values
     * @return array<string, string> raw key (as string) → label
     */
    private function lookup(DataSource $dataSource, array $target, array $values, ?User $user): array
    {
        $key = $this->quote($dataSource, $target['keyColumn']);
        $label = $this->quote($dataSource, $target['labelColumn']);
        $from = $this->quote($dataSource, $target['table']);
        $placeholders = implode(', ', array_fill(0, count($values), '?'));

        $sql = 'select '.$key.' as '.$this->quote($dataSource, 'md_fk_key')
            .', '.$label.' as '.$this->quote($dataSource, 'md_fk_label')
            .' from '.$from.' where '.$key.' in ('.$placeholders.')';

        try {
            $this->guard->validate($sql, $dataSource->engine);

            $rowAccess = app(RowAccessResolver::class)->resolve($dataSource, ['user' => $user]);
            $compiled = $rowAccess === null ? null : (new ScopedTableCompiler($dataSource->engine, $dataSource->server_version))
                ->labels($rowAccess->scope, $target['table'], $target['keyColumn'], $target['labelColumn'], $values);

            $result = $this->runner->run(
                $dataSource,
                $compiled?->sql ?? $this->limiter->wrap($sql, count($values)),
                $compiled?->bindings ?? array_values($values),
                ['source' => 'fk_remap', 'user_id' => $user?->id, 'user' => $user,
                    'row_permit' => $rowAccess === null ? null : RowQueryPermit::issue($rowAccess, $compiled)],
            );
        } catch (Throwable $e) {
            // Presentation only: a failed remap degrades to raw ids.
            Log::debug('mad-dash: FK label lookup failed', [
                'data_source_id' => $dataSource->id,
                'target' => $target['table'],
                'message' => $e->getMessage(),
            ]);

            return [];
        }

        $normalized = $this->normalizer->normalize(
            $result['rows'] ?? [],
            array_map(
                fn (array $column) => ['name' => $column['name'], 'native_type' => $column['type']],
                $result['columns'] ?? [],
            ),
        );

        return $this->index($normalized['columns'], $normalized['rows']);
    }

    /**
     * @param  list<array{name: string, type: string}>  $columns
     * @param  list<list<mixed>>  $rows
     * @return array<string, string>
     */
    private function index(array $columns, array $rows): array
    {
        $keyIndex = null;
        $labelIndex = null;

        // Engines echo the alias in their own case (pgsql lowercases).
        foreach (array_values($columns) as $i => $column) {
            $name = (string) ($column['name'] ?? '');

            if (strcasecmp($name, 'md_fk_key') === 0) {
                $keyIndex = $i;
            } elseif (strcasecmp($name, 'md_fk_label') === 0) {
                $labelIndex = $i;
            }
        }

        if ($keyIndex === null || $labelIndex === null) {
            return [];
        }

        $out = [];

        foreach ($rows as $row) {
            $key = $row[$keyIndex] ?? null;
            $label = $row[$labelIndex] ?? null;

            if ($key === null || $label === null || ! is_scalar($key) || ! is_scalar($label)) {
                continue;
            }

            $out[(string) $key] = (string) $label;
        }

        return $out;
    }

    /** Quoting always comes from the engine's own grammar, never a backtick. */
    private function quote(DataSource $dataSource, string $identifier): string
    {
        return HeadlessConnectionFactory::for($dataSource->engine, $dataSource->server_version)
            ->getQueryGrammar()
            ->wrap($identifier);
    }
}
