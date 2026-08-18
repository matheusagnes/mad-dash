<?php

namespace Tests\Feature;

use App\Services\DatabaseManager\Transport\ClickHouseHttpTransport;
use App\Services\Semantic\HeadlessConnectionFactory;
use App\Services\Widgets\QueryErrorTranslator;
use App\Support\ErrorCodes;
use Illuminate\Http\Client\ConnectionException;
use Illuminate\Http\Client\Request;
use Illuminate\Support\Facades\Http;
use PHPUnit\Framework\Attributes\DataProvider;
use RuntimeException;
use Tests\TestCase;

/**
 * The ClickHouse HTTP wire, asserted with Http::fake — no server involved.
 *
 * What is pinned here is everything that would otherwise only be visible on a
 * live host: the SQL really travels in the request BODY, values really travel
 * as `param_*` fields (never spliced into the SQL), the read-only + budget
 * settings are really on every request in the right ORDER, the JSONCompact
 * envelope is really parsed into the {columns, rows} shape the rest of
 * mad-dash consumes, and a ClickHouse error body really becomes the ApiException
 * the frontend already knows.
 *
 * Running the same expectations against a live server is opt-in through
 * MD_TEST_CLICKHOUSE_URL (see the last test).
 */
class ClickHouseTransportTest extends TestCase
{
    /** A JSONCompact envelope, the way ClickHouse serializes one. */
    private function envelope(array $meta, array $data): array
    {
        return [
            'meta' => $meta,
            'data' => $data,
            'rows' => count($data),
            'statistics' => ['elapsed' => 0.001, 'rows_read' => count($data), 'bytes_read' => 8],
        ];
    }

    private function transport(array $overrides = []): ClickHouseHttpTransport
    {
        return new ClickHouseHttpTransport(
            host: $overrides['host'] ?? 'ch.example.com',
            port: array_key_exists('port', $overrides) ? $overrides['port'] : 8123,
            database: $overrides['database'] ?? 'analytics',
            username: $overrides['username'] ?? 'reader',
            password: $overrides['password'] ?? 'secret-pw',
            readOnly: $overrides['readOnly'] ?? true,
            options: $overrides['options'] ?? [],
        );
    }

    /** Query string of the single request that was sent. */
    private function sentQuery(): array
    {
        $query = [];
        Http::assertSent(function (Request $request) use (&$query) {
            parse_str((string) parse_url($request->url(), PHP_URL_QUERY), $query);

            return true;
        });

        return $query;
    }

    // ── request shape ─────────────────────────────────────────────────────

    public function test_the_sql_travels_in_the_body_and_values_travel_as_parameters(): void
    {
        Http::fake([
            '*' => Http::response($this->envelope(
                [['name' => 'status', 'type' => 'String'], ['name' => 'n', 'type' => 'UInt64']],
                [['paid', 3]],
            )),
        ]);

        $result = $this->transport()->run(
            'select `status`, count(*) as `n` from `orders` where `status` = ? group by `status`',
            ['paid'],
        );

        Http::assertSent(function (Request $request) {
            // The statement itself is the raw body — with the `?` rewritten to
            // a NATIVE ClickHouse parameter reference, never to a value.
            $this->assertSame(
                'select `status`, count(*) as `n` from `orders` '
                .'where `status` = {md_p0:String} group by `status`',
                $request->body(),
            );
            $this->assertStringNotContainsString('paid', $request->body());
            $this->assertSame('POST', $request->method());

            return true;
        });

        // …and the value rides alongside as a parameter field.
        $this->assertSame('paid', $this->sentQuery()['param_md_p0']);

        $this->assertSame([
            ['name' => 'status', 'type' => 'String'],
            ['name' => 'n', 'type' => 'UInt64'],
        ], $result['columns']);
        $this->assertSame([['paid', 3]], $result['rows']);
        $this->assertSame(1, $result['rowCount']);
        $this->assertIsInt($result['execMs']);
    }

    public function test_named_placeholders_keep_their_names_and_infer_their_types(): void
    {
        Http::fake(['*' => Http::response($this->envelope([['name' => 'x', 'type' => 'UInt8']], [[1]]))]);

        $this->transport()->run(
            'select 1 as x from t where (:opt is null or c = :opt) and n > :n and f = :f and b = :b',
            ['opt' => null, 'n' => 5, 'f' => 1.5, 'b' => true],
        );

        Http::assertSent(function (Request $request) {
            $this->assertSame(
                'select 1 as x from t where ({opt:Nullable(String)} is null or c = {opt:Nullable(String)}) '
                .'and n > {n:Int64} and f = {f:Float64} and b = {b:UInt8}',
                $request->body(),
            );

            return true;
        });

        $query = $this->sentQuery();
        // `\N` is the text spelling of NULL for a Nullable type — it is what
        // makes `(:opt IS NULL OR …)` behave like it does on the PDO engines.
        $this->assertSame('\\N', $query['param_opt']);
        $this->assertSame('5', $query['param_n']);
        $this->assertSame('1.5', $query['param_f']);
        $this->assertSame('1', $query['param_b']);
    }

    public function test_a_marker_inside_a_literal_or_comment_is_never_rewritten(): void
    {
        Http::fake(['*' => Http::response($this->envelope([['name' => 'x', 'type' => 'String']], [['?']]))]);

        $this->transport()->run("select '?' as x -- keep :this\nfrom t where c = ?", ['v']);

        Http::assertSent(function (Request $request) {
            $this->assertSame(
                "select '?' as x -- keep :this\nfrom t where c = {md_p0:String}",
                $request->body(),
            );

            return true;
        });
    }

    public function test_every_request_carries_the_read_only_and_budget_settings(): void
    {
        config()->set('mad-dash.timeouts.statement_ms', 20000);
        config()->set('mad-dash.limits.render_rows', 1000);

        Http::fake(['*' => Http::response($this->envelope([['name' => 'x', 'type' => 'UInt8']], [[1]]))]);

        $this->transport()->run('select 1 as x');

        $query = $this->sentQuery();
        $this->assertSame('1', $query['readonly']);
        $this->assertSame('20', $query['max_execution_time']);
        // +1 leaves room for ResultLimiter's truncation sentinel row.
        $this->assertSame('1001', $query['max_result_rows']);
        $this->assertSame('break', $query['result_overflow_mode']);
        $this->assertSame('JSONCompact', $query['default_format']);
        $this->assertSame('0', $query['output_format_json_quote_64bit_integers']);
        $this->assertSame('analytics', $query['database']);
    }

    public function test_readonly_comes_last_so_the_budgets_can_still_be_set(): void
    {
        Http::fake(['*' => Http::response($this->envelope([['name' => 'x', 'type' => 'UInt8']], [[1]]))]);

        $this->transport()->run('select 1 as x');

        Http::assertSent(function (Request $request) {
            $raw = (string) parse_url($request->url(), PHP_URL_QUERY);

            // ClickHouse applies URL settings left to right and readonly=1
            // forbids changing settings AFTER it — so the order is load-bearing,
            // not cosmetic.
            $this->assertLessThan(
                strpos($raw, 'readonly=1'),
                strpos($raw, 'max_execution_time='),
                'max_execution_time must be set before readonly=1',
            );
            $this->assertLessThan(strpos($raw, 'readonly=1'), strpos($raw, 'max_result_rows='));

            return true;
        });
    }

    public function test_credentials_travel_as_basic_auth_not_url_parameters(): void
    {
        Http::fake(['*' => Http::response($this->envelope([['name' => 'x', 'type' => 'UInt8']], [[1]]))]);

        $this->transport()->run('select 1 as x');

        Http::assertSent(function (Request $request) {
            $this->assertSame(
                'Basic '.base64_encode('reader:secret-pw'),
                $request->header('Authorization')[0] ?? null,
            );
            // A password in the query string would land in every proxy log.
            $this->assertStringNotContainsString('secret-pw', $request->url());

            return true;
        });
    }

    public function test_the_endpoint_follows_the_secure_option(): void
    {
        Http::fake(['*' => Http::response($this->envelope([['name' => 'x', 'type' => 'UInt8']], [[1]]))]);

        $this->transport(['port' => null, 'options' => ['secure' => true]])->run('select 1 as x');

        Http::assertSent(fn (Request $request) => str_starts_with($request->url(), 'https://ch.example.com:8443/'));
    }

    // ── read-only belt ────────────────────────────────────────────────────

    public function test_a_write_statement_is_refused_before_a_socket_is_opened(): void
    {
        Http::fake();

        $this->expectException(RuntimeException::class);
        $this->expectExceptionMessage('read-only');

        try {
            $this->transport()->run('insert into t values (1)');
        } finally {
            Http::assertNothingSent();
        }
    }

    // ── response parsing ──────────────────────────────────────────────────

    public function test_a_response_that_is_not_jsoncompact_is_refused(): void
    {
        Http::fake(['*' => Http::response('1', 200, ['Content-Type' => 'text/tab-separated-values'])]);

        $this->expectException(RuntimeException::class);
        $this->expectExceptionMessage('unexpected response body');

        $this->transport()->run('select 1');
    }

    // ── errors ────────────────────────────────────────────────────────────

    public function test_a_clickhouse_error_body_survives_into_the_exception(): void
    {
        Http::fake(['*' => Http::response(
            "Code: 47. DB::Exception: Unknown identifier: totl. (UNKNOWN_IDENTIFIER)\n",
            400,
        )]);

        try {
            $this->transport()->run('select totl from orders');
            $this->fail('a 4xx must throw');
        } catch (RuntimeException $e) {
            $this->assertStringContainsString('ClickHouse HTTP 400', $e->getMessage());
            $this->assertStringContainsString('UNKNOWN_IDENTIFIER', $e->getMessage());
        }
    }

    /**
     * @return array<string, array{string, int, string, ?string}>
     */
    public static function errorProvider(): array
    {
        return [
            'unknown column' => [
                'Code: 47. DB::Exception: Unknown identifier: totl. (UNKNOWN_IDENTIFIER)',
                400, ErrorCodes::QUERY_FAILED, 'unknown_column',
            ],
            'syntax error' => [
                'Code: 62. DB::Exception: Syntax error: failed at position 8. (SYNTAX_ERROR)',
                400, ErrorCodes::QUERY_FAILED, 'syntax_error',
            ],
            'readonly violation' => [
                'Code: 164. DB::Exception: Cannot execute query in readonly mode. (READONLY)',
                403, ErrorCodes::QUERY_FAILED, 'permission_denied',
            ],
            'not enough privileges' => [
                'Code: 497. DB::Exception: reader: Not enough privileges. (ACCESS_DENIED)',
                403, ErrorCodes::QUERY_FAILED, 'permission_denied',
            ],
            'timeout' => [
                'Code: 159. DB::Exception: Timeout exceeded: elapsed 20.1 seconds, maximum: 20. (TIMEOUT_EXCEEDED)',
                400, ErrorCodes::QUERY_TIMEOUT, 'timeout',
            ],
            'bad credentials' => [
                'Code: 516. DB::Exception: reader: Authentication failed: password is incorrect, '
                    .'or there is no user with such name. (AUTHENTICATION_FAILED)',
                403, ErrorCodes::DATASOURCE_UNREACHABLE, null,
            ],
            'unknown database' => [
                'Code: 81. DB::Exception: Database nope does not exist. (UNKNOWN_DATABASE)',
                404, ErrorCodes::DATASOURCE_UNREACHABLE, null,
            ],
        ];
    }

    #[DataProvider('errorProvider')]
    public function test_clickhouse_errors_translate_to_the_shared_api_codes(
        string $body,
        int $status,
        string $code,
        ?string $hint,
    ): void {
        Http::fake(['*' => Http::response($body, $status)]);

        try {
            $this->transport()->run('select 1');
            $this->fail('a failed response must throw');
        } catch (RuntimeException $e) {
            $api = (new QueryErrorTranslator)->translate($e, exposeDriverMessage: true);
            $this->assertSame($code, $api->errorCode);
            $this->assertSame($hint, $api->details['hint'] ?? null);
            // The raw text is only ever exposed to owners/admins, never by default.
            $this->assertStringContainsString('DB::Exception', $api->details['driverMessage']);
        }
    }

    public function test_an_unreachable_host_translates_to_datasource_unreachable(): void
    {
        Http::fake(fn () => throw new ConnectionException(
            'cURL error 7: Failed to connect to ch.example.com port 8123: Connection refused',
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

    // ── introspection ─────────────────────────────────────────────────────

    public function test_introspection_reads_system_tables_and_columns_in_two_requests(): void
    {
        Http::fake([
            '*' => Http::sequence()
                ->push($this->envelope(
                    [
                        ['name' => 'name', 'type' => 'String'],
                        ['name' => 'engine', 'type' => 'String'],
                        ['name' => 'total_rows', 'type' => 'Nullable(UInt64)'],
                    ],
                    [
                        ['orders', 'MergeTree', 4200],
                        ['orders_view', 'View', null],
                        ['events', 'Distributed', null],
                    ],
                ))
                ->push($this->envelope(
                    [
                        ['name' => 'table', 'type' => 'String'],
                        ['name' => 'name', 'type' => 'String'],
                        ['name' => 'type', 'type' => 'String'],
                        ['name' => 'is_in_primary_key', 'type' => 'UInt8'],
                    ],
                    [
                        ['orders', 'id', 'UInt64', 1],
                        ['orders', 'country', 'LowCardinality(String)', 0],
                        ['orders', 'total', 'Nullable(Decimal(10, 2))', 0],
                        ['orders_view', 'id', 'UInt64', 0],
                    ],
                )),
        ]);

        $schema = $this->transport()->introspect();

        $this->assertSame('clickhouse', $schema['engine']);
        $this->assertCount(3, $schema['tables']);

        [$orders, $view, $events] = $schema['tables'];

        $this->assertSame('table', $orders['type']);
        $this->assertSame(4200, $orders['rowCount']);
        $this->assertSame([
            ['name' => 'id', 'type' => 'UInt64', 'isPrimary' => true, 'isForeign' => false, 'allowNull' => false, 'references' => null],
            ['name' => 'country', 'type' => 'LowCardinality(String)', 'isPrimary' => false, 'isForeign' => false, 'allowNull' => false, 'references' => null],
            ['name' => 'total', 'type' => 'Nullable(Decimal(10, 2))', 'isPrimary' => false, 'isForeign' => false, 'allowNull' => true, 'references' => null],
        ], $orders['columns']);
        // ClickHouse has no secondary indexes; the sparse primary key is
        // reported per column instead.
        $this->assertSame([], $orders['indexes']);

        $this->assertSame('view', $view['type']);
        $this->assertNull($view['rowCount'], 'views never report a row count');
        $this->assertNull($events['rowCount'], 'engines that cannot count cheaply report null');

        // Exactly two round trips for the whole database — never one per table.
        Http::assertSentCount(2);
        Http::assertSent(fn (Request $request) => str_contains($request->url(), 'param_db=analytics'));
    }

    public function test_table_structure_binds_the_table_name(): void
    {
        Http::fake(['*' => Http::response($this->envelope(
            [
                ['name' => 'table', 'type' => 'String'],
                ['name' => 'name', 'type' => 'String'],
                ['name' => 'type', 'type' => 'String'],
                ['name' => 'is_in_primary_key', 'type' => 'UInt8'],
            ],
            [['orders', 'id', 'UInt64', 1]],
        ))]);

        $structure = $this->transport()->tableStructure('orders');

        $this->assertSame('orders', $structure['name']);
        $this->assertTrue($structure['columns'][0]['isPrimary']);

        $query = $this->sentQuery();
        $this->assertSame('analytics', $query['param_db']);
        $this->assertSame('orders', $query['param_t']);
    }

    public function test_ping_reports_the_server_version(): void
    {
        Http::fake(['*' => Http::response($this->envelope(
            [['name' => 'version', 'type' => 'String']],
            [['24.8.4.13']],
        ))]);

        $ping = $this->transport()->ping();

        $this->assertTrue($ping['ok']);
        $this->assertSame('24.8.4.13', $ping['version']);
        $this->assertIsInt($ping['latencyMs']);
        Http::assertSent(fn (Request $request) => $request->body() === 'SELECT version() AS version');
    }

    public function test_explain_asks_clickhouse_for_the_plan(): void
    {
        Http::fake(['*' => Http::response($this->envelope(
            [['name' => 'explain', 'type' => 'String']],
            [['Expression ((Projection + Before ORDER BY))'], ['  ReadFromMergeTree (analytics.orders)']],
        ))]);

        $plan = $this->transport()->explain('select 1');

        $this->assertSame('clickhouse', $plan['driver']);
        $this->assertSame('Expression ((Projection + Before ORDER BY))', $plan['rows'][0]['explain']);
        Http::assertSent(fn (Request $request) => $request->body() === 'EXPLAIN select 1');
    }

    // ── opt-in live server ────────────────────────────────────────────────

    /**
     * Runs the real wire against a real server when MD_TEST_CLICKHOUSE_URL is
     * set, e.g.
     *
     *   MD_TEST_CLICKHOUSE_URL=http://localhost:8123
     *   MD_TEST_CLICKHOUSE_DATABASE=default
     *   MD_TEST_CLICKHOUSE_USER=default
     *   MD_TEST_CLICKHOUSE_PASSWORD=
     *
     * Everything above already covers the request/response contract, so this
     * only proves the server AGREES with it — the settings are accepted in the
     * order we send them, JSONCompact really comes back, and the date bucket
     * fragments really evaluate.
     */
    public function test_real_clickhouse_when_configured(): void
    {
        $url = getenv('MD_TEST_CLICKHOUSE_URL');
        if (! $url) {
            $this->markTestSkipped('MD_TEST_CLICKHOUSE_URL not set — live ClickHouse run skipped.');
        }

        $parts = parse_url((string) $url);
        $transport = new ClickHouseHttpTransport(
            host: (string) ($parts['host'] ?? 'localhost'),
            port: isset($parts['port']) ? (int) $parts['port'] : null,
            database: getenv('MD_TEST_CLICKHOUSE_DATABASE') ?: 'default',
            username: getenv('MD_TEST_CLICKHOUSE_USER') ?: 'default',
            password: getenv('MD_TEST_CLICKHOUSE_PASSWORD') ?: '',
            options: ['secure' => ($parts['scheme'] ?? 'http') === 'https'],
        );

        try {
            $ping = $transport->ping();
            $this->assertTrue($ping['ok']);
            $this->assertNotSame('', (string) $ping['version']);

            // A parameterized query, a Monday-start week and a timezone
            // conversion in one statement.
            $dialect = HeadlessConnectionFactory::dialect('clickhouse');
            $result = $transport->run(
                'SELECT '.$dialect->dateTrunc("toDate('2025-01-19')", 'week').' AS w, ? AS echoed',
                ['hello'],
            );

            $this->assertSame('2025-01-13', substr((string) $result['rows'][0][0], 0, 10));
            $this->assertSame('hello', $result['rows'][0][1]);
        } finally {
            $transport->close();
        }
    }

    public function test_a_writable_source_omits_readonly_but_keeps_the_budgets(): void
    {
        // Same rule PdoTransport::prime() follows: the read-only SWITCH is only
        // applied to a read-only source. Every connector defaults to read-only,
        // so this is the opt-out path, not the common one.
        Http::fake(['*' => Http::response($this->envelope([['name' => 'x', 'type' => 'UInt8']], [[1]]))]);

        $this->transport(['readOnly' => false])->run('select 1 as x');

        $query = $this->sentQuery();
        $this->assertArrayNotHasKey('readonly', $query);
        $this->assertSame('break', $query['result_overflow_mode']);
        $this->assertSame('JSONCompact', $query['default_format']);
    }

    public function test_an_error_inside_a_200_body_is_not_mistaken_for_an_empty_result(): void
    {
        // ClickHouse cannot change the status code once it has started
        // streaming, so a late failure is appended to the JSON body instead.
        Http::fake(['*' => Http::response([
            'meta' => [['name' => 'x', 'type' => 'UInt8']],
            'data' => [],
            'rows' => 0,
            'exception' => 'Code: 241. DB::Exception: Memory limit exceeded. (MEMORY_LIMIT_EXCEEDED)',
        ])]);

        $this->expectException(RuntimeException::class);
        $this->expectExceptionMessage('MEMORY_LIMIT_EXCEEDED');

        $this->transport()->run('select 1');
    }

    public function test_a_statement_with_no_result_set_reports_zero_rows(): void
    {
        // ClickHouse answers a statement that produces no result set with an
        // EMPTY body, not an empty envelope. mad-dash never issues one, but a
        // `read_only = false` source can, and PdoTransport reports those as
        // zero rows rather than an error.
        Http::fake(['*' => Http::response('', 200)]);

        $result = $this->transport(['readOnly' => false])->run('optimize table t final');

        $this->assertSame([], $result['columns']);
        $this->assertSame([], $result['rows']);
        $this->assertSame(0, $result['rowCount']);
    }
}
