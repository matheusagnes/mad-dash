<?php

namespace Tests\Unit\Query;

use App\Services\Query\ResultNormalizer;
use PHPUnit\Framework\TestCase;

class ResultNormalizerTest extends TestCase
{
    private ResultNormalizer $normalizer;

    protected function setUp(): void
    {
        $this->normalizer = new ResultNormalizer;
    }

    public function test_pgsql_style_meta_produces_typed_columns_and_cells(): void
    {
        $meta = [
            ['name' => 'id', 'native_type' => 'int8'],
            ['name' => 'price', 'native_type' => 'numeric'],
            ['name' => 'active', 'native_type' => 'bool'],
            ['name' => 'note', 'native_type' => 'text'],
        ];
        $rows = [
            ['42', '19.90', 't', 'hello'],
            ['7', '0.5', 'f', null],
        ];

        $result = $this->normalizer->normalize($rows, $meta);

        $this->assertSame([
            ['name' => 'id', 'type' => 'number'],
            ['name' => 'price', 'type' => 'number'],
            ['name' => 'active', 'type' => 'boolean'],
            ['name' => 'note', 'type' => 'string'],
        ], $result['columns']);

        $this->assertSame([42, 19.9, true, 'hello'], $result['rows'][0]);
        $this->assertSame([7, 0.5, false, null], $result['rows'][1]);
    }

    public function test_mysql_style_meta_native_types(): void
    {
        $meta = [
            ['name' => 'n', 'native_type' => 'LONGLONG'],
            ['name' => 'd', 'native_type' => 'NEWDECIMAL'],
            ['name' => 'created', 'native_type' => 'DATETIME'],
        ];
        $rows = [['9', '1.50', '2026-01-01 10:00:00']];

        $result = $this->normalizer->normalize($rows, $meta);

        $this->assertSame([
            ['name' => 'n', 'type' => 'number'],
            ['name' => 'd', 'type' => 'number'],
            ['name' => 'created', 'type' => 'datetime'],
        ], $result['columns']);
        $this->assertSame([9, 1.5, '2026-01-01 10:00:00'], $result['rows'][0]);
    }

    public function test_sqlite_declared_type_wins_over_dynamic_native_type(): void
    {
        $meta = [
            ['name' => 'n', 'native_type' => 'string', 'sqlite:decl_type' => 'INTEGER'],
            ['name' => 'label', 'native_type' => 'string', 'sqlite:decl_type' => 'VARCHAR(80)'],
        ];
        $rows = [['7', '123']];

        $result = $this->normalizer->normalize($rows, $meta);

        $this->assertSame('number', $result['columns'][0]['type']);
        $this->assertSame('string', $result['columns'][1]['type']);
        $this->assertSame(7, $result['rows'][0][0]);
        // Numeric-looking text in a STRING column stays a string.
        $this->assertSame('123', $result['rows'][0][1]);
    }

    public function test_precision_guards_keep_risky_numerics_as_strings(): void
    {
        $meta = [
            ['name' => 'zerofill', 'native_type' => 'int8'],
            ['name' => 'big_id', 'native_type' => 'int8'],
            ['name' => 'safe', 'native_type' => 'int8'],
            ['name' => 'huge_dec', 'native_type' => 'numeric'],
        ];
        $rows = [[
            '00042',               // leading zeros → keep string
            '1234567890123456',    // 16 digits > JS-safe 15 → keep string
            '123456789012345',     // 15 digits → int
            '12345678901234567890.5', // >15 mantissa digits → keep string
        ]];

        $result = $this->normalizer->normalize($rows, $meta);

        $this->assertSame(['00042', '1234567890123456', 123456789012345, '12345678901234567890.5'], $result['rows'][0]);
    }

    public function test_php_native_scalars_and_null_pass_through(): void
    {
        $meta = [
            ['name' => 'i', 'native_type' => 'int4'],
            ['name' => 'f', 'native_type' => 'float8'],
            ['name' => 'b', 'native_type' => 'bool'],
            ['name' => 's', 'native_type' => 'text'],
        ];
        $rows = [[7, 1.25, true, null]];

        $result = $this->normalizer->normalize($rows, $meta);

        $this->assertSame([7, 1.25, true, null], $result['rows'][0]);
    }

    public function test_boolean_column_maps_int_and_string_variants(): void
    {
        $meta = [['name' => 'flag', 'native_type' => 'bool']];

        $result = $this->normalizer->normalize([[1], [0], ['true'], ['false']], $meta);

        $this->assertSame([[true], [false], [true], [false]], $result['rows']);
    }

    public function test_binary_column_becomes_base64_marker(): void
    {
        $meta = [['name' => 'payload', 'native_type' => 'bytea']];
        $bytes = "\x89PNG\x00\x01";

        $result = $this->normalizer->normalize([[$bytes]], $meta);

        $this->assertSame('binary', $result['columns'][0]['type']);
        $this->assertSame(['__binary' => true, 'base64' => base64_encode($bytes)], $result['rows'][0][0]);
    }

    public function test_invalid_utf8_in_string_column_becomes_base64_marker(): void
    {
        $meta = [['name' => 'note', 'native_type' => 'text']];
        $invalid = "abc\xC3\x28def"; // broken UTF-8 sequence

        $result = $this->normalizer->normalize([[$invalid]], $meta);

        $this->assertSame(['__binary' => true, 'base64' => base64_encode($invalid)], $result['rows'][0][0]);
    }

    public function test_pgsql_bytea_stream_resource_becomes_base64_marker(): void
    {
        $meta = [['name' => 'blob', 'native_type' => 'bytea']];
        $stream = fopen('php://memory', 'r+');
        fwrite($stream, "\x00\x01\x02");
        rewind($stream);

        $result = $this->normalizer->normalize([[$stream]], $meta);

        $this->assertSame(['__binary' => true, 'base64' => base64_encode("\x00\x01\x02")], $result['rows'][0][0]);
    }

    public function test_unknown_meta_falls_back_to_value_inference(): void
    {
        $meta = [
            ['name' => 'calc'],           // no type info at all
            ['name' => 'mixed'],
        ];
        $rows = [
            ['10', 'x1'],
            ['2.5', '7'],
            [null, 'y'],
        ];

        $result = $this->normalizer->normalize($rows, $meta);

        $this->assertSame('number', $result['columns'][0]['type']);
        $this->assertSame('string', $result['columns'][1]['type']);
        $this->assertSame([10, 'x1'], $result['rows'][0]);
        $this->assertSame([2.5, '7'], $result['rows'][1]);
    }

    public function test_missing_meta_names_get_positional_fallback(): void
    {
        $result = $this->normalizer->normalize([['a', 'b']], [[], []]);

        $this->assertSame('col_0', $result['columns'][0]['name']);
        $this->assertSame('col_1', $result['columns'][1]['name']);
    }

    public function test_empty_result_set(): void
    {
        $result = $this->normalizer->normalize([], [['name' => 'a', 'native_type' => 'int4']]);

        $this->assertSame([['name' => 'a', 'type' => 'number']], $result['columns']);
        $this->assertSame([], $result['rows']);
    }

    public function test_special_float_strings_stay_strings(): void
    {
        $meta = [['name' => 'f', 'native_type' => 'float8']];

        $result = $this->normalizer->normalize([['NaN'], ['Infinity'], ['1e3']], $meta);

        // NaN/Infinity are not JSON-safe numbers; exponent form converts fine.
        $this->assertSame([['NaN'], ['Infinity'], [1000.0]], $result['rows']);
    }
}
