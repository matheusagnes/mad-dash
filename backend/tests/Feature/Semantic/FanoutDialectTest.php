<?php

namespace Tests\Feature\Semantic;

use App\Services\Semantic\DatasetCompiler;
use App\Services\Semantic\HeadlessConnectionFactory;
use App\Services\Semantic\SqlBuilder;
use PHPUnit\Framework\Attributes\DataProvider;
use Tests\TestCase;

/**
 * The fan-out-safe shape on every supported engine.
 *
 * ROW_NUMBER over a partition is the one construct the shape needs, and it
 * exists on all five (PostgreSQL 8.4+, MySQL 8.0+, SQLite 3.25+, SQL Server
 * 2005+, ClickHouse 21.x+) — but SQL Server REFUSES a bare
 * `OVER(PARTITION BY …)` for it, so the dialect seam is what makes the shape
 * portable. These are compile-time assertions (no server needed, exactly
 * like SqlSrvCompileTest); the numeric proof runs against real SQLite in
 * FanoutSafeJoinTest.
 */
class FanoutDialectTest extends TestCase
{
    /** orders ─many→ order_items, both keyed. */
    private function definition(): array
    {
        return [
            'primary' => 'o',
            'tables' => [
                ['alias' => 'o', 'name' => 'orders', 'key' => 'id'],
                ['alias' => 'i', 'name' => 'order_items', 'key' => 'id'],
            ],
            'joins' => [
                ['left' => 'o', 'right' => 'i', 'type' => 'left', 'cardinality' => 'many',
                    'on' => [['left' => 'id', 'right' => 'order_id']]],
            ],
            'fields' => [
                ['name' => 'total', 'type' => 'number', 'table' => 'o', 'column' => 'total'],
                ['name' => 'product', 'type' => 'string', 'table' => 'i', 'column' => 'product'],
            ],
            'metrics' => [['name' => 'revenue', 'agg' => 'sum', 'field' => 'total']],
        ];
    }

    /** @return list<array{0: string, 1: string, 2: string}> engine, open, close */
    public static function engines(): array
    {
        return [
            'pgsql' => ['pgsql', '"', '"'],
            'mysql' => ['mysql', '`', '`'],
            'sqlite' => ['sqlite', '"', '"'],
            'sqlsrv' => ['sqlsrv', '[', ']'],
            'clickhouse' => ['clickhouse', '`', '`'],
            'bigquery' => ['bigquery', '`', '`'],
            'snowflake' => ['snowflake', '"', '"'],
        ];
    }

    #[DataProvider('engines')]
    public function test_the_deduplicating_shape_compiles(string $engine, string $open, string $close): void
    {
        $compiled = (new SqlBuilder)->build(
            (new DatasetCompiler)->compile($this->definition(), $engine),
            ['dimensions' => [['field' => 'product']], 'metrics' => ['revenue']],
            $engine,
        );

        $quote = fn (string $name) => $open.$name.$close;
        $fan = $quote(SqlBuilder::FAN_ALIAS);

        // The window, quoted by the engine's own grammar.
        $this->assertStringContainsString(
            'partition by '.$quote('i').'.'.$quote('product').', '.$quote('o').'.'.$quote('id'),
            $compiled->sql,
        );
        // The guard, and the derived table it reads from.
        $this->assertStringContainsString(
            'sum(case when '.$fan.'.'.$quote('__md_rn_0').' = 1 then '.$fan.'.'.$quote('e0').' end)',
            $compiled->sql,
        );
        $this->assertStringContainsString(') as '.$fan, $compiled->sql);
        $this->assertStringContainsString('group by '.$fan.'.'.$quote('d0'), $compiled->sql);
        $this->assertSame([], $compiled->bindings);
        $this->assertTrue($compiled->fanoutSafe);
    }

    public function test_sql_server_orders_the_window_because_it_must(): void
    {
        // Every other engine accepts a bare PARTITION BY; SQL Server raises
        // "The function 'ROW_NUMBER' must have an OVER clause with ORDER BY".
        $sql = (new SqlBuilder)->build(
            (new DatasetCompiler)->compile($this->definition(), 'sqlsrv'),
            ['dimensions' => [['field' => 'product']], 'metrics' => ['revenue']],
            'sqlsrv',
        )->sql;

        $this->assertStringContainsString('order by (select null))', $sql);
    }

    /**
     * The same engines without the quoting pair: a provider must not hand a
     * test more arguments than it accepts, and this one only names a dialect.
     *
     * @return array<string, array{0: string}>
     */
    public static function engineNames(): array
    {
        return array_map(static fn (array $case) => [$case[0]], self::engines());
    }

    #[DataProvider('engineNames')]
    public function test_the_row_number_fragment_is_a_dialect_decision(string $engine): void
    {
        $fragment = HeadlessConnectionFactory::dialect($engine)->rowNumberOver(['a', 'b']);

        $this->assertStringStartsWith('row_number() over (partition by a, b', $fragment);
        $this->assertStringEndsWith(')', $fragment);
    }
}
