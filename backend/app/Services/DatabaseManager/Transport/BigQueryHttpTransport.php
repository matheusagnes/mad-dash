<?php

namespace App\Services\DatabaseManager\Transport;

use App\Models\DataSource;
use App\Services\DatabaseManager\BigQueryIntrospectionSql;
use App\Services\DatabaseManager\BigQueryTypeMap;
use App\Services\DatabaseManager\WarehouseReadGuard;
use Illuminate\Http\Client\ConnectionException;
use Illuminate\Http\Client\Response;
use Illuminate\Support\Facades\Http;
use RuntimeException;
use Throwable;

/**
 * BigQuery transport — the second non-PDO member of the {@see DbTransport}
 * family (after {@see ClickHouseHttpTransport}, whose shape it follows).
 *
 * BigQuery ships no PDO driver and no wire protocol: it is a REST API, so this
 * class sits ALONGSIDE PdoTransport rather than under it, implementing the same
 * high-level contract (introspect / tableStructure / run / explain / ping /
 * close) so QueryRunner and every controller stay unaware of the difference.
 *
 * ── The wire ──────────────────────────────────────────────────────────────
 * One `jobs.query` request per statement:
 *
 *   POST https://bigquery.googleapis.com/bigquery/v2/projects/{project}/queries
 *   Authorization: Bearer {OAuth2 access token}
 *   {"query": "SELECT … WHERE status = @md_p0",
 *    "useLegacySql": false,
 *    "parameterMode": "NAMED",
 *    "queryParameters": [{"name": "md_p0", …}],
 *    "defaultDataset": {"projectId": …, "datasetId": …},
 *    "maximumBytesBilled": "21474836480",
 *    "timeoutMs": 15000, "jobTimeoutMs": "15000", "maxResults": 1001}
 *
 * Values never join the SQL text: `?`/`:name` markers are rewritten to native
 * `@name` references and sent as typed `queryParameters` by
 * {@see BigQueryParams}.
 *
 * `defaultDataset` is what lets the semantic layer keep emitting bare
 * `` `orders` `` instead of `project.dataset.orders` — the compiled SQL is
 * identical in shape to every other engine's, and the dataset scoping happens
 * in the job, not in the query text.
 *
 * ── Hardening ─────────────────────────────────────────────────────────────
 * BigQuery has NO read-only session, job flag or transaction mode, so the
 * belts are:
 *
 *   {@see WarehouseReadGuard}  statement shape, applied to EVERY statement and
 *                              NOT tied to the connection's read_only flag —
 *                              there is no server switch that flag could ask
 *                              for (see that class for the full reasoning).
 *   maximumBytesBilled         a HARD cost ceiling. BigQuery bills scanned
 *                              bytes, so this is the safety knob the connector
 *                              cannot run without: the server refuses the job
 *                              when its own estimate exceeds the cap, and
 *                              nothing is billed.
 *   jobTimeoutMs               the job is killed server-side at the shared
 *                              mad-dash statement budget.
 *   maxResults                 pages are capped at the render-row limit + the
 *                              truncation sentinel, and paging STOPS there
 *                              rather than walking a billion-row result.
 *   the warehouse-side role    the real fence — dataViewer + jobUser only.
 *                              Documented in docs/connectors.md.
 *
 * ── No SSH ────────────────────────────────────────────────────────────────
 * There is nothing to tunnel to: BigQuery is one public API endpoint with no
 * customer-side host, so `mode` is always 'direct' for this engine and
 * close() has nothing to release.
 */
final class BigQueryHttpTransport implements DbTransport
{
    /** Extra seconds allowed over the server budget before the client gives up. */
    private const CLIENT_SLACK_S = 10;

    private ?GoogleServiceAccount $account = null;

    private ?string $project = null;

    /**
     * @param  string  $dataset  the BigQuery dataset (`database` on the data source)
     * @param  string|null  $credentials  the service-account JSON, already decrypted
     * @param  array<string, mixed>  $options  project_id / location / max_bytes_billed
     */
    public function __construct(
        private readonly string $dataset,
        private readonly ?string $credentials,
        private readonly array $options = [],
    ) {}

    /** Builds from a saved data source (encrypted casts decrypt on read). */
    public static function fromDataSource(DataSource $dataSource): self
    {
        return new self(
            dataset: (string) $dataSource->database,
            credentials: $dataSource->credentials,
            options: is_array($dataSource->options) ? $dataSource->options : [],
        );
    }

    // ── DbTransport ───────────────────────────────────────────────────────

    public function run(string $sql, array $params = []): array
    {
        WarehouseReadGuard::assertRead('bigquery', $sql);

        $start = microtime(true);
        [$rewritten, $parameters] = BigQueryParams::rewrite($sql, $params);
        [$columns, $rows] = $this->execute($rewritten, $parameters);

        return [
            'columns' => $columns,
            'rows' => $rows,
            'rowCount' => count($rows),
            'execMs' => (int) round((microtime(true) - $start) * 1000),
        ];
    }

    /**
     * BigQuery has no EXPLAIN: a plan only exists once a job has RUN, which is
     * the one thing an "explain" must not do here (running is what costs
     * money). The dry run is the honest answer — it validates the statement
     * against the real schema and reports what the query WOULD scan, which is
     * exactly the question a BigQuery user asks before pressing run.
     */
    public function explain(string $sql): array
    {
        $estimate = $this->dryRun($sql);

        return [
            'driver' => 'bigquery',
            'rows' => [[
                'bytesProcessed' => $estimate['bytesProcessed'],
                'bytesProcessedHuman' => self::humanBytes($estimate['bytesProcessed']),
                'maximumBytesBilled' => $estimate['maxBytesBilled'],
                'maximumBytesBilledHuman' => self::humanBytes($estimate['maxBytesBilled']),
                'withinCostCap' => $estimate['withinCostCap'],
                'cacheHit' => $estimate['cacheHit'],
            ]],
        ];
    }

    /**
     * Cost estimate for a statement, WITHOUT running it (`dryRun: true`).
     *
     * A dry run is free — BigQuery compiles the query, resolves the schema and
     * reports `totalBytesProcessed` without reading a byte of table data. It
     * is also the cheapest possible validity check, which is why ping() uses
     * one too.
     *
     * @return array{bytesProcessed:int, maxBytesBilled:int, withinCostCap:bool, cacheHit:bool}
     */
    public function dryRun(string $sql, array $params = []): array
    {
        WarehouseReadGuard::assertRead('bigquery', $sql);

        [$rewritten, $parameters] = BigQueryParams::rewrite($sql, $params);
        $payload = $this->postQuery($rewritten, $parameters, dryRun: true);

        $bytes = (int) ($payload['totalBytesProcessed'] ?? 0);
        $cap = BigQueryEndpoint::maxBytesBilled($this->options);

        return [
            'bytesProcessed' => $bytes,
            'maxBytesBilled' => $cap,
            'withinCostCap' => $bytes <= $cap,
            'cacheHit' => (bool) ($payload['cacheHit'] ?? false),
        ];
    }

    public function ping(): array
    {
        $start = microtime(true);

        // A dry run costs nothing and still exercises the whole chain: sign
        // the assertion, mint the token, reach the API, resolve the project.
        $this->dryRun('SELECT 1');

        return [
            'ok' => true,
            // BigQuery is a service, not a server: there is no version to
            // report, so the identity that authenticated is the useful thing
            // to show next to "Connected" (it is the value a user has to paste
            // into an IAM grant).
            'version' => 'BigQuery · '.$this->account()->clientEmail(),
            'latencyMs' => (int) round((microtime(true) - $start) * 1000),
        ];
    }

    public function introspect(bool $withCounts = true): array
    {
        $project = $this->project();
        $dataset = BigQueryEndpoint::assertName($this->dataset);

        $tables = $this->select(BigQueryIntrospectionSql::tables($project, $dataset));

        // ONE query for every column of the dataset, grouped here — a BigQuery
        // dataset is flat, so this replaces the per-table N+1 the PDO
        // introspector cannot avoid.
        $byTable = [];
        foreach ($this->select(BigQueryIntrospectionSql::columns($project, $dataset)) as $column) {
            $byTable[(string) $column['table_name']][] = $this->column($column);
        }

        $counts = $withCounts ? $this->rowCounts($project, $dataset) : [];

        $out = [];
        foreach ($tables as $table) {
            $name = (string) $table['table_name'];
            $type = $this->tableType((string) ($table['table_type'] ?? ''));
            $out[] = [
                'name' => $name,
                'type' => $type,
                'rowCount' => $type === 'table' ? ($counts[$name] ?? null) : null,
                'columns' => $byTable[$name] ?? [],
                // BigQuery has no b-tree indexes; partitioning/clustering is
                // physical layout, not a schema-tree concept.
                'indexes' => [],
            ];
        }

        return ['engine' => 'bigquery', 'tables' => $out];
    }

    public function tableStructure(string $table): array
    {
        $rows = $this->select(
            BigQueryIntrospectionSql::tableColumns($this->project(), BigQueryEndpoint::assertName($this->dataset)),
            ['t' => $table],
        );

        return [
            'name' => $table,
            'columns' => array_map(fn (array $c) => $this->column($c), $rows),
            'indexes' => [],
        ];
    }

    /** Nothing to release: no socket is held between requests. */
    public function close(): void {}

    // ── internals ─────────────────────────────────────────────────────────

    /**
     * Execute and return ASSOCIATIVE rows. Used by every internal statement.
     *
     * @param  array<array-key, mixed>  $params
     * @return list<array<string, mixed>>
     */
    private function select(string $sql, array $params = []): array
    {
        $result = $this->run($sql, $params);
        $names = array_column($result['columns'], 'name');

        return array_map(
            fn (array $row) => array_combine($names, array_slice($row, 0, count($names))),
            $result['rows'],
        );
    }

    /**
     * Submit the job, wait for it, page it, decode it.
     *
     * @param  list<array<string, mixed>>  $parameters
     * @return array{0: list<array{name:string,type:string}>, 1: list<list<mixed>>}
     */
    private function execute(string $sql, array $parameters): array
    {
        $payload = $this->postQuery($sql, $parameters, dryRun: false);

        $fields = $this->schemaFields($payload);
        $rows = $this->decodeRows($fields, $payload['rows'] ?? []);
        $cap = BigQueryEndpoint::maxRows();

        $jobId = (string) ($payload['jobReference']['jobId'] ?? '');
        $location = (string) ($payload['jobReference']['location'] ?? '')
            ?: (BigQueryEndpoint::location($this->options) ?? '');
        $pageToken = (string) ($payload['pageToken'] ?? '');
        $complete = (bool) ($payload['jobComplete'] ?? false);

        // A job that outlived `timeoutMs` answers with jobComplete=false and a
        // job reference; getQueryResults blocks for another slice until it is
        // done. The loop is bounded by the statement budget AND by a request
        // count, so a wedged job can never spin here forever.
        $deadline = microtime(true) + (BigQueryEndpoint::timeoutMs() / 1000) + self::CLIENT_SLACK_S;

        for ($i = 0; $i < 100 && $jobId !== ''; $i++) {
            if ($complete && ($pageToken === '' || count($rows) >= $cap)) {
                break;
            }
            if (microtime(true) > $deadline) {
                throw new RuntimeException(
                    'BigQuery: the query exceeded the statement time budget '
                    .'(max_execution_time '.BigQueryEndpoint::timeoutMs().'ms) and was abandoned.'
                );
            }

            $payload = $this->getQueryResults($jobId, $location, $complete ? $pageToken : '');

            $complete = (bool) ($payload['jobComplete'] ?? false);
            if (! $complete) {
                continue;
            }

            $fields = $fields === [] ? $this->schemaFields($payload) : $fields;
            foreach ($this->decodeRows($fields, $payload['rows'] ?? []) as $row) {
                $rows[] = $row;
            }
            $pageToken = (string) ($payload['pageToken'] ?? '');
        }

        // The row cap is a BELT under ResultLimiter's SQL-level LIMIT: it
        // degrades (stop paging) rather than failing, exactly like ClickHouse's
        // result_overflow_mode=break.
        if (count($rows) > $cap) {
            $rows = array_slice($rows, 0, $cap);
        }

        $columns = array_map(
            fn (array $f) => ['name' => (string) ($f['name'] ?? ''), 'type' => self::columnType($f)],
            $fields,
        );

        return [$columns, array_values($rows)];
    }

    /**
     * @param  list<array<string, mixed>>  $parameters
     * @return array<string, mixed>
     */
    private function postQuery(string $sql, array $parameters, bool $dryRun): array
    {
        $timeoutMs = BigQueryEndpoint::timeoutMs();

        $body = [
            'query' => $sql,
            // Legacy SQL has different semantics for everything the semantic
            // layer emits; it is off explicitly, never by default.
            'useLegacySql' => false,
            'dryRun' => $dryRun,
            'timeoutMs' => $timeoutMs,
            // int64 fields travel as strings (the API's JSON mapping).
            'jobTimeoutMs' => (string) $timeoutMs,
            'maximumBytesBilled' => (string) BigQueryEndpoint::maxBytesBilled($this->options),
            'maxResults' => BigQueryEndpoint::maxRows(),
            'useQueryCache' => true,
            // Cost attribution: BigQuery's billing export groups by label, so a
            // finance team can see what mad-dash spent without guessing.
            'labels' => ['app' => 'mad-dash'],
            'defaultDataset' => [
                'projectId' => $this->project(),
                'datasetId' => BigQueryEndpoint::assertName($this->dataset),
            ],
        ];

        if ($parameters !== []) {
            $body['parameterMode'] = 'NAMED';
            $body['queryParameters'] = $parameters;
        }

        $location = BigQueryEndpoint::location($this->options);
        if ($location !== null) {
            $body['location'] = $location;
        }

        return $this->send(
            fn (string $token) => Http::withToken($token)
                ->connectTimeout(self::connectSeconds())
                ->timeout((int) ceil($timeoutMs / 1000) + self::CLIENT_SLACK_S)
                ->asJson()
                ->post(BigQueryEndpoint::queries($this->project()), $body),
        );
    }

    /** @return array<string, mixed> */
    private function getQueryResults(string $jobId, string $location, string $pageToken): array
    {
        $timeoutMs = BigQueryEndpoint::timeoutMs();

        $query = array_filter([
            'maxResults' => BigQueryEndpoint::maxRows(),
            'timeoutMs' => $timeoutMs,
            'location' => $location !== '' ? $location : null,
            'pageToken' => $pageToken !== '' ? $pageToken : null,
        ], fn ($v) => $v !== null);

        return $this->send(
            fn (string $token) => Http::withToken($token)
                ->connectTimeout(self::connectSeconds())
                ->timeout((int) ceil($timeoutMs / 1000) + self::CLIENT_SLACK_S)
                ->withQueryParameters($query)
                ->get(BigQueryEndpoint::queryResults($this->project(), $jobId)),
        );
    }

    /**
     * One round trip, with the ONE retry that matters: a 401 means the cached
     * access token was revoked or the key was rotated, so it is dropped and a
     * fresh one is minted. Anything else is reported as-is — retrying a 403 or
     * a 400 would only burn the user's quota.
     *
     * @param  callable(string): Response  $call
     * @return array<string, mixed>
     */
    private function send(callable $call): array
    {
        try {
            $response = $call($this->account()->accessToken());

            if ($response->status() === 401) {
                $this->account()->forget();
                $response = $call($this->account()->accessToken());
            }
        } catch (ConnectionException $e) {
            // Kept verbatim: QueryErrorTranslator classifies connect-phase
            // failures from the transport's own wording.
            throw new RuntimeException($e->getMessage(), 0, $e);
        }

        if ($response->failed()) {
            throw new RuntimeException($this->errorMessage($response));
        }

        $payload = $response->json();
        if (! is_array($payload)) {
            throw new RuntimeException('BigQuery returned an unexpected response body (expected JSON).');
        }

        // A job can FAIL after the request succeeded: the HTTP status is 200
        // and the failure rides in `errors`/`status.errorResult`. Without this
        // check such a query would look like an empty — but successful —
        // result set.
        $failure = $payload['status']['errorResult'] ?? ($payload['errors'][0] ?? null);
        if (is_array($failure) && ($failure['reason'] ?? '') !== 'stopped') {
            throw new RuntimeException('BigQuery: '.self::reasonText($failure));
        }

        return $payload;
    }

    /**
     * BigQuery's error envelope is
     * `{"error": {"code": 403, "message": "…", "errors": [{"reason": "accessDenied", …}]}}`.
     * The reason keyword matters as much as the prose (it is what
     * QueryErrorTranslator classifies on), so both are kept and a sentence
     * saying WHAT TO FIX is appended for the three failures users actually hit.
     */
    private function errorMessage(Response $response): string
    {
        $body = $response->json();
        $error = is_array($body) ? ($body['error'] ?? []) : [];
        $detail = is_array($error['errors'][0] ?? null) ? $error['errors'][0] : [];

        $reason = (string) ($detail['reason'] ?? '');
        $message = trim((string) ($error['message'] ?? $detail['message'] ?? $response->body()));

        $text = 'BigQuery HTTP '.$response->status()
            .($reason !== '' ? ' ['.$reason.']' : '')
            .($message !== '' ? ': '.$message : '');

        return $text.self::advice($response->status(), $reason, $message);
    }

    /** A short, actionable clause for the failures that actually happen. */
    private static function advice(int $status, string $reason, string $message): string
    {
        if ($reason === 'accessDenied' || $status === 403) {
            return ' — grant the service account roles/bigquery.dataViewer on the dataset '
                .'and roles/bigquery.jobUser on the billing project.';
        }

        if ($reason === 'notFound' || $status === 404) {
            return str_contains($message, 'location')
                ? ' — the dataset lives in another region; set the connection\'s location.'
                : ' — check the project and dataset on the connection.';
        }

        if (str_contains($message, 'maximumBytesBilled')) {
            return ' — the query would scan more than the connection\'s cost cap allows; '
                .'narrow it, or raise the cap on the connection.';
        }

        return '';
    }

    /** @param array<string, mixed> $failure */
    private static function reasonText(array $failure): string
    {
        $reason = (string) ($failure['reason'] ?? '');
        $message = trim((string) ($failure['message'] ?? ''));

        return ($reason !== '' ? '['.$reason.'] ' : '').$message.self::advice(0, $reason, $message);
    }

    // ── decoding ──────────────────────────────────────────────────────────

    /**
     * @param  array<string, mixed>  $payload
     * @return list<array<string, mixed>>
     */
    private function schemaFields(array $payload): array
    {
        $fields = $payload['schema']['fields'] ?? [];

        return is_array($fields) ? array_values(array_filter($fields, 'is_array')) : [];
    }

    /**
     * `[{"f": [{"v": …}, …]}, …]` => positional rows of scalar cells.
     *
     * @param  list<array<string, mixed>>  $fields
     * @return list<list<mixed>>
     */
    private function decodeRows(array $fields, mixed $rows): array
    {
        if (! is_array($rows)) {
            return [];
        }

        $out = [];
        foreach ($rows as $row) {
            $cells = is_array($row) && is_array($row['f'] ?? null) ? $row['f'] : [];
            $decoded = [];
            foreach ($fields as $i => $field) {
                $raw = is_array($cells[$i] ?? null) ? ($cells[$i]['v'] ?? null) : null;
                $decoded[] = self::flatten($this->decodeCell($field, $raw));
            }
            $out[] = $decoded;
        }

        return $out;
    }

    /**
     * A cell must be a SCALAR (or the binary marker) by the time it leaves the
     * transport: everything downstream — ResultLimiter, BlockBuilder, the JSON
     * envelope — assumes that. STRUCTs and REPEATED fields are therefore
     * serialized to compact JSON text here instead of crashing the renderer.
     */
    private static function flatten(mixed $value): mixed
    {
        if (! is_array($value) || isset($value['__binary'])) {
            return $value;
        }

        return json_encode($value, JSON_UNESCAPED_UNICODE | JSON_UNESCAPED_SLASHES | JSON_PARTIAL_OUTPUT_ON_ERROR);
    }

    /** @param array<string, mixed> $field */
    private function decodeCell(array $field, mixed $value): mixed
    {
        if (strtoupper((string) ($field['mode'] ?? '')) === 'REPEATED') {
            if (! is_array($value)) {
                return null;
            }

            return array_map(
                fn ($entry) => $this->decodeOne($field, is_array($entry) ? ($entry['v'] ?? null) : null),
                array_values($value),
            );
        }

        return $this->decodeOne($field, $value);
    }

    /** @param array<string, mixed> $field */
    private function decodeOne(array $field, mixed $value): mixed
    {
        if ($value === null) {
            return null;
        }

        $type = strtoupper((string) ($field['type'] ?? 'STRING'));

        if ($type === 'RECORD' || $type === 'STRUCT') {
            $sub = is_array($field['fields'] ?? null) ? array_values($field['fields']) : [];
            $cells = is_array($value) && is_array($value['f'] ?? null) ? array_values($value['f']) : [];

            $out = [];
            foreach ($sub as $i => $subField) {
                if (! is_array($subField)) {
                    continue;
                }
                $raw = is_array($cells[$i] ?? null) ? ($cells[$i]['v'] ?? null) : null;
                $out[(string) ($subField['name'] ?? $i)] = $this->decodeCell($subField, $raw);
            }

            return $out;
        }

        return self::decodeScalar($type, $value);
    }

    /**
     * BigQuery serializes EVERY scalar as a JSON string — an INT64 arrives as
     * "42", a FLOAT64 as "1.5", a BOOL as "true". Three of them need real work:
     *
     *   BOOLEAN    "true"/"false" become real booleans.
     *   TIMESTAMP  arrives as EPOCH SECONDS ("1735689600.0"), which would be
     *              meaningless in a table cell — it is rendered as UTC
     *              'Y-m-d H:i:s' (with a fractional part only when there is
     *              one), matching what every other engine hands back.
     *   BYTES      arrives base64-encoded; it becomes the same
     *              ['__binary' => true, 'base64' => …] marker ResultNormalizer
     *              emits for pgsql bytea, so the frontend shows a byte badge
     *              rather than mojibake.
     *
     * Numbers deliberately stay STRINGS: ResultNormalizer applies the
     * product-wide precision rule (>15 digits stays text so JS cannot round a
     * BIGNUMERIC), and doing it twice in two places would be a bug waiting to
     * happen. DATE / DATETIME / TIME / JSON already arrive as readable text.
     */
    private static function decodeScalar(string $type, mixed $value): mixed
    {
        if (is_array($value)) {
            // Defensive: a nested value under a scalar-typed field.
            return json_encode($value, JSON_UNESCAPED_UNICODE | JSON_PARTIAL_OUTPUT_ON_ERROR);
        }

        $raw = (string) $value;

        return match ($type) {
            'BOOLEAN', 'BOOL' => $raw === 'true' || $raw === '1',
            'TIMESTAMP' => self::epochToUtc($raw),
            'BYTES' => ['__binary' => true, 'base64' => $raw],
            default => $raw,
        };
    }

    /**
     * Epoch seconds (possibly fractional) => 'Y-m-d H:i:s[.u]' in UTC.
     *
     * Parsed from the STRING rather than through a float: a microsecond-precise
     * epoch needs 16 significant digits, which is past the point where a
     * double starts losing them. Values that are not plain decimals (an
     * exponent form) fall back to the float path, and anything unparseable is
     * passed through untouched rather than throwing.
     */
    private static function epochToUtc(string $raw): string
    {
        if (preg_match('/^(-?\d+)(?:\.(\d+))?$/', trim($raw), $m) === 1) {
            $seconds = (int) $m[1];
            $fraction = rtrim($m[2] ?? '', '0');
        } elseif (is_numeric($raw)) {
            $float = (float) $raw;
            $seconds = (int) floor($float);
            $fraction = rtrim(sprintf('%06d', (int) round(($float - $seconds) * 1000000)), '0');
        } else {
            return $raw;
        }

        $stamp = gmdate('Y-m-d H:i:s', $seconds);

        return $fraction === '' ? $stamp : $stamp.'.'.substr($fraction, 0, 6);
    }

    /**
     * The type reported for a column.
     *
     * A REPEATED field is announced as ARRAY (its CELL holds a list, so it is
     * text — the element type would be a lie), and a STRUCT keeps RECORD,
     * which {@see BigQueryTypeMap} normalizes to `json`.
     *
     * @param  array<string, mixed>  $field
     */
    private static function columnType(array $field): string
    {
        $type = strtoupper((string) ($field['type'] ?? 'STRING'));

        return strtoupper((string) ($field['mode'] ?? '')) === 'REPEATED' ? 'ARRAY' : $type;
    }

    /**
     * INFORMATION_SCHEMA.COLUMNS row => the schema-tree column shape.
     *
     * @param  array<string, mixed>  $row
     */
    private function column(array $row): array
    {
        return [
            'name' => (string) $row['column_name'],
            // The RAW standard-SQL type, in its canonical casing
            // (`ARRAY<STRUCT<id INT64>>`): every other engine reports its raw
            // type too, and BigQueryTypeMap normalizes where a normalized type
            // is actually wanted.
            'type' => (string) $row['data_type'],
            // BigQuery constraints are unenforced and virtually never declared;
            // see BigQueryIntrospectionSql for why they are not read.
            'isPrimary' => false,
            'isForeign' => false,
            'allowNull' => strtoupper((string) ($row['is_nullable'] ?? 'YES')) !== 'NO',
            'references' => null,
        ];
    }

    /**
     * Row counts, best effort. A reader without project-level table listing
     * cannot see TABLE_STORAGE, and a connection with no declared location
     * cannot address it at all — neither is a reason to fail the whole
     * introspection, so both degrade to "no counts".
     *
     * @return array<string, int>
     */
    private function rowCounts(string $project, string $dataset): array
    {
        $location = BigQueryEndpoint::location($this->options);
        if ($location === null) {
            return [];
        }

        try {
            $counts = [];
            foreach ($this->select(BigQueryIntrospectionSql::rowCounts($project, $location), ['db' => $dataset]) as $row) {
                $counts[(string) $row['table_name']] = (int) $row['total_rows'];
            }

            return $counts;
        } catch (Throwable) {
            return [];
        }
    }

    /** INFORMATION_SCHEMA.TABLES.table_type => 'view' | 'table'. */
    private function tableType(string $type): string
    {
        return str_contains(strtoupper($type), 'VIEW') ? 'view' : 'table';
    }

    // ── plumbing ──────────────────────────────────────────────────────────

    private function account(): GoogleServiceAccount
    {
        return $this->account ??= GoogleServiceAccount::fromJson($this->credentials);
    }

    private function project(): string
    {
        return $this->project ??= BigQueryEndpoint::projectId($this->options, $this->account()->projectId());
    }

    private static function connectSeconds(): int
    {
        return max(1, (int) ceil(((int) config('mad-dash.timeouts.connect_ms', 5000)) / 1000));
    }

    /** Bytes as the UI shows them, so a cost cap reads as "20 GB", not "21474836480". */
    private static function humanBytes(int $bytes): string
    {
        $units = ['B', 'KB', 'MB', 'GB', 'TB', 'PB'];
        $value = (float) max(0, $bytes);
        $unit = 0;

        while ($value >= 1024 && $unit < count($units) - 1) {
            $value /= 1024;
            $unit++;
        }

        return ($value >= 10 || $unit === 0 ? (string) round($value) : (string) round($value, 1)).' '.$units[$unit];
    }
}
