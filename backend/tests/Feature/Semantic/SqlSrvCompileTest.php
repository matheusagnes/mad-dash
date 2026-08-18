<?php

namespace Tests\Feature\Semantic;

use App\Services\Semantic\DatasetCompiler;
use App\Services\Semantic\DatasetValidator;
use App\Services\Semantic\SqlBuilder;
use App\Services\Widgets\WidgetSpecValidator;
use Tests\TestCase;

/**
 * The sqlsrv COMPILE path: save-time validation and semantic-layer SQL
 * generation for engine `sqlsrv`, none of which needs pdo_sqlsrv installed
 * (the grammar is plain PHP built by the headless connection — the extension
 * is only required to open a socket).
 *
 * Executing the generated SQL against a live server is the opt-in job of
 * DateBucketTest via MD_TEST_SQLSRV_DSN.
 */
class SqlSrvCompileTest extends TestCase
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
                ['name' => 'order_date', 'type' => 'date', 'table' => 'o', 'column' => 'order_date'],
                ['name' => 'status', 'type' => 'string', 'table' => 'o', 'column' => 'status'],
                ['name' => 'total', 'type' => 'number', 'table' => 'o', 'column' => 'total'],
                ['name' => 'country', 'type' => 'string', 'table' => 'c', 'column' => 'country'],
            ],
            'metrics' => [
                ['name' => 'revenue', 'agg' => 'sum', 'field' => 'total'],
            ],
        ];
    }

    public function test_dataset_validation_accepts_engine_sqlsrv(): void
    {
        $normalized = app(DatasetValidator::class)->validate($this->definition(), 'sqlsrv');

        $this->assertSame('o', $normalized['primary']);
        $this->assertCount(1, $normalized['metrics']);
    }

    public function test_grouped_query_compiles_to_bracket_quoted_sql(): void
    {
        $compiled = (new SqlBuilder)->build(
            (new DatasetCompiler)->compile($this->definition()),
            [
                'dimensions' => [['field' => 'country']],
                'metrics' => ['revenue'],
                'filters' => [['field' => 'status', 'op' => '=', 'value' => 'paid']],
            ],
            'sqlsrv',
        );

        // Bracket identifiers prove the SQL Server grammar is the one running.
        $this->assertStringContainsString('[orders] as [o]', $compiled->sql);
        $this->assertStringContainsString('[c].[country]', $compiled->sql);
        $this->assertStringContainsString('sum([o].[total])', $compiled->sql);
        $this->assertSame(['paid'], $compiled->bindings);
    }

    public function test_date_bucket_dimension_compiles_with_the_sqlsrv_fragment(): void
    {
        $compiled = (new SqlBuilder)->build(
            (new DatasetCompiler)->compile($this->definition()),
            [
                'dimensions' => [['field' => 'order_date', 'bucket' => 'month']],
                'metrics' => ['revenue'],
            ],
            'sqlsrv',
        );

        $this->assertStringContainsString(
            'datefromparts(year([o].[order_date]), month([o].[order_date]), 1)',
            $compiled->sql,
        );
    }

    public function test_row_cap_compiles_through_the_sqlsrv_grammar(): void
    {
        $compiled = (new SqlBuilder)->build(
            (new DatasetCompiler)->compile($this->definition()),
            ['dimensions' => [['field' => 'country']], 'metrics' => ['revenue']],
            'sqlsrv',
            null,
            50,
        );

        $this->assertNotSame('', $compiled->sql);
    }

    public function test_widget_spec_validation_accepts_engine_sqlsrv(): void
    {
        // A bracketed identifier is legal SQL Server and must survive the
        // guard's keyword scan (the bracket branch strips it as a name).
        app(WidgetSpecValidator::class)->validate(
            [
                'sql' => 'SELECT [status] AS status, COUNT(*) AS n FROM [orders] GROUP BY [status]',
                'params' => [],
                'map' => ['labelCol' => 'status', 'valueCol' => 'n'],
                'display' => ['type' => 'bar'],
            ],
            'sql',
            'sqlsrv',
            null,
        );

        $this->addToAssertionCount(1);
    }
}
