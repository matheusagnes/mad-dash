<?php

namespace Tests\Unit\Semantic;

use App\Exceptions\ApiException;
use App\Services\Semantic\DatasetValidator;
use App\Support\ErrorCodes;
use PHPUnit\Framework\TestCase;

class DatasetValidatorTest extends TestCase
{
    private DatasetValidator $validator;

    protected function setUp(): void
    {
        $this->validator = new DatasetValidator;
    }

    /** A minimal valid definition to mutate per case. */
    private function definition(array $overrides = []): array
    {
        return array_merge([
            'primary' => 'o',
            'tables' => [
                ['alias' => 'o', 'name' => 'orders'],
                ['alias' => 'c', 'name' => 'customers'],
            ],
            'joins' => [
                ['left' => 'o', 'right' => 'c', 'on' => [['left' => 'customer_id', 'right' => 'id']]],
            ],
            'fields' => [
                ['name' => 'total', 'type' => 'number', 'table' => 'o', 'column' => 'total'],
                ['name' => 'country', 'type' => 'string', 'table' => 'c', 'column' => 'country'],
            ],
            'metrics' => [
                ['name' => 'revenue', 'agg' => 'sum', 'field' => 'total'],
            ],
        ], $overrides);
    }

    private function assertFailsWith(array $definition, string $errorCode, ?string $messagePart = null): ApiException
    {
        try {
            $this->validator->validate($definition);
            $this->fail('Expected rejection ('.($messagePart ?? $errorCode).')');
        } catch (ApiException $e) {
            $this->assertSame($errorCode, $e->errorCode);
            $this->assertSame(422, $e->status);
            if ($messagePart !== null) {
                $this->assertStringContainsString($messagePart, $e->getMessage());
            }

            return $e;
        }
    }

    // ── fan-out metadata (tables[].key + joins[].cardinality) ───────────────

    public function test_normalizes_a_single_column_key_into_a_list(): void
    {
        $normalized = $this->validator->validate($this->definition([
            'tables' => [
                ['alias' => 'o', 'name' => 'orders', 'key' => 'id'],
                ['alias' => 'c', 'name' => 'customers', 'key' => ['tenant_id', 'id']],
            ],
        ]));

        $this->assertSame(['id'], $normalized['tables'][0]['key']);
        $this->assertSame(['tenant_id', 'id'], $normalized['tables'][1]['key']);
    }

    public function test_an_absent_key_stays_absent(): void
    {
        $normalized = $this->validator->validate($this->definition());

        $this->assertArrayNotHasKey('key', $normalized['tables'][0]);
        $this->assertArrayNotHasKey('cardinality', $normalized['joins'][0]);
    }

    public function test_rejects_an_unusable_key(): void
    {
        $withKey = fn (mixed $key) => $this->definition([
            'tables' => [
                ['alias' => 'o', 'name' => 'orders', 'key' => $key],
                ['alias' => 'c', 'name' => 'customers'],
            ],
        ]);

        $this->assertFailsWith($withKey([]), ErrorCodes::VALIDATION_FAILED, 'tables[0].key');
        $this->assertFailsWith($withKey(['id', 'id']), ErrorCodes::VALIDATION_FAILED, 'must not repeat');
        $this->assertFailsWith($withKey(['1bad']), ErrorCodes::VALIDATION_FAILED, 'tables[0].key[0]');
        $this->assertFailsWith(
            $withKey(range(1, DatasetValidator::MAX_KEY_COLUMNS + 1)),
            ErrorCodes::VALIDATION_FAILED,
            'at most',
        );
    }

    public function test_accepts_and_keeps_a_declared_cardinality(): void
    {
        foreach (DatasetValidator::CARDINALITIES as $cardinality) {
            $normalized = $this->validator->validate($this->definition([
                'joins' => [[
                    'left' => 'o', 'right' => 'c', 'cardinality' => $cardinality,
                    'on' => [['left' => 'customer_id', 'right' => 'id']],
                ]],
            ]));

            $this->assertSame($cardinality, $normalized['joins'][0]['cardinality']);
        }
    }

    public function test_rejects_an_unknown_cardinality(): void
    {
        $error = $this->assertFailsWith(
            $this->definition([
                'joins' => [[
                    'left' => 'o', 'right' => 'c', 'cardinality' => 'some',
                    'on' => [['left' => 'customer_id', 'right' => 'id']],
                ]],
            ]),
            ErrorCodes::VALIDATION_FAILED,
            'joins[0].cardinality',
        );

        $this->assertSame('some', $error->details['cardinality']);
    }

    public function test_normalizes_a_valid_definition(): void
    {
        $normalized = $this->validator->validate($this->definition());

        $this->assertSame('o', $normalized['primary']);
        $this->assertSame('left', $normalized['joins'][0]['type']);       // default filled
        $this->assertSame('total', $normalized['fields'][0]['label']);    // label defaults to name
        $this->assertSame('revenue', $normalized['metrics'][0]['label']);
        $this->assertSame([], $normalized['metrics'][0]['filter']);       // filter normalized to list
        $this->assertNull($normalized['tables'][0]['schema']);
    }

    public function test_splits_dotted_table_names_into_schema(): void
    {
        $normalized = $this->validator->validate($this->definition([
            'tables' => [
                ['alias' => 'o', 'name' => 'sales.orders'],
                ['alias' => 'c', 'name' => 'customers', 'schema' => 'crm'],
            ],
        ]));

        $this->assertSame(['alias' => 'o', 'name' => 'orders', 'schema' => 'sales'], $normalized['tables'][0]);
        $this->assertSame('crm', $normalized['tables'][1]['schema']);
    }

    public function test_rejects_bad_identifiers(): void
    {
        $bad = ['o-x', '1abc', 'a b', 'a.b.c', 'drop;table', '', str_repeat('a', 65)];

        foreach ($bad as $alias) {
            $this->assertFailsWith(
                $this->definition(['tables' => [['alias' => $alias, 'name' => 'orders']], 'joins' => [], 'primary' => $alias]),
                ErrorCodes::VALIDATION_FAILED,
            );
        }

        // Bad column identifier.
        $this->assertFailsWith(
            $this->definition(['fields' => [['name' => 'x', 'type' => 'number', 'table' => 'o', 'column' => 'a;b']]]),
            ErrorCodes::VALIDATION_FAILED,
        );
    }

    public function test_rejects_unknown_primary_and_join_aliases(): void
    {
        $this->assertFailsWith(
            $this->definition(['primary' => 'zz']),
            ErrorCodes::VALIDATION_FAILED,
            'primary',
        );

        $this->assertFailsWith(
            $this->definition(['joins' => [['left' => 'o', 'right' => 'zz', 'on' => [['left' => 'a', 'right' => 'b']]]]]),
            ErrorCodes::VALIDATION_FAILED,
            'declared table alias',
        );
    }

    public function test_rejects_join_cycles(): void
    {
        $this->assertFailsWith($this->definition([
            'tables' => [
                ['alias' => 'a', 'name' => 't1'],
                ['alias' => 'b', 'name' => 't2'],
                ['alias' => 'c', 'name' => 't3'],
            ],
            'primary' => 'a',
            'joins' => [
                ['left' => 'a', 'right' => 'b', 'on' => [['left' => 'x', 'right' => 'y']]],
                ['left' => 'b', 'right' => 'c', 'on' => [['left' => 'x', 'right' => 'y']]],
                ['left' => 'c', 'right' => 'a', 'on' => [['left' => 'x', 'right' => 'y']]],
            ],
            'fields' => [['name' => 'x', 'type' => 'number', 'table' => 'a', 'column' => 'x']],
            'metrics' => [],
        ]), ErrorCodes::VALIDATION_FAILED, 'cycle');

        // A duplicate join between the same pair is also a cycle.
        $this->assertFailsWith($this->definition([
            'joins' => [
                ['left' => 'o', 'right' => 'c', 'on' => [['left' => 'customer_id', 'right' => 'id']]],
                ['left' => 'c', 'right' => 'o', 'on' => [['left' => 'id', 'right' => 'customer_id']]],
            ],
        ]), ErrorCodes::VALIDATION_FAILED, 'cycle');
    }

    public function test_rejects_disconnected_join_graph(): void
    {
        $e = $this->assertFailsWith($this->definition([
            'tables' => [
                ['alias' => 'o', 'name' => 'orders'],
                ['alias' => 'c', 'name' => 'customers'],
                ['alias' => 'x', 'name' => 'orphan'],
            ],
        ]), ErrorCodes::VALIDATION_FAILED, 'disconnected');

        $this->assertSame(['x'], $e->details['aliases']);
    }

    public function test_rejects_caps(): void
    {
        $manyTables = [['alias' => 't0', 'name' => 'base']];
        $joins = [];
        for ($i = 1; $i <= 32; $i++) {
            $manyTables[] = ['alias' => "t$i", 'name' => "tab$i"];
            $joins[] = ['left' => 't0', 'right' => "t$i", 'on' => [['left' => 'id', 'right' => 'id']]];
        }
        $this->assertFailsWith($this->definition([
            'primary' => 't0', 'tables' => $manyTables, 'joins' => $joins,
            'fields' => [['name' => 'x', 'type' => 'number', 'table' => 't0', 'column' => 'x']],
            'metrics' => [],
        ]), ErrorCodes::VALIDATION_FAILED, 'Too many tables');

        $manyFields = [];
        for ($i = 0; $i <= 200; $i++) {
            $manyFields[] = ['name' => "f$i", 'type' => 'number', 'table' => 'o', 'column' => "c$i"];
        }
        $this->assertFailsWith(
            $this->definition(['fields' => $manyFields]),
            ErrorCodes::VALIDATION_FAILED,
            'Too many fields',
        );

        $manyMetrics = [];
        for ($i = 0; $i <= 100; $i++) {
            $manyMetrics[] = ['name' => "m$i", 'agg' => 'sum', 'field' => 'total'];
        }
        $this->assertFailsWith(
            $this->definition(['metrics' => $manyMetrics]),
            ErrorCodes::VALIDATION_FAILED,
            'Too many metrics',
        );
    }

    public function test_rejects_duplicates_and_collisions(): void
    {
        $this->assertFailsWith($this->definition([
            'tables' => [['alias' => 'o', 'name' => 'orders'], ['alias' => 'o', 'name' => 'other']],
        ]), ErrorCodes::VALIDATION_FAILED, 'Duplicate table alias');

        $this->assertFailsWith($this->definition([
            'fields' => [
                ['name' => 'total', 'type' => 'number', 'table' => 'o', 'column' => 'total'],
                ['name' => 'total', 'type' => 'number', 'table' => 'o', 'column' => 'total2'],
            ],
        ]), ErrorCodes::VALIDATION_FAILED, 'Duplicate field');

        $this->assertFailsWith($this->definition([
            'metrics' => [
                ['name' => 'revenue', 'agg' => 'sum', 'field' => 'total'],
                ['name' => 'revenue', 'agg' => 'avg', 'field' => 'total'],
            ],
        ]), ErrorCodes::VALIDATION_FAILED, 'Duplicate metric');

        // Metric shadowing a field name is ambiguous for refs → rejected.
        $this->assertFailsWith($this->definition([
            'metrics' => [['name' => 'total', 'agg' => 'sum', 'field' => 'total']],
        ]), ErrorCodes::VALIDATION_FAILED, 'collides');
    }

    public function test_field_shape_rules(): void
    {
        // Neither column nor expression.
        $this->assertFailsWith(
            $this->definition(['fields' => [['name' => 'x', 'type' => 'number']]]),
            ErrorCodes::VALIDATION_FAILED,
        );

        // Both column and expression.
        $this->assertFailsWith(
            $this->definition(['fields' => [
                ['name' => 'x', 'type' => 'number', 'table' => 'o', 'column' => 'a', 'expression' => '1'],
            ]]),
            ErrorCodes::VALIDATION_FAILED,
        );

        // Unknown type.
        $this->assertFailsWith(
            $this->definition(['fields' => [['name' => 'x', 'type' => 'json', 'table' => 'o', 'column' => 'a']]]),
            ErrorCodes::VALIDATION_FAILED,
            'type must be one of',
        );
    }

    public function test_metric_rules(): void
    {
        $this->assertFailsWith(
            $this->definition(['metrics' => [['name' => 'm', 'agg' => 'mode', 'field' => 'total']]]),
            ErrorCodes::VALIDATION_FAILED,
            'agg must be one of',
        );

        // "*" only with count.
        $this->assertFailsWith(
            $this->definition(['metrics' => [['name' => 'm', 'agg' => 'sum', 'field' => '*']]]),
            ErrorCodes::VALIDATION_FAILED,
            'only valid with agg "count"',
        );
        $ok = $this->validator->validate(
            $this->definition(['metrics' => [['name' => 'm', 'agg' => 'count', 'field' => '*']]]),
        );
        $this->assertSame('*', $ok['metrics'][0]['field']);

        // Unknown metric field → suggestion.
        $e = $this->assertFailsWith(
            $this->definition(['metrics' => [['name' => 'm', 'agg' => 'sum', 'field' => 'totall']]]),
            ErrorCodes::DATASET_UNKNOWN_FIELD,
        );
        $this->assertSame('total', $e->details['suggestion']);

        // Metric filter: unknown op / unknown field.
        $this->assertFailsWith(
            $this->definition(['metrics' => [[
                'name' => 'm', 'agg' => 'sum', 'field' => 'total',
                'filter' => ['field' => 'country', 'op' => 'matches', 'value' => 'x'],
            ]]]),
            ErrorCodes::VALIDATION_FAILED,
            'unknown filter op',
        );
        $this->assertFailsWith(
            $this->definition(['metrics' => [[
                'name' => 'm', 'agg' => 'sum', 'field' => 'total',
                'filter' => ['field' => 'ghost', 'op' => '=', 'value' => 'x'],
            ]]]),
            ErrorCodes::DATASET_UNKNOWN_FIELD,
        );

        // Single filter object is normalized to a list.
        $ok = $this->validator->validate($this->definition(['metrics' => [[
            'name' => 'm', 'agg' => 'sum', 'field' => 'total',
            'filter' => ['field' => 'country', 'op' => '=', 'value' => 'BR'],
        ]]]));
        $this->assertCount(1, $ok['metrics'][0]['filter']);
    }

    public function test_expression_fields_parse_and_resolve(): void
    {
        // Valid calculated field.
        $ok = $this->validator->validate($this->definition(['fields' => [
            ['name' => 'total', 'type' => 'number', 'table' => 'o', 'column' => 'total'],
            ['name' => 'double_total', 'type' => 'number', 'expression' => 'total * 2'],
        ]]));
        $this->assertSame('total * 2', $ok['fields'][1]['expression']);

        // Syntax error carries the field name in details.
        $e = $this->assertFailsWith(
            $this->definition(['fields' => [
                ['name' => 'total', 'type' => 'number', 'table' => 'o', 'column' => 'total'],
                ['name' => 'bad', 'type' => 'number', 'expression' => 'total +'],
            ]]),
            ErrorCodes::DATASET_INVALID_EXPRESSION,
        );
        $this->assertSame('bad', $e->details['field']);

        // Unknown ref with Levenshtein suggestion.
        $e = $this->assertFailsWith(
            $this->definition(['fields' => [
                ['name' => 'total', 'type' => 'number', 'table' => 'o', 'column' => 'total'],
                ['name' => 'x', 'type' => 'number', 'expression' => 'totall * 2'],
            ]]),
            ErrorCodes::DATASET_UNKNOWN_FIELD,
        );
        $this->assertSame('total', $e->details['suggestion']);

        // Referencing a metric from an expression → pointed message.
        $this->assertFailsWith(
            $this->definition(['fields' => [
                ['name' => 'total', 'type' => 'number', 'table' => 'o', 'column' => 'total'],
                ['name' => 'x', 'type' => 'number', 'expression' => 'revenue * 2'],
            ]]),
            ErrorCodes::DATASET_UNKNOWN_FIELD,
            'is a metric',
        );
    }

    public function test_expression_reference_cycles_and_depth(): void
    {
        // a → b → a cycle.
        $this->assertFailsWith(
            $this->definition(['fields' => [
                ['name' => 'total', 'type' => 'number', 'table' => 'o', 'column' => 'total'],
                ['name' => 'a', 'type' => 'number', 'expression' => 'b + 1'],
                ['name' => 'b', 'type' => 'number', 'expression' => 'a + 1'],
            ]]),
            ErrorCodes::DATASET_INVALID_EXPRESSION,
            'Circular reference',
        );

        // Self-reference.
        $this->assertFailsWith(
            $this->definition(['fields' => [
                ['name' => 'total', 'type' => 'number', 'table' => 'o', 'column' => 'total'],
                ['name' => 'a', 'type' => 'number', 'expression' => 'a + 1'],
            ]]),
            ErrorCodes::DATASET_INVALID_EXPRESSION,
            'Circular reference',
        );

        // Chain of 6 calculated fields exceeds depth 5.
        $chain = [['name' => 'total', 'type' => 'number', 'table' => 'o', 'column' => 'total']];
        $prev = 'total';
        for ($i = 1; $i <= 6; $i++) {
            $chain[] = ['name' => "f$i", 'type' => 'number', 'expression' => "$prev + 1"];
            $prev = "f$i";
        }
        $this->assertFailsWith(
            $this->definition(['fields' => $chain]),
            ErrorCodes::DATASET_INVALID_EXPRESSION,
            'deeper than 5',
        );

        // Depth of exactly 5 is fine.
        array_pop($chain);
        $this->assertIsArray($this->validator->validate($this->definition(['fields' => $chain])));
    }
}
