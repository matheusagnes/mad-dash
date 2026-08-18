<?php

namespace Tests\Unit\Widgets;

use App\Services\Widgets\SqlColumnFormats;
use PHPUnit\Framework\TestCase;

/**
 * Inferred presentation intent for a kind=sql result.
 *
 * The two halves of the contract are equally load-bearing: a measure MUST get
 * a descriptor (a KPI reading `116952.36` in a pt-BR workspace is the bug this
 * exists for) and a year, an id or a bare row count MUST NOT (turning `2026`
 * into `2.026` would be a worse bug than the one being fixed).
 */
class SqlColumnFormatsTest extends TestCase
{
    private SqlColumnFormats $formats;

    protected function setUp(): void
    {
        $this->formats = new SqlColumnFormats;
    }

    /**
     * @param  list<array{0: string, 1: string}>  $specs
     * @return list<array{name: string, type: string}>
     */
    private function cols(array $specs): array
    {
        return array_map(fn (array $s) => ['name' => $s[0], 'type' => $s[1]], $specs);
    }

    /** @return array<string, mixed>|null */
    private function formatOf(string $name, string $type, array $values, ?string $currency = null): ?array
    {
        $columns = $this->formats->decorate(
            $this->cols([[$name, $type]]),
            array_map(fn ($v) => [$v], $values),
            $currency,
        );

        return $columns[0]['format'] ?? null;
    }

    // --- what MUST be formatted -------------------------------------------

    public function test_a_fractional_value_is_a_measure_whatever_the_column_is_called(): void
    {
        // The shape alone proves it: no year, id or row count has decimals.
        $this->assertSame(['kind' => 'number'], $this->formatOf('resultado', 'number', [1234.5, 99.25]));
    }

    public function test_a_money_name_becomes_a_currency_descriptor(): void
    {
        $this->assertSame(
            ['kind' => 'currency', 'currency' => 'BRL'],
            $this->formatOf('revenue', 'number', [116952.36], 'BRL'),
        );
    }

    public function test_money_without_a_configured_currency_still_groups_the_digits(): void
    {
        // No code invented: the renderer groups but prints no symbol.
        $this->assertSame(['kind' => 'currency'], $this->formatOf('avg_ticket', 'number', [216.58]));
    }

    public function test_an_integer_measure_is_formatted_when_its_name_says_so(): void
    {
        $this->assertNotNull($this->formatOf('quantity', 'number', [12000, 8400]));
    }

    public function test_a_unit_scaled_rate_becomes_a_percent(): void
    {
        $this->assertSame(['kind' => 'percent'], $this->formatOf('conversion_rate', 'number', [0.42, 0.31]));
    }

    public function test_a_rate_stored_as_0_to_100_is_not_multiplied_by_a_hundred(): void
    {
        // No proof of the 0..1 scale → it falls back to a plain quantity.
        $this->assertSame(['kind' => 'number'], $this->formatOf('conversion_rate', 'number', [42.5, 31.2]));
    }

    // --- what MUST NOT be formatted ---------------------------------------

    public function test_a_year_column_is_left_alone(): void
    {
        $this->assertNull($this->formatOf('year', 'number', [2024, 2025, 2026]));
        $this->assertNull($this->formatOf('order_year', 'number', [2026]));
    }

    public function test_a_measure_name_holding_calendar_years_is_still_left_alone(): void
    {
        // `total` is measure vocabulary, but every value sits in the year
        // window and they are all integers — evidence beats vocabulary.
        $this->assertNull($this->formatOf('total', 'number', [2024, 2025, 2026]));
    }

    public function test_identifier_shaped_columns_are_left_alone(): void
    {
        foreach (['id', 'customer_id', 'cpf', 'zip', 'phone'] as $name) {
            $this->assertNull($this->formatOf($name, 'number', [123456789]), $name);
        }
    }

    public function test_a_bare_integer_count_with_a_neutral_name_is_left_alone(): void
    {
        // `paid_orders` is neither money nor measure vocabulary: under-
        // formatting costs a separator, over-formatting prints a lie.
        $this->assertNull($this->formatOf('paid_orders', 'number', [540]));
    }

    public function test_non_numeric_columns_are_never_decorated(): void
    {
        $this->assertNull($this->formatOf('country', 'string', ['BR']));
        $this->assertNull($this->formatOf('created_at', 'datetime', ['2026-01-01']));
    }

    public function test_a_column_with_no_values_gets_nothing(): void
    {
        $this->assertNull($this->formatOf('revenue', 'number', []));
        $this->assertNull($this->formatOf('revenue', 'number', [null, null]));
    }

    // --- the wiring rules -------------------------------------------------

    public function test_an_existing_descriptor_is_never_overwritten(): void
    {
        $explicit = ['kind' => 'percent'];
        $columns = $this->formats->decorate(
            [['name' => 'revenue', 'type' => 'number', 'format' => $explicit]],
            [[1234.5]],
        );

        $this->assertSame($explicit, $columns[0]['format']);
    }

    public function test_every_column_is_judged_independently(): void
    {
        $columns = $this->formats->decorate(
            $this->cols([['year', 'number'], ['revenue', 'number'], ['orders', 'number']]),
            [[2026, 116952.36, 540], [2025, 90210.10, 402]],
            'BRL',
        );

        $this->assertArrayNotHasKey('format', $columns[0]);
        $this->assertSame(['kind' => 'currency', 'currency' => 'BRL'], $columns[1]['format']);
        $this->assertArrayNotHasKey('format', $columns[2]);
    }

    public function test_rows_and_column_names_are_never_mutated(): void
    {
        $rows = [[1234.5]];
        $columns = $this->formats->decorate($this->cols([['revenue', 'number']]), $rows);

        $this->assertSame([[1234.5]], $rows);
        $this->assertSame('revenue', $columns[0]['name']);
        $this->assertSame('number', $columns[0]['type']);
    }
}
