<?php

namespace App\Services\Semantic;

use App\Exceptions\ApiException;
use App\Services\Semantic\Ast\FieldRef;
use App\Services\Semantic\Dialects\Dialect;
use App\Support\ErrorCodes;
use Illuminate\Database\Connection;

/**
 * Compiled form of a dataset definition: field map (name → type + SQL
 * resolver), metric map, join graph and primary alias. Produced exclusively
 * by DatasetCompiler from a validated definition.
 *
 * resolveField() is the ONLY door from a reference name to SQL text: column
 * fields wrap `alias.column` through the headless connection's grammar,
 * calculated fields compile their AST with references resolved recursively
 * (cycle/depth guarded — defense in depth behind DatasetValidator). Every
 * fragment reports which table aliases it touches so JoinPlanner can prune.
 *
 * SQL-based datasets (definition base 'sql') carry the raw SELECT in $baseSql
 * and its declared params in $baseParams; `primary` is the reserved BASE_ALIAS
 * the compiled query FROM-aliases the subquery as, `tables`/`joins` are empty,
 * and column fields (no `table` key) resolve as `"__md_base"."column"`.
 */
final class CompiledDataset
{
    /** FROM alias of the base subquery on SQL-based datasets. */
    public const BASE_ALIAS = '__md_base';

    /** @var array<string, array{sql: string, bindings: list<mixed>, aliases: list<string>}> */
    private array $resolved = [];

    /**
     * @param  array<string, array>  $tables  alias => {alias, name, schema}
     * @param  list<array>  $joins
     * @param  array<string, array>  $fields  name => normalized field (+ 'ast' when calculated)
     * @param  array<string, array>  $metrics  name => normalized metric
     * @param  string|null  $baseSql  raw base SELECT (SQL-based datasets only)
     * @param  list<array{name: string, type: string, default: mixed, required: bool}>  $baseParams
     */
    public function __construct(
        public readonly string $definitionHash,
        public readonly array $definition,
        public readonly string $primary,
        public readonly array $tables,
        public readonly array $joins,
        private readonly array $fields,
        private readonly array $metrics,
        public readonly ?string $baseSql = null,
        public readonly array $baseParams = [],
    ) {}

    public function isSqlBased(): bool
    {
        return $this->baseSql !== null;
    }

    public function hasField(string $name): bool
    {
        return isset($this->fields[$name]);
    }

    public function field(string $name): array
    {
        return $this->fields[$name];
    }

    /** @return list<string> */
    public function fieldNames(): array
    {
        return array_keys($this->fields);
    }

    public function hasMetric(string $name): bool
    {
        return isset($this->metrics[$name]);
    }

    public function metric(string $name): array
    {
        return $this->metrics[$name];
    }

    /** @return list<string> */
    public function metricNames(): array
    {
        return array_keys($this->metrics);
    }

    /** @return array{sql: string, bindings: list<mixed>, aliases: list<string>} */
    public function resolveField(string $name, Connection $connection, Dialect $dialect): array
    {
        return $this->resolveWithStack($name, $connection, $dialect, []);
    }

    /**
     * @param  array<string, true>  $stack  calculated fields currently being resolved
     * @return array{sql: string, bindings: list<mixed>, aliases: list<string>}
     */
    private function resolveWithStack(string $name, Connection $connection, Dialect $dialect, array $stack): array
    {
        $key = $dialect->name().'|'.$name;
        if (isset($this->resolved[$key])) {
            return $this->resolved[$key];
        }

        if (! isset($this->fields[$name])) {
            throw new ApiException(
                ErrorCodes::DATASET_UNKNOWN_FIELD,
                "Unknown field '$name'.",
                422,
                array_filter([
                    'field' => $name,
                    'suggestion' => DatasetValidator::suggest($name, array_keys($this->fields)),
                ]),
            );
        }

        $field = $this->fields[$name];

        if (isset($field['column'])) {
            // SQL-based fields carry no table — they address the base subquery.
            $alias = $field['table'] ?? self::BASE_ALIAS;

            return $this->resolved[$key] = [
                'sql' => $connection->getQueryGrammar()->wrap($alias.'.'.$field['column']),
                'bindings' => [],
                'aliases' => [$alias],
            ];
        }

        // Calculated field — DatasetValidator already refused cycles and deep
        // chains at save time; guard again at compile time.
        if (isset($stack[$name]) || count($stack) >= DatasetValidator::MAX_REFERENCE_DEPTH) {
            throw new ApiException(
                ErrorCodes::DATASET_INVALID_EXPRESSION,
                "Field '$name': circular or too deeply nested calculated-field reference.",
                422,
                ['field' => $name],
            );
        }
        $stack[$name] = true;

        $aliases = [];
        $fragment = (new ExpressionCompiler($dialect))->compile(
            $field['ast'],
            function (FieldRef $ref) use ($connection, $dialect, $stack, &$aliases): array {
                $inner = $this->resolveWithStack($ref->name, $connection, $dialect, $stack);
                foreach ($inner['aliases'] as $alias) {
                    $aliases[$alias] = true;
                }

                return ['sql' => $inner['sql'], 'bindings' => $inner['bindings']];
            },
        );

        return $this->resolved[$key] = [
            'sql' => $fragment['sql'],
            'bindings' => $fragment['bindings'],
            'aliases' => array_keys($aliases),
        ];
    }
}
