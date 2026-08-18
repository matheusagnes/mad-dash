<?php

namespace Tests\Unit\DataSources;

use App\Services\DatabaseManager\SqlSrvIntrospectionSql;
use App\Services\DatabaseManager\Transport\SqlSrvDsn;
use App\Services\DataSources\DataSourceWriter;
use App\Services\Semantic\Dialects\SqlSrvDialect;
use App\Services\Semantic\HeadlessConnectionFactory;
use App\Services\Semantic\HeadlessSqlServerConnection;
use PHPUnit\Framework\TestCase;

/**
 * The SQL Server connector, compile-level only: DSN mapping, introspection
 * statements and the headless grammar. Nothing here opens a socket or needs
 * pdo_sqlsrv installed — the extension is a CONNECT-time requirement, not a
 * compile-time one.
 *
 * Running the same expectations against a live server is opt-in through
 * MD_TEST_SQLSRV_DSN (see DateBucketTest).
 */
class SqlSrvConnectorTest extends TestCase
{
    // ── engine whitelist ──────────────────────────────────────────────────

    public function test_sqlsrv_is_an_accepted_engine(): void
    {
        $this->assertContains('sqlsrv', DataSourceWriter::ENGINES);
        // The three original engines must keep working.
        foreach (['mysql', 'pgsql', 'sqlite'] as $engine) {
            $this->assertContains($engine, DataSourceWriter::ENGINES);
        }
    }

    // ── connection config mapping ─────────────────────────────────────────

    public function test_dsn_joins_host_and_port_with_a_comma_and_defaults_tls(): void
    {
        $this->assertSame(
            'sqlsrv:Server=sql.example.com,1433;Database=shop;Encrypt=yes;TrustServerCertificate=no',
            SqlSrvDsn::build('sql.example.com', 1433, 'shop'),
        );
    }

    public function test_dsn_omits_the_port_when_none_is_configured(): void
    {
        $this->assertSame(
            'sqlsrv:Server=sql.example.com;Database=shop;Encrypt=yes;TrustServerCertificate=no',
            SqlSrvDsn::build('sql.example.com', null, 'shop'),
        );
    }

    public function test_tls_options_map_json_booleans_onto_yes_no(): void
    {
        $this->assertStringContainsString(
            'Encrypt=no;TrustServerCertificate=yes',
            SqlSrvDsn::build('h', 1433, 'db', ['encrypt' => false, 'trust_server_certificate' => true]),
        );

        // String spellings a hand-written payload may carry.
        $this->assertStringContainsString(
            'Encrypt=no;TrustServerCertificate=yes',
            SqlSrvDsn::build('h', 1433, 'db', ['encrypt' => 'false', 'trust_server_certificate' => '1']),
        );

        // Unparseable values fall back to the safe defaults.
        $this->assertStringContainsString(
            'Encrypt=yes;TrustServerCertificate=no',
            SqlSrvDsn::build('h', 1433, 'db', ['encrypt' => 'maybe', 'trust_server_certificate' => 'maybe']),
        );
    }

    public function test_default_port_is_1433(): void
    {
        $this->assertSame(1433, SqlSrvDsn::DEFAULT_PORT);
    }

    // ── introspection SQL ─────────────────────────────────────────────────

    public function test_introspection_statements_scope_to_the_default_schema(): void
    {
        foreach ([
            SqlSrvIntrospectionSql::tables(),
            SqlSrvIntrospectionSql::columns(),
            SqlSrvIntrospectionSql::primaryKeys(),
            SqlSrvIntrospectionSql::foreignKeys(),
            SqlSrvIntrospectionSql::indexes(),
        ] as $sql) {
            $this->assertStringContainsString('SCHEMA_NAME()', $sql);
        }
    }

    public function test_table_listing_reads_information_schema(): void
    {
        $sql = $this->normalize(SqlSrvIntrospectionSql::tables());

        $this->assertSame(
            'SELECT table_name AS name, table_type AS type FROM information_schema.tables '
            .'WHERE table_schema = SCHEMA_NAME() ORDER BY table_name',
            $sql,
        );
    }

    public function test_column_listing_binds_the_table_name_and_keeps_declaration_order(): void
    {
        $sql = $this->normalize(SqlSrvIntrospectionSql::columns());

        $this->assertSame(
            'SELECT column_name, data_type, is_nullable FROM information_schema.columns '
            .'WHERE table_name = :t AND table_schema = SCHEMA_NAME() ORDER BY ordinal_position',
            $sql,
        );
    }

    public function test_primary_keys_come_from_information_schema_constraints(): void
    {
        $sql = $this->normalize(SqlSrvIntrospectionSql::primaryKeys());

        $this->assertStringContainsString('information_schema.table_constraints', $sql);
        $this->assertStringContainsString("tc.constraint_type = 'PRIMARY KEY'", $sql);
        $this->assertStringContainsString('tc.table_name = :t', $sql);
        $this->assertStringContainsString('ORDER BY kcu.ordinal_position', $sql);
    }

    public function test_foreign_keys_come_from_sys_catalog_views_with_the_column_pairing(): void
    {
        $sql = $this->normalize(SqlSrvIntrospectionSql::foreignKeys());

        // sys.foreign_key_columns is the only source that keeps parent and
        // referenced COLUMNS paired on composite keys.
        $this->assertStringContainsString('sys.foreign_key_columns fkc', $sql);
        $this->assertStringContainsString('pc.column_id = fkc.parent_column_id', $sql);
        $this->assertStringContainsString('rc.column_id = fkc.referenced_column_id', $sql);
        $this->assertStringContainsString('pt.name = :t', $sql);
        $this->assertStringContainsString('SELECT pc.name AS col, rt.name AS ref_table, rc.name AS ref_col', $sql);
    }

    public function test_indexes_come_from_sys_indexes_in_key_order_and_skip_heaps(): void
    {
        $sql = $this->normalize(SqlSrvIntrospectionSql::indexes());

        $this->assertStringContainsString('sys.indexes i', $sql);
        $this->assertStringContainsString('sys.index_columns ic', $sql);
        $this->assertStringContainsString('i.name IS NOT NULL', $sql);
        $this->assertStringContainsString('ORDER BY i.name, ic.key_ordinal', $sql);
    }

    // ── headless compile path ─────────────────────────────────────────────

    public function test_factory_resolves_the_sqlsrv_connection_and_dialect(): void
    {
        $this->assertInstanceOf(HeadlessSqlServerConnection::class, HeadlessConnectionFactory::for('sqlsrv'));
        $this->assertInstanceOf(SqlSrvDialect::class, HeadlessConnectionFactory::dialect('sqlsrv'));
        $this->assertSame('sqlsrv', HeadlessConnectionFactory::dialect('sqlsrv')->name());
    }

    public function test_headless_connection_compiles_but_never_executes(): void
    {
        $connection = HeadlessConnectionFactory::for('sqlsrv', '16.0.1000');

        // Bracket quoting + TOP-style limiting come from the framework's own
        // SQL Server grammar; asserting them pins that we really got it.
        $query = $connection->query()->from('orders')->select('status')->limit(5);
        $this->assertSame('select top 5 [status] from [orders]', $query->toSql());
        $this->assertSame('16.0.1000', $connection->getServerVersion());

        $this->expectException(\LogicException::class);
        $connection->select('select 1');
    }

    /** Collapses the statement's formatting whitespace for exact assertions. */
    private function normalize(string $sql): string
    {
        return trim((string) preg_replace('/\s+/', ' ', $sql));
    }
}
