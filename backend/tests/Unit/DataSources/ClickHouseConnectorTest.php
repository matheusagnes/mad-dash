<?php

namespace Tests\Unit\DataSources;

use App\Services\DatabaseManager\ClickHouseIntrospectionSql;
use App\Services\DatabaseManager\ClickHouseTypeMap;
use App\Services\DatabaseManager\Transport\ClickHouseEndpoint;
use App\Services\DataSources\DataSourceWriter;
use App\Services\Semantic\Dialects\ClickHouseDialect;
use App\Services\Semantic\HeadlessClickHouseConnection;
use App\Services\Semantic\HeadlessConnectionFactory;
use PHPUnit\Framework\Attributes\DataProvider;
use PHPUnit\Framework\TestCase;

/**
 * The ClickHouse connector, compile-level only: endpoint mapping, introspection
 * statements, type mapping and the headless grammar. Nothing here opens a
 * socket — and unlike the four PDO engines there is no extension to install
 * either, because ClickHouse is reached over HTTP.
 *
 * The HTTP wire itself is covered by ClickHouseTransportTest (Http::fake), and
 * running against a real server is opt-in through MD_TEST_CLICKHOUSE_URL.
 */
class ClickHouseConnectorTest extends TestCase
{
    // ── engine whitelist ──────────────────────────────────────────────────

    public function test_clickhouse_is_an_accepted_engine(): void
    {
        $this->assertContains('clickhouse', DataSourceWriter::ENGINES);
        // The four previous engines must keep working.
        foreach (['mysql', 'pgsql', 'sqlite', 'sqlsrv'] as $engine) {
            $this->assertContains($engine, DataSourceWriter::ENGINES);
        }
    }

    // ── endpoint mapping ──────────────────────────────────────────────────

    public function test_endpoint_defaults_to_plain_http_on_8123(): void
    {
        $this->assertSame('http://ch.example.com:8123/', ClickHouseEndpoint::url('ch.example.com', 8123));
        $this->assertSame('http://ch.example.com:8123/', ClickHouseEndpoint::url('ch.example.com', null));
        $this->assertSame(8123, ClickHouseEndpoint::DEFAULT_PORT);
    }

    public function test_secure_option_selects_https_and_the_8443_default_port(): void
    {
        $this->assertSame(
            'https://ch.example.com:8443/',
            ClickHouseEndpoint::url('ch.example.com', null, ['secure' => true]),
        );
        // An explicit port always wins over the scheme default.
        $this->assertSame(
            'https://ch.example.com:9440/',
            ClickHouseEndpoint::url('ch.example.com', 9440, ['secure' => true]),
        );
        $this->assertSame(8443, ClickHouseEndpoint::DEFAULT_SECURE_PORT);
    }

    public function test_secure_option_accepts_the_string_spellings_and_falls_back_safely(): void
    {
        $this->assertTrue(ClickHouseEndpoint::isSecure(['secure' => '1']));
        $this->assertTrue(ClickHouseEndpoint::isSecure(['secure' => 'true']));
        $this->assertFalse(ClickHouseEndpoint::isSecure(['secure' => 'false']));
        // Unparseable / absent → plain http, the conservative default.
        $this->assertFalse(ClickHouseEndpoint::isSecure(['secure' => 'maybe']));
        $this->assertFalse(ClickHouseEndpoint::isSecure([]));
    }

    public function test_tunnelled_endpoint_targets_the_local_forward_over_plain_http(): void
    {
        // A certificate issued for the real host could never match 127.0.0.1;
        // the SSH hop IS the transport security here.
        $this->assertSame('http://127.0.0.1:54321/', ClickHouseEndpoint::tunnelUrl(54321));
    }

    // ── introspection SQL ─────────────────────────────────────────────────

    public function test_introspection_statements_scope_to_the_bound_database(): void
    {
        foreach ([
            ClickHouseIntrospectionSql::tables(),
            ClickHouseIntrospectionSql::columns(),
            ClickHouseIntrospectionSql::tableColumns(),
        ] as $sql) {
            $this->assertStringContainsString('database = :db', $sql);
            // Nothing is interpolated: the scope always travels as a binding.
            $this->assertStringNotContainsString("'", $sql);
        }
    }

    public function test_table_listing_reads_system_tables_with_the_cheap_row_counter(): void
    {
        $this->assertSame(
            'SELECT name, engine, total_rows FROM system.tables WHERE database = :db ORDER BY name',
            $this->normalize(ClickHouseIntrospectionSql::tables()),
        );
    }

    public function test_column_listing_reads_every_column_of_the_database_in_one_statement(): void
    {
        $this->assertSame(
            'SELECT table, name, type, is_in_primary_key FROM system.columns '
            .'WHERE database = :db ORDER BY table, position',
            $this->normalize(ClickHouseIntrospectionSql::columns()),
        );
    }

    public function test_single_table_columns_bind_the_table_name_and_keep_declaration_order(): void
    {
        $this->assertSame(
            'SELECT table, name, type, is_in_primary_key FROM system.columns '
            .'WHERE database = :db AND table = :t ORDER BY position',
            $this->normalize(ClickHouseIntrospectionSql::tableColumns()),
        );
    }

    // ── type mapping ──────────────────────────────────────────────────────

    /**
     * The mapping table, exhaustively. ClickHouse type names are an algebra,
     * not an enum — the wrappers matter as much as the heads.
     *
     * @return array<string, array{string, string}>
     */
    public static function typeProvider(): array
    {
        return [
            'String' => ['String', 'string'],
            'FixedString' => ['FixedString(16)', 'string'],
            'LowCardinality(String)' => ['LowCardinality(String)', 'string'],
            'Nullable(String)' => ['Nullable(String)', 'string'],
            'nested wrappers' => ['LowCardinality(Nullable(String))', 'string'],
            'UUID' => ['UUID', 'string'],
            'Enum8' => ["Enum8('a' = 1, 'b' = 2)", 'string'],
            'IPv4' => ['IPv4', 'string'],
            'Array' => ['Array(UInt8)', 'string'],
            'Map' => ['Map(String, UInt64)', 'string'],
            'Tuple' => ['Tuple(UInt8, String)', 'string'],

            'Int8' => ['Int8', 'number'],
            'Int64' => ['Int64', 'number'],
            'UInt64' => ['UInt64', 'number'],
            'Nullable(Int32)' => ['Nullable(Int32)', 'number'],
            'Float32' => ['Float32', 'number'],
            'Float64' => ['Float64', 'number'],
            'Decimal' => ['Decimal(10, 2)', 'number'],
            'Decimal64' => ['Decimal64(4)', 'number'],

            'Date' => ['Date', 'date'],
            'Date32' => ['Date32', 'date'],
            'DateTime' => ['DateTime', 'datetime'],
            'DateTime with zone' => ["DateTime('Europe/Lisbon')", 'datetime'],
            'DateTime64' => ['DateTime64(3)', 'datetime'],
            'Nullable(DateTime64)' => ["Nullable(DateTime64(3, 'UTC'))", 'datetime'],

            'Bool' => ['Bool', 'boolean'],
            'Nullable(Bool)' => ['Nullable(Bool)', 'boolean'],

            'JSON' => ['JSON', 'json'],
        ];
    }

    #[DataProvider('typeProvider')]
    public function test_clickhouse_types_map_onto_the_normalized_vocabulary(string $chType, string $expected): void
    {
        $this->assertSame($expected, ClickHouseTypeMap::normalize($chType), $chType);
    }

    public function test_unknown_types_are_not_claimed_so_other_drivers_keep_their_path(): void
    {
        // normalize() returning null is what lets ResultNormalizer run this
        // parser for EVERY driver: a native type it does not recognize keeps
        // falling through to value-based inference.
        $this->assertNull(ClickHouseTypeMap::normalize('varchar'));
        $this->assertNull(ClickHouseTypeMap::normalize('bytea'));
        $this->assertNull(ClickHouseTypeMap::normalize(''));

        // fieldType() always answers, because a dataset field needs a type.
        $this->assertSame('string', ClickHouseTypeMap::fieldType('varchar'));
        $this->assertSame('number', ClickHouseTypeMap::fieldType('Nullable(Float64)'));
        $this->assertSame('string', ClickHouseTypeMap::fieldType('JSON'));
    }

    public function test_nullability_is_read_from_the_type_name(): void
    {
        // ClickHouse columns are NOT NULL unless wrapped — there is no
        // is_nullable catalog column to consult.
        $this->assertTrue(ClickHouseTypeMap::isNullable('Nullable(String)'));
        $this->assertTrue(ClickHouseTypeMap::isNullable('LowCardinality(Nullable(String))'));
        $this->assertTrue(ClickHouseTypeMap::isNullable('Array(Nullable(UInt8))'));
        $this->assertFalse(ClickHouseTypeMap::isNullable('String'));
        $this->assertFalse(ClickHouseTypeMap::isNullable('LowCardinality(String)'));
    }

    // ── headless compile path ─────────────────────────────────────────────

    public function test_factory_resolves_the_clickhouse_connection_and_dialect(): void
    {
        $this->assertInstanceOf(HeadlessClickHouseConnection::class, HeadlessConnectionFactory::for('clickhouse'));
        $this->assertInstanceOf(ClickHouseDialect::class, HeadlessConnectionFactory::dialect('clickhouse'));
        $this->assertSame('clickhouse', HeadlessConnectionFactory::dialect('clickhouse')->name());
    }

    public function test_headless_connection_compiles_but_never_executes(): void
    {
        $connection = HeadlessConnectionFactory::for('clickhouse', '24.8.4.13');

        // Backticks + a trailing LIMIT prove the MySQL-derived grammar is the
        // one running (SQL Server would emit `top 5` and brackets).
        $query = $connection->query()->from('orders')->select('status')->limit(5);
        $this->assertSame('select `status` from `orders` limit 5', $query->toSql());
        $this->assertSame('24.8.4.13', $connection->getServerVersion());
        $this->assertFalse($connection->isMaria());

        $this->expectException(\LogicException::class);
        $connection->select('select 1');
    }

    public function test_grammar_drops_the_mysql_isms_clickhouse_does_not_have(): void
    {
        $connection = HeadlessConnectionFactory::for('clickhouse');
        $grammar = $connection->getQueryGrammar();

        // `like binary` (mysql's case-sensitive form) does not exist; LIKE is
        // already case-sensitive and ILIKE is the insensitive one.
        $sensitive = $connection->query()->from('t')->whereLike('name', 'a%', true);
        $this->assertStringContainsString('`name` like ?', $sensitive->toSql());
        $this->assertStringNotContainsString('binary', $sensitive->toSql());

        $insensitive = $connection->query()->from('t')->whereLike('name', 'a%', false);
        $this->assertStringContainsString('`name` ilike ?', $insensitive->toSql());

        // No `for update` / `lock in share mode`, and rand() not RAND().
        $this->assertSame('rand()', $grammar->compileRandom(''));
        $this->assertSame('rand(7)', $grammar->compileRandom(7));
        $this->assertStringNotContainsString(
            'for update',
            $connection->query()->from('t')->lockForUpdate()->toSql(),
        );
    }

    /** Collapses the statement's formatting whitespace for exact assertions. */
    private function normalize(string $sql): string
    {
        return trim((string) preg_replace('/\s+/', ' ', $sql));
    }
}
