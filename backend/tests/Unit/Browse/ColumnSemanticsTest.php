<?php

namespace Tests\Unit\Browse;

use App\Services\Browse\ColumnTypes;
use PHPUnit\Framework\Attributes\DataProvider;
use Tests\TestCase;

/**
 * The PRESENTATION INTENT a generated model infers for a column.
 *
 * This is what stands between a first-run dashboard and `116952.36` on the
 * first KPI a new user ever sees. The rules are deliberately conservative:
 * a wrong guess must cost a thousands separator, never a wrong number and
 * never a currency symbol nobody configured — so every case below is written
 * from the "what would embarrass us" side.
 */
class ColumnSemanticsTest extends TestCase
{
    // --- money ------------------------------------------------------------

    /** @return list<array{string, string}> */
    public static function moneyNames(): array
    {
        return [
            ['total', 'REAL'],
            ['order_total', 'DECIMAL'],
            ['valor_pago', 'NUMERIC'],
            ['revenue', 'DOUBLE'],
            ['unit_price', 'REAL'],
            ['shipping_cost', 'REAL'],
            ['saldo', 'REAL'],
            ['imposto', 'REAL'],
            ['order_tax', 'REAL'],
            ['gmv', 'BIGINT'],
        ];
    }

    #[DataProvider('moneyNames')]
    public function test_money_shaped_names_become_currency(string $name, string $native): void
    {
        $this->assertSame(
            ['semanticType' => 'currency'],
            ColumnTypes::semanticFor($name, 'number', $native),
        );
    }

    public function test_a_money_native_type_wins_over_an_unremarkable_name(): void
    {
        // SQL Server spells the intent in the schema; the column may be
        // called anything at all.
        $this->assertSame(
            ['semanticType' => 'currency'],
            ColumnTypes::semanticFor('opening', 'number', 'MONEY'),
        );
    }

    public function test_the_organizations_currency_rides_along_when_it_has_one(): void
    {
        $this->assertSame(
            ['semanticType' => 'currency', 'formatOptions' => ['currency' => 'BRL']],
            ColumnTypes::semanticFor('total', 'number', 'REAL', [], 'BRL'),
        );
    }

    public function test_a_volume_is_a_measure_but_not_money(): void
    {
        // `qty` ranks as a KPI-worthy measure (measureScore) yet printing
        // "R$ 12" over a box count would be worse than printing nothing.
        $this->assertSame(2, ColumnTypes::measureScore('qty'));
        $this->assertSame(
            ['semanticType' => 'quantity'],
            ColumnTypes::semanticFor('qty', 'number', 'INTEGER', [], 'BRL'),
        );
    }

    // --- ratios -----------------------------------------------------------

    public function test_a_ratio_column_becomes_percent_only_when_the_profile_proves_the_scale(): void
    {
        $this->assertSame(
            ['semanticType' => 'percent'],
            ColumnTypes::semanticFor('conversion_rate', 'number', 'REAL', ['min' => 0.0, 'max' => 0.87]),
        );
    }

    public function test_a_rate_stored_as_0_to_100_is_left_alone(): void
    {
        // Under `percent` Intl multiplies by 100: 42 would render "4.200%".
        $this->assertSame(
            ['semanticType' => 'quantity'],
            ColumnTypes::semanticFor('conversion_rate', 'number', 'REAL', ['min' => 0.0, 'max' => 87.0]),
        );
    }

    public function test_a_rate_with_no_profile_is_left_alone(): void
    {
        // Silence is not evidence: an unprofiled table must not gamble on the
        // scale of a column it has never read. `taxa` also proves the money
        // vocabulary does not swallow it through the English `tax`.
        $this->assertSame(
            ['semanticType' => 'quantity'],
            ColumnTypes::semanticFor('taxa_de_conversao', 'number', 'REAL'),
        );
    }

    public function test_short_money_tokens_do_not_leak_into_ordinary_words(): void
    {
        // `arr` inside `arrival`, `fee` inside `coffee` — a substring match
        // here would print a currency over a count of arrivals.
        foreach (['arrival_count', 'coffee_units', 'taxa'] as $name) {
            $this->assertSame(
                ['semanticType' => 'quantity'],
                ColumnTypes::semanticFor($name, 'number', 'INTEGER'),
                $name,
            );
        }
    }

    public function test_a_ratio_name_outranks_a_money_name_when_the_scale_agrees(): void
    {
        // `discount_rate` matches both vocabularies; a proven 0..1 scale
        // settles it.
        $this->assertSame(
            ['semanticType' => 'percent'],
            ColumnTypes::semanticFor('discount_rate', 'number', 'REAL', ['min' => 0.02, 'max' => 0.5], 'BRL'),
        );
    }

    // --- what gets nothing -------------------------------------------------

    public function test_keys_get_no_intent_at_all(): void
    {
        // Grouping an id into "1.234" is the same mistake as summing it.
        $this->assertSame([], ColumnTypes::semanticFor('customer_id', 'number', 'INTEGER'));
        $this->assertSame([], ColumnTypes::semanticFor('cep', 'number', 'INTEGER'));
        $this->assertSame([], ColumnTypes::semanticFor('total', 'number', 'REAL', [], null, isPrimary: true));
        $this->assertSame([], ColumnTypes::semanticFor('total', 'number', 'REAL', [], null, isForeign: true));
    }

    /** @return list<array{string}> */
    public static function nonNumericTypes(): array
    {
        return [['string'], ['date'], ['datetime'], ['boolean']];
    }

    #[DataProvider('nonNumericTypes')]
    public function test_only_numbers_get_an_intent(string $type): void
    {
        // The textual intents change BEHAVIOUR (`url` makes a cell a link),
        // so they are never guessed from a name.
        $this->assertSame([], ColumnTypes::semanticFor('total_url', $type, 'TEXT'));
    }

    public function test_a_plain_numeric_column_still_gets_grouped(): void
    {
        // `quantity` is what turns 116952 into 116.952 in the reader's locale;
        // it is the difference between a dashboard and a CSV dump.
        $this->assertSame(
            ['semanticType' => 'quantity'],
            ColumnTypes::semanticFor('widgets_shipped', 'number', 'INTEGER'),
        );
    }
}
