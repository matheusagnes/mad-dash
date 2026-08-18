<?php

namespace Tests\Feature;

use App\Services\DatabaseManager\Transport\SnowflakeHttpTransport;
use App\Services\Semantic\HeadlessConnectionFactory;
use App\Services\Widgets\QueryErrorTranslator;
use App\Support\ErrorCodes;
use Illuminate\Http\Client\ConnectionException;
use Illuminate\Http\Client\Request;
use Illuminate\Support\Facades\Http;
use PHPUnit\Framework\Attributes\DataProvider;
use RuntimeException;
use Tests\Support\TestRsaKey;
use Tests\TestCase;

/**
 * The Snowflake SQL API wire, asserted against RECORDED response payloads with
 * Http::fake — no Snowflake account involved.
 *
 * What is pinned here is everything that would otherwise only be visible
 * against a live account: the key-pair JWT is really signed with the right
 * issuer fingerprint (and cached, and re-signed on a 401), values really travel
 * as ordinal `bindings` and never inside the SQL, the session parameters that
 * make results deterministic are really on every request, identifiers are
 * really folded the way Snowflake folds them, a chunked result set is really
 * paged, Snowflake's NUMERIC temporal encoding really becomes readable
 * timestamps, and a Snowflake error body really becomes the ApiException the
 * frontend already knows.
 *
 * Running the same expectations against a real account is opt-in through
 * MD_TEST_SNOWFLAKE_ACCOUNT (see the last test).
 */
class SnowflakeTransportTest extends TestCase
{
    protected function setUp(): void
    {
        parent::setUp();
        // The JWT cache is process-wide by design; tests must not inherit one
        // another's token.
        cache()->flush();
    }

    private function transport(array $overrides = []): SnowflakeHttpTransport
    {
        return new SnowflakeHttpTransport(
            account: $overrides['account'] ?? 'acme-analytics',
            user: $overrides['user'] ?? 'mad_dash',
            privateKey: array_key_exists('privateKey', $overrides)
                ? $overrides['privateKey']
                : TestRsaKey::privateKey(),
            passphrase: $overrides['passphrase'] ?? null,
            database: $overrides['database'] ?? 'analytics',
            options: $overrides['options'] ?? ['schema' => 'public', 'warehouse' => 'bi_wh', 'role' => 'mad_dash_reader'],
        );
    }

    /**
     * A `/api/v2/statements` response, shaped exactly the way Snowflake
     * serializes one: every value is a STRING, rows are positional arrays.
     */
    private function payload(array $rowType, array $rows, array $extra = []): array
    {
        return $extra + [
            'resultSetMetaData' => [
                'numRows' => count($rows),
                'format' => 'jsonv2',
                'rowType' => $rowType,
                'partitionInfo' => [['rowCount' => count($rows), 'uncompressedSize' => 128]],
            ],
            'data' => $rows,
            'code' => '090001',
            'statementStatusUrl' => '/api/v2/statements/01b1-abcd',
            'sqlState' => '00000',
            'statementHandle' => '01b1-abcd',
            'message' => 'Statement executed successfully.',
            'createdOn' => 1735689600000,
        ];
    }

    /** A column descriptor, the way `resultSetMetaData.rowType` carries one. */
    private function column(string $name, string $type, array $extra = []): array
    {
        return $extra + [
            'name' => $name,
            'database' => 'ANALYTICS',
            'schema' => 'PUBLIC',
            'table' => 'ORDERS',
            'type' => $type,
            'nullable' => true,
            'byteLength' => null,
            'length' => null,
            'scale' => null,
            'precision' => null,
        ];
    }

    private function fake(array $responses): void
    {
        Http::fake([
            '*.snowflakecomputing.com/*' => count($responses) === 1
                ? Http::response($responses[0])
                : array_reduce(
                    $responses,
                    fn ($sequence, $payload) => $sequence->push($payload),
                    Http::sequence(),
                ),
        ]);
    }

    /** The decoded JSON body of the first statement request. */
    private function sentBody(): array
    {
        $body = [];
        Http::assertSent(function (Request $request) use (&$body) {
            if ($request->method() === 'POST' && $body === []) {
                $body = $request->data();
            }

            return true;
        });

        return $body;
    }

    // ── authentication ────────────────────────────────────────────────────

    public function test_the_request_carries_a_key_pair_jwt_with_the_public_key_fingerprint(): void
    {
        $this->fake([$this->payload([$this->column('X', 'fixed')], [['1']])]);

        $this->transport()->run('select 1 as x');

        Http::assertSent(function (Request $request) {
            // Without this header Snowflake treats the bearer as an OAuth token
            // and answers a bare 401.
            $this->assertSame('KEYPAIR_JWT', $request->header('X-Snowflake-Authorization-Token-Type')[0]);

            $jwt = str_replace('Bearer ', '', $request->header('Authorization')[0]);
            [$header, $claims] = array_map(
                fn (string $part) => json_decode(base64_decode(strtr($part, '-_', '+/')), true),
                array_slice(explode('.', $jwt), 0, 2),
            );

            $this->assertSame('RS256', $header['alg']);
            // ACCOUNT.USER, both upper-cased the way Snowflake stores them.
            $this->assertSame('ACME-ANALYTICS.MAD_DASH', $claims['sub']);
            // The issuer proves the token was signed by the key registered as
            // RSA_PUBLIC_KEY on that user.
            $this->assertSame('ACME-ANALYTICS.MAD_DASH.'.TestRsaKey::fingerprint(), $claims['iss']);
            $this->assertLessThanOrEqual(3600, $claims['exp'] - $claims['iat']);

            return true;
        });
    }

    public function test_the_legacy_account_locator_drops_its_region_in_the_jwt_but_not_in_the_host(): void
    {
        $this->fake([$this->payload([$this->column('X', 'fixed')], [['1']])]);

        $this->transport(['account' => 'xy12345.sa-east-1.aws'])->run('select 1 as x');

        Http::assertSent(function (Request $request) {
            $this->assertSame(
                'https://xy12345.sa-east-1.aws.snowflakecomputing.com/api/v2/statements',
                (string) preg_replace('/\?.*/', '', $request->url()),
            );

            $jwt = str_replace('Bearer ', '', $request->header('Authorization')[0]);
            $claims = json_decode(base64_decode(strtr(explode('.', $jwt)[1], '-_', '+/')), true);
            // Snowflake wants the locator WITHOUT the region/cloud suffix here.
            $this->assertSame('XY12345.MAD_DASH', $claims['sub']);

            return true;
        });
    }

    public function test_a_401_drops_the_cached_token_and_retries_once(): void
    {
        Http::fake([
            '*.snowflakecomputing.com/*' => Http::sequence()
                ->push(['code' => '390144', 'message' => 'JWT token is invalid.'], 401)
                ->push($this->payload([$this->column('X', 'fixed')], [['1']])),
        ]);

        $result = $this->transport()->run('select 1 as x');

        $this->assertSame([['1']], $result['rows']);
        Http::assertSentCount(2);
    }

    public function test_a_public_key_pasted_by_mistake_is_named_as_such(): void
    {
        Http::fake();

        try {
            $this->transport(['privateKey' => TestRsaKey::pair()['public']])->run('select 1');
            $this->fail('a public key must throw');
        } catch (RuntimeException $e) {
            $this->assertStringContainsString('that is the PUBLIC key', $e->getMessage());
        }

        Http::assertNothingSent();
    }

    public function test_a_missing_private_key_fails_before_a_socket_is_opened(): void
    {
        Http::fake();

        try {
            $this->transport(['privateKey' => null])->run('select 1');
            $this->fail('a missing key must throw');
        } catch (RuntimeException $e) {
            $this->assertStringContainsString('no private key stored', $e->getMessage());
        }

        Http::assertNothingSent();
    }

    // ── request shape ─────────────────────────────────────────────────────

    public function test_the_sql_travels_verbatim_and_values_travel_as_ordinal_bindings(): void
    {
        $this->fake([$this->payload(
            [$this->column('STATUS', 'text'), $this->column('N', 'fixed')],
            [['paid', '3']],
        )]);

        $sql = 'select "status", count(*) as "n" from "ORDERS" where "status" = ? group by "status"';
        $result = $this->transport()->run($sql, ['paid']);

        $body = $this->sentBody();

        // `?` IS Snowflake's native binding syntax, so the statement the rest
        // of mad-dash produced travels COMPLETELY unchanged.
        $this->assertSame($sql, $body['statement']);
        $this->assertStringNotContainsString('paid', $body['statement']);
        $this->assertSame(['1' => ['type' => 'TEXT', 'value' => 'paid']], $body['bindings']);

        $this->assertSame(
            [['name' => 'STATUS', 'type' => 'text'], ['name' => 'N', 'type' => 'fixed']],
            $result['columns'],
        );
        $this->assertSame([['paid', '3']], $result['rows']);
        $this->assertSame(1, $result['rowCount']);
        $this->assertIsInt($result['execMs']);
    }

    public function test_binding_types_follow_the_php_value(): void
    {
        $this->fake([$this->payload([$this->column('X', 'fixed')], [['1']])]);

        $this->transport()->run(
            'select 1 as x from t where (? is null or c = ?) and n > ? and f = ? and b = ?',
            [null, null, 5, 1.5, true],
        );

        $this->assertSame([
            '1' => ['type' => 'TEXT', 'value' => null],
            '2' => ['type' => 'TEXT', 'value' => null],
            '3' => ['type' => 'FIXED', 'value' => '5'],
            '4' => ['type' => 'REAL', 'value' => '1.5'],
            '5' => ['type' => 'BOOLEAN', 'value' => 'true'],
        ], $this->sentBody()['bindings']);
    }

    public function test_every_request_pins_the_session_parameters_and_the_context(): void
    {
        config()->set('mad-dash.timeouts.statement_ms', 20000);

        $this->fake([$this->payload([$this->column('X', 'fixed')], [['1']])]);

        $this->transport()->run('select 1 as x');
        $body = $this->sentBody();

        $this->assertSame(20, $body['timeout']);
        // Unquoted identifiers are folded here, once, exactly the way
        // Snowflake's own parser folds them.
        $this->assertSame('ANALYTICS', $body['database']);
        $this->assertSame('PUBLIC', $body['schema']);
        $this->assertSame('BI_WH', $body['warehouse']);
        $this->assertSame('MAD_DASH_READER', $body['role']);

        $this->assertSame([
            // A SERVER-side belt under the guard's `;` rule.
            'MULTI_STATEMENT_COUNT' => '1',
            'STATEMENT_TIMEOUT_IN_SECONDS' => '20',
            // mad-dash assumes stored datetimes are UTC; the account default
            // must not be able to change what a dashboard shows.
            'TIMEZONE' => 'UTC',
            'BINARY_OUTPUT_FORMAT' => 'BASE64',
        ], $body['parameters']);
    }

    public function test_a_quoted_name_keeps_its_case(): void
    {
        $this->fake([$this->payload([$this->column('X', 'fixed')], [['1']])]);

        // An object somebody created quoted only ever resolves quoted.
        $this->transport(['database' => '"mixedCase"', 'options' => ['schema' => '"myTeam"']])->run('select 1 as x');

        $body = $this->sentBody();
        $this->assertSame('mixedCase', $body['database']);
        $this->assertSame('myTeam', $body['schema']);
    }

    public function test_the_schema_defaults_to_public(): void
    {
        $this->fake([$this->payload([$this->column('X', 'fixed')], [['1']])]);

        $this->transport(['options' => []])->run('select 1 as x');

        $this->assertSame('PUBLIC', $this->sentBody()['schema']);
    }

    // ── read-only belt ────────────────────────────────────────────────────

    /**
     * @return array<string, array{string}>
     */
    public static function writeStatementProvider(): array
    {
        return [
            'insert' => ['insert into t values (1)'],
            'create' => ['create table t as select 1'],
            // Snowflake unloads a table to a stage with this one.
            'copy into a stage' => ['copy into @my_stage from (select * from orders)'],
            'put' => ['put file:///tmp/x @stage'],
            'use' => ['use role accountadmin'],
            'alter session' => ['alter session set statement_timeout_in_seconds = 0'],
            'multi-statement' => ['select 1; drop table orders'],
            'dml in a cte' => ['with x as (delete from t) select * from x'],
        ];
    }

    #[DataProvider('writeStatementProvider')]
    public function test_a_write_statement_is_refused_before_a_socket_is_opened(string $sql): void
    {
        Http::fake();

        $this->expectException(RuntimeException::class);
        $this->expectExceptionMessage('read-only');

        try {
            $this->transport()->run($sql);
        } finally {
            Http::assertNothingSent();
        }
    }

    // ── response decoding ─────────────────────────────────────────────────

    public function test_snowflakes_numeric_temporal_encoding_becomes_readable(): void
    {
        $this->fake([$this->payload(
            [
                $this->column('ID', 'fixed'),
                $this->column('AMOUNT', 'fixed', ['scale' => 2]),
                $this->column('RATE', 'real'),
                $this->column('PAID', 'boolean'),
                $this->column('DAY', 'date'),
                $this->column('AT_NTZ', 'timestamp_ntz'),
                $this->column('AT_TZ', 'timestamp_tz'),
                $this->column('CLOCK', 'time'),
                $this->column('PAYLOAD', 'binary'),
                $this->column('META', 'variant'),
                $this->column('MISSING', 'text'),
            ],
            [[
                '42', '19.90', '0.5', 'true',
                // Snowflake counts DAYS since the epoch for a DATE …
                '20454',
                // … and (fractional) epoch SECONDS for a timestamp.
                '1735689600.500000000',
                // TIMESTAMP_TZ adds the offset in minutes, biased by 1440.
                '1735689600.000000000 1260',
                '45296.500000000',
                base64_encode('bin'),
                '{"k":1}',
                null,
            ]],
        )]);

        [$row] = $this->transport()->run('select * from orders')['rows'];

        // Numbers stay STRINGS out of the transport: ResultNormalizer owns the
        // product-wide precision rule and must not be second-guessed here.
        $this->assertSame('42', $row[0]);
        $this->assertSame('19.90', $row[1]);
        $this->assertSame('0.5', $row[2]);
        $this->assertTrue($row[3]);
        $this->assertSame('2026-01-01', $row[4]);
        $this->assertSame('2025-01-01 00:00:00.5', $row[5]);
        // 1260 - 1440 = -180 minutes (UTC-3).
        $this->assertSame('2024-12-31 21:00:00', $row[6]);
        $this->assertSame('12:34:56.5', $row[7]);
        $this->assertSame(['__binary' => true, 'base64' => base64_encode('bin')], $row[8]);
        // Semi-structured values already arrive as JSON text.
        $this->assertSame('{"k":1}', $row[9]);
        $this->assertNull($row[10]);
    }

    public function test_a_chunked_result_set_is_paged_by_partition(): void
    {
        Http::fake([
            '*.snowflakecomputing.com/*' => Http::sequence()
                ->push($this->payload(
                    [$this->column('N', 'fixed')],
                    [['1'], ['2']],
                    ['resultSetMetaData' => [
                        'numRows' => 4,
                        'format' => 'jsonv2',
                        'rowType' => [$this->column('N', 'fixed')],
                        'partitionInfo' => [['rowCount' => 2], ['rowCount' => 2]],
                    ]],
                ))
                ->push(['data' => [['3'], ['4']]]),
        ]);

        $result = $this->transport()->run('select n from big');

        $this->assertSame([['1'], ['2'], ['3'], ['4']], $result['rows']);
        Http::assertSent(fn (Request $request) => $request->method() === 'GET'
            && str_contains($request->url(), '/statements/01b1-abcd')
            && str_contains($request->url(), 'partition=1'));
    }

    public function test_paging_stops_at_the_row_cap(): void
    {
        config()->set('mad-dash.limits.render_rows', 2);

        Http::fake([
            '*.snowflakecomputing.com/*' => Http::sequence()
                ->push($this->payload(
                    [$this->column('N', 'fixed')],
                    [['1'], ['2'], ['3']],
                    ['resultSetMetaData' => [
                        'rowType' => [$this->column('N', 'fixed')],
                        'partitionInfo' => [['rowCount' => 3], ['rowCount' => 3]],
                    ]],
                ))
                ->push(['data' => [['4'], ['5'], ['6']]]),
        ]);

        $result = $this->transport()->run('select n from big');

        // render_rows + 1 sentinel row, then paging stops — degrade, not fail.
        $this->assertSame([['1'], ['2'], ['3']], $result['rows']);
        Http::assertSentCount(1);
    }

    public function test_an_async_statement_is_polled_until_it_completes(): void
    {
        Http::fake([
            '*.snowflakecomputing.com/*' => Http::sequence()
                ->push([
                    'code' => '333334',
                    'message' => 'Asynchronous execution in progress.',
                    'statementHandle' => '01b1-slow',
                    'statementStatusUrl' => '/api/v2/statements/01b1-slow',
                ], 202)
                ->push($this->payload([$this->column('N', 'fixed')], [['7']])),
        ]);

        $result = $this->transport()->run('select count(*) as n from orders');

        $this->assertSame([['7']], $result['rows']);
        Http::assertSent(fn (Request $request) => $request->method() === 'GET'
            && str_contains($request->url(), '/statements/01b1-slow'));
    }

    // ── errors ────────────────────────────────────────────────────────────

    /**
     * @return array<string, array{array<string, mixed>, int, string, ?string}>
     */
    public static function errorProvider(): array
    {
        return [
            'unknown column' => [
                ['code' => '000904', 'message' => "SQL compilation error:\nerror line 1 at position 7\ninvalid identifier 'TOTL'", 'sqlState' => '42000'],
                422, ErrorCodes::QUERY_FAILED, 'unknown_column',
            ],
            'syntax error' => [
                ['code' => '001003', 'message' => "SQL compilation error:\nsyntax error line 1 at position 8 unexpected '<EOF>'", 'sqlState' => '42601'],
                422, ErrorCodes::QUERY_FAILED, 'syntax_error',
            ],
            'missing grant' => [
                ['code' => '003001', 'message' => 'SQL access control error: Insufficient privileges to operate on schema \'PUBLIC\'', 'sqlState' => '42501'],
                403, ErrorCodes::QUERY_FAILED, 'permission_denied',
            ],
            'expired key' => [
                ['code' => '390144', 'message' => 'JWT token is invalid.', 'sqlState' => '390144'],
                401, ErrorCodes::DATASOURCE_UNREACHABLE, null,
            ],
            'statement timeout' => [
                ['code' => '000630', 'message' => 'Statement reached its statement or warehouse timeout of 15 second(s) and was canceled.', 'sqlState' => '57014'],
                422, ErrorCodes::QUERY_TIMEOUT, 'timeout',
            ],
        ];
    }

    #[DataProvider('errorProvider')]
    public function test_snowflake_errors_translate_to_the_shared_api_codes(
        array $body,
        int $status,
        string $code,
        ?string $hint,
    ): void {
        Http::fake(['*.snowflakecomputing.com/*' => Http::response($body, $status)]);

        try {
            $this->transport()->run('select 1');
            $this->fail('a failed response must throw');
        } catch (RuntimeException $e) {
            $api = (new QueryErrorTranslator)->translate($e, exposeDriverMessage: true);
            $this->assertSame($code, $api->errorCode);
            $this->assertSame($hint, $api->details['hint'] ?? null);
            $this->assertStringContainsString('Snowflake HTTP', $api->details['driverMessage']);
        }
    }

    public function test_a_missing_grant_explains_which_grants_are_needed(): void
    {
        Http::fake(['*.snowflakecomputing.com/*' => Http::response(
            ['code' => '003001', 'message' => 'SQL access control error: Insufficient privileges to operate on schema'],
            403,
        )]);

        try {
            $this->transport()->run('select 1');
            $this->fail('a 403 must throw');
        } catch (RuntimeException $e) {
            $this->assertStringContainsString('USAGE on the warehouse, database and schema', $e->getMessage());
        }
    }

    public function test_a_suspended_or_missing_warehouse_is_explained(): void
    {
        Http::fake(['*.snowflakecomputing.com/*' => Http::response(
            ['code' => '000606', 'message' => 'No active warehouse selected in the current session.'],
            400,
        )]);

        try {
            $this->transport()->run('select 1');
            $this->fail('a 400 must throw');
        } catch (RuntimeException $e) {
            $this->assertStringContainsString('set the warehouse on the connection', $e->getMessage());
        }
    }

    public function test_an_unreachable_account_translates_to_datasource_unreachable(): void
    {
        Http::fake(fn () => throw new ConnectionException(
            'cURL error 6: Could not resolve host: typo.snowflakecomputing.com',
        ));

        try {
            $this->transport()->run('select 1');
            $this->fail('a connection failure must throw');
        } catch (RuntimeException $e) {
            $api = (new QueryErrorTranslator)->translate($e, exposeDriverMessage: false);
            $this->assertSame(ErrorCodes::DATASOURCE_UNREACHABLE, $api->errorCode);
            $this->assertSame(502, $api->status);
        }
    }

    // ── introspection / plan / ping ───────────────────────────────────────

    public function test_introspection_reads_information_schema_in_two_requests(): void
    {
        Http::fake([
            '*.snowflakecomputing.com/*' => Http::sequence()
                ->push($this->payload(
                    [
                        $this->column('TABLE_NAME', 'text'),
                        $this->column('TABLE_TYPE', 'text'),
                        $this->column('ROW_COUNT', 'fixed'),
                    ],
                    [
                        ['ORDERS', 'BASE TABLE', '4200'],
                        ['ORDERS_VIEW', 'VIEW', null],
                    ],
                ))
                ->push($this->payload(
                    [
                        $this->column('TABLE_NAME', 'text'),
                        $this->column('COLUMN_NAME', 'text'),
                        $this->column('DATA_TYPE', 'text'),
                        $this->column('IS_NULLABLE', 'text'),
                        $this->column('ORDINAL_POSITION', 'fixed'),
                    ],
                    [
                        ['ORDERS', 'ID', 'NUMBER', 'NO', '1'],
                        ['ORDERS', 'CREATED_AT', 'TIMESTAMP_NTZ', 'YES', '2'],
                        ['ORDERS', 'META', 'VARIANT', 'YES', '3'],
                        ['ORDERS_VIEW', 'ID', 'NUMBER', 'YES', '1'],
                    ],
                )),
        ]);

        $schema = $this->transport()->introspect();

        $this->assertSame('snowflake', $schema['engine']);
        $this->assertCount(2, $schema['tables']);

        [$orders, $view] = $schema['tables'];

        $this->assertSame('table', $orders['type']);
        // Snowflake's own counter — never a COUNT(*), which would resume the
        // warehouse and burn credits.
        $this->assertSame(4200, $orders['rowCount']);
        $this->assertSame([
            ['name' => 'ID', 'type' => 'NUMBER', 'isPrimary' => false, 'isForeign' => false, 'allowNull' => false, 'references' => null],
            ['name' => 'CREATED_AT', 'type' => 'TIMESTAMP_NTZ', 'isPrimary' => false, 'isForeign' => false, 'allowNull' => true, 'references' => null],
            ['name' => 'META', 'type' => 'VARIANT', 'isPrimary' => false, 'isForeign' => false, 'allowNull' => true, 'references' => null],
        ], $orders['columns']);
        $this->assertSame([], $orders['indexes']);

        $this->assertSame('view', $view['type']);
        $this->assertNull($view['rowCount']);

        // Two round trips for the whole schema — never one per table — and the
        // schema is a BIND, not a splice.
        Http::assertSentCount(2);
        $body = $this->sentBody();
        $this->assertStringContainsString('"ANALYTICS".INFORMATION_SCHEMA.TABLES', $body['statement']);
        $this->assertSame(['1' => ['type' => 'TEXT', 'value' => 'PUBLIC']], $body['bindings']);
    }

    public function test_table_structure_binds_the_schema_and_table(): void
    {
        $this->fake([$this->payload(
            [
                $this->column('TABLE_NAME', 'text'),
                $this->column('COLUMN_NAME', 'text'),
                $this->column('DATA_TYPE', 'text'),
                $this->column('IS_NULLABLE', 'text'),
                $this->column('ORDINAL_POSITION', 'fixed'),
            ],
            [['ORDERS', 'ID', 'NUMBER', 'NO', '1']],
        )]);

        $structure = $this->transport()->tableStructure('ORDERS');

        $this->assertSame('ORDERS', $structure['name']);
        $this->assertFalse($structure['columns'][0]['allowNull']);
        $this->assertSame([
            '1' => ['type' => 'TEXT', 'value' => 'PUBLIC'],
            '2' => ['type' => 'TEXT', 'value' => 'ORDERS'],
        ], $this->sentBody()['bindings']);
    }

    public function test_explain_wraps_an_already_guarded_statement(): void
    {
        $this->fake([$this->payload(
            [$this->column('operation', 'text'), $this->column('objects', 'text')],
            [['TableScan', 'ANALYTICS.PUBLIC.ORDERS'], ['Aggregate', '']],
        )]);

        $plan = $this->transport()->explain('select count(*) from "ORDERS"');

        $this->assertSame('snowflake', $plan['driver']);
        $this->assertSame('TableScan', $plan['rows'][0]['operation']);
        $this->assertSame(
            'EXPLAIN USING TABULAR select count(*) from "ORDERS"',
            $this->sentBody()['statement'],
        );
    }

    public function test_explain_still_refuses_a_write_statement(): void
    {
        Http::fake();

        $this->expectException(RuntimeException::class);
        $this->expectExceptionMessage('read-only');

        try {
            $this->transport()->explain('drop table orders');
        } finally {
            Http::assertNothingSent();
        }
    }

    public function test_ping_reports_the_server_version(): void
    {
        $this->fake([$this->payload([$this->column('VERSION', 'text')], [['9.4.2']])]);

        $ping = $this->transport()->ping();

        $this->assertTrue($ping['ok']);
        $this->assertSame('9.4.2', $ping['version']);
        $this->assertIsInt($ping['latencyMs']);
    }

    // ── opt-in live warehouse ─────────────────────────────────────────────

    /**
     * Runs the real wire against a real account when MD_TEST_SNOWFLAKE_ACCOUNT
     * is set, e.g.
     *
     *   MD_TEST_SNOWFLAKE_ACCOUNT=myorg-myaccount
     *   MD_TEST_SNOWFLAKE_USER=MAD_DASH
     *   MD_TEST_SNOWFLAKE_KEY=/path/to/rsa_key.p8
     *   MD_TEST_SNOWFLAKE_PASSPHRASE=            # optional
     *   MD_TEST_SNOWFLAKE_DATABASE=ANALYTICS
     *   MD_TEST_SNOWFLAKE_SCHEMA=PUBLIC          # optional
     *   MD_TEST_SNOWFLAKE_WAREHOUSE=BI_WH        # optional
     *   MD_TEST_SNOWFLAKE_ROLE=MAD_DASH_READER   # optional
     *
     * Everything above already covers the request/response contract, so this
     * only proves the SERVICE agrees with it — the session parameters are
     * accepted as we send them, the bindings bind, and the date bucket
     * fragments really evaluate.
     */
    public function test_real_snowflake_when_configured(): void
    {
        $account = getenv('MD_TEST_SNOWFLAKE_ACCOUNT');
        $keyPath = getenv('MD_TEST_SNOWFLAKE_KEY');
        if (! $account || ! $keyPath || ! is_file((string) $keyPath)) {
            $this->markTestSkipped('MD_TEST_SNOWFLAKE_ACCOUNT/_KEY not set — live Snowflake run skipped.');
        }

        $transport = new SnowflakeHttpTransport(
            account: (string) $account,
            user: getenv('MD_TEST_SNOWFLAKE_USER') ?: 'MAD_DASH',
            privateKey: (string) file_get_contents((string) $keyPath),
            passphrase: getenv('MD_TEST_SNOWFLAKE_PASSPHRASE') ?: null,
            database: getenv('MD_TEST_SNOWFLAKE_DATABASE') ?: 'ANALYTICS',
            options: array_filter([
                'schema' => getenv('MD_TEST_SNOWFLAKE_SCHEMA') ?: null,
                'warehouse' => getenv('MD_TEST_SNOWFLAKE_WAREHOUSE') ?: null,
                'role' => getenv('MD_TEST_SNOWFLAKE_ROLE') ?: null,
            ]),
        );

        try {
            $ping = $transport->ping();
            $this->assertTrue($ping['ok']);
            $this->assertNotSame('', (string) $ping['version']);

            $dialect = HeadlessConnectionFactory::dialect('snowflake');
            $result = $transport->run(
                'SELECT '.$dialect->dateTrunc("to_date('2025-01-19')", 'week').' AS w, ? AS echoed',
                ['hello'],
            );

            $this->assertSame('2025-01-13', substr((string) $result['rows'][0][0], 0, 10));
            $this->assertSame('hello', $result['rows'][0][1]);
        } finally {
            $transport->close();
        }
    }
}
