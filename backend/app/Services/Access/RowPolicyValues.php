<?php

namespace App\Services\Access;

use App\Exceptions\ApiException;
use App\Support\ErrorCodes;
use App\Support\Json;
use DateTimeImmutable;

/** Strict storage-type validation; display heuristics must not coerce access keys. */
final class RowPolicyValues
{
    /** Typed union used by both live resolution and the administrator preview. */
    public static function combine(array $sets): array
    {
        $values = [];
        foreach ($sets as $set) {
            foreach ($set as $value) {
                $values[Json::canonical([get_debug_type($value), $value])] = $value;
            }
        }

        return array_values($values);
    }

    public static function inputKind(string $nativeType): string
    {
        try {
            self::normalize([], $nativeType, 'column');
        } catch (ApiException) {
            return 'unsupported';
        }
        $type = strtoupper(trim($nativeType));
        while (preg_match('/^(?:NULLABLE|LOWCARDINALITY)\((.*)\)$/', $type, $match)) {
            $type = $match[1];
        }

        return in_array($type, ['BOOL', 'BOOLEAN', 'BIT'], true) ? 'boolean' : 'text';
    }

    public static function normalize(array $values, string $nativeType, string $field, ?string $engine = null): array
    {
        $type = strtoupper(trim($nativeType));
        while (preg_match('/^(?:NULLABLE|LOWCARDINALITY)\((.*)\)$/', $type, $match)) {
            $type = $match[1];
        }
        $integer = preg_match('/^(?:(?:U?INT(?:8|16|32|64|128|256)?|INTEGER|TINYINT|SMALLINT|MEDIUMINT|BIGINT|SERIAL|BIGSERIAL|SMALLSERIAL)(?:\(\d+\))?(?: UNSIGNED)?|(?:NUMBER|NUMERIC|DECIMAL)\(\d+,\s*0\))$/', $type) === 1;
        $number = preg_match('/^(?:DECIMAL|DEC|NUMERIC|NUMBER|FLOAT(?:32|64)?|DOUBLE(?: PRECISION)?|REAL|MONEY|SMALLMONEY|FIXED)(?:\([\d, ]+\))?(?: UNSIGNED)?$/', $type) === 1;
        $text = preg_match('/^(?:CHAR|NCHAR|VARCHAR|NVARCHAR|VARCHAR2|CHARACTER(?: VARYING)?|TEXT|TINYTEXT|MEDIUMTEXT|LONGTEXT|STRING|FIXEDSTRING|ENUM|SET)(?:\(.*\))?$/', $type) === 1;
        $boolean = in_array($type, ['BOOL', 'BOOLEAN', 'BIT'], true);
        $uuid = in_array($type, ['UUID', 'UNIQUEIDENTIFIER'], true);
        $date = $type === 'DATE' || $type === 'DATE32';
        if (! $integer && ! $number && ! $text && ! $boolean && ! $uuid && ! $date) {
            self::fail($field, 'column_type_unsupported');
        }
        $normalized = [];
        foreach ($values as $index => $value) {
            $valid = match (true) {
                $integer => is_int($value) || (is_string($value) && preg_match('/^-?(?:0|[1-9][0-9]*)$/D', $value)),
                $number => is_int($value) || (is_float($value) && is_finite($value))
                    || (is_string($value) && preg_match('/^-?(?:0|[1-9][0-9]*)(?:\.[0-9]+)?$/D', $value)),
                $boolean => is_bool($value),
                $uuid => is_string($value) && preg_match('/^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/iD', $value),
                $date => is_string($value) && preg_match('/^[0-9]{4}-[0-9]{2}-[0-9]{2}$/D', $value)
                    && ($parsed = DateTimeImmutable::createFromFormat('!Y-m-d', $value)) !== false
                    && $parsed->format('Y-m-d') === $value,
                default => is_string($value),
            };
            if (! $valid || (is_string($value) && strlen($value) > 4096)
                || ($integer && ! self::integerFits((string) $value, $type, $engine))
                || (($integer || $number) && (str_starts_with($type, 'UINT') || str_contains($type, 'UNSIGNED')) && str_starts_with((string) $value, '-'))) {
                self::fail($field.'.'.$index, 'value_type_mismatch');
            }
            $normalized[Json::canonical([get_debug_type($value), $value])] = $value;
        }
        ksort($normalized, SORT_STRING);

        return array_values($normalized);
    }

    private static function integerFits(string $value, string $type, ?string $engine): bool
    {
        $magnitude = ltrim($value, '-');
        if (preg_match('/^(?:NUMBER|NUMERIC|DECIMAL)\((\d+),\s*0\)$/', $type, $match)) {
            return strlen($magnitude) <= (int) $match[1];
        }
        $unsigned = str_starts_with($type, 'UINT') || str_contains($type, 'UNSIGNED')
            || ($engine === 'sqlsrv' && $type === 'TINYINT');
        if ($unsigned && str_starts_with($value, '-')) {
            return false;
        }
        $bits = match (true) {
            $engine === 'sqlite' => 64,
            preg_match('/^U?INT(8|16|32|64|128|256)$/', $type, $match) === 1 => (int) $match[1],
            str_starts_with($type, 'TINYINT') => 8,
            str_starts_with($type, 'SMALLINT'), $type === 'SMALLSERIAL' => 16,
            str_starts_with($type, 'MEDIUMINT') => 24,
            str_starts_with($type, 'BIGINT'), $type === 'BIGSERIAL' => 64,
            $type === 'INTEGER' && $engine === null => 64,
            default => 32,
        };
        $negative = str_starts_with($value, '-');
        $limit = self::integerLimit($bits, $unsigned, $negative);

        return strlen($magnitude) < strlen($limit)
            || (strlen($magnitude) === strlen($limit) && strcmp($magnitude, $limit) <= 0);
    }

    private static function integerLimit(int $bits, bool $unsigned, bool $negative): string
    {
        static $limits = [];
        $key = $bits.':'.(int) $unsigned.':'.(int) $negative;
        if (isset($limits[$key])) {
            return $limits[$key];
        }
        // Decimal string arithmetic avoids float rounding for 64–256 bit keys.
        $limit = '1';
        for ($i = 0; $i < ($unsigned ? $bits : $bits - 1); $i++) {
            $carry = 0;
            for ($j = strlen($limit) - 1; $j >= 0; $j--) {
                $digit = ((int) $limit[$j]) * 2 + $carry;
                $limit[$j] = (string) ($digit % 10);
                $carry = intdiv($digit, 10);
            }
            if ($carry !== 0) {
                $limit = $carry.$limit;
            }
        }
        if (! $negative || $unsigned) {
            for ($i = strlen($limit) - 1; $i >= 0; $i--) {
                if ($limit[$i] !== '0') {
                    $limit[$i] = (string) (((int) $limit[$i]) - 1);
                    break;
                }
                $limit[$i] = '9';
            }
        }

        return $limits[$key] = $limit;
    }

    private static function fail(string $field, string $reason): never
    {
        throw new ApiException(ErrorCodes::VALIDATION_FAILED, 'Choose values compatible with the selected physical column.', 422,
            ['field' => $field, 'reason' => 'row_policy_'.$reason]);
    }
}
