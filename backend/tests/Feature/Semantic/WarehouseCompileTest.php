<?php

namespace Tests\Feature\Semantic;

use App\Services\Semantic\DatasetCompiler;
use App\Services\Semantic\DatasetValidator;
use App\Services\Semantic\HeadlessConnectionFactory;
use App\Services\Semantic\SqlBuilder;
use App\Services\Widgets\WidgetSpecValidator;
use PHPUnit\Framework\Attributes\DataProvider;
use Tests\TestCase;

/**
 * The COMPILE path for engines `bigquery` and `snowflake`: save-time
 * validation and semantic-layer SQL generation, none of which needs a
 * warehouse or a PDO driver (there IS no driver for either — the grammars are
 * plain PHP built by the headless connections, and the wires are HTTP).
 *
 * Executing the generated SQL against a live warehouse is the opt-in job of
 * BigQueryTransportTest / SnowflakeTransportTest.
 */
class WarehouseCompileTest extends TestCase
{
    private function definition(): array
    {
        return [
            'primary' => 'o',
            'tables' => [
                ['alias' => 'o', 'name' => 'orders'],
                ['alias' => 'c', 'name' => 'customers'],
            ],
            'joins' => [
                ['left' => 'o', 'right' => 'c', 'type' => 'left', 'on' => [['left' => 'customer_id', 'right' => 'id']]],
            ],
            'fields' => [
                ['name' => 'order_date', 'type' => 'datetime', 'table' => 'o', 'column' => 'order_date'],
                ['name' => 'status', 'type' => 'string', 'table' => 'o', 'column' => 'status'],
                ['name' => 'total', 'type' => 'number', 'table' => 'o', 'column' => 'total'],
                ['name' => 'country', 'type' => 'string', 'table' => 'c', 'column' => 'country'],
                ['name' => 'label', 'type' => 'string', 'expression' => "concat(status, '-', country)"],
                ['name' => 'name_len', 'type' => 'number', 'expression' => 'length(country)'],
            ],
            'metrics' => [
                ['name' => 'revenue', 'agg' => 'sum', 'field' => 'total'],
                ['name' => 'buyers', 'agg' => 'countDistinct', 'field' => 'country'],
            ],
        ];
    }

    /** @return array<string, array{string}> */
    public static function engines(): array
    {
        return ['bigquery' => ['bigquery'], 'snowflake' => ['snowflake']];
    }

    #[DataProvider('engines')]
    public function test_dataset_validation_accepts_the_engine(string $engine): void
    {
        $normalized = app(DatasetValidator::class)->validate($this->definition(), $engine);

        $this->assertSame('o', $normalized['primary']);
        $this->assertCount(2, $normalized['metrics']);
    }

    public function test_bigquery_compiles_to_backtick_quoted_sql(): void
    {
        $compiled = (new SqlBuilder)->build(
            (new DatasetCompiler)->compile($this->definition()),
            [
                'dimensions' => [['field' => 'country']],
                'metrics' => ['revenue', 'buyers'],
                'filters' => [['field' => 'status', 'op' => '=', 'value' => 'paid']],
            ],
            'bigquery',
        );

        // Backticks prove the MySQL-derived grammar is the one running; they are
        // also what makes a hyphenated project id legal in an identifier.
        $this->assertStringContainsString('`orders` as `o`', $compiled->sql);
        $this->assertStringContainsString('left join `customers` as `c`', $compiled->sql);
        $this->assertStringContainsString('sum(`o`.`total`)', $compiled->sql);
        $this->assertStringContainsString('count(distinct `c`.`country`)', $compiled->sql);

        // Values stay OUT of the SQL text: the `?` marker only becomes a
        // `@md_p0` reference inside the transport.
        $this->assertStringContainsString('?', $compiled->sql);
        $this->assertSame(['paid'], $compiled->bindings);
    }

    public function test_snowflake_compiles_to_double_quoted_sql_without_folding_case(): void
    {
        $definition = $this->definition();
        // Names come from INFORMATION_SCHEMA, so they are already STORED names.
        $definition['tables'] = [['alias' => 'o', 'name' => 'ORDERS'], ['alias' => 'c', 'name' => 'CUSTOMERS']];
        foreach ($definition['fields'] as $i => $field) {
            if (isset($field['column'])) {
                $definition['fields'][$i]['column'] = strtoupper($field['column']);
            }
        }
        $definition['joins'][0]['on'] = [['left' => 'CUSTOMER_ID', 'right' => 'ID']];

        $compiled = (new SqlBuilder)->build(
            (new DatasetCompiler)->compile($definition),
            [
                'dimensions' => [['field' => 'country']],
                'metrics' => ['revenue'],
                'filters' => [['field' => 'status', 'op' => '=', 'value' => 'paid']],
            ],
            'snowflake',
        );

        $this->assertStringContainsString('"ORDERS" as "o"', $compiled->sql);
        $this->assertStringContainsString('left join "CUSTOMERS" as "c"', $compiled->sql);
        $this->assertStringContainsString('sum("o"."TOTAL")', $compiled->sql);
        // The stored name is emitted VERBATIM — folding it here would break the
        // objects somebody created quoted.
        $this->assertStringNotContainsString('"total"', $compiled->sql);
        $this->assertSame(['paid'], $compiled->bindings);
    }

    public function test_bigquery_date_buckets_compile_with_explicit_date_and_monday_weeks(): void
    {
        foreach ([
            'day' => 'date(`o`.`order_date`)',
            // WEEK(MONDAY), never the bare WEEK — that one starts on Sunday.
            'week' => 'date_trunc(date(`o`.`order_date`), week(monday))',
            'month' => 'date_trunc(date(`o`.`order_date`), month)',
            'quarter' => 'date_trunc(date(`o`.`order_date`), quarter)',
            'year' => 'date_trunc(date(`o`.`order_date`), year)',
        ] as $bucket => $fragment) {
            $compiled = (new SqlBuilder)->build(
                (new DatasetCompiler)->compile($this->definition()),
                ['dimensions' => [['field' => 'order_date', 'bucket' => $bucket]], 'metrics' => ['revenue']],
                'bigquery',
            );

            $this->assertStringContainsString($fragment, $compiled->sql, $bucket);
            // GROUP BY repeats the FULL expression, never the alias.
            $this->assertStringContainsString('group by '.$fragment, $compiled->sql, $bucket);
        }
    }

    public function test_snowflake_weeks_are_computed_not_configured(): void
    {
        $compiled = (new SqlBuilder)->build(
            (new DatasetCompiler)->compile($this->definition()),
            ['dimensions' => [['field' => 'order_date', 'bucket' => 'week']], 'metrics' => ['revenue']],
            'snowflake',
        );

        // DATE_TRUNC('WEEK', …) would depend on the account's WEEK_START; the
        // ISO weekday arithmetic is immune to it.
        $this->assertStringContainsString(
            'dateadd(day, -(dayofweekiso(to_date("o"."order_date")) - 1), to_date("o"."order_date"))',
            $compiled->sql,
        );
        $this->assertStringNotContainsString("date_trunc('week'", $compiled->sql);
    }

    public function test_the_org_timezone_threads_into_the_bucket_sql(): void
    {
        $bigquery = (new SqlBuilder)->build(
            (new DatasetCompiler)->compile($this->definition()),
            ['dimensions' => [['field' => 'order_date', 'bucket' => 'day']], 'metrics' => ['revenue']],
            'bigquery',
            null,
            100,
            [],
            'America/Sao_Paulo',
        );

        $this->assertStringContainsString(
            "date(datetime(timestamp(`o`.`order_date`), 'America/Sao_Paulo'))",
            $bigquery->sql,
        );

        $snowflake = (new SqlBuilder)->build(
            (new DatasetCompiler)->compile($this->definition()),
            ['dimensions' => [['field' => 'order_date', 'bucket' => 'day']], 'metrics' => ['revenue']],
            'snowflake',
            null,
            100,
            [],
            'America/Sao_Paulo',
        );

        $this->assertStringContainsString(
            "to_date(convert_timezone('UTC', 'America/Sao_Paulo', to_timestamp_ntz(\"o\".\"order_date\")))",
            $snowflake->sql,
        );
    }

    #[DataProvider('engines')]
    public function test_the_row_cap_compiles_to_a_trailing_limit(string $engine): void
    {
        $compiled = (new SqlBuilder)->build(
            (new DatasetCompiler)->compile($this->definition()),
            ['dimensions' => [['field' => 'country']], 'metrics' => ['revenue']],
            $engine,
            null,
            50,
        );

        // LIMIT n, not TOP/FETCH — both warehouses speak the LIMIT/OFFSET form.
        $this->assertStringContainsString('limit 51', $compiled->sql);
    }

    public function test_bigquery_has_no_ilike_so_both_directions_compile_to_like(): void
    {
        // The documented divergence: emitting LOWER(col) LIKE LOWER(?) instead
        // would defeat every partition/cluster prune, which on BigQuery is a
        // bill rather than a slow query.
        $dialect = HeadlessConnectionFactory::dialect('bigquery');
        $this->assertSame('like', $dialect->likeOperator(true));
        $this->assertSame('like', $dialect->likeOperator(false));

        // Snowflake DOES have ILIKE, so it behaves like pgsql.
        $snowflake = HeadlessConnectionFactory::dialect('snowflake');
        $this->assertSame('ilike', $snowflake->likeOperator(true));
        $this->assertSame('like', $snowflake->likeOperator(false));
    }

    public function test_safe_divide_uses_the_native_helper_only_where_it_returns_null(): void
    {
        // BigQuery's SAFE_DIVIDE returns NULL on a zero divisor …
        $this->assertSame(
            'safe_divide(a, b)',
            HeadlessConnectionFactory::dialect('bigquery')->safeDivide('a', 'b'),
        );
        // … while Snowflake's DIV0/DIV0NULL return ZERO, so the CASE guard is
        // what keeps "no denominator" meaning "unknown".
        $this->assertSame(
            'case when b = 0 then null else (a / b) end',
            HeadlessConnectionFactory::dialect('snowflake')->safeDivide('a', 'b'),
        );
    }

    #[DataProvider('engines')]
    public function test_expression_fields_compile_with_portable_function_names(string $engine): void
    {
        $compiled = (new SqlBuilder)->build(
            (new DatasetCompiler)->compile($this->definition()),
            ['dimensions' => [['field' => 'label'], ['field' => 'name_len']], 'metrics' => ['revenue']],
            $engine,
        );

        $this->assertStringContainsString('concat(', $compiled->sql);
        // Both warehouses count CHARACTERS in LENGTH(), like pgsql/sqlite —
        // only mysql and clickhouse need the char_length alias.
        $this->assertStringContainsString('length(', $compiled->sql);
        $this->assertStringNotContainsString('char_length(', $compiled->sql);
    }

    public function test_widget_spec_validation_accepts_both_engines(): void
    {
        app(WidgetSpecValidator::class)->validate(
            [
                'sql' => 'SELECT `status` AS status, count(*) AS n FROM `orders` GROUP BY `status`',
                'params' => [],
                'map' => ['labelCol' => 'status', 'valueCol' => 'n'],
                'display' => ['type' => 'bar'],
            ],
            'sql',
            'bigquery',
            null,
        );

        app(WidgetSpecValidator::class)->validate(
            [
                'sql' => 'SELECT "STATUS" AS status, count(*) AS n FROM "ORDERS" GROUP BY "STATUS"',
                'params' => [],
                'map' => ['labelCol' => 'status', 'valueCol' => 'n'],
                'display' => ['type' => 'bar'],
            ],
            'sql',
            'snowflake',
            null,
        );

        $this->addToAssertionCount(2);
    }
}
