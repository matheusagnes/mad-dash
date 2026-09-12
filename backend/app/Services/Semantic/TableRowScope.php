<?php

namespace App\Services\Semantic;

use App\Exceptions\ApiException;
use App\Support\ErrorCodes;
use App\Support\Json;
use Illuminate\Database\Connection;
use Illuminate\Database\Query\Builder;
use InvalidArgumentException;

/**
 * Compiler input for already-resolved table restrictions, NOT authorization.
 * No HTTP input, actor lookup, persistence or cache policy belongs here. The
 * caller must bind this scope to its authorized source and current principal.
 *
 * Each physical table read needs an explicit entry. `all` permits its rows;
 * `filter` permits only the supplied column values (an empty list permits none).
 * Aliases are deliberately absent: renaming or self-joining a table must not
 * evade its restriction. Null and an explicit schema remain distinct identities.
 */
final class TableRowScope
{
    private readonly array $tables;

    public readonly string $fingerprint;

    /**
     * @param  list<array{name: string, schema?: ?string, mode: string, column?: string, values?: list<string|int|float|bool>}>  $tables
     */
    public function __construct(array $tables)
    {
        if (! array_is_list($tables) || count($tables) > 256) {
            throw new InvalidArgumentException('A table row scope must be a list of at most 256 entries.');
        }

        $normalized = [];
        $fingerprints = [];
        foreach ($tables as $table) {
            if (! is_array($table)) {
                throw new InvalidArgumentException('A table row scope entry must be an array.');
            }
            $name = $table['name'] ?? null;
            $schema = $table['schema'] ?? null;
            $mode = $table['mode'] ?? null;
            $this->identifier($name);
            if ($schema !== null) {
                $this->identifier($schema);
            }
            if (! in_array($mode, ['all', 'filter'], true)) {
                throw new InvalidArgumentException('A table row scope mode must be all or filter.');
            }
            $keys = $mode === 'all' ? ['name', 'schema', 'mode'] : ['name', 'schema', 'mode', 'column', 'values'];
            if (array_diff(array_keys($table), $keys) !== []) {
                throw new InvalidArgumentException('A table row scope entry contains unsupported keys.');
            }

            $key = $this->tableKey($name, $schema);
            if (isset($normalized[$key])) {
                throw new InvalidArgumentException('A physical table must have exactly one row scope entry.');
            }
            $entry = ['name' => $name, 'schema' => $schema, 'mode' => $mode];
            $typedValues = [];
            if ($mode === 'filter') {
                $this->identifier($table['column'] ?? null);
                $values = $table['values'] ?? null;
                if (! is_array($values) || ! array_is_list($values) || count($values) > 1000) {
                    throw new InvalidArgumentException('Row scope values must be a list of at most 1000 scalars.');
                }
                foreach ($values as $value) {
                    if ((! is_string($value) && ! is_int($value) && ! is_float($value) && ! is_bool($value))
                        || (is_float($value) && ! is_finite($value))
                        || (is_string($value) && strlen($value) > 4096)) {
                        throw new InvalidArgumentException('Row scope values must be finite non-null scalars, with strings at most 4096 bytes.');
                    }
                    // Preserve types: "1", 1 and true must not collapse into
                    // one binding or fingerprint through PHP array-key coercion.
                    $typedValues[Json::canonical([get_debug_type($value), $value])] = $value;
                }
                ksort($typedValues, SORT_STRING);
                $entry += ['column' => $table['column'], 'values' => array_values($typedValues)];
            }
            $normalized[$key] = $entry;
            $fingerprints[$key] = [$entry, array_keys($typedValues)];
        }

        $this->tables = $normalized;
        $this->fingerprint = Json::hash($fingerprints);
    }

    /** Reject SQL bases even when every listed table is explicitly unrestricted. */
    public function assertTableBased(CompiledDataset $dataset): void
    {
        if ($dataset->isSqlBased()) {
            throw new ApiException(
                ErrorCodes::AUTH_FORBIDDEN,
                'A table row scope requires a table-based model.',
                403,
                ['reason' => 'row_scope_sql_base'],
            );
        }
    }

    /** A derived table filters source rows before any outer join or aggregate. */
    public function query(array $table, Connection $connection): Builder
    {
        $scope = $this->tables[$this->tableKey($table['name'], $table['schema'] ?? null)] ?? null;
        if ($scope === null) {
            throw new ApiException(
                ErrorCodes::AUTH_FORBIDDEN,
                'The query reads a table without a resolved row scope.',
                403,
                ['reason' => 'row_scope_table_missing'],
            );
        }

        $name = $scope['schema'] === null ? $scope['name'] : $scope['schema'].'.'.$scope['name'];
        $query = $connection->query()->from($name)->select('*');
        if ($scope['mode'] === 'filter') {
            // whereIn([]) emits a false predicate; it never drops the filter.
            $query->whereIn($scope['column'], $scope['values']);
        }

        return $query;
    }

    /** Match the same qualified-name shorthand as table-based model definitions. */
    public function queryNamed(string $name, Connection $connection): Builder
    {
        $parts = explode('.', $name);

        return $this->query(count($parts) === 2
            ? ['schema' => $parts[0], 'name' => $parts[1]]
            : ['schema' => null, 'name' => $name], $connection);
    }

    private function tableKey(string $name, ?string $schema): string
    {
        return Json::canonical([$schema, $name]);
    }

    private function identifier(mixed $value): void
    {
        if (! is_string($value) || ! preg_match(DatasetValidator::IDENTIFIER, $value)) {
            throw new InvalidArgumentException('Row scope identifiers must use the semantic identifier grammar.');
        }
    }
}
