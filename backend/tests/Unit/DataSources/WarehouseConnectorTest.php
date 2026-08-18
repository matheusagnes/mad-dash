<?php

namespace Tests\Unit\DataSources;

use App\Services\DatabaseManager\BigQueryIntrospectionSql;
use App\Services\DatabaseManager\BigQueryTypeMap;
use App\Services\DatabaseManager\SnowflakeIntrospectionSql;
use App\Services\DatabaseManager\SnowflakeTypeMap;
use App\Services\DatabaseManager\Transport\BigQueryEndpoint;
use App\Services\DatabaseManager\Transport\BigQueryParams;
use App\Services\DatabaseManager\Transport\SnowflakeEndpoint;
use App\Services\DatabaseManager\Transport\SnowflakeIdentifier;
use App\Services\DatabaseManager\WarehouseReadGuard;
use App\Services\DatabaseManager\WarehouseTypeMap;
use App\Services\Query\ResultNormalizer;
use PHPUnit\Framework\Attributes\DataProvider;
use RuntimeException;
use Tests\TestCase;

/**
 * The pure pieces of the two cloud connectors: endpoint/identifier mapping,
 * the read-only guard, parameter binding and type normalization. Nothing here
 * opens a socket — the wire itself is covered by BigQueryTransportTest and
 * SnowflakeTransportTest against recorded payloads.
 */
class WarehouseConnectorTest extends TestCase
{
    // ── BigQuery: endpoints and identifiers ───────────────────────────────

    public function test_bigquery_urls_are_project_scoped(): void
    {
        $this->assertSame(
            'https://bigquery.googleapis.com/bigquery/v2/projects/acme-analytics/queries',
            BigQueryEndpoint::queries('acme-analytics'),
        );
        $this->assertSame(
            'https://bigquery.googleapis.com/bigquery/v2/projects/acme-analytics/queries/job_1',
            BigQueryEndpoint::queryResults('acme-analytics', 'job_1'),
        );
    }

    public function test_the_bigquery_project_falls_back_to_the_key_file(): void
    {
        $this->assertSame('from-options', BigQueryEndpoint::projectId(['project_id' => 'from-options'], 'from-key'));
        $this->assertSame('from-key', BigQueryEndpoint::projectId([], 'from-key'));

        $this->expectException(RuntimeException::class);
        $this->expectExceptionMessage('no project configured');
        BigQueryEndpoint::projectId([], null);
    }

    /**
     * @return array<string, array{string}>
     */
    public static function badIdentifierProvider(): array
    {
        return [
            'backtick escape' => ['acme`.`other'],
            'statement injection' => ['acme; drop schema x'],
            'space' => ['acme analytics'],
            'quote' => ["acme'"],
        ];
    }

    #[DataProvider('badIdentifierProvider')]
    public function test_bigquery_refuses_identifiers_it_would_have_to_splice(string $name): void
    {
        // Project and dataset CANNOT travel as query parameters — they end up
        // inside `\`project\`.\`dataset\``, so they are validated by an
        // allowlist instead of escaped.
        $this->expectException(RuntimeException::class);
        BigQueryEndpoint::assertName($name);
    }

    public function test_bigquery_qualifies_with_backticks(): void
    {
        $this->assertSame('`acme-analytics`.`warehouse_v2`', BigQueryEndpoint::qualify('acme-analytics', 'warehouse_v2'));
    }

    public function test_the_bigquery_cost_cap_prefers_the_connection_then_the_instance(): void
    {
        config()->set('mad-dash.warehouse.bigquery.max_bytes_billed', 21474836480);

        $this->assertSame(21474836480, BigQueryEndpoint::maxBytesBilled([]));
        $this->assertSame(500, BigQueryEndpoint::maxBytesBilled(['max_bytes_billed' => 500]));
        // A zero or nonsense override must never mean "unlimited".
        $this->assertSame(21474836480, BigQueryEndpoint::maxBytesBilled(['max_bytes_billed' => 0]));
        $this->assertSame(21474836480, BigQueryEndpoint::maxBytesBilled(['max_bytes_billed' => 'lots']));
    }

    public function test_the_bigquery_location_is_validated_before_it_reaches_a_region_identifier(): void
    {
        $this->assertNull(BigQueryEndpoint::location([]));
        $this->assertSame('southamerica-east1', BigQueryEndpoint::location(['location' => 'southamerica-east1']));

        $this->expectException(RuntimeException::class);
        BigQueryEndpoint::location(['location' => 'us`.`x']);
    }

    public function test_the_bigquery_introspection_statements_are_dataset_scoped(): void
    {
        $tables = BigQueryIntrospectionSql::tables('acme-analytics', 'warehouse');
        $this->assertStringContainsString('`acme-analytics`.`warehouse`.INFORMATION_SCHEMA.TABLES', $tables);

        $columns = BigQueryIntrospectionSql::columns('acme-analytics', 'warehouse');
        $this->assertStringContainsString('INFORMATION_SCHEMA.COLUMNS', $columns);
        $this->assertStringContainsString('ORDER BY table_name, ordinal_position', $columns);

        // The table name is a PARAMETER; only the dataset is spliced.
        $this->assertStringContainsString('WHERE table_name = :t', BigQueryIntrospectionSql::tableColumns('acme-analytics', 'warehouse'));

        // Row counts come from the region-scoped storage metadata, never a
        // COUNT(*) — on BigQuery that would be a billed scan per table.
        $counts = BigQueryIntrospectionSql::rowCounts('acme-analytics', 'US');
        $this->assertStringContainsString('`region-us`.INFORMATION_SCHEMA.TABLE_STORAGE', $counts);
        $this->assertStringContainsString('WHERE table_schema = :db', $counts);
    }

    // ── BigQuery: parameters ──────────────────────────────────────────────

    public function test_bigquery_markers_become_named_parameters_and_values_stay_out_of_the_sql(): void
    {
        [$sql, $parameters] = BigQueryParams::rewrite(
            'select * from t where a = ? and b = :b and c = :b and d = ?',
            ['x', 'y', 'b' => 'z'],
        );

        $this->assertSame('select * from t where a = @md_p0 and b = @b and c = @b and d = @md_p1', $sql);
        $this->assertStringNotContainsString("'x'", $sql);

        $byName = array_column($parameters, null, 'name');
        // A repeated :name binds ONCE.
        $this->assertSame(['md_p0', 'b', 'md_p1'], array_keys($byName));
        $this->assertSame('x', $byName['md_p0']['parameterValue']['value']);
        $this->assertSame('z', $byName['b']['parameterValue']['value']);
        $this->assertSame('y', $byName['md_p1']['parameterValue']['value']);
    }

    public function test_bigquery_parameter_types_follow_the_php_value(): void
    {
        [, $parameters] = BigQueryParams::rewrite(
            'select ?, ?, ?, ?, ?',
            [null, true, 7, 1.5, 'text'],
        );

        $this->assertSame(
            ['STRING', 'BOOL', 'INT64', 'FLOAT64', 'STRING'],
            array_map(fn (array $p) => $p['parameterType']['type'], $parameters),
        );
        $this->assertNull($parameters[0]['parameterValue']['value']);
        $this->assertSame('true', $parameters[1]['parameterValue']['value']);
        $this->assertSame('7', $parameters[2]['parameterValue']['value']);
        // var_export, not (string) — locale-independent and round-trip precise.
        $this->assertSame('1.5', $parameters[3]['parameterValue']['value']);
    }

    // ── Snowflake: identifiers ────────────────────────────────────────────

    public function test_snowflake_folds_bare_identifiers_and_respects_quoted_ones(): void
    {
        // Snowflake's own parser: bare → UPPER, quoted → verbatim. Getting
        // this wrong is one lowercase letter away from "database does not
        // exist" on every query.
        $this->assertSame('ANALYTICS', SnowflakeIdentifier::stored('analytics'));
        $this->assertSame('ANALYTICS', SnowflakeIdentifier::stored('  Analytics '));
        $this->assertSame('mixedCase', SnowflakeIdentifier::stored('"mixedCase"'));
        $this->assertSame('has"quote', SnowflakeIdentifier::stored('"has""quote"'));
    }

    public function test_snowflake_quotes_a_stored_name_verbatim(): void
    {
        $this->assertSame('"ANALYTICS"', SnowflakeIdentifier::quote('ANALYTICS'));
        $this->assertSame('"mixedCase"', SnowflakeIdentifier::quote('mixedCase'));
        // Doubling makes the splice injection-free.
        $this->assertSame('"a""; drop"', SnowflakeIdentifier::quote('a"; drop'));
    }

    public function test_snowflake_refuses_a_bare_identifier_with_illegal_characters(): void
    {
        $this->expectException(RuntimeException::class);
        $this->expectExceptionMessage('invalid database');
        SnowflakeIdentifier::stored('analytics"; drop database x --', 'database');
    }

    public function test_the_snowflake_host_is_derived_from_every_account_spelling(): void
    {
        $expected = 'myorg-myaccount.snowflakecomputing.com';

        $this->assertSame($expected, SnowflakeEndpoint::host('myorg-myaccount'));
        $this->assertSame($expected, SnowflakeEndpoint::host('MYORG-MYACCOUNT'));
        $this->assertSame($expected, SnowflakeEndpoint::host('https://myorg-myaccount.snowflakecomputing.com/'));
        $this->assertSame('xy12345.sa-east-1.aws.snowflakecomputing.com', SnowflakeEndpoint::host('xy12345.sa-east-1.aws'));
    }

    public function test_the_jwt_account_drops_the_region_suffix(): void
    {
        $this->assertSame('MYORG-MYACCOUNT', SnowflakeEndpoint::jwtAccount('myorg-myaccount'));
        $this->assertSame('XY12345', SnowflakeEndpoint::jwtAccount('xy12345.sa-east-1.aws'));
        $this->assertSame('XY12345', SnowflakeEndpoint::jwtAccount('xy12345.snowflakecomputing.com'));
    }

    public function test_the_snowflake_session_parameters_are_pinned(): void
    {
        config()->set('mad-dash.timeouts.statement_ms', 30000);

        $this->assertSame([
            'MULTI_STATEMENT_COUNT' => '1',
            'STATEMENT_TIMEOUT_IN_SECONDS' => '30',
            'TIMEZONE' => 'UTC',
            'BINARY_OUTPUT_FORMAT' => 'BASE64',
        ], SnowflakeEndpoint::parameters());
    }

    public function test_the_snowflake_introspection_statements_are_database_scoped(): void
    {
        $tables = SnowflakeIntrospectionSql::tables('ANALYTICS');
        $this->assertStringContainsString('"ANALYTICS".INFORMATION_SCHEMA.TABLES', $tables);
        // row_count is Snowflake's own counter — never a COUNT(*), which would
        // resume the warehouse and burn credits.
        $this->assertStringContainsString('row_count', $tables);
        $this->assertStringContainsString('WHERE table_schema = ?', $tables);

        $this->assertStringContainsString(
            'WHERE table_schema = ? AND table_name = ?',
            SnowflakeIntrospectionSql::tableColumns('ANALYTICS'),
        );
    }

    // ── the read-only belt ────────────────────────────────────────────────

    /**
     * @return array<string, array{string}>
     */
    public static function acceptedStatementProvider(): array
    {
        return [
            'select' => ['select 1'],
            'with' => ['with x as (select 1 as n) select * from x'],
            'trailing semicolon' => ['select 1;'],
            'semicolon in a literal' => ["select ';' as x"],
            // A quoted identifier that happens to be a keyword is stripped
            // before the scan, so real schemas keep working.
            'keyword as a quoted column' => ['select `delete`, `create` from `orders`'],
            'keyword as a snowflake column' => ['select "DELETE" from "ORDERS"'],
            // Whole-word matching only.
            'column named like a verb' => ['select created_at, updated_at, deleted_by from t'],
        ];
    }

    #[DataProvider('acceptedStatementProvider')]
    public function test_the_guard_accepts_a_single_read(string $sql): void
    {
        WarehouseReadGuard::assertRead('bigquery', $sql);
        WarehouseReadGuard::assertRead('snowflake', $sql);
        $this->addToAssertionCount(1);
    }

    /**
     * @return array<string, array{string}>
     */
    public static function refusedStatementProvider(): array
    {
        return [
            'insert' => ['insert into t values (1)'],
            'update' => ['update t set a = 1'],
            'stacked statements' => ['select 1; select 2'],
            'dml in a cte' => ['with x as (insert into t values (1)) select * from x'],
            'bigquery export' => ["export data options(uri='gs://b/*') as select 1"],
            'snowflake copy' => ['copy into @stage from t'],
            'grant' => ['grant select on t to role r'],
            'empty' => ['   '],
            'comment only' => ['-- nothing here'],
            'unterminated literal' => ["select 'oops"],
        ];
    }

    #[DataProvider('refusedStatementProvider')]
    public function test_the_guard_refuses_anything_that_is_not_a_single_read(string $sql): void
    {
        // These two engines have NO server-side read-only mode, so this belt is
        // the only statement-level fence and it is never optional.
        $this->expectException(\Throwable::class);
        WarehouseReadGuard::assertRead('bigquery', $sql);
    }

    // ── type normalization ────────────────────────────────────────────────

    /**
     * @return array<string, array{string, ?string}>
     */
    public static function bigQueryTypeProvider(): array
    {
        return [
            // REST schema vocabulary …
            'INTEGER' => ['INTEGER', 'number'],
            'FLOAT' => ['FLOAT', 'number'],
            'BOOLEAN' => ['BOOLEAN', 'boolean'],
            'RECORD' => ['RECORD', 'json'],
            // … and the standard-SQL one.
            'INT64' => ['INT64', 'number'],
            'FLOAT64' => ['FLOAT64', 'number'],
            'NUMERIC(10, 2)' => ['NUMERIC(10, 2)', 'number'],
            'BIGNUMERIC' => ['BIGNUMERIC', 'number'],
            'BOOL' => ['BOOL', 'boolean'],
            'STRING' => ['STRING', 'string'],
            'BYTES' => ['BYTES', 'binary'],
            'DATE' => ['DATE', 'date'],
            'DATETIME' => ['DATETIME', 'datetime'],
            'TIMESTAMP' => ['TIMESTAMP', 'datetime'],
            'TIME' => ['TIME', 'string'],
            'JSON' => ['JSON', 'json'],
            'STRUCT<a INT64>' => ['STRUCT<a INT64>', 'json'],
            'ARRAY<STRING>' => ['ARRAY<STRING>', 'string'],
            'GEOGRAPHY' => ['GEOGRAPHY', 'string'],
            'RANGE<DATE>' => ['RANGE<DATE>', 'string'],
            'not a bigquery type' => ['int2', null],
        ];
    }

    #[DataProvider('bigQueryTypeProvider')]
    public function test_bigquery_types_normalize(string $type, ?string $expected): void
    {
        $this->assertSame($expected, BigQueryTypeMap::normalize($type));
    }

    /**
     * @return array<string, array{string, ?string}>
     */
    public static function snowflakeTypeProvider(): array
    {
        return [
            // SQL API vocabulary …
            'fixed' => ['fixed', 'number'],
            'real' => ['real', 'number'],
            'text' => ['text', 'string'],
            'boolean' => ['boolean', 'boolean'],
            'date' => ['date', 'date'],
            'time' => ['time', 'string'],
            'timestamp_ntz' => ['timestamp_ntz', 'datetime'],
            'timestamp_ltz' => ['timestamp_ltz', 'datetime'],
            'timestamp_tz' => ['timestamp_tz', 'datetime'],
            'variant' => ['variant', 'json'],
            'object' => ['object', 'json'],
            'array' => ['array', 'string'],
            'binary' => ['binary', 'binary'],
            'geography' => ['geography', 'string'],
            // … and INFORMATION_SCHEMA's.
            'NUMBER(38,0)' => ['NUMBER(38,0)', 'number'],
            'VARCHAR(16777216)' => ['VARCHAR(16777216)', 'string'],
            'TIMESTAMP_NTZ(9)' => ['TIMESTAMP_NTZ(9)', 'datetime'],
            'FLOAT' => ['FLOAT', 'number'],
            'not a snowflake type' => ['bytea', null],
        ];
    }

    #[DataProvider('snowflakeTypeProvider')]
    public function test_snowflake_types_normalize(string $type, ?string $expected): void
    {
        $this->assertSame($expected, SnowflakeTypeMap::normalize($type));
    }

    public function test_the_warehouse_map_is_the_single_entry_point(): void
    {
        $this->assertSame('number', WarehouseTypeMap::normalize('BIGNUMERIC'));
        $this->assertSame('datetime', WarehouseTypeMap::normalize('timestamp_ntz'));
        $this->assertNull(WarehouseTypeMap::normalize('some_unknown_type'));
    }

    public function test_the_result_normalizer_types_warehouse_columns(): void
    {
        // The whole point of bolting the warehouse map onto the normalizer: a
        // Snowflake TIMESTAMP_NTZ column must not fall through to "string".
        $normalized = (new ResultNormalizer)->normalize(
            [['1', '2025-01-01 00:00:00', 'true', '{"k":1}']],
            [
                ['name' => 'id', 'native_type' => 'fixed'],
                ['name' => 'at', 'native_type' => 'timestamp_ntz'],
                ['name' => 'ok', 'native_type' => 'BOOLEAN'],
                ['name' => 'meta', 'native_type' => 'RECORD'],
            ],
        );

        $this->assertSame(
            [
                ['name' => 'id', 'type' => 'number'],
                ['name' => 'at', 'type' => 'datetime'],
                ['name' => 'ok', 'type' => 'boolean'],
                ['name' => 'meta', 'type' => 'json'],
            ],
            $normalized['columns'],
        );

        // …and the normalizer still owns the value conversions.
        $this->assertSame(1, $normalized['rows'][0][0]);
        $this->assertTrue($normalized['rows'][0][2]);
    }

    public function test_field_types_collapse_to_the_semantic_five(): void
    {
        $this->assertSame('string', BigQueryTypeMap::fieldType('STRUCT<a INT64>'));
        $this->assertSame('number', BigQueryTypeMap::fieldType('BIGNUMERIC'));
        $this->assertSame('string', SnowflakeTypeMap::fieldType('VARIANT'));
        $this->assertSame('datetime', SnowflakeTypeMap::fieldType('TIMESTAMP_LTZ(9)'));
    }
}
