<?php

namespace Tests\Feature;

use App\Services\DatabaseManager\Transport\BigQueryHttpTransport;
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
 * The BigQuery REST wire, asserted against RECORDED response payloads with
 * Http::fake — no Google account involved.
 *
 * What is pinned here is everything that would otherwise only be visible
 * against a live project: the OAuth2 assertion is really signed and exchanged
 * (and cached, and re-minted on a 401), values really travel as typed
 * `queryParameters` and never inside the SQL, the cost cap and the job
 * timeouts are really on every request, an unfinished job is really polled,
 * BigQuery's string-encoded scalars really become typed cells (epoch seconds →
 * a readable timestamp, STRUCT/ARRAY → JSON text), and a BigQuery error body
 * really becomes the ApiException the frontend already knows.
 *
 * Running the same expectations against a real project is opt-in through
 * MD_TEST_BIGQUERY_CREDENTIALS (see the last test).
 */
class BigQueryTransportTest extends TestCase
{
    private const TOKEN_URL = 'https://oauth2.googleapis.com/token';

    protected function setUp(): void
    {
        parent::setUp();
        // The token cache is process-wide by design; tests must not inherit
        // one another's token.
        cache()->flush();
    }

    private function transport(array $overrides = []): BigQueryHttpTransport
    {
        return new BigQueryHttpTransport(
            dataset: $overrides['dataset'] ?? 'analytics',
            credentials: array_key_exists('credentials', $overrides)
                ? $overrides['credentials']
                : TestRsaKey::serviceAccountJson(),
            options: $overrides['options'] ?? ['location' => 'US'],
        );
    }

    /** The oauth2 token response Google returns for a JWT-bearer grant. */
    private function tokenResponse(int $expiresIn = 3599): array
    {
        return ['access_token' => 'ya29.fake-token', 'expires_in' => $expiresIn, 'token_type' => 'Bearer'];
    }

    /**
     * A `jobs.query` response, shaped exactly the way BigQuery serializes one:
     * every scalar is a STRING, rows are `{f: [{v: …}]}`.
     */
    private function queryResponse(array $fields, array $rows, array $extra = []): array
    {
        return $extra + [
            'kind' => 'bigquery#queryResponse',
            'schema' => ['fields' => $fields],
            'jobReference' => ['projectId' => 'acme-analytics', 'jobId' => 'job_abc', 'location' => 'US'],
            'totalRows' => (string) count($rows),
            'rows' => array_map(
                fn (array $cells) => ['f' => array_map(fn ($v) => ['v' => $v], $cells)],
                $rows,
            ),
            'totalBytesProcessed' => '10485760',
            'jobComplete' => true,
            'cacheHit' => false,
        ];
    }

    /** Fakes the token endpoint plus one query response. */
    private function fake(array $queryResponses): void
    {
        Http::fake([
            self::TOKEN_URL => Http::response($this->tokenResponse()),
            'bigquery.googleapis.com/*' => count($queryResponses) === 1
                ? Http::response($queryResponses[0])
                : array_reduce(
                    $queryResponses,
                    fn ($sequence, $payload) => $sequence->push($payload),
                    Http::sequence(),
                ),
        ]);
    }

    /** The decoded JSON body of the first request sent to the BigQuery API. */
    private function sentJobBody(): array
    {
        $body = [];
        Http::assertSent(function (Request $request) use (&$body) {
            if (str_contains($request->url(), 'bigquery.googleapis.com') && $body === []) {
                $body = $request->data();
            }

            return true;
        });

        return $body;
    }

    // ── authentication ────────────────────────────────────────────────────

    public function test_the_access_token_is_minted_from_a_signed_jwt_assertion(): void
    {
        $this->fake([$this->queryResponse([['name' => 'x', 'type' => 'INTEGER']], [['1']])]);

        $this->transport()->run('select 1 as x');

        Http::assertSent(function (Request $request) {
            if (! str_starts_with($request->url(), self::TOKEN_URL)) {
                return false;
            }

            $this->assertSame('urn:ietf:params:oauth:grant-type:jwt-bearer', $request['grant_type']);

            // The assertion is a real RS256 JWT carrying the service account's
            // identity and the BigQuery scope.
            [$header, $claims] = array_map(
                fn (string $part) => json_decode(base64_decode(strtr($part, '-_', '+/')), true),
                array_slice(explode('.', (string) $request['assertion']), 0, 2),
            );
            $this->assertSame('RS256', $header['alg']);
            $this->assertSame('aa11bb22cc33', $header['kid']);
            $this->assertSame('mad-dash@acme-analytics.iam.gserviceaccount.com', $claims['iss']);
            $this->assertSame('https://www.googleapis.com/auth/bigquery', $claims['scope']);
            $this->assertSame(self::TOKEN_URL, $claims['aud']);

            // The PRIVATE KEY itself never goes on the wire.
            $this->assertStringNotContainsString('PRIVATE KEY', (string) $request['assertion']);

            return true;
        });

        Http::assertSent(fn (Request $request) => str_contains($request->url(), 'bigquery.googleapis.com')
            && $request->header('Authorization')[0] === 'Bearer ya29.fake-token');
    }

    public function test_the_token_is_cached_across_statements(): void
    {
        $this->fake([
            $this->queryResponse([['name' => 'x', 'type' => 'INTEGER']], [['1']]),
            $this->queryResponse([['name' => 'x', 'type' => 'INTEGER']], [['2']]),
        ]);

        $transport = $this->transport();
        $transport->run('select 1 as x');
        $transport->run('select 2 as x');

        // Two queries, ONE token exchange — otherwise every widget render would
        // pay a second round trip.
        $tokenRequests = 0;
        Http::assertSent(function (Request $request) use (&$tokenRequests) {
            $tokenRequests += str_starts_with($request->url(), self::TOKEN_URL) ? 1 : 0;

            return true;
        });
        $this->assertSame(1, $tokenRequests);
    }

    public function test_a_401_drops_the_cached_token_and_retries_once(): void
    {
        Http::fake([
            self::TOKEN_URL => Http::sequence()
                ->push($this->tokenResponse())
                ->push(['access_token' => 'ya29.fresh-token', 'expires_in' => 3599]),
            'bigquery.googleapis.com/*' => Http::sequence()
                ->push(['error' => ['code' => 401, 'message' => 'Invalid Credentials']], 401)
                ->push($this->queryResponse([['name' => 'x', 'type' => 'INTEGER']], [['1']])),
        ]);

        $result = $this->transport()->run('select 1 as x');

        // Numbers stay STRINGS out of the transport (see the decoding test).
        $this->assertSame([['1']], $result['rows']);
        // The retry used a FRESH token — a revoked/rotated key recovers without
        // the user touching anything.
        Http::assertSent(fn (Request $request) => str_contains($request->url(), 'bigquery.googleapis.com')
            && ($request->header('Authorization')[0] ?? '') === 'Bearer ya29.fresh-token');
    }

    public function test_a_credentials_file_that_is_not_a_service_account_fails_with_a_useful_message(): void
    {
        Http::fake();

        try {
            $this->transport(['credentials' => json_encode(['type' => 'authorized_user', 'client_id' => 'x'])])
                ->run('select 1');
            $this->fail('a non-service-account key must throw');
        } catch (RuntimeException $e) {
            $this->assertStringContainsString('not a service-account key', $e->getMessage());
        }

        Http::assertNothingSent();
    }

    // ── request shape ─────────────────────────────────────────────────────

    public function test_the_sql_travels_as_a_job_and_values_travel_as_query_parameters(): void
    {
        $this->fake([$this->queryResponse(
            [['name' => 'status', 'type' => 'STRING'], ['name' => 'n', 'type' => 'INTEGER']],
            [['paid', '3']],
        )]);

        $result = $this->transport()->run(
            'select `status`, count(*) as `n` from `orders` where `status` = ? group by `status`',
            ['paid'],
        );

        $body = $this->sentJobBody();

        // The `?` became a NATIVE parameter reference, never a value.
        $this->assertSame(
            'select `status`, count(*) as `n` from `orders` '
            .'where `status` = @md_p0 group by `status`',
            $body['query'],
        );
        $this->assertStringNotContainsString('paid', $body['query']);
        $this->assertSame('NAMED', $body['parameterMode']);
        $this->assertSame([[
            'name' => 'md_p0',
            'parameterType' => ['type' => 'STRING'],
            'parameterValue' => ['value' => 'paid'],
        ]], $body['queryParameters']);

        $this->assertSame([['name' => 'status', 'type' => 'STRING'], ['name' => 'n', 'type' => 'INTEGER']], $result['columns']);
        $this->assertSame([['paid', '3']], $result['rows']);
        $this->assertSame(1, $result['rowCount']);
        $this->assertIsInt($result['execMs']);
    }

    public function test_named_placeholders_keep_their_names_and_infer_their_types(): void
    {
        $this->fake([$this->queryResponse([['name' => 'x', 'type' => 'INTEGER']], [['1']])]);

        $this->transport()->run(
            'select 1 as x from t where (:opt is null or c = :opt) and n > :n and f = :f and b = :b',
            ['opt' => null, 'n' => 5, 'f' => 1.5, 'b' => true],
        );

        $body = $this->sentJobBody();

        $this->assertSame(
            'select 1 as x from t where (@opt is null or c = @opt) '
            .'and n > @n and f = @f and b = @b',
            $body['query'],
        );

        $byName = array_column($body['queryParameters'], null, 'name');
        // A repeated :name binds ONCE — BigQuery resolves each occurrence.
        $this->assertCount(4, $byName);
        $this->assertSame(['type' => 'STRING'], $byName['opt']['parameterType']);
        $this->assertNull($byName['opt']['parameterValue']['value']);
        $this->assertSame(['type' => 'INT64'], $byName['n']['parameterType']);
        $this->assertSame('5', $byName['n']['parameterValue']['value']);
        $this->assertSame(['type' => 'FLOAT64'], $byName['f']['parameterType']);
        $this->assertSame('1.5', $byName['f']['parameterValue']['value']);
        $this->assertSame(['type' => 'BOOL'], $byName['b']['parameterType']);
        $this->assertSame('true', $byName['b']['parameterValue']['value']);
    }

    public function test_a_marker_inside_a_literal_or_comment_is_never_rewritten(): void
    {
        $this->fake([$this->queryResponse([['name' => 'x', 'type' => 'STRING']], [['?']])]);

        $this->transport()->run("select '?' as x -- keep :this\nfrom t where c = ?", ['v']);

        $this->assertSame(
            "select '?' as x -- keep :this\nfrom t where c = @md_p0",
            $this->sentJobBody()['query'],
        );
    }

    public function test_every_job_carries_the_cost_cap_the_timeouts_and_the_default_dataset(): void
    {
        config()->set('mad-dash.timeouts.statement_ms', 20000);
        config()->set('mad-dash.limits.render_rows', 1000);
        config()->set('mad-dash.warehouse.bigquery.max_bytes_billed', 1073741824);

        $this->fake([$this->queryResponse([['name' => 'x', 'type' => 'INTEGER']], [['1']])]);

        $this->transport()->run('select 1 as x');
        $body = $this->sentJobBody();

        // The HARD cost ceiling: BigQuery refuses the job server-side rather
        // than billing a runaway scan.
        $this->assertSame('1073741824', $body['maximumBytesBilled']);
        $this->assertFalse($body['useLegacySql']);
        $this->assertFalse($body['dryRun']);
        $this->assertSame(20000, $body['timeoutMs']);
        $this->assertSame('20000', $body['jobTimeoutMs']);
        // +1 leaves room for ResultLimiter's truncation sentinel row.
        $this->assertSame(1001, $body['maxResults']);
        $this->assertSame('US', $body['location']);
        $this->assertSame(['app' => 'mad-dash'], $body['labels']);
        // The default dataset is what lets the semantic layer keep emitting
        // bare `orders` instead of project.dataset.orders.
        $this->assertSame(
            ['projectId' => 'acme-analytics', 'datasetId' => 'analytics'],
            $body['defaultDataset'],
        );
    }

    public function test_a_per_connection_cost_cap_overrides_the_instance_default(): void
    {
        config()->set('mad-dash.warehouse.bigquery.max_bytes_billed', 21474836480);

        $this->fake([$this->queryResponse([['name' => 'x', 'type' => 'INTEGER']], [['1']])]);

        $this->transport(['options' => ['location' => 'US', 'max_bytes_billed' => 500000000]])->run('select 1 as x');

        $this->assertSame('500000000', $this->sentJobBody()['maximumBytesBilled']);
    }

    public function test_the_project_falls_back_to_the_one_in_the_key_file(): void
    {
        $this->fake([$this->queryResponse([['name' => 'x', 'type' => 'INTEGER']], [['1']])]);

        // No project_id option at all.
        $this->transport(['options' => []])->run('select 1 as x');

        Http::assertSent(fn (Request $request) => ! str_contains($request->url(), 'bigquery.googleapis.com')
            || str_contains($request->url(), '/projects/acme-analytics/queries'));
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
            // BigQuery writes files OUT of the warehouse with this one.
            'export data' => ["export data options(uri='gs://b/*.csv') as select * from t"],
            'multi-statement script' => ['select 1; drop table orders'],
            'dml in a cte' => ['with x as (insert into t values (1)) select * from x'],
            'script' => ['begin select 1; end'],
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

    public function test_bigquery_string_encoded_scalars_become_typed_cells(): void
    {
        $this->fake([$this->queryResponse(
            [
                ['name' => 'id', 'type' => 'INTEGER', 'mode' => 'REQUIRED'],
                ['name' => 'amount', 'type' => 'NUMERIC', 'mode' => 'NULLABLE'],
                ['name' => 'paid', 'type' => 'BOOLEAN', 'mode' => 'NULLABLE'],
                ['name' => 'created_at', 'type' => 'TIMESTAMP', 'mode' => 'NULLABLE'],
                ['name' => 'day', 'type' => 'DATE', 'mode' => 'NULLABLE'],
                ['name' => 'payload', 'type' => 'BYTES', 'mode' => 'NULLABLE'],
                ['name' => 'missing', 'type' => 'STRING', 'mode' => 'NULLABLE'],
            ],
            [['42', '19.90', 'true', '1735689600.5', '2025-01-01', base64_encode('bin'), null]],
        )]);

        [$row] = $this->transport()->run('select * from orders')['rows'];

        // Numbers stay STRINGS out of the transport: ResultNormalizer owns the
        // product-wide precision rule and must not be second-guessed here.
        $this->assertSame('42', $row[0]);
        $this->assertSame('19.90', $row[1]);
        $this->assertTrue($row[2]);
        // Epoch seconds would be meaningless in a table cell.
        $this->assertSame('2025-01-01 00:00:00.5', $row[3]);
        $this->assertSame('2025-01-01', $row[4]);
        $this->assertSame(['__binary' => true, 'base64' => base64_encode('bin')], $row[5]);
        $this->assertNull($row[6]);
    }

    public function test_nested_and_repeated_columns_degrade_to_json_text(): void
    {
        $this->fake([$this->queryResponse(
            [
                ['name' => 'tags', 'type' => 'STRING', 'mode' => 'REPEATED'],
                [
                    'name' => 'customer',
                    'type' => 'RECORD',
                    'mode' => 'NULLABLE',
                    'fields' => [
                        ['name' => 'id', 'type' => 'INTEGER', 'mode' => 'NULLABLE'],
                        ['name' => 'name', 'type' => 'STRING', 'mode' => 'NULLABLE'],
                    ],
                ],
                [
                    'name' => 'items',
                    'type' => 'RECORD',
                    'mode' => 'REPEATED',
                    'fields' => [['name' => 'sku', 'type' => 'STRING', 'mode' => 'NULLABLE']],
                ],
            ],
            [[
                [['v' => 'a'], ['v' => 'b']],
                ['f' => [['v' => '7'], ['v' => 'Ana']]],
                [['v' => ['f' => [['v' => 'X-1']]]], ['v' => ['f' => [['v' => 'X-2']]]]],
            ]],
        )]);

        $result = $this->transport()->run('select * from orders');
        [$row] = $result['rows'];

        // A cell must be a scalar by the time it leaves the transport, so the
        // nested shapes become compact JSON instead of crashing the renderer.
        $this->assertSame('["a","b"]', $row[0]);
        $this->assertSame('{"id":"7","name":"Ana"}', $row[1]);
        $this->assertSame('[{"sku":"X-1"},{"sku":"X-2"}]', $row[2]);

        // A REPEATED column is announced as ARRAY: its cell holds a list, so
        // the element type would be a lie.
        $this->assertSame(
            [
                ['name' => 'tags', 'type' => 'ARRAY'],
                ['name' => 'customer', 'type' => 'RECORD'],
                ['name' => 'items', 'type' => 'ARRAY'],
            ],
            $result['columns'],
        );
    }

    public function test_an_unfinished_job_is_polled_until_it_completes(): void
    {
        Http::fake([
            self::TOKEN_URL => Http::response($this->tokenResponse()),
            'bigquery.googleapis.com/*' => Http::sequence()
                ->push([
                    'kind' => 'bigquery#queryResponse',
                    'jobReference' => ['projectId' => 'acme-analytics', 'jobId' => 'job_slow', 'location' => 'US'],
                    'jobComplete' => false,
                ])
                ->push($this->queryResponse([['name' => 'n', 'type' => 'INTEGER']], [['7']])),
        ]);

        $result = $this->transport()->run('select count(*) as n from orders');

        $this->assertSame([['7']], $result['rows']);
        Http::assertSent(fn (Request $request) => $request->method() === 'GET'
            && str_contains($request->url(), '/queries/job_slow')
            && str_contains($request->url(), 'location=US'));
    }

    public function test_paging_stops_at_the_row_cap(): void
    {
        config()->set('mad-dash.limits.render_rows', 2);

        $page = fn (array $rows, ?string $token) => $this->queryResponse(
            [['name' => 'n', 'type' => 'INTEGER']],
            $rows,
            $token === null ? [] : ['pageToken' => $token],
        );

        Http::fake([
            self::TOKEN_URL => Http::response($this->tokenResponse()),
            'bigquery.googleapis.com/*' => Http::sequence()
                ->push($page([['1'], ['2']], 'tok-1'))
                ->push($page([['3'], ['4']], 'tok-2'))
                // Never reached: the cap (2 + 1 sentinel) is hit above.
                ->push($page([['5']], null)),
        ]);

        $result = $this->transport()->run('select n from big');

        // render_rows + 1 sentinel row, then paging stops — degrade, not fail.
        $this->assertSame([['1'], ['2'], ['3']], $result['rows']);
    }

    // ── errors ────────────────────────────────────────────────────────────

    /**
     * @return array<string, array{array<string, mixed>, int, string, ?string}>
     */
    public static function errorProvider(): array
    {
        return [
            'unknown column' => [
                ['error' => ['code' => 400, 'message' => 'Unrecognized name: totl at [1:8]', 'errors' => [
                    ['reason' => 'invalidQuery', 'message' => 'Unrecognized name: totl at [1:8]'],
                ]]],
                400, ErrorCodes::QUERY_FAILED, 'unknown_column',
            ],
            'syntax error' => [
                ['error' => ['code' => 400, 'message' => 'Syntax error: Unexpected end of statement at [1:20]', 'errors' => [
                    ['reason' => 'invalidQuery', 'message' => 'Syntax error: Unexpected end of statement'],
                ]]],
                400, ErrorCodes::QUERY_FAILED, 'syntax_error',
            ],
            'missing role' => [
                ['error' => ['code' => 403, 'message' => 'Access Denied: Table acme:analytics.orders: User does not have bigquery.tables.getData permission.', 'errors' => [
                    ['reason' => 'accessDenied', 'message' => 'Access Denied'],
                ]]],
                403, ErrorCodes::QUERY_FAILED, 'permission_denied',
            ],
            'wrong project' => [
                ['error' => ['code' => 404, 'message' => 'Not found: Project acme-typo', 'errors' => [
                    ['reason' => 'notFound', 'message' => 'Not found: Project acme-typo'],
                ]]],
                404, ErrorCodes::DATASOURCE_UNREACHABLE, null,
            ],
            'wrong location' => [
                ['error' => ['code' => 404, 'message' => 'Not found: Dataset acme:analytics was not found in location US', 'errors' => [
                    ['reason' => 'notFound', 'message' => 'Not found: Dataset'],
                ]]],
                404, ErrorCodes::DATASOURCE_UNREACHABLE, null,
            ],
            'cost cap' => [
                ['error' => ['code' => 400, 'message' => 'Query exceeded limit for bytes billed: 21474836480. 32212254720 or higher required.', 'errors' => [
                    ['reason' => 'bytesBilledLimitExceeded', 'message' => 'Query exceeded limit for bytes billed'],
                ]]],
                400, ErrorCodes::QUERY_COST_LIMIT, 'cost_limit',
            ],
            'job timeout' => [
                ['error' => ['code' => 400, 'message' => 'Job execution was cancelled: Job timed out after 15s', 'errors' => [
                    ['reason' => 'stopped', 'message' => 'Job execution was cancelled'],
                ]]],
                400, ErrorCodes::QUERY_TIMEOUT, 'timeout',
            ],
        ];
    }

    #[DataProvider('errorProvider')]
    public function test_bigquery_errors_translate_to_the_shared_api_codes(
        array $body,
        int $status,
        string $code,
        ?string $hint,
    ): void {
        Http::fake([
            self::TOKEN_URL => Http::response($this->tokenResponse()),
            'bigquery.googleapis.com/*' => Http::response($body, $status),
        ]);

        try {
            $this->transport()->run('select 1');
            $this->fail('a failed response must throw');
        } catch (RuntimeException $e) {
            $api = (new QueryErrorTranslator)->translate($e, exposeDriverMessage: true);
            $this->assertSame($code, $api->errorCode);
            $this->assertSame($hint, $api->details['hint'] ?? null);
            // The raw text is only ever exposed to owners/admins.
            $this->assertStringContainsString('BigQuery HTTP', $api->details['driverMessage']);
        }
    }

    public function test_a_permission_error_explains_which_roles_are_missing(): void
    {
        Http::fake([
            self::TOKEN_URL => Http::response($this->tokenResponse()),
            'bigquery.googleapis.com/*' => Http::response(['error' => [
                'code' => 403,
                'message' => 'Access Denied: Table acme:analytics.orders',
                'errors' => [['reason' => 'accessDenied']],
            ]], 403),
        ]);

        try {
            $this->transport()->run('select 1');
            $this->fail('a 403 must throw');
        } catch (RuntimeException $e) {
            $this->assertStringContainsString('roles/bigquery.dataViewer', $e->getMessage());
            $this->assertStringContainsString('roles/bigquery.jobUser', $e->getMessage());
        }
    }

    public function test_a_job_that_fails_after_a_200_is_still_an_error(): void
    {
        Http::fake([
            self::TOKEN_URL => Http::response($this->tokenResponse()),
            'bigquery.googleapis.com/*' => Http::response([
                'kind' => 'bigquery#queryResponse',
                'jobComplete' => true,
                'errors' => [['reason' => 'invalidQuery', 'message' => 'Unrecognized name: totl']],
            ]),
        ]);

        // Without this check the query would look like an empty — but
        // successful — result set.
        $this->expectException(RuntimeException::class);
        $this->expectExceptionMessage('Unrecognized name');

        $this->transport()->run('select totl from orders');
    }

    public function test_an_unreachable_api_translates_to_datasource_unreachable(): void
    {
        Http::fake(fn () => throw new ConnectionException(
            'cURL error 6: Could not resolve host: bigquery.googleapis.com',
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

    // ── dry run / explain ─────────────────────────────────────────────────

    public function test_explain_is_a_dry_run_that_reports_the_cost_estimate(): void
    {
        config()->set('mad-dash.warehouse.bigquery.max_bytes_billed', 21474836480);

        Http::fake([
            self::TOKEN_URL => Http::response($this->tokenResponse()),
            'bigquery.googleapis.com/*' => Http::response([
                'kind' => 'bigquery#queryResponse',
                'schema' => ['fields' => [['name' => 'n', 'type' => 'INTEGER']]],
                'totalBytesProcessed' => '1288490188',
                'jobComplete' => true,
                'cacheHit' => false,
            ]),
        ]);

        $plan = $this->transport()->explain('select count(*) as n from orders');

        $this->assertSame('bigquery', $plan['driver']);
        $this->assertSame(1288490188, $plan['rows'][0]['bytesProcessed']);
        $this->assertSame('1.2 GB', $plan['rows'][0]['bytesProcessedHuman']);
        $this->assertSame('20 GB', $plan['rows'][0]['maximumBytesBilledHuman']);
        $this->assertTrue($plan['rows'][0]['withinCostCap']);

        // A dry run reads no table data — that is the whole point of asking
        // BEFORE running.
        $this->assertTrue($this->sentJobBody()['dryRun']);
    }

    public function test_explain_flags_a_query_that_would_blow_the_cost_cap(): void
    {
        config()->set('mad-dash.warehouse.bigquery.max_bytes_billed', 1048576);

        Http::fake([
            self::TOKEN_URL => Http::response($this->tokenResponse()),
            'bigquery.googleapis.com/*' => Http::response([
                'jobComplete' => true,
                'totalBytesProcessed' => '10737418240',
            ]),
        ]);

        $plan = $this->transport()->explain('select * from events');

        $this->assertFalse($plan['rows'][0]['withinCostCap']);
    }

    public function test_ping_uses_a_free_dry_run_and_reports_the_service_account(): void
    {
        Http::fake([
            self::TOKEN_URL => Http::response($this->tokenResponse()),
            'bigquery.googleapis.com/*' => Http::response(['jobComplete' => true, 'totalBytesProcessed' => '0']),
        ]);

        $ping = $this->transport()->ping();

        $this->assertTrue($ping['ok']);
        $this->assertStringContainsString('mad-dash@acme-analytics.iam.gserviceaccount.com', (string) $ping['version']);
        $this->assertIsInt($ping['latencyMs']);
        $this->assertTrue($this->sentJobBody()['dryRun']);
    }

    // ── introspection ─────────────────────────────────────────────────────

    public function test_introspection_reads_information_schema_in_three_requests(): void
    {
        Http::fake([
            self::TOKEN_URL => Http::response($this->tokenResponse()),
            'bigquery.googleapis.com/*' => Http::sequence()
                ->push($this->queryResponse(
                    [['name' => 'table_name', 'type' => 'STRING'], ['name' => 'table_type', 'type' => 'STRING']],
                    [['orders', 'BASE TABLE'], ['orders_view', 'VIEW']],
                ))
                ->push($this->queryResponse(
                    [
                        ['name' => 'table_name', 'type' => 'STRING'],
                        ['name' => 'column_name', 'type' => 'STRING'],
                        ['name' => 'data_type', 'type' => 'STRING'],
                        ['name' => 'is_nullable', 'type' => 'STRING'],
                        ['name' => 'ordinal_position', 'type' => 'INTEGER'],
                    ],
                    [
                        ['orders', 'id', 'INT64', 'NO', '1'],
                        ['orders', 'total', 'NUMERIC', 'YES', '2'],
                        ['orders', 'items', 'ARRAY<STRUCT<sku STRING>>', 'YES', '3'],
                        ['orders_view', 'id', 'INT64', 'YES', '1'],
                    ],
                ))
                ->push($this->queryResponse(
                    [['name' => 'table_name', 'type' => 'STRING'], ['name' => 'total_rows', 'type' => 'INTEGER']],
                    [['orders', '4200']],
                )),
        ]);

        $schema = $this->transport()->introspect();

        $this->assertSame('bigquery', $schema['engine']);
        $this->assertCount(2, $schema['tables']);

        [$orders, $view] = $schema['tables'];

        $this->assertSame('table', $orders['type']);
        $this->assertSame(4200, $orders['rowCount']);
        $this->assertSame([
            ['name' => 'id', 'type' => 'INT64', 'isPrimary' => false, 'isForeign' => false, 'allowNull' => false, 'references' => null],
            ['name' => 'total', 'type' => 'NUMERIC', 'isPrimary' => false, 'isForeign' => false, 'allowNull' => true, 'references' => null],
            ['name' => 'items', 'type' => 'ARRAY<STRUCT<sku STRING>>', 'isPrimary' => false, 'isForeign' => false, 'allowNull' => true, 'references' => null],
        ], $orders['columns']);
        // BigQuery has no b-tree indexes.
        $this->assertSame([], $orders['indexes']);

        $this->assertSame('view', $view['type']);
        $this->assertNull($view['rowCount'], 'views never report a row count');

        // Exactly three round trips for the whole dataset — never one per table.
        $queries = 0;
        Http::assertSent(function (Request $request) use (&$queries) {
            $queries += str_contains($request->url(), 'bigquery.googleapis.com') ? 1 : 0;

            return true;
        });
        $this->assertSame(3, $queries);
    }

    public function test_row_counts_are_skipped_when_the_connection_declares_no_location(): void
    {
        Http::fake([
            self::TOKEN_URL => Http::response($this->tokenResponse()),
            'bigquery.googleapis.com/*' => Http::sequence()
                ->push($this->queryResponse(
                    [['name' => 'table_name', 'type' => 'STRING'], ['name' => 'table_type', 'type' => 'STRING']],
                    [['orders', 'BASE TABLE']],
                ))
                ->push($this->queryResponse(
                    [
                        ['name' => 'table_name', 'type' => 'STRING'],
                        ['name' => 'column_name', 'type' => 'STRING'],
                        ['name' => 'data_type', 'type' => 'STRING'],
                        ['name' => 'is_nullable', 'type' => 'STRING'],
                        ['name' => 'ordinal_position', 'type' => 'INTEGER'],
                    ],
                    [['orders', 'id', 'INT64', 'NO', '1']],
                )),
        ]);

        // TABLE_STORAGE is region-scoped, so with no location there is nothing
        // to address — that degrades to "no counts", never to a failure.
        $schema = $this->transport(['options' => []])->introspect();

        $this->assertNull($schema['tables'][0]['rowCount']);
    }

    public function test_table_structure_binds_the_table_name(): void
    {
        $this->fake([$this->queryResponse(
            [
                ['name' => 'table_name', 'type' => 'STRING'],
                ['name' => 'column_name', 'type' => 'STRING'],
                ['name' => 'data_type', 'type' => 'STRING'],
                ['name' => 'is_nullable', 'type' => 'STRING'],
                ['name' => 'ordinal_position', 'type' => 'INTEGER'],
            ],
            [['orders', 'id', 'INT64', 'NO', '1']],
        )]);

        $structure = $this->transport()->tableStructure('orders');

        $this->assertSame('orders', $structure['name']);
        $this->assertFalse($structure['columns'][0]['allowNull']);

        $body = $this->sentJobBody();
        $this->assertStringContainsString('@t', $body['query']);
        $this->assertStringNotContainsString("'orders'", $body['query']);
        $this->assertSame('orders', $body['queryParameters'][0]['parameterValue']['value']);
    }

    public function test_the_information_schema_statements_are_qualified_and_validated(): void
    {
        Http::fake();

        // A dataset name outside Google's own character rules is refused rather
        // than spliced into an identifier position.
        $this->expectException(RuntimeException::class);
        $this->expectExceptionMessage('invalid dataset id');

        $this->transport(['dataset' => 'analytics`; drop schema x --'])->introspect();
    }

    // ── opt-in live warehouse ─────────────────────────────────────────────

    /**
     * Runs the real wire against a real project when MD_TEST_BIGQUERY_CREDENTIALS
     * is set, e.g.
     *
     *   MD_TEST_BIGQUERY_CREDENTIALS=/path/to/service-account.json
     *   MD_TEST_BIGQUERY_DATASET=analytics
     *   MD_TEST_BIGQUERY_PROJECT=acme-analytics      # optional
     *   MD_TEST_BIGQUERY_LOCATION=US                 # optional
     *
     * Everything above already covers the request/response contract, so this
     * only proves the SERVICE agrees with it — the job options are accepted as
     * we send them, the parameters bind, and the date bucket fragments really
     * evaluate.
     */
    public function test_real_bigquery_when_configured(): void
    {
        $path = getenv('MD_TEST_BIGQUERY_CREDENTIALS');
        if (! $path || ! is_file((string) $path)) {
            $this->markTestSkipped('MD_TEST_BIGQUERY_CREDENTIALS not set — live BigQuery run skipped.');
        }

        $transport = new BigQueryHttpTransport(
            dataset: getenv('MD_TEST_BIGQUERY_DATASET') ?: 'analytics',
            credentials: (string) file_get_contents((string) $path),
            options: array_filter([
                'project_id' => getenv('MD_TEST_BIGQUERY_PROJECT') ?: null,
                'location' => getenv('MD_TEST_BIGQUERY_LOCATION') ?: null,
            ]),
        );

        try {
            $this->assertTrue($transport->ping()['ok']);

            // A parameterized query, a Monday-start week and a timezone
            // conversion in one statement.
            $dialect = HeadlessConnectionFactory::dialect('bigquery');
            $result = $transport->run(
                'SELECT '.$dialect->dateTrunc("DATE '2025-01-19'", 'week').' AS w, ? AS echoed',
                ['hello'],
            );

            $this->assertSame('2025-01-13', substr((string) $result['rows'][0][0], 0, 10));
            $this->assertSame('hello', $result['rows'][0][1]);
        } finally {
            $transport->close();
        }
    }
}
