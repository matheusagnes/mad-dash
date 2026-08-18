<?php

namespace App\Services\Semantic;

use App\Exceptions\ApiException;
use App\Services\Query\NamedParamBinder;
use App\Services\Query\SqlGuard;
use App\Support\ErrorCodes;

/**
 * Validates a dataset definition array and returns its normalized form.
 *
 * Two variants, discriminated by `base` (absent or 'tables' = table mode):
 *
 * Table mode (canonical):
 *   { primary, tables: [{alias, name, schema?, key?}],
 *     joins: [{left, right, type?, cardinality?, on: [{left, right}]}],
 *     fields: [{name, label?, type, semanticType?, formatOptions?, table, column}
 *              | {name, label?, type, semanticType?, formatOptions?, expression}],
 *     metrics: [{name, label?, agg, field, filter?}] }
 *
 * `semanticType` is a PRESENTATION intent layered on the storage type
 * (currency|percent|quantity over `number`; country|url|email|identifier over
 * `string`) with optional `formatOptions` {currency, decimals, compact}. It
 * never changes the SQL — see SemanticFormat, which turns it into the format
 * descriptor BlockBuilder attaches to emitted blocks.
 *
 * SQL mode ("advanced model" — a raw SELECT is the base relation):
 *   { base: 'sql', sql: '<SELECT …>',
 *     params?: [{name, type: string|number|date, default?, required?}],
 *     fields: [{name, label?, type, column} | {name, label?, type, expression}],
 *     metrics: [...same as table mode] }
 *   `column` names a RESULT column of the SQL (identifier-shaped — alias
 *   anything exotic in the SELECT). No primary/tables/joins are allowed. The
 *   SQL passes SqlGuard (fail-closed single read-only SELECT) and its
 *   `:placeholder` set must EXACTLY equal the declared param names
 *   (details.missing / details.undeclared on mismatch). Caps: sql ≤ 20000
 *   chars, ≤ 50 params.
 *
 * FAN-OUT METADATA (table mode, both optional and both additive — a
 * definition that omits them normalizes exactly as it did before they
 * existed): `joins[].cardinality` ('one'|'many') declares how many rows of
 * the RIGHT alias exist per row of the LEFT one, and `tables[].key` (a
 * column name or a list of them) declares what uniquely identifies one row
 * of an alias. Together they let the compiler aggregate over deduplicated
 * rows instead of double-counting a to-many join — see JoinPlanner and
 * SqlBuilder.
 *
 * Rules (both modes): every alias/name/schema/column/field/metric name
 * matches the strict identifier regex (a table name may be schema-qualified
 * with exactly two segments); joins only reference declared aliases; the join
 * graph must be connected and acyclic from `primary`; every expression parses,
 * references only existing fields and has no reference cycles (chain depth
 * ≤ 5); metric agg ∈ {sum, avg, count, min, max, countDistinct} with field
 * "*" reserved to count; caps 32 tables / 200 fields / 100 metrics.
 *
 * Structural problems → validation.failed; forbidden SQL → sql.forbidden;
 * expression syntax → dataset.invalid_expression; unknown references →
 * dataset.unknown_field with a Levenshtein suggestion.
 */
final class DatasetValidator
{
    public const IDENTIFIER = '/^[A-Za-z_][A-Za-z0-9_]{0,63}$/';

    public const MAX_TABLES = 32;

    public const MAX_FIELDS = 200;

    public const MAX_METRICS = 100;

    public const MAX_REFERENCE_DEPTH = 5;

    public const MAX_SQL_LENGTH = 20000;

    public const MAX_SQL_PARAMS = 50;

    public const AGGREGATIONS = ['sum', 'avg', 'count', 'min', 'max', 'countDistinct'];

    public const FIELD_TYPES = ['string', 'number', 'date', 'datetime', 'boolean'];

    /**
     * Presentation intent of a field, on top of its storage type. Purely a
     * FORMATTING hint: it never changes the SQL, only the format descriptor
     * BlockBuilder attaches to the emitted block (see SemanticFormat).
     */
    public const SEMANTIC_TYPES = ['currency', 'percent', 'quantity', 'country', 'url', 'email', 'identifier'];

    /** Semantic types that only make sense over a `number` field. */
    public const NUMERIC_SEMANTIC_TYPES = ['currency', 'percent', 'quantity'];

    /** Semantic types that only make sense over a `string` field. */
    public const TEXTUAL_SEMANTIC_TYPES = ['country', 'url', 'email', 'identifier'];

    /** Currency codes the formatter offers (ISO 4217 subset). */
    public const CURRENCIES = ['BRL', 'USD', 'EUR'];

    public const FORMAT_OPTIONS = ['currency', 'decimals', 'compact'];

    public const MAX_DECIMALS = 6;

    public const PARAM_TYPES = ['string', 'number', 'date'];

    public const JOIN_TYPES = ['left', 'inner'];

    /**
     * How many rows of a join's RIGHT alias exist per row of its LEFT alias.
     * Absent means "not declared" — see JoinPlanner for what the compiler
     * does with each state.
     */
    public const CARDINALITIES = ['one', 'many'];

    /** Columns allowed in a table's uniqueness key (`tables[].key`). */
    public const MAX_KEY_COLUMNS = 8;

    public const BASES = ['tables', 'sql'];

    /** Matches the param-default date shape (subset of the render coercion). */
    private const ISO_DATE_PATTERN = '/^\d{4}-\d{2}-\d{2}([ T]\d{2}:\d{2}(:\d{2})?)?$/';

    private ExpressionParser $parser;

    private SqlGuard $sqlGuard;

    private NamedParamBinder $binder;

    public function __construct(
        ?ExpressionParser $parser = null,
        ?SqlGuard $sqlGuard = null,
        ?NamedParamBinder $binder = null,
    ) {
        $this->parser = $parser ?? new ExpressionParser;
        $this->sqlGuard = $sqlGuard ?? new SqlGuard;
        $this->binder = $binder ?? new NamedParamBinder;
    }

    /**
     * @param  string|null  $engine  target engine
     *                               ('mysql'|'pgsql'|'sqlite'|'sqlsrv'|'clickhouse') —
     *                               only widens SQL-mode literal recognition
     *                               (SqlGuard / placeholder walker); null stays
     *                               fail-closed.
     * @return array the normalized definition
     *
     * @throws ApiException
     */
    public function validate(array $definition, ?string $engine = null): array
    {
        $base = $definition['base'] ?? 'tables';
        if (! in_array($base, self::BASES, true)) {
            $this->fail('"base" must be one of: '.implode(', ', self::BASES).'.', [
                'base' => is_scalar($base) ? $base : null,
            ]);
        }

        if ($base === 'sql') {
            return $this->validateSqlBase($definition, $engine);
        }

        $tables = $this->validateTables($definition);
        $primary = $this->validatePrimary($definition, $tables);
        $joins = $this->validateJoins($definition, $tables, $primary);
        [$fields, $asts] = $this->validateFields($definition, $tables);
        $metrics = $this->validateMetrics($definition, $fields);
        $this->validateReferences($fields, $asts, $metrics);

        return [
            'primary' => $primary,
            'tables' => array_values($tables),
            'joins' => $joins,
            'fields' => array_values($fields),
            'metrics' => array_values($metrics),
        ];
    }

    /**
     * SQL mode: the raw SELECT is the base relation; fields map its RESULT
     * columns (or calculated expressions over them); metrics are unchanged.
     */
    private function validateSqlBase(array $definition, ?string $engine): array
    {
        foreach (['primary', 'tables', 'joins'] as $key) {
            if (array_key_exists($key, $definition)) {
                $this->fail("SQL-based datasets must not declare \"$key\".", ['field' => $key]);
            }
        }

        $sql = $definition['sql'] ?? null;
        if (! is_string($sql) || trim($sql) === '') {
            $this->fail('"sql" must be a non-empty SELECT statement.', ['field' => 'sql']);
        }
        if (strlen($sql) > self::MAX_SQL_LENGTH) {
            $this->fail(
                'SQL is too long ('.strlen($sql).' chars, max '.self::MAX_SQL_LENGTH.').',
                ['field' => 'sql'],
            );
        }
        $sql = trim($sql);

        // Fail-closed single read-only SELECT — same fence as sql widgets;
        // violations surface as 422 sql.forbidden with their own details.
        $this->sqlGuard->validate($sql, $engine);

        $params = $this->validateSqlParams($definition);

        // The :placeholder set must EXACTLY equal the declared param names —
        // an undeclared placeholder would silently bind null; a declared-but-
        // unused param is a dead filter (mirror of the sql-widget rule).
        $placeholders = $this->binder->placeholders($sql, $engine);
        $declared = array_column($params, 'name');
        $undeclared = array_values(array_diff($placeholders, $declared));
        $missing = array_values(array_diff($declared, $placeholders));
        if ($undeclared !== [] || $missing !== []) {
            $this->fail(
                '"params" must declare exactly the :placeholders used in the SQL.',
                ['undeclared' => $undeclared, 'missing' => $missing],
            );
        }

        [$fields, $asts] = $this->validateFields($definition, [], sqlBase: true);
        $metrics = $this->validateMetrics($definition, $fields);
        $this->validateReferences($fields, $asts, $metrics);

        return [
            'base' => 'sql',
            'sql' => $sql,
            'params' => $params,
            'fields' => array_values($fields),
            'metrics' => array_values($metrics),
        ];
    }

    /** @return list<array{name: string, type: string, default: mixed, required: bool}> */
    private function validateSqlParams(array $definition): array
    {
        $raw = $definition['params'] ?? [];
        if (! is_array($raw) || ! array_is_list($raw)) {
            $this->fail('"params" must be a list of param declarations.');
        }
        if (count($raw) > self::MAX_SQL_PARAMS) {
            $this->fail('Too many params ('.count($raw).', max '.self::MAX_SQL_PARAMS.').');
        }

        $params = [];
        foreach ($raw as $i => $param) {
            if (! is_array($param)) {
                $this->fail("params[$i] must be an object.");
            }

            $name = $param['name'] ?? null;
            $this->identifier($name, "params[$i].name");
            if (isset($params[$name])) {
                $this->fail("Duplicate param '$name'.");
            }

            $type = $param['type'] ?? 'string';
            if (! in_array($type, self::PARAM_TYPES, true)) {
                $this->fail(
                    "params[$i].type must be one of: ".implode(', ', self::PARAM_TYPES).'.',
                    ['param' => $name],
                );
            }

            if (isset($param['required']) && ! is_bool($param['required'])) {
                $this->fail("params[$i].required must be a boolean.", ['param' => $name]);
            }

            // Defaults must already conform to the declared type — a default
            // that fails render-time coercion would be a save-time-safe,
            // render-time-broken dataset.
            $default = $param['default'] ?? null;
            if ($default !== null) {
                if (! is_scalar($default)) {
                    $this->fail("params[$i].default must be a scalar or null.", ['param' => $name]);
                }
                if ($type === 'number' && ! is_numeric($default)) {
                    $this->fail("params[$i].default must be a number.", ['param' => $name]);
                }
                if ($type === 'date' && (! is_string($default) || ! preg_match(self::ISO_DATE_PATTERN, trim($default)))) {
                    $this->fail("params[$i].default must be an ISO date (YYYY-MM-DD).", ['param' => $name]);
                }
            }

            $params[$name] = [
                'name' => $name,
                'type' => $type,
                'default' => $default,
                'required' => ($param['required'] ?? false) === true,
            ];
        }

        return array_values($params);
    }

    /**
     * Nearest candidate by Levenshtein distance (≤ 3), used for the
     * "did you mean" hint on dataset.unknown_field errors.
     *
     * @param  list<string>  $candidates
     */
    public static function suggest(string $name, array $candidates): ?string
    {
        $best = null;
        $bestDistance = PHP_INT_MAX;

        foreach ($candidates as $candidate) {
            $distance = levenshtein(strtolower($name), strtolower($candidate));
            if ($distance < $bestDistance) {
                $bestDistance = $distance;
                $best = $candidate;
            }
        }

        return $bestDistance <= 3 ? $best : null;
    }

    /** @return array<string, array{alias: string, name: string, schema: ?string}> keyed by alias */
    private function validateTables(array $definition): array
    {
        $raw = $definition['tables'] ?? null;
        if (! is_array($raw) || $raw === [] || ! array_is_list($raw)) {
            $this->fail('Definition must declare a non-empty "tables" list.');
        }
        if (count($raw) > self::MAX_TABLES) {
            $this->fail('Too many tables ('.count($raw).', max '.self::MAX_TABLES.').');
        }

        $tables = [];
        foreach ($raw as $i => $table) {
            if (! is_array($table)) {
                $this->fail("tables[$i] must be an object.");
            }

            $alias = $table['alias'] ?? null;
            $name = $table['name'] ?? null;
            $schema = $table['schema'] ?? null;

            $this->identifier($alias, "tables[$i].alias");

            // A dotted name is shorthand for schema-qualification: exactly two
            // segments, and never combined with an explicit schema key.
            if (is_string($name) && str_contains($name, '.')) {
                if ($schema !== null) {
                    $this->fail("tables[$i]: use either a dotted name or a schema key, not both.");
                }
                $segments = explode('.', $name);
                if (count($segments) !== 2) {
                    $this->fail("tables[$i].name may have at most two dot-separated segments.");
                }
                [$schema, $name] = $segments;
            }

            $this->identifier($name, "tables[$i].name");
            if ($schema !== null) {
                $this->identifier($schema, "tables[$i].schema");
            }

            if (isset($tables[$alias])) {
                $this->fail("Duplicate table alias '$alias'.");
            }

            $entry = ['alias' => $alias, 'name' => $name, 'schema' => $schema];

            // `key` is OPTIONAL and only normalized when declared: a
            // definition that never mentions it round-trips byte-identical
            // (older models keep validating and hashing exactly as before).
            if (array_key_exists('key', $table)) {
                $entry['key'] = $this->keyColumns($table['key'], $i);
            }

            $tables[$alias] = $entry;
        }

        return $tables;
    }

    /**
     * `tables[].key` → the normalized list of columns that uniquely identify
     * one row of the alias. Accepts a bare string (single-column key) or a
     * list; duplicates are refused because a key column repeated twice is
     * always a mistake, never a wider key.
     *
     * @return list<string>
     */
    private function keyColumns(mixed $raw, int $index): array
    {
        $columns = is_string($raw) ? [$raw] : $raw;

        if (! is_array($columns) || $columns === [] || ! array_is_list($columns)) {
            $this->fail("tables[$index].key must be a column name or a non-empty list of column names.");
        }
        if (count($columns) > self::MAX_KEY_COLUMNS) {
            $this->fail("tables[$index].key may have at most ".self::MAX_KEY_COLUMNS.' columns.');
        }

        foreach ($columns as $j => $column) {
            $this->identifier($column, "tables[$index].key[$j]");
        }
        if (count(array_unique($columns)) !== count($columns)) {
            $this->fail("tables[$index].key must not repeat a column.");
        }

        return array_values($columns);
    }

    private function validatePrimary(array $definition, array $tables): string
    {
        $primary = $definition['primary'] ?? null;
        if (! is_string($primary) || ! isset($tables[$primary])) {
            $this->fail('"primary" must name a declared table alias.', ['primary' => $primary]);
        }

        return $primary;
    }

    /** @return list<array{left: string, right: string, type: string, on: list<array{left: string, right: string}>}> */
    private function validateJoins(array $definition, array $tables, string $primary): array
    {
        $raw = $definition['joins'] ?? [];
        if (! is_array($raw) || ! array_is_list($raw)) {
            $this->fail('"joins" must be a list.');
        }

        $joins = [];
        // Union-find over aliases: a join between two already-connected
        // components is a cycle.
        $parent = array_combine(array_keys($tables), array_keys($tables));
        $find = function (string $a) use (&$parent, &$find): string {
            return $parent[$a] === $a ? $a : $parent[$a] = $find($parent[$a]);
        };

        foreach ($raw as $i => $join) {
            if (! is_array($join)) {
                $this->fail("joins[$i] must be an object.");
            }

            $left = $join['left'] ?? null;
            $right = $join['right'] ?? null;
            $type = $join['type'] ?? 'left';

            foreach (['left' => $left, 'right' => $right] as $side => $alias) {
                if (! is_string($alias) || ! isset($tables[$alias])) {
                    $this->fail("joins[$i].$side must reference a declared table alias.", [$side => $alias]);
                }
            }
            if ($left === $right) {
                $this->fail("joins[$i] cannot join an alias to itself.");
            }
            if (! in_array($type, self::JOIN_TYPES, true)) {
                $this->fail("joins[$i].type must be one of: ".implode(', ', self::JOIN_TYPES).'.');
            }

            $on = $join['on'] ?? null;
            if (! is_array($on) || $on === [] || ! array_is_list($on)) {
                $this->fail("joins[$i].on must be a non-empty list of column pairs.");
            }
            $pairs = [];
            foreach ($on as $j => $pair) {
                $this->identifier($pair['left'] ?? null, "joins[$i].on[$j].left");
                $this->identifier($pair['right'] ?? null, "joins[$i].on[$j].right");
                $pairs[] = ['left' => $pair['left'], 'right' => $pair['right']];
            }

            if ($find($left) === $find($right)) {
                $this->fail("Join graph has a cycle (joins[$i]: $left ↔ $right).");
            }
            $parent[$find($left)] = $find($right);

            $entry = ['left' => $left, 'right' => $right, 'type' => $type, 'on' => $pairs];

            // Same additive-only rule as tables[].key: an undeclared
            // cardinality stays absent so pre-existing definitions normalize,
            // hash and compile byte-identically.
            if (array_key_exists('cardinality', $join)) {
                $cardinality = $join['cardinality'];
                if (! in_array($cardinality, self::CARDINALITIES, true)) {
                    $this->fail(
                        "joins[$i].cardinality must be one of: ".implode(', ', self::CARDINALITIES).'.',
                        ['cardinality' => is_scalar($cardinality) ? $cardinality : null],
                    );
                }
                $entry['cardinality'] = $cardinality;
            }

            $joins[] = $entry;
        }

        $disconnected = array_values(array_filter(
            array_keys($tables),
            fn (string $alias) => $find($alias) !== $find($primary),
        ));
        if ($disconnected !== []) {
            $this->fail(
                'Join graph is disconnected: no join path from primary to: '.implode(', ', $disconnected).'.',
                ['aliases' => $disconnected],
            );
        }

        return $joins;
    }

    /**
     * @param  bool  $sqlBase  SQL mode: fields carry a bare `column` (a result
     *                         column of the base SELECT, identifier-shaped) and
     *                         never a `table`.
     * @return array{0: array<string, array>, 1: array<string, Ast\Node>}
     *                                                                    [fields keyed by name, parsed ASTs of expression fields]
     */
    private function validateFields(array $definition, array $tables, bool $sqlBase = false): array
    {
        $raw = $definition['fields'] ?? null;
        if (! is_array($raw) || $raw === [] || ! array_is_list($raw)) {
            $this->fail('Definition must declare a non-empty "fields" list.');
        }
        if (count($raw) > self::MAX_FIELDS) {
            $this->fail('Too many fields ('.count($raw).', max '.self::MAX_FIELDS.').');
        }

        $fields = [];
        $asts = [];
        foreach ($raw as $i => $field) {
            if (! is_array($field)) {
                $this->fail("fields[$i] must be an object.");
            }

            $name = $field['name'] ?? null;
            $this->identifier($name, "fields[$i].name");
            if (isset($fields[$name])) {
                $this->fail("Duplicate field name '$name'.");
            }

            $type = $field['type'] ?? null;
            if (! in_array($type, self::FIELD_TYPES, true)) {
                $this->fail("fields[$i].type must be one of: ".implode(', ', self::FIELD_TYPES).'.', ['field' => $name]);
            }

            if ($sqlBase && isset($field['table'])) {
                $this->fail("fields[$i] must not declare a table on a SQL-based dataset.", ['field' => $name]);
            }

            $hasColumn = isset($field['table']) || isset($field['column']);
            $hasExpression = isset($field['expression']);
            if ($hasColumn === $hasExpression) {
                $this->fail(
                    $sqlBase
                        ? "fields[$i] must have either a column or an expression, not both."
                        : "fields[$i] must have either table+column or an expression, not both.",
                    ['field' => $name],
                );
            }

            $normalized = [
                'name' => $name,
                'label' => is_string($field['label'] ?? null) && $field['label'] !== '' ? $field['label'] : $name,
                'type' => $type,
            ];

            // Presentation intent — optional, and only kept when present so a
            // definition round-trips byte-identically through validate().
            $normalized += $this->validateSemantics($field, $name, $type, $i);

            if ($hasColumn) {
                if (! $sqlBase) {
                    $table = $field['table'] ?? null;
                    if (! is_string($table) || ! isset($tables[$table])) {
                        $this->fail("fields[$i].table must reference a declared table alias.", ['field' => $name, 'table' => $table]);
                    }
                    $normalized['table'] = $table;
                }
                $this->identifier($field['column'] ?? null, "fields[$i].column");
                $normalized['column'] = $field['column'];
            } else {
                $expression = $field['expression'];
                if (! is_string($expression) || trim($expression) === '') {
                    $this->fail("fields[$i].expression must be a non-empty string.", ['field' => $name]);
                }
                try {
                    $asts[$name] = $this->parser->parse($expression);
                } catch (ApiException $e) {
                    throw new ApiException(
                        $e->errorCode,
                        "Field '$name': ".$e->getMessage(),
                        $e->status,
                        [...$e->details, 'field' => $name],
                    );
                }
                $normalized['expression'] = $expression;
            }

            $fields[$name] = $normalized;
        }

        return [$fields, $asts];
    }

    /**
     * `semanticType` + `formatOptions` on one field.
     *
     * The pairing is enforced, not merely the enum: a `currency` intent over a
     * `string` column (or `email` over a `number`) is a modelling mistake that
     * would silently produce a format hint no renderer can honour, so it is a
     * 422 at save time instead. formatOptions are refused wholesale without a
     * semanticType, and each option is refused for intents that cannot use it
     * — `decimals` on an `email` field is always a typo.
     *
     * @return array{semanticType?: string, formatOptions?: array<string, mixed>}
     */
    private function validateSemantics(array $field, string $name, string $type, int $i): array
    {
        $semanticType = $field['semanticType'] ?? null;
        $options = $field['formatOptions'] ?? null;

        if ($semanticType === null) {
            if ($options !== null) {
                $this->fail("fields[$i].formatOptions requires a semanticType.", ['field' => $name]);
            }

            return [];
        }

        if (! in_array($semanticType, self::SEMANTIC_TYPES, true)) {
            $this->fail(
                "fields[$i].semanticType must be one of: ".implode(', ', self::SEMANTIC_TYPES).'.',
                ['field' => $name],
            );
        }

        $numeric = in_array($semanticType, self::NUMERIC_SEMANTIC_TYPES, true);
        $expected = $numeric ? 'number' : 'string';

        if ($type !== $expected) {
            $this->fail(
                "fields[$i].semanticType \"$semanticType\" requires a $expected field ('$name' is $type).",
                ['field' => $name, 'semanticType' => $semanticType],
            );
        }

        $normalized = ['semanticType' => $semanticType];

        if ($options === null) {
            return $normalized;
        }

        if (! is_array($options) || array_is_list($options)) {
            $this->fail("fields[$i].formatOptions must be an object.", ['field' => $name]);
        }

        $unknown = array_values(array_diff(array_keys($options), self::FORMAT_OPTIONS));
        if ($unknown !== []) {
            $this->fail(
                "fields[$i].formatOptions has unknown keys: ".implode(', ', $unknown).'.',
                ['field' => $name, 'unknown' => $unknown],
            );
        }

        if (! $numeric && $options !== []) {
            $this->fail(
                "fields[$i].formatOptions does not apply to semanticType \"$semanticType\".",
                ['field' => $name, 'semanticType' => $semanticType],
            );
        }

        $kept = [];

        if (array_key_exists('currency', $options)) {
            if ($semanticType !== 'currency') {
                $this->fail(
                    "fields[$i].formatOptions.currency requires semanticType \"currency\".",
                    ['field' => $name, 'semanticType' => $semanticType],
                );
            }
            if (! in_array($options['currency'], self::CURRENCIES, true)) {
                $this->fail(
                    "fields[$i].formatOptions.currency must be one of: ".implode(', ', self::CURRENCIES).'.',
                    ['field' => $name],
                );
            }
            $kept['currency'] = $options['currency'];
        }

        if (array_key_exists('decimals', $options)) {
            $decimals = $options['decimals'];
            if (! is_int($decimals) || $decimals < 0 || $decimals > self::MAX_DECIMALS) {
                $this->fail(
                    "fields[$i].formatOptions.decimals must be an integer between 0 and ".self::MAX_DECIMALS.'.',
                    ['field' => $name],
                );
            }
            $kept['decimals'] = $decimals;
        }

        if (array_key_exists('compact', $options)) {
            if (! is_bool($options['compact'])) {
                $this->fail("fields[$i].formatOptions.compact must be a boolean.", ['field' => $name]);
            }
            $kept['compact'] = $options['compact'];
        }

        return $kept === [] ? $normalized : $normalized + ['formatOptions' => $kept];
    }

    /** @return array<string, array> keyed by name */
    private function validateMetrics(array $definition, array $fields): array
    {
        $raw = $definition['metrics'] ?? [];
        if (! is_array($raw) || ! array_is_list($raw)) {
            $this->fail('"metrics" must be a list.');
        }
        if (count($raw) > self::MAX_METRICS) {
            $this->fail('Too many metrics ('.count($raw).', max '.self::MAX_METRICS.').');
        }

        $metrics = [];
        foreach ($raw as $i => $metric) {
            if (! is_array($metric)) {
                $this->fail("metrics[$i] must be an object.");
            }

            $name = $metric['name'] ?? null;
            $this->identifier($name, "metrics[$i].name");
            if (isset($metrics[$name])) {
                $this->fail("Duplicate metric name '$name'.");
            }
            if (isset($fields[$name])) {
                $this->fail("Metric '$name' collides with a field of the same name.");
            }

            $agg = $metric['agg'] ?? null;
            if (! in_array($agg, self::AGGREGATIONS, true)) {
                $this->fail("metrics[$i].agg must be one of: ".implode(', ', self::AGGREGATIONS).'.', ['metric' => $name]);
            }

            $field = $metric['field'] ?? null;
            if ($field === '*') {
                if ($agg !== 'count') {
                    $this->fail("Metric '$name': field \"*\" is only valid with agg \"count\".", ['metric' => $name]);
                }
            } elseif (! is_string($field) || ! isset($fields[$field])) {
                throw new ApiException(
                    ErrorCodes::DATASET_UNKNOWN_FIELD,
                    "Metric '$name' references unknown field '".(is_string($field) ? $field : '')."'.",
                    422,
                    array_filter([
                        'metric' => $name,
                        'field' => is_string($field) ? $field : null,
                        'suggestion' => is_string($field) ? self::suggest($field, array_keys($fields)) : null,
                    ]),
                );
            }

            $filter = $metric['filter'] ?? [];
            $filter = $filter === [] ? [] : (array_is_list($filter) ? $filter : [$filter]);
            foreach ($filter as $j => $condition) {
                if (! is_array($condition) || ! is_string($condition['field'] ?? null) || ! is_string($condition['op'] ?? null)) {
                    $this->fail("Metric '$name': filter[$j] must be {field, op, value?}.", ['metric' => $name]);
                }
                if (! isset($fields[$condition['field']])) {
                    throw new ApiException(
                        ErrorCodes::DATASET_UNKNOWN_FIELD,
                        "Metric '$name': filter references unknown field '{$condition['field']}'.",
                        422,
                        array_filter([
                            'metric' => $name,
                            'field' => $condition['field'],
                            'suggestion' => self::suggest($condition['field'], array_keys($fields)),
                        ]),
                    );
                }
                if (! in_array($condition['op'], FilterCompiler::OPS, true)) {
                    $this->fail("Metric '$name': unknown filter op '{$condition['op']}'.", ['metric' => $name]);
                }
            }

            $metrics[$name] = [
                'name' => $name,
                'label' => is_string($metric['label'] ?? null) && $metric['label'] !== '' ? $metric['label'] : $name,
                'agg' => $agg,
                'field' => $field,
                'filter' => $filter,
            ];
        }

        return $metrics;
    }

    /**
     * Expression fields may only reference existing fields, without cycles,
     * with reference chains at most MAX_REFERENCE_DEPTH deep.
     *
     * @param  array<string, Ast\Node>  $asts
     */
    private function validateReferences(array $fields, array $asts, array $metrics): void
    {
        foreach ($asts as $name => $ast) {
            foreach ($ast->fieldRefs() as $ref) {
                if (isset($fields[$ref])) {
                    continue;
                }

                $hint = isset($metrics[$ref])
                    ? " ('$ref' is a metric; expressions may only reference fields)"
                    : '';

                throw new ApiException(
                    ErrorCodes::DATASET_UNKNOWN_FIELD,
                    "Field '$name' references unknown field '$ref'$hint.",
                    422,
                    array_filter([
                        'field' => $name,
                        'ref' => $ref,
                        'suggestion' => self::suggest($ref, array_keys($fields)),
                    ]),
                );
            }
        }

        // Depth of a field = 1 + max depth of referenced EXPRESSION fields
        // (column fields cost nothing); a cycle is reported as such.
        $depths = [];
        $visiting = [];
        $depthOf = function (string $name) use (&$depthOf, &$depths, &$visiting, $asts): int {
            if (! isset($asts[$name])) {
                return 0; // column field
            }
            if (isset($depths[$name])) {
                return $depths[$name];
            }
            if (isset($visiting[$name])) {
                throw new ApiException(
                    ErrorCodes::DATASET_INVALID_EXPRESSION,
                    "Circular reference detected in field '$name'.",
                    422,
                    ['field' => $name],
                );
            }

            $visiting[$name] = true;
            $max = 0;
            foreach ($asts[$name]->fieldRefs() as $ref) {
                $max = max($max, $depthOf($ref));
            }
            unset($visiting[$name]);

            return $depths[$name] = 1 + $max;
        };

        foreach (array_keys($asts) as $name) {
            if ($depthOf($name) > self::MAX_REFERENCE_DEPTH) {
                throw new ApiException(
                    ErrorCodes::DATASET_INVALID_EXPRESSION,
                    "Field '$name': calculated-field references nest deeper than ".self::MAX_REFERENCE_DEPTH.' levels.',
                    422,
                    ['field' => $name],
                );
            }
        }
    }

    private function identifier(mixed $value, string $at): void
    {
        if (! is_string($value) || ! preg_match(self::IDENTIFIER, $value)) {
            $this->fail("$at must match ".self::IDENTIFIER.'.', ['value' => is_scalar($value) ? $value : null]);
        }
    }

    private function fail(string $message, array $details = []): never
    {
        throw new ApiException(ErrorCodes::VALIDATION_FAILED, $message, 422, $details);
    }
}
