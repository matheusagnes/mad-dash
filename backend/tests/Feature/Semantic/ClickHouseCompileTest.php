<?php

namespace Tests\Feature\Semantic;

use App\Exceptions\ApiException;
use App\Services\Semantic\DatasetCompiler;
use App\Services\Semantic\DatasetValidator;
use App\Services\Semantic\SqlBuilder;
use App\Services\Widgets\WidgetSpecValidator;
use Tests\TestCase;

/**
 * The clickhouse COMPILE path: save-time validation and semantic-layer SQL
 * generation for engine `clickhouse`, none of which needs a server or a PDO
 * driver (there IS no ClickHouse PDO driver — the grammar is plain PHP built
 * by the headless connection, and the wire is HTTP).
 *
 * Executing the generated SQL against a live server is the opt-in job of
 * ClickHouseTransportTest via MD_TEST_CLICKHOUSE_URL.
 */
class ClickHouseCompileTest extends TestCase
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

    public function test_dataset_validation_accepts_engine_clickhouse(): void
    {
        $normalized = app(DatasetValidator::class)->validate($this->definition(), 'clickhouse');

        $this->assertSame('o', $normalized['primary']);
        $this->assertCount(2, $normalized['metrics']);
    }

    public function test_grouped_query_compiles_to_backtick_quoted_sql(): void
    {
        $compiled = (new SqlBuilder)->build(
            (new DatasetCompiler)->compile($this->definition()),
            [
                'dimensions' => [['field' => 'country']],
                'metrics' => ['revenue', 'buyers'],
                'filters' => [['field' => 'status', 'op' => '=', 'value' => 'paid']],
            ],
            'clickhouse',
        );

        // Backticks prove the MySQL-derived grammar is the one running; SQL
        // Server would emit brackets and pgsql/sqlite double quotes.
        $this->assertStringContainsString('`orders` as `o`', $compiled->sql);
        $this->assertStringContainsString('left join `customers` as `c`', $compiled->sql);
        $this->assertStringContainsString('`c`.`country`', $compiled->sql);
        $this->assertStringContainsString('sum(`o`.`total`)', $compiled->sql);
        $this->assertStringContainsString('count(distinct `c`.`country`)', $compiled->sql);

        // Values stay OUT of the SQL text on this engine too — the `?` marker
        // only becomes a `{md_p0:String}` reference inside the transport.
        $this->assertStringContainsString('?', $compiled->sql);
        $this->assertSame(['paid'], $compiled->bindings);
    }

    public function test_date_bucket_dimension_compiles_with_the_clickhouse_fragment(): void
    {
        foreach ([
            'day' => 'toDate(`o`.`order_date`)',
            'week' => 'toStartOfWeek(`o`.`order_date`, 1)',
            'month' => 'toStartOfMonth(`o`.`order_date`)',
            'quarter' => 'toStartOfQuarter(`o`.`order_date`)',
            'year' => 'toStartOfYear(`o`.`order_date`)',
        ] as $bucket => $fragment) {
            $compiled = (new SqlBuilder)->build(
                (new DatasetCompiler)->compile($this->definition()),
                ['dimensions' => [['field' => 'order_date', 'bucket' => $bucket]], 'metrics' => ['revenue']],
                'clickhouse',
            );

            $this->assertStringContainsString($fragment, $compiled->sql, $bucket);
            // GROUP BY repeats the FULL expression, never the alias.
            $this->assertStringContainsString('group by '.$fragment, $compiled->sql, $bucket);
        }
    }

    public function test_the_org_timezone_threads_into_the_bucket_sql(): void
    {
        $compiled = (new SqlBuilder)->build(
            (new DatasetCompiler)->compile($this->definition()),
            ['dimensions' => [['field' => 'order_date', 'bucket' => 'day']], 'metrics' => ['revenue']],
            'clickhouse',
            null,
            100,
            [],
            'America/Sao_Paulo',
        );

        $this->assertStringContainsString(
            "toDate(toTimeZone(toDateTime(`o`.`order_date`, 'UTC'), 'America/Sao_Paulo'))",
            $compiled->sql,
        );
    }

    public function test_expression_fields_compile_with_the_clickhouse_function_names(): void
    {
        $compiled = (new SqlBuilder)->build(
            (new DatasetCompiler)->compile($this->definition()),
            ['dimensions' => [['field' => 'label'], ['field' => 'name_len']], 'metrics' => ['revenue']],
            'clickhouse',
        );

        $this->assertStringContainsString('concat(`o`.`status`, ?, `c`.`country`)', $compiled->sql);
        // ClickHouse length() counts BYTES like mysql's; char_length is the
        // documented alias of lengthUTF8, so it is the portable choice.
        $this->assertStringContainsString('char_length(`c`.`country`)', $compiled->sql);
        // …and the byte-counting bare length() is never emitted.
        $this->assertDoesNotMatchRegularExpression('/(?<!char_)length\(/', $compiled->sql);
    }

    public function test_row_cap_compiles_to_a_trailing_limit(): void
    {
        $compiled = (new SqlBuilder)->build(
            (new DatasetCompiler)->compile($this->definition()),
            ['dimensions' => [['field' => 'country']], 'metrics' => ['revenue']],
            'clickhouse',
            null,
            50,
        );

        // LIMIT, not TOP/FETCH — the whole reason the grammar derives from the
        // MySQL one rather than the SQL Server one.
        $this->assertStringContainsString('limit 51', $compiled->sql);
    }

    public function test_widget_spec_validation_accepts_engine_clickhouse(): void
    {
        app(WidgetSpecValidator::class)->validate(
            [
                'sql' => 'SELECT `status` AS status, count(*) AS n FROM `orders` GROUP BY `status`',
                'params' => [],
                'map' => ['labelCol' => 'status', 'valueCol' => 'n'],
                'display' => ['type' => 'bar'],
            ],
            'sql',
            'clickhouse',
            null,
        );

        $this->addToAssertionCount(1);
    }

    public function test_widget_spec_validation_refuses_a_format_trailer(): void
    {
        // The response format is fixed by the transport's URL settings; a
        // FORMAT clause would override it and hand back bytes the JSONCompact
        // parser cannot read.
        $this->expectException(ApiException::class);
        $this->expectExceptionMessage('FORMAT CSV');

        app(WidgetSpecValidator::class)->validate(
            [
                'sql' => 'SELECT status, count(*) AS n FROM orders GROUP BY status FORMAT CSV',
                'params' => [],
                'map' => ['labelCol' => 'status', 'valueCol' => 'n'],
                'display' => ['type' => 'bar'],
            ],
            'sql',
            'clickhouse',
            null,
        );
    }
}
