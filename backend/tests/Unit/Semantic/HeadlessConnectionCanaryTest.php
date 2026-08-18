<?php

namespace Tests\Unit\Semantic;

use App\Services\Semantic\Dialects\ClickHouseDialect;
use App\Services\Semantic\Dialects\MysqlDialect;
use App\Services\Semantic\Dialects\PgsqlDialect;
use App\Services\Semantic\Dialects\SqliteDialect;
use App\Services\Semantic\Dialects\SqlSrvDialect;
use App\Services\Semantic\HeadlessClickHouseConnection;
use App\Services\Semantic\HeadlessConnectionFactory;
use App\Services\Semantic\HeadlessMySqlConnection;
use App\Services\Semantic\HeadlessPostgresConnection;
use App\Services\Semantic\HeadlessSQLiteConnection;
use App\Services\Semantic\HeadlessSqlServerConnection;
use Illuminate\Database\Query\Builder;
use InvalidArgumentException;
use LogicException;
use PHPUnit\Framework\TestCase;

/**
 * Canary: a fixed builder query must compile to a byte-identical SQL string
 * per dialect. If a framework upgrade changes grammar output, this fails
 * loudly here instead of silently altering every semantic-layer query.
 */
class HeadlessConnectionCanaryTest extends TestCase
{
    private function canaryQuery(string $engine): Builder
    {
        return HeadlessConnectionFactory::for($engine)
            ->query()
            ->from('orders as o')
            ->selectRaw('count(*) as n')
            ->where('o.status', 'paid')
            ->groupBy('o.country');
    }

    public function test_fixed_query_compiles_to_fixed_sql_per_dialect(): void
    {
        $expected = [
            'sqlite' => 'select count(*) as n from "orders" as "o" where "o"."status" = ? group by "o"."country"',
            'pgsql' => 'select count(*) as n from "orders" as "o" where "o"."status" = ? group by "o"."country"',
            'mysql' => 'select count(*) as n from `orders` as `o` where `o`.`status` = ? group by `o`.`country`',
            'sqlsrv' => 'select count(*) as n from [orders] as [o] where [o].[status] = ? group by [o].[country]',
            // ClickHouse borrows the mysql grammar: same backticks, same clause order.
            'clickhouse' => 'select count(*) as n from `orders` as `o` where `o`.`status` = ? group by `o`.`country`',
            // BigQuery borrows the mysql grammar too — GoogleSQL quotes with
            // backticks, which is also what makes a hyphenated project id
            // legal in an identifier position.
            'bigquery' => 'select count(*) as n from `orders` as `o` where `o`.`status` = ? group by `o`.`country`',
            // Snowflake borrows the pgsql grammar: double quotes, and NO case
            // folding here — the names it receives are already the stored ones.
            'snowflake' => 'select count(*) as n from "orders" as "o" where "o"."status" = ? group by "o"."country"',
        ];

        foreach ($expected as $engine => $sql) {
            $query = $this->canaryQuery($engine);
            $this->assertSame($sql, $query->toSql(), $engine);
            $this->assertSame(['paid'], $query->getBindings(), $engine);
        }
    }

    public function test_execution_entry_points_throw(): void
    {
        foreach (['sqlite', 'pgsql', 'mysql', 'sqlsrv', 'clickhouse', 'bigquery', 'snowflake'] as $engine) {
            $connection = HeadlessConnectionFactory::for($engine);

            foreach (['select', 'selectOne', 'statement', 'affectingStatement', 'insert', 'update', 'delete', 'unprepared'] as $method) {
                try {
                    $connection->{$method}('select 1');
                    $this->fail("$engine::$method should throw");
                } catch (LogicException $e) {
                    $this->assertSame('headless connection cannot execute', $e->getMessage());
                }
            }

            // The PDO closure itself throws too (second layer, fail-closed).
            try {
                $connection->getPdo();
                $this->fail("$engine::getPdo should throw");
            } catch (LogicException $e) {
                $this->assertSame('headless connection cannot execute', $e->getMessage());
            }
        }
    }

    public function test_builder_get_throws_instead_of_executing(): void
    {
        $this->expectException(LogicException::class);
        $this->canaryQuery('sqlite')->get();
    }

    public function test_server_version_is_answered_from_the_injected_string(): void
    {
        $this->assertSame('8.0.36', HeadlessConnectionFactory::for('mysql', '8.0.36')->getServerVersion());
        $this->assertSame('16.2', HeadlessConnectionFactory::for('pgsql', '16.2')->getServerVersion());
        $this->assertSame('3.41.0', HeadlessConnectionFactory::for('sqlite', '3.41.0')->getServerVersion());
        $this->assertSame('16.0.1000', HeadlessConnectionFactory::for('sqlsrv', '16.0.1000')->getServerVersion());
        $this->assertSame('24.8.4.13', HeadlessConnectionFactory::for('clickhouse', '24.8.4.13')->getServerVersion());

        // Defaults exist so version-dependent grammar paths never touch PDO.
        $this->assertNotSame('', HeadlessConnectionFactory::for('mysql')->getServerVersion());

        // MariaDB detection comes from the string, not from PDO.
        $maria = HeadlessConnectionFactory::for('mysql', '5.5.5-10.11.6-MariaDB');
        $this->assertInstanceOf(HeadlessMySqlConnection::class, $maria);
        $this->assertTrue($maria->isMaria());
        $this->assertSame('10.11.6', $maria->getServerVersion());
        $this->assertFalse(HeadlessConnectionFactory::for('mysql', '8.0.36')->isMaria());
    }

    public function test_group_limit_paths_stay_headless(): void
    {
        // MySqlGrammar::useLegacyGroupLimit() and SQLiteGrammar's group limit
        // both consult getServerVersion(); with the injected version this
        // must compile without touching PDO.
        foreach (['mysql', 'sqlite'] as $engine) {
            $sql = HeadlessConnectionFactory::for($engine)
                ->query()
                ->from('orders')
                ->groupLimit(3, 'country')
                ->toSql();
            $this->assertNotSame('', $sql, $engine);
        }
    }

    public function test_factory_maps_engines_and_memoizes(): void
    {
        $this->assertInstanceOf(HeadlessMySqlConnection::class, HeadlessConnectionFactory::for('mysql'));
        $this->assertInstanceOf(HeadlessPostgresConnection::class, HeadlessConnectionFactory::for('pgsql'));
        $this->assertInstanceOf(HeadlessSQLiteConnection::class, HeadlessConnectionFactory::for('sqlite'));
        $this->assertInstanceOf(HeadlessSqlServerConnection::class, HeadlessConnectionFactory::for('sqlsrv'));
        $this->assertInstanceOf(HeadlessClickHouseConnection::class, HeadlessConnectionFactory::for('clickhouse'));

        $this->assertSame(
            HeadlessConnectionFactory::for('pgsql', '16.0'),
            HeadlessConnectionFactory::for('pgsql', '16.0'),
            'same engine+version memoizes',
        );
        $this->assertNotSame(
            HeadlessConnectionFactory::for('pgsql', '15.0'),
            HeadlessConnectionFactory::for('pgsql', '16.0'),
            'different versions are distinct connections',
        );

        $this->expectException(InvalidArgumentException::class);
        HeadlessConnectionFactory::for('mssql');
    }

    public function test_dialect_factory_maps_engines(): void
    {
        $this->assertInstanceOf(MysqlDialect::class, HeadlessConnectionFactory::dialect('mysql'));
        $this->assertInstanceOf(PgsqlDialect::class, HeadlessConnectionFactory::dialect('pgsql'));
        $this->assertInstanceOf(SqliteDialect::class, HeadlessConnectionFactory::dialect('sqlite'));
        $this->assertInstanceOf(SqlSrvDialect::class, HeadlessConnectionFactory::dialect('sqlsrv'));
        $this->assertInstanceOf(ClickHouseDialect::class, HeadlessConnectionFactory::dialect('clickhouse'));
        $this->assertSame('mysql', HeadlessConnectionFactory::dialect('mysql')->name());

        $this->expectException(InvalidArgumentException::class);
        HeadlessConnectionFactory::dialect('oracle');
    }
}
