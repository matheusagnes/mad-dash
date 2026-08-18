<?php

namespace Tests\Unit\Semantic;

use App\Exceptions\ApiException;
use App\Services\Semantic\DatasetValidator;
use App\Services\Semantic\SemanticFormat;
use App\Support\ErrorCodes;
use PHPUnit\Framework\TestCase;

/**
 * Semantic column types: the `semanticType` / `formatOptions` pair on a
 * dataset field, its validation rules (enum, TYPE PAIRING, unknown options)
 * and the format descriptor SemanticFormat derives from it — including the
 * metric inheritance rule (counts are quantities, whatever they count).
 */
class SemanticTypeTest extends TestCase
{
    private DatasetValidator $validator;

    protected function setUp(): void
    {
        $this->validator = new DatasetValidator;
    }

    /** A definition whose two fields are one number and one string. */
    private function definition(array $fieldOverrides = [], array $metrics = []): array
    {
        return [
            'primary' => 'o',
            'tables' => [['alias' => 'o', 'name' => 'orders']],
            'joins' => [],
            'fields' => [
                array_merge(
                    ['name' => 'total', 'type' => 'number', 'table' => 'o', 'column' => 'total'],
                    $fieldOverrides['total'] ?? [],
                ),
                array_merge(
                    ['name' => 'contact', 'type' => 'string', 'table' => 'o', 'column' => 'contact'],
                    $fieldOverrides['contact'] ?? [],
                ),
            ],
            'metrics' => $metrics,
        ];
    }

    private function assertRejects(array $definition, string $messagePart): ApiException
    {
        try {
            $this->validator->validate($definition);
            $this->fail("Expected rejection ($messagePart)");
        } catch (ApiException $e) {
            $this->assertSame(ErrorCodes::VALIDATION_FAILED, $e->errorCode);
            $this->assertSame(422, $e->status);
            $this->assertStringContainsString($messagePart, $e->getMessage());

            return $e;
        }
    }

    // --- validation: accepted pairings ------------------------------------

    public function test_accepts_numeric_semantic_types_on_a_number_field(): void
    {
        foreach (['currency', 'percent', 'quantity'] as $semanticType) {
            $normalized = $this->validator->validate(
                $this->definition(['total' => ['semanticType' => $semanticType]]),
            );

            $this->assertSame($semanticType, $normalized['fields'][0]['semanticType'], $semanticType);
        }
    }

    public function test_accepts_textual_semantic_types_on_a_string_field(): void
    {
        foreach (['country', 'url', 'email', 'identifier'] as $semanticType) {
            $normalized = $this->validator->validate(
                $this->definition(['contact' => ['semanticType' => $semanticType]]),
            );

            $this->assertSame($semanticType, $normalized['fields'][1]['semanticType'], $semanticType);
        }
    }

    public function test_normalization_round_trips_semantics_unchanged(): void
    {
        $definition = $this->definition([
            'total' => [
                'semanticType' => 'currency',
                'formatOptions' => ['currency' => 'BRL', 'decimals' => 2, 'compact' => true],
            ],
            'contact' => ['semanticType' => 'email'],
        ]);

        $once = $this->validator->validate($definition);
        // Feeding a normalized definition back in is exactly what
        // DatasetCompiler does on every render (defense in depth).
        $twice = $this->validator->validate($once);

        $this->assertSame($once, $twice);
        $this->assertSame([
            'name' => 'total',
            'label' => 'total',
            'type' => 'number',
            'semanticType' => 'currency',
            'formatOptions' => ['currency' => 'BRL', 'decimals' => 2, 'compact' => true],
            'table' => 'o',
            'column' => 'total',
        ], $once['fields'][0]);
    }

    public function test_a_field_without_semantics_stays_byte_identical(): void
    {
        $normalized = $this->validator->validate($this->definition());

        $this->assertArrayNotHasKey('semanticType', $normalized['fields'][0]);
        $this->assertArrayNotHasKey('formatOptions', $normalized['fields'][0]);
    }

    // --- validation: rejected pairings ------------------------------------

    public function test_rejects_a_numeric_semantic_type_on_a_string_field(): void
    {
        $e = $this->assertRejects(
            $this->definition(['contact' => ['semanticType' => 'currency']]),
            'requires a number field',
        );

        $this->assertSame('contact', $e->details['field']);
        $this->assertSame('currency', $e->details['semanticType']);
    }

    public function test_rejects_a_textual_semantic_type_on_a_number_field(): void
    {
        $this->assertRejects(
            $this->definition(['total' => ['semanticType' => 'email']]),
            'requires a string field',
        );
    }

    public function test_rejects_a_semantic_type_on_a_date_field(): void
    {
        // date/datetime/boolean take no semantic type at all — neither branch.
        $definition = $this->definition();
        $definition['fields'][] = [
            'name' => 'placed_at', 'type' => 'date', 'table' => 'o', 'column' => 'placed_at',
            'semanticType' => 'quantity',
        ];

        $this->assertRejects($definition, 'requires a number field');
    }

    public function test_rejects_an_unknown_semantic_type(): void
    {
        $this->assertRejects(
            $this->definition(['total' => ['semanticType' => 'bitcoin']]),
            'semanticType must be one of',
        );
    }

    public function test_rejects_unknown_format_option_keys(): void
    {
        $e = $this->assertRejects(
            $this->definition(['total' => [
                'semanticType' => 'currency',
                'formatOptions' => ['currency' => 'BRL', 'prefix' => 'R$'],
            ]]),
            'unknown keys',
        );

        $this->assertSame(['prefix'], $e->details['unknown']);
    }

    public function test_rejects_an_unknown_currency_code(): void
    {
        $this->assertRejects(
            $this->definition(['total' => [
                'semanticType' => 'currency',
                'formatOptions' => ['currency' => 'XPT'],
            ]]),
            'currency must be one of',
        );
    }

    public function test_rejects_a_currency_option_without_the_currency_intent(): void
    {
        $this->assertRejects(
            $this->definition(['total' => [
                'semanticType' => 'percent',
                'formatOptions' => ['currency' => 'BRL'],
            ]]),
            'requires semanticType "currency"',
        );
    }

    public function test_rejects_out_of_range_decimals(): void
    {
        foreach ([-1, 7, 2.5, '2'] as $decimals) {
            $this->assertRejects(
                $this->definition(['total' => [
                    'semanticType' => 'quantity',
                    'formatOptions' => ['decimals' => $decimals],
                ]]),
                'decimals must be an integer between 0 and 6',
            );
        }
    }

    public function test_rejects_a_non_boolean_compact(): void
    {
        $this->assertRejects(
            $this->definition(['total' => [
                'semanticType' => 'quantity',
                'formatOptions' => ['compact' => 'yes'],
            ]]),
            'compact must be a boolean',
        );
    }

    public function test_rejects_format_options_on_a_textual_intent(): void
    {
        $this->assertRejects(
            $this->definition(['contact' => [
                'semanticType' => 'email',
                'formatOptions' => ['decimals' => 2],
            ]]),
            'does not apply to semanticType "email"',
        );
    }

    public function test_rejects_format_options_without_a_semantic_type(): void
    {
        $this->assertRejects(
            $this->definition(['total' => ['formatOptions' => ['decimals' => 2]]]),
            'formatOptions requires a semanticType',
        );
    }

    public function test_semantics_are_allowed_on_calculated_fields(): void
    {
        $definition = $this->definition();
        $definition['fields'][] = [
            'name' => 'margin', 'type' => 'number', 'expression' => 'total * 0.3',
            'semanticType' => 'currency', 'formatOptions' => ['currency' => 'USD'],
        ];

        $normalized = $this->validator->validate($definition);

        $this->assertSame('currency', $normalized['fields'][2]['semanticType']);
        $this->assertSame(['currency' => 'USD'], $normalized['fields'][2]['formatOptions']);
    }

    // --- SemanticFormat: descriptors --------------------------------------

    public function test_field_descriptor_maps_intent_to_kind(): void
    {
        $this->assertSame(
            ['kind' => 'currency', 'currency' => 'BRL', 'decimals' => 2],
            SemanticFormat::forField([
                'semanticType' => 'currency',
                'formatOptions' => ['currency' => 'BRL', 'decimals' => 2],
            ]),
        );

        $this->assertSame(['kind' => 'percent'], SemanticFormat::forField(['semanticType' => 'percent']));
        // `quantity` is simply a formatted number to a renderer.
        $this->assertSame(['kind' => 'number'], SemanticFormat::forField(['semanticType' => 'quantity']));
        $this->assertSame(['kind' => 'url'], SemanticFormat::forField(['semanticType' => 'url']));
        $this->assertSame(['kind' => 'email'], SemanticFormat::forField(['semanticType' => 'email']));
    }

    public function test_reserved_intents_emit_no_descriptor(): void
    {
        // country is reserved for maps, identifier changes nothing today —
        // emitting a hint no renderer honours would be payload weight.
        $this->assertNull(SemanticFormat::forField(['semanticType' => 'country']));
        $this->assertNull(SemanticFormat::forField(['semanticType' => 'identifier']));
        $this->assertNull(SemanticFormat::forField(['type' => 'number']));
    }

    public function test_value_metrics_inherit_the_base_fields_intent(): void
    {
        $field = ['semanticType' => 'currency', 'formatOptions' => ['currency' => 'BRL']];

        foreach (['sum', 'avg', 'min', 'max'] as $agg) {
            $this->assertSame(
                ['kind' => 'currency', 'currency' => 'BRL'],
                SemanticFormat::forMetric(['agg' => $agg, 'field' => 'total'], $field),
                $agg,
            );
        }
    }

    public function test_counting_metrics_become_quantities_whatever_they_count(): void
    {
        $currency = ['semanticType' => 'currency', 'formatOptions' => ['currency' => 'BRL']];

        // A count of money columns is a number of ROWS — inheriting BRL here
        // would render "R$ 42" for "42 orders".
        foreach (['count', 'countDistinct'] as $agg) {
            $this->assertSame(
                ['kind' => 'number'],
                SemanticFormat::forMetric(['agg' => $agg, 'field' => 'total'], $currency),
                $agg,
            );
        }

        // count(*) has no base field at all.
        $this->assertSame(['kind' => 'number'], SemanticFormat::forMetric(['agg' => 'count', 'field' => '*'], null));
    }

    public function test_a_metric_over_a_plain_field_has_no_descriptor(): void
    {
        $this->assertNull(SemanticFormat::forMetric(['agg' => 'sum', 'field' => 'total'], ['type' => 'number']));
        $this->assertNull(SemanticFormat::forMetric(['agg' => 'avg', 'field' => 'total'], null));
    }
}
