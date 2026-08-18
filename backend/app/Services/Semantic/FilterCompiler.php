<?php

namespace App\Services\Semantic;

use App\Exceptions\ApiException;
use App\Services\Semantic\Dialects\Dialect;
use App\Support\ErrorCodes;
use Illuminate\Database\Connection;

/**
 * Compiles filter conditions {field, op, value} into SQL fragments.
 *
 * - Operator allowlist only; values are coerced by the field's declared type
 *   (dates normalized to ISO, numbers must be numeric, booleans strict,
 *   strings capped at 512 chars) — a value that doesn't coerce is a 422,
 *   never spliced text.
 * - contains/starts_with/ends_with escape `% _ \` inside the BOUND value
 *   (the pattern itself is always a `?`); pgsql uses ILIKE so all three
 *   engines match case-insensitively for ASCII. sqlite has no default LIKE
 *   escape character, so an explicit ESCAPE '\' is emitted there.
 * - Conditions on metric refs belong in HAVING: SqlBuilder routes them to
 *   havingCondition() with the compiled metric fragment (numeric ops only).
 */
final class FilterCompiler
{
    public const OPS = [
        '=', '!=', '>', '>=', '<', '<=',
        'in', 'not_in', 'between', 'is_null', 'is_not_null',
        'contains', 'starts_with', 'ends_with',
    ];

    public const METRIC_OPS = ['=', '!=', '>', '>=', '<', '<=', 'in', 'not_in', 'between'];

    public const MAX_LIST_VALUES = 200;

    public const MAX_STRING_LENGTH = 512;

    /**
     * Compile one condition on a dataset FIELD (metric refs are rejected —
     * SqlBuilder routes those to havingCondition()).
     *
     * @return array{sql: string, bindings: list<mixed>, aliases: list<string>}
     */
    public function condition(array $filter, CompiledDataset $dataset, Connection $connection, Dialect $dialect): array
    {
        $fieldName = $filter['field'] ?? null;
        if (! is_string($fieldName) || ! $dataset->hasField($fieldName)) {
            throw new ApiException(
                ErrorCodes::DATASET_UNKNOWN_FIELD,
                "Filter references unknown field '".(is_string($fieldName) ? $fieldName : '')."'.",
                422,
                array_filter([
                    'field' => is_string($fieldName) ? $fieldName : null,
                    'suggestion' => is_string($fieldName)
                        ? DatasetValidator::suggest($fieldName, $dataset->fieldNames())
                        : null,
                ]),
            );
        }

        $op = $filter['op'] ?? null;
        if (! in_array($op, self::OPS, true)) {
            $this->fail("Unknown filter op '".(is_string($op) ? $op : '')."'.", ['field' => $fieldName]);
        }

        $type = $dataset->field($fieldName)['type'];
        $resolved = $dataset->resolveField($fieldName, $connection, $dialect);

        [$sql, $bindings] = $this->apply($resolved['sql'], $resolved['bindings'], $op, $filter, $type, $fieldName, $dialect);

        return ['sql' => $sql, 'bindings' => $bindings, 'aliases' => $resolved['aliases']];
    }

    /**
     * Compile one HAVING condition against an already-compiled metric
     * fragment (aggregated expression). Only numeric ops are meaningful.
     *
     * @param  array{sql: string, bindings: list<mixed>, aliases: list<string>}  $metricFragment
     * @return array{sql: string, bindings: list<mixed>, aliases: list<string>}
     */
    public function havingCondition(array $filter, array $metricFragment, string $metricName, Dialect $dialect): array
    {
        $op = $filter['op'] ?? null;
        if (! in_array($op, self::METRIC_OPS, true)) {
            $this->fail(
                "Op '".(is_string($op) ? $op : '')."' cannot apply to metric '$metricName' (numeric ops only).",
                ['metric' => $metricName],
            );
        }

        [$sql, $bindings] = $this->apply(
            $metricFragment['sql'],
            $metricFragment['bindings'],
            $op,
            $filter,
            'number',
            $metricName,
            $dialect,
        );

        return ['sql' => $sql, 'bindings' => $bindings, 'aliases' => $metricFragment['aliases']];
    }

    /**
     * Shared op assembly on an arbitrary left-hand fragment.
     *
     * @param  list<mixed>  $exprBindings
     * @return array{0: string, 1: list<mixed>}
     */
    private function apply(
        string $expr,
        array $exprBindings,
        string $op,
        array $filter,
        string $type,
        string $ref,
        Dialect $dialect,
    ): array {
        $hasValue = array_key_exists('value', $filter);
        $value = $filter['value'] ?? null;

        // PDO's execute() binds every value as TEXT; sqlite expressions and
        // aggregates carry no type affinity, so numeric comparisons there
        // need a compiler-generated cast around the placeholder (the value
        // itself still always travels as a binding). mysql/pgsql coerce text
        // parameters natively.
        $mark = $dialect->name() === 'sqlite' && in_array($type, ['number', 'boolean'], true)
            ? 'cast(? as numeric)'
            : '?';

        switch ($op) {
            case 'is_null':
                return ['('.$expr.' is null)', $exprBindings];
            case 'is_not_null':
                return ['('.$expr.' is not null)', $exprBindings];

            case '=':
            case '!=':
                $this->requireValue($hasValue, $op, $ref);
                $operator = $op === '!=' ? '<>' : '=';

                return ['('.$expr.' '.$operator.' '.$mark.')', [...$exprBindings, $this->coerce($value, $type, $ref)]];

            case '>':
            case '>=':
            case '<':
            case '<=':
                $this->requireValue($hasValue, $op, $ref);
                if ($type === 'boolean') {
                    $this->fail("Op '$op' cannot apply to boolean field '$ref'.", ['field' => $ref]);
                }

                return ['('.$expr.' '.$op.' '.$mark.')', [...$exprBindings, $this->coerce($value, $type, $ref)]];

            case 'in':
            case 'not_in':
                $values = $this->coerceList($value, $type, $ref, $op);
                $marks = implode(', ', array_fill(0, count($values), $mark));
                $keyword = $op === 'in' ? 'in' : 'not in';

                return ['('.$expr.' '.$keyword.' ('.$marks.'))', [...$exprBindings, ...$values]];

            case 'between':
                if (! is_array($value) || ! array_is_list($value) || count($value) !== 2) {
                    $this->fail("Op 'between' on '$ref' requires a [min, max] pair.", ['field' => $ref]);
                }

                return [
                    '('.$expr.' between '.$mark.' and '.$mark.')',
                    [...$exprBindings, $this->coerce($value[0], $type, $ref), $this->coerce($value[1], $type, $ref)],
                ];

            case 'contains':
            case 'starts_with':
            case 'ends_with':
                if ($type !== 'string') {
                    $this->fail("Op '$op' only applies to string fields ('$ref' is $type).", ['field' => $ref]);
                }
                $raw = $this->coerce($value, 'string', $ref);
                // Escape LIKE wildcards inside the BOUND value; the SQL text
                // only ever contains `?`.
                $escaped = addcslashes($raw, '\%_');
                $pattern = match ($op) {
                    'contains' => '%'.$escaped.'%',
                    'starts_with' => $escaped.'%',
                    'ends_with' => '%'.$escaped,
                };
                $operator = $dialect->likeOperator(true);
                // mysql/pgsql default the LIKE escape char to backslash;
                // sqlite has none unless declared.
                $escape = $dialect->name() === 'sqlite' ? " escape '\\'" : '';

                return ['('.$expr.' '.$operator.' ?'.$escape.')', [...$exprBindings, $pattern]];
        }

        $this->fail("Unknown filter op '$op'.", ['field' => $ref]); // @codeCoverageIgnore — allowlist-checked upstream
    }

    private function requireValue(bool $hasValue, string $op, string $ref): void
    {
        if (! $hasValue) {
            $this->fail("Op '$op' on '$ref' requires a value.", ['field' => $ref]);
        }
    }

    /** @return list<mixed> */
    private function coerceList(mixed $value, string $type, string $ref, string $op): array
    {
        if (! is_array($value) || ! array_is_list($value) || $value === []) {
            $this->fail("Op '$op' on '$ref' requires a non-empty list of values.", ['field' => $ref]);
        }
        if (count($value) > self::MAX_LIST_VALUES) {
            $this->fail("Op '$op' on '$ref' exceeds ".self::MAX_LIST_VALUES.' values.', ['field' => $ref]);
        }

        return array_map(fn (mixed $item) => $this->coerce($item, $type, $ref), $value);
    }

    private function coerce(mixed $value, string $type, string $ref): int|float|string
    {
        switch ($type) {
            case 'number':
                if (is_int($value) || is_float($value)) {
                    return $value;
                }
                if (is_string($value) && is_numeric($value)) {
                    return str_contains($value, '.') || stripos($value, 'e') !== false ? (float) $value : (int) $value;
                }
                $this->fail("Value for '$ref' must be numeric.", ['field' => $ref]);
                // no break
            case 'string':
                if (is_int($value) || is_float($value)) {
                    $value = (string) $value;
                }
                if (! is_string($value)) {
                    $this->fail("Value for '$ref' must be a string.", ['field' => $ref]);
                }
                if (strlen($value) > self::MAX_STRING_LENGTH) {
                    $this->fail("Value for '$ref' exceeds ".self::MAX_STRING_LENGTH.' bytes.', ['field' => $ref]);
                }

                return $value;

            case 'boolean':
                // Strict: true/false or 1/0 only. Bound as int (portable; pg
                // coerces the text form back to boolean).
                if (is_bool($value)) {
                    return (int) $value;
                }
                if ($value === 0 || $value === 1) {
                    return $value;
                }
                $this->fail("Value for '$ref' must be a boolean.", ['field' => $ref]);
                // no break
            case 'date':
            case 'datetime':
                return $this->coerceDate($value, $type, $ref);
        }

        $this->fail("Unknown field type '$type' for '$ref'.", ['field' => $ref]); // @codeCoverageIgnore
    }

    /** Normalize date input to ISO ('Y-m-d' / 'Y-m-d H:i:s'); reject garbage. */
    private function coerceDate(mixed $value, string $type, string $ref): string
    {
        if (! is_string($value)) {
            $this->fail("Value for '$ref' must be an ISO date string.", ['field' => $ref]);
        }

        if (preg_match('/^(\d{4}-\d{2}-\d{2})$/', $value, $m)) {
            $normalized = $m[1];
        } elseif (preg_match('/^(\d{4}-\d{2}-\d{2})[T ](\d{2}:\d{2})(?::(\d{2}))?$/', $value, $m)) {
            $normalized = $type === 'date' ? $m[1] : $m[1].' '.$m[2].':'.($m[3] ?? '00');
        } else {
            $this->fail("Value for '$ref' must be an ISO date (YYYY-MM-DD[ HH:MM[:SS]]).", ['field' => $ref]);
        }

        // Reject well-shaped but impossible dates (2025-02-30).
        [$y, $mo, $d] = array_map('intval', explode('-', substr($normalized, 0, 10)));
        if (! checkdate($mo, $d, $y)) {
            $this->fail("Value for '$ref' is not a valid calendar date.", ['field' => $ref]);
        }

        return $normalized;
    }

    private function fail(string $message, array $details = []): never
    {
        throw new ApiException(ErrorCodes::VALIDATION_FAILED, $message, 422, $details);
    }
}
