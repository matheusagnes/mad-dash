<?php

namespace Tests\Unit\Semantic;

use App\Exceptions\ApiException;
use App\Services\Access\RowPolicyValues;
use PHPUnit\Framework\Attributes\DataProvider;
use PHPUnit\Framework\TestCase;

class RowPolicyValuesTest extends TestCase
{
    public static function compatible(): array
    {
        return [
            'sqlite integer beyond JavaScript precision' => ['INTEGER', '9007199254740993'],
            'mysql unsigned integer' => ['BIGINT UNSIGNED', '18446744073709551615'],
            'postgres integer' => ['BIGINT', -17],
            'signed bigint minimum' => ['BIGINT', '-9223372036854775808'],
            'signed bigint maximum' => ['BIGINT', '9223372036854775807'],
            'wide unsigned integer' => ['UInt128', '340282366920938463463374607431768211455'],
            'sql server text identifiers' => ['NVARCHAR(40)', '001'],
            'clickhouse wrapped integer' => ['LowCardinality(Nullable(UInt64))', '9007199254740993'],
            'clickhouse fixed string' => ['FixedString(16)', '001'],
            'bigquery exact decimal' => ['NUMERIC', '123456789012345678901.23456789'],
            'snowflake integral number' => ['NUMBER(38,0)', '123456789012345678901234567890'],
            'snowflake decimal' => ['NUMBER(12,2)', '100.25'],
            'sql string remains a binding' => ['TEXT', "' OR 1=1 --"],
            'boolean' => ['BOOLEAN', false],
            'uuid' => ['UUID', '550e8400-e29b-41d4-a716-446655440000'],
            'valid leap date' => ['DATE', '2024-02-29'],
        ];
    }

    #[DataProvider('compatible')]
    public function test_supported_keys_keep_their_original_type_and_precision(string $type, mixed $value): void
    {
        $this->assertSame([$value], RowPolicyValues::normalize([$value, $value], $type, 'rules.0.grants.0.values'));
    }

    public static function incompatible(): array
    {
        return [
            ['INTEGER', 1.5], ['INTEGER', true], ['INTEGER', '1 OR 1=1'], ['INTEGER', '01'],
            ['INTEGER', null], ['INTEGER', [1]], ['UInt64', '-1'], ['BOOLEAN', 'false'],
            ['TEXT', 123], ['UUID', 'not-a-uuid'], ['DATE', '2025-02-29'], ['DATE', '2024-2-29'],
            ['DATE', "2024-02-29\0"],
            ['NUMERIC', INF], ['NUMERIC', NAN], ['NUMERIC', '12,50'], ['NUMBER(10,0)', '12.5'],
            ['JSON', '{}'], ['BLOB', 'tenant-key'], ['UNKNOWN', 'tenant-key'],
            ['BIGINT', '9223372036854775808'], ['BIGINT', '-9223372036854775809'],
            ['UInt64', '18446744073709551616'], ['NUMBER(10,0)', '10000000000'],
            ['UInt128', '340282366920938463463374607431768211456'],
        ];
    }

    public function test_integer_aliases_follow_the_selected_engine_range(): void
    {
        $this->assertSame(['9007199254740993'], RowPolicyValues::normalize(['9007199254740993'], 'INT', 'values', 'sqlite'));
        $this->assertSame([255], RowPolicyValues::normalize([255], 'TINYINT', 'values', 'sqlsrv'));
        foreach ([['INTEGER', '2147483648', 'pgsql'], ['INT', '2147483648', 'mysql'], ['TINYINT', -1, 'sqlsrv']] as [$type, $value, $engine]) {
            try {
                RowPolicyValues::normalize([$value], $type, 'values', $engine);
                $this->fail('The value exceeds the physical integer range.');
            } catch (ApiException $exception) {
                $this->assertSame(422, $exception->status);
            }
        }
    }

    #[DataProvider('incompatible')]
    public function test_incompatible_values_are_rejected_without_implicit_storage_coercion(string $type, mixed $value): void
    {
        $this->expectException(ApiException::class);
        RowPolicyValues::normalize([$value], $type, 'rules.0.grants.0.values');
    }
}
