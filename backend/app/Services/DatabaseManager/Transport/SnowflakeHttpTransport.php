<?php

namespace App\Services\DatabaseManager\Transport;

use App\Models\DataSource;
use App\Services\DatabaseManager\SnowflakeIntrospectionSql;
use App\Services\DatabaseManager\WarehouseReadGuard;
use Illuminate\Http\Client\ConnectionException;
use Illuminate\Http\Client\PendingRequest;
use Illuminate\Http\Client\Response;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Str;
use RuntimeException;

/**
 * Snowflake transport — the third non-PDO member of the {@see DbTransport}
 * family, built on the SQL REST API (`/api/v2/statements`).
 *
 * There is no PDO driver and, deliberately, no ODBC: an ODBC connector would
 * mean a system driver manager, a vendor .so per platform and a build step,
 * for a warehouse that ships a perfectly good HTTP API. So this class sits
 * ALONGSIDE PdoTransport, implementing the same high-level contract
 * (introspect / tableStructure / run / explain / ping / close) so QueryRunner
 * and every controller stay unaware of the difference.
 *
 * ── The wire ──────────────────────────────────────────────────────────────
 * One request per statement:
 *
 *   POST https://{account}.snowflakecomputing.com/api/v2/statements
 *   Authorization: Bearer {key-pair JWT}
 *   X-Snowflake-Authorization-Token-Type: KEYPAIR_JWT
 *   {"statement": "select … where status = ?",
 *    "database": "ANALYTICS", "schema": "PUBLIC",
 *    "warehouse": "BI_WH", "role": "MAD_DASH_READER",
 *    "timeout": 15,
 *    "bindings": {"1": {"type": "TEXT", "value": "paid"}},
 *    "parameters": {"MULTI_STATEMENT_COUNT": "1", "TIMEZONE": "UTC", …}}
 *
 * Values never join the SQL text: the `?` markers the rest of mad-dash already
 * produces ARE Snowflake's native binding syntax, so the statement travels
 * unchanged and the values ride in the ordinal `bindings` map.
 *
 * ── Hardening ─────────────────────────────────────────────────────────────
 * Snowflake has NO read-only session or transaction mode, so the belts are:
 *
 *   {@see WarehouseReadGuard}   statement shape, applied to EVERY statement
 *                               and NOT tied to the connection's read_only
 *                               flag — there is no server switch that flag
 *                               could ask for (see that class).
 *   MULTI_STATEMENT_COUNT=1     a SERVER-side belt under the guard's `;` rule:
 *                               Snowflake itself refuses a request carrying
 *                               more than one statement.
 *   STATEMENT_TIMEOUT_IN_SECONDS  the job is killed server-side at the shared
 *                               mad-dash statement budget.
 *   row + partition caps        paging STOPS at the render-row limit rather
 *                               than walking a billion-row result set.
 *   the warehouse-side role     the real fence — a role with USAGE + SELECT
 *                               and nothing else. Documented in
 *                               docs/connectors.md.
 *
 * ── Identifier case ───────────────────────────────────────────────────────
 * Snowflake upper-cases unquoted identifiers, so the connection's
 * database/schema/warehouse/role are resolved ONCE here through
 * {@see SnowflakeIdentifier} and everything below only ever sees stored names.
 *
 * ── No SSH ────────────────────────────────────────────────────────────────
 * There is nothing to tunnel to: Snowflake is a public HTTPS endpoint, so
 * `mode` is always 'direct' for this engine and close() has nothing to release.
 */
final class SnowflakeHttpTransport implements DbTransport
{
    /** Extra seconds allowed over the server budget before the client gives up. */
    private const CLIENT_SLACK_S = 10;

    /** Snowflake's "still running" response code (HTTP 202). */
    private const IN_PROGRESS = '333334';

    private ?SnowflakeKeyPairAuth $auth = null;

    private readonly string $database;

    private readonly string $schema;

    /**
     * @param  string  $account  account identifier or full host (`host` on the data source)
     * @param  string  $user  the Snowflake user the key belongs to
     * @param  string|null  $privateKey  the RSA private key PEM, already decrypted
     * @param  string|null  $passphrase  passphrase for an encrypted key, already decrypted
     * @param  array<string, mixed>  $options  schema / warehouse / role
     */
    public function __construct(
        private readonly string $account,
        private readonly string $user,
        private readonly ?string $privateKey,
        private readonly ?string $passphrase,
        string $database,
        private readonly array $options = [],
    ) {
        $this->database = SnowflakeIdentifier::stored($database, 'database');
        $this->schema = SnowflakeIdentifier::stored(
            trim((string) ($options['schema'] ?? '')) !== '' ? (string) $options['schema'] : 'PUBLIC',
            'schema',
        );
    }

    /** Builds from a saved data source (encrypted casts decrypt on read). */
    public static function fromDataSource(DataSource $dataSource): self
    {
        return new self(
            account: (string) $dataSource->host,
            user: (string) $dataSource->username,
            privateKey: $dataSource->credentials,
            passphrase: $dataSource->password,
            database: (string) $dataSource->database,
            options: is_array($dataSource->options) ? $dataSource->options : [],
        );
    }

    // ── DbTransport ───────────────────────────────────────────────────────

    public function run(string $sql, array $params = []): array
    {
        WarehouseReadGuard::assertRead('snowflake', $sql);

        return $this->statement($sql, $params);
    }

    /**
     * Snowflake DOES have a real EXPLAIN, and it needs no running warehouse:
     * the plan is compiled by the cloud services layer, so an explain costs no
     * credits. `USING TABULAR` gives one row per plan step, which is the shape
     * the PDO transports hand back.
     *
     * The INNER statement is guarded first and the EXPLAIN wrapper is added
     * afterwards — the guard's own rule (leading SELECT/WITH) must not be
     * loosened just to let this one prefix through.
     */
    public function explain(string $sql): array
    {
        WarehouseReadGuard::assertRead('snowflake', $sql);

        $result = $this->statement('EXPLAIN USING TABULAR '.$sql);
        $names = array_column($result['columns'], 'name');

        return [
            'driver' => 'snowflake',
            'rows' => array_map(
                fn (array $row) => array_combine($names, array_slice($row, 0, count($names))),
                $result['rows'],
            ),
        ];
    }

    public function ping(): array
    {
        $start = microtime(true);
        $rows = $this->select('SELECT CURRENT_VERSION() AS version');

        return [
            'ok' => true,
            'version' => isset($rows[0]['version']) ? (string) $rows[0]['version'] : null,
            'latencyMs' => (int) round((microtime(true) - $start) * 1000),
        ];
    }

    public function introspect(bool $withCounts = true): array
    {
        $tables = $this->select(SnowflakeIntrospectionSql::tables($this->database), [$this->schema]);

        // ONE query for every column of the schema, grouped here — this
        // replaces the per-table N+1 the PDO introspector cannot avoid.
        $byTable = [];
        foreach ($this->select(SnowflakeIntrospectionSql::columns($this->database), [$this->schema]) as $column) {
            $byTable[(string) $column['table_name']][] = $this->column($column);
        }

        $out = [];
        foreach ($tables as $table) {
            $name = (string) $table['table_name'];
            $type = $this->tableType((string) ($table['table_type'] ?? ''));
            $out[] = [
                'name' => $name,
                'type' => $type,
                // row_count is Snowflake's own counter — never a COUNT(*),
                // which would resume the warehouse and burn credits.
                'rowCount' => $withCounts && $type === 'table' && ($table['row_count'] ?? null) !== null
                    ? (int) $table['row_count']
                    : null,
                'columns' => $byTable[$name] ?? [],
                // Snowflake has no indexes; see SnowflakeIntrospectionSql.
                'indexes' => [],
            ];
        }

        return ['engine' => 'snowflake', 'tables' => $out];
    }

    public function tableStructure(string $table): array
    {
        $rows = $this->select(
            SnowflakeIntrospectionSql::tableColumns($this->database),
            [$this->schema, $table],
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
     * Execute and return ASSOCIATIVE rows with LOWERCASED keys.
     *
     * The lowercasing is load-bearing, not cosmetic: `SELECT table_name …` is
     * an unquoted identifier, so Snowflake folds it and answers with a column
     * called TABLE_NAME. Every internal statement reads its own output by
     * name, so the fold is undone here, once.
     *
     * @param  list<mixed>  $params
     * @return list<array<string, mixed>>
     */
    private function select(string $sql, array $params = []): array
    {
        $result = $this->statement($sql, $params);
        $names = array_map(
            fn (array $column) => strtolower($column['name']),
            $result['columns'],
        );

        return array_map(
            fn (array $row) => array_combine($names, array_slice($row, 0, count($names))),
            $result['rows'],
        );
    }

    /**
     * Submit one statement and collect every partition of its result.
     *
     * Separate from run() so explain() can wrap an ALREADY-GUARDED statement:
     * nothing reaches here without the guard having seen the user's SQL.
     *
     * @param  list<mixed>  $params
     * @return array{columns: list<array{name:string,type:string}>, rows: list<list<mixed>>, rowCount:int, execMs:int}
     */
    private function statement(string $sql, array $params = []): array
    {
        $start = microtime(true);
        $payload = $this->submit($sql, array_values($params));

        $rowType = $this->rowType($payload);
        $rows = $this->decodeRows($rowType, $payload['data'] ?? []);
        $cap = SnowflakeEndpoint::maxRows();

        // A result set is chunked server-side; partition 0 comes inline and the
        // rest are fetched by index. Paging stops at the row cap (degrade, not
        // fail — the same contract ClickHouse's result_overflow_mode=break has)
        // and at the partition cap, so a pathological chunking cannot loop.
        $handle = (string) ($payload['statementHandle'] ?? '');
        $partitions = is_array($payload['resultSetMetaData']['partitionInfo'] ?? null)
            ? count($payload['resultSetMetaData']['partitionInfo'])
            : 1;
        $maxPartitions = min($partitions, SnowflakeEndpoint::maxPartitions());

        for ($i = 1; $i < $maxPartitions && $handle !== '' && count($rows) < $cap; $i++) {
            $page = $this->fetchPartition($handle, $i);
            foreach ($this->decodeRows($rowType, $page['data'] ?? []) as $row) {
                $rows[] = $row;
            }
        }

        if (count($rows) > $cap) {
            $rows = array_slice($rows, 0, $cap);
        }

        $columns = array_map(
            fn (array $column) => [
                'name' => (string) ($column['name'] ?? ''),
                'type' => (string) ($column['type'] ?? 'text'),
            ],
            $rowType,
        );

        return [
            'columns' => $columns,
            'rows' => array_values($rows),
            'rowCount' => count($rows),
            'execMs' => (int) round((microtime(true) - $start) * 1000),
        ];
    }

    /**
     * POST the statement, then poll while Snowflake reports "still running"
     * (HTTP 202 + code 333334). The loop is bounded by the statement budget
     * AND by a request count, so a wedged statement can never spin here.
     *
     * @param  list<mixed>  $params
     * @return array<string, mixed>
     */
    private function submit(string $sql, array $params): array
    {
        $body = array_filter([
            'statement' => $sql,
            'timeout' => SnowflakeEndpoint::timeoutSeconds(),
            'database' => $this->database,
            'schema' => $this->schema,
            'warehouse' => $this->identifierOption('warehouse'),
            'role' => $this->identifierOption('role'),
            'parameters' => SnowflakeEndpoint::parameters(),
            'bindings' => self::bindings($params),
        ], fn ($value) => $value !== null && $value !== []);

        // requestId makes the POST idempotent: a retried request that Snowflake
        // already accepted returns the SAME statement rather than running it
        // twice.
        $requestId = (string) Str::uuid();

        [$status, $payload] = $this->send(
            fn (PendingRequest $request) => $request
                ->withQueryParameters(['requestId' => $requestId])
                ->post(SnowflakeEndpoint::statements($this->account), $body),
        );

        $deadline = microtime(true) + SnowflakeEndpoint::timeoutSeconds() + self::CLIENT_SLACK_S;
        $handle = (string) ($payload['statementHandle'] ?? '');

        for ($i = 0; $i < 100 && $status === 202 && $handle !== ''; $i++) {
            if (microtime(true) > $deadline) {
                throw new RuntimeException(
                    'Snowflake: the statement exceeded the time budget '
                    .'(STATEMENT_TIMEOUT_IN_SECONDS '.SnowflakeEndpoint::timeoutSeconds().') and was abandoned.'
                );
            }

            [$status, $payload] = $this->send(
                fn (PendingRequest $request) => $request->get(SnowflakeEndpoint::statement($this->account, $handle)),
            );
        }

        if ($status === 202 || (string) ($payload['code'] ?? '') === self::IN_PROGRESS) {
            throw new RuntimeException('Snowflake: the statement is still running after the time budget elapsed.');
        }

        return $payload;
    }

    /** @return array<string, mixed> */
    private function fetchPartition(string $handle, int $partition): array
    {
        [, $payload] = $this->send(
            fn (PendingRequest $request) => $request
                ->withQueryParameters(['partition' => $partition])
                ->get(SnowflakeEndpoint::statement($this->account, $handle)),
        );

        return $payload;
    }

    /**
     * One round trip, with the ONE retry that matters: a 401 means the cached
     * JWT was rejected (rotated key, clock skew), so it is dropped and a fresh
     * one is signed. Anything else is reported as-is.
     *
     * @param  callable(PendingRequest): Response  $call
     * @return array{0: int, 1: array<string, mixed>}
     */
    private function send(callable $call): array
    {
        try {
            $response = $call($this->request());

            if ($response->status() === 401) {
                $this->auth()->forget();
                $response = $call($this->request());
            }
        } catch (ConnectionException $e) {
            // Kept verbatim: QueryErrorTranslator classifies connect-phase
            // failures from the transport's own wording.
            throw new RuntimeException($e->getMessage(), 0, $e);
        }

        $payload = $response->json();
        $payload = is_array($payload) ? $payload : [];

        // 202 is "still running", not a failure.
        if ($response->failed()) {
            throw new RuntimeException($this->errorMessage($response, $payload));
        }

        return [$response->status(), $payload];
    }

    private function request(): PendingRequest
    {
        return Http::withToken($this->auth()->token())
            ->withHeaders([
                // Without this header Snowflake treats the bearer as an OAuth
                // token and rejects the JWT with a bare 401.
                'X-Snowflake-Authorization-Token-Type' => 'KEYPAIR_JWT',
                'Accept' => 'application/json',
                'User-Agent' => 'mad-dash',
            ])
            ->connectTimeout(self::connectSeconds())
            ->timeout(SnowflakeEndpoint::timeoutSeconds() + self::CLIENT_SLACK_S)
            ->asJson();
    }

    /**
     * Snowflake's error envelope is
     * `{"code": "002003", "message": "SQL compilation error: …", "sqlState": "42S02"}`.
     * The message is kept verbatim (QueryErrorTranslator classifies on it) and
     * a sentence saying WHAT TO FIX is appended for the failures users hit.
     *
     * @param  array<string, mixed>  $payload
     */
    private function errorMessage(Response $response, array $payload): string
    {
        $message = trim((string) ($payload['message'] ?? $response->body()));
        $code = (string) ($payload['code'] ?? '');

        $text = 'Snowflake HTTP '.$response->status()
            .($code !== '' ? ' ['.$code.']' : '')
            .($message !== '' ? ': '.$message : '');

        return $text.self::advice($response->status(), $message);
    }

    /** A short, actionable clause for the failures that actually happen. */
    private static function advice(int $status, string $message): string
    {
        if ($status === 401 || str_contains($message, 'JWT token is invalid')) {
            return ' — the key-pair token was rejected: check that the account identifier and user are right '
                .'and that this key is the one set as RSA_PUBLIC_KEY on the user.';
        }

        // Checked BEFORE the generic privilege branch: Snowflake reports a
        // missing object and a missing grant with the SAME sentence, and that
        // ambiguity is itself the thing worth telling the user about.
        if (str_contains($message, 'does not exist or not authorized')) {
            return ' — check the database, schema and role on the connection; Snowflake reports a missing '
                .'grant and a missing object the same way.';
        }

        if (str_contains($message, 'Insufficient privileges')) {
            return ' — the role is missing a grant: it needs USAGE on the warehouse, database and schema, '
                .'and SELECT on the objects.';
        }

        if (str_contains($message, 'No active warehouse')) {
            return ' — set the warehouse on the connection (or grant the role a default one).';
        }

        return '';
    }

    // ── decoding ──────────────────────────────────────────────────────────

    /**
     * @param  array<string, mixed>  $payload
     * @return list<array<string, mixed>>
     */
    private function rowType(array $payload): array
    {
        $rowType = $payload['resultSetMetaData']['rowType'] ?? [];

        return is_array($rowType) ? array_values(array_filter($rowType, 'is_array')) : [];
    }

    /**
     * `[["paid", "3"], …]` => positional rows of typed cells.
     *
     * @param  list<array<string, mixed>>  $rowType
     * @return list<list<mixed>>
     */
    private function decodeRows(array $rowType, mixed $rows): array
    {
        if (! is_array($rows)) {
            return [];
        }

        $out = [];
        foreach ($rows as $row) {
            $cells = [];
            foreach ($rowType as $i => $column) {
                $value = is_array($row) ? ($row[$i] ?? null) : null;
                $cells[] = self::decodeCell(strtolower((string) ($column['type'] ?? 'text')), $value);
            }
            $out[] = $cells;
        }

        return $out;
    }

    /**
     * Snowflake's `jsonv2` result format serializes EVERY value as a JSON
     * string — and encodes the temporal types NUMERICALLY, which is the part
     * that would otherwise show up as garbage in a table cell:
     *
     *   date            days since 1970-01-01      "20454"        → 2025-12-31
     *   time            seconds since midnight     "45296.5"      → 12:34:56.5
     *   timestamp_ntz   epoch seconds (fractional) "1735689600.0" → 2025-01-01 00:00:00
     *   timestamp_ltz   idem; the session is pinned to UTC by SnowflakeEndpoint
     *   timestamp_tz    "<epoch> <offset minutes>" → rendered at that offset
     *   binary          base64 (BINARY_OUTPUT_FORMAT is pinned) → binary marker
     *   boolean         "true" / "false"           → a real boolean
     *
     * Numbers deliberately stay STRINGS: ResultNormalizer applies the
     * product-wide precision rule (>15 digits stays text so JS cannot round a
     * NUMBER(38,0)), and doing it twice in two places would be a bug waiting to
     * happen. VARIANT / OBJECT / ARRAY already arrive as JSON text.
     */
    private static function decodeCell(string $type, mixed $value): mixed
    {
        if ($value === null) {
            return null;
        }

        $raw = is_scalar($value)
            ? (string) $value
            : (string) json_encode($value, JSON_UNESCAPED_UNICODE | JSON_PARTIAL_OUTPUT_ON_ERROR);

        return match ($type) {
            'boolean' => $raw === 'true' || $raw === '1',
            'date' => self::daysToDate($raw),
            'time' => self::secondsToTime($raw),
            'timestamp_ntz', 'timestamp_ltz' => self::epochToTimestamp($raw, 0),
            'timestamp_tz' => self::timestampWithZone($raw),
            'binary' => ['__binary' => true, 'base64' => $raw],
            default => $raw,
        };
    }

    /** Days since the epoch => 'Y-m-d'. */
    private static function daysToDate(string $raw): string
    {
        if (preg_match('/^-?\d+$/', trim($raw)) !== 1) {
            return $raw;
        }

        return gmdate('Y-m-d', ((int) $raw) * 86400);
    }

    /** Seconds since midnight (possibly fractional) => 'H:i:s[.u]'. */
    private static function secondsToTime(string $raw): string
    {
        [$seconds, $fraction] = self::splitDecimal($raw);
        if ($seconds === null) {
            return $raw;
        }

        $time = gmdate('H:i:s', ((int) $seconds) % 86400);

        return $fraction === '' ? $time : $time.'.'.$fraction;
    }

    /** Epoch seconds (possibly fractional) + an offset in minutes => 'Y-m-d H:i:s[.u]'. */
    private static function epochToTimestamp(string $raw, int $offsetMinutes): string
    {
        [$seconds, $fraction] = self::splitDecimal($raw);
        if ($seconds === null) {
            return $raw;
        }

        $stamp = gmdate('Y-m-d H:i:s', (int) $seconds + $offsetMinutes * 60);

        return $fraction === '' ? $stamp : $stamp.'.'.$fraction;
    }

    /**
     * TIMESTAMP_TZ arrives as "<epoch seconds> <offset minutes>", where the
     * offset is stored with a 1440-minute bias (1440 = UTC).
     */
    private static function timestampWithZone(string $raw): string
    {
        $parts = preg_split('/\s+/', trim($raw)) ?: [];
        if (count($parts) < 2 || ! is_numeric($parts[1])) {
            return self::epochToTimestamp($raw, 0);
        }

        return self::epochToTimestamp($parts[0], ((int) $parts[1]) - 1440);
    }

    /**
     * Split "123.456" into ['123', '456'], parsed from the STRING rather than
     * through a float: a microsecond-precise epoch needs 16 significant
     * digits, which is past the point where a double starts losing them.
     *
     * @return array{0: ?string, 1: string}
     */
    private static function splitDecimal(string $raw): array
    {
        if (preg_match('/^(-?\d+)(?:\.(\d+))?$/', trim($raw), $m) !== 1) {
            return [null, ''];
        }

        return [$m[1], substr(rtrim($m[2] ?? '', '0'), 0, 6)];
    }

    /**
     * PHP values => the ordinal `bindings` map.
     *
     * The keys are "1", "2", … in statement order, which is what makes the `?`
     * markers the rest of mad-dash already emits work unchanged. NULL binds as
     * a TEXT null, which is what makes the documented optional-filter idiom
     * `WHERE (? IS NULL OR col = ?)` behave here as it does on the PDO engines.
     *
     * @param  list<mixed>  $params
     * @return array<string, array<string, string|null>>
     */
    private static function bindings(array $params): array
    {
        $out = [];

        foreach ($params as $i => $value) {
            [$type, $encoded] = match (true) {
                $value === null => ['TEXT', null],
                is_bool($value) => ['BOOLEAN', $value ? 'true' : 'false'],
                is_int($value) => ['FIXED', (string) $value],
                // var_export is locale-independent and round-trip precise;
                // (string) $float would honour precision/locale ini settings.
                is_float($value) => ['REAL', var_export($value, true)],
                default => ['TEXT', (string) $value],
            };

            $out[(string) ($i + 1)] = ['type' => $type, 'value' => $encoded];
        }

        return $out;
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
            // The RAW Snowflake type, in its canonical casing (`TIMESTAMP_NTZ`,
            // `NUMBER`, `VARIANT`): every other engine reports its raw type too,
            // and SnowflakeTypeMap normalizes where a normalized type is wanted.
            'type' => (string) $row['data_type'],
            // Snowflake constraints are unenforced and their column lists are
            // not queryable; see SnowflakeIntrospectionSql.
            'isPrimary' => false,
            'isForeign' => false,
            'allowNull' => strtoupper((string) ($row['is_nullable'] ?? 'YES')) !== 'NO',
            'references' => null,
        ];
    }

    /** INFORMATION_SCHEMA.TABLES.table_type => 'view' | 'table'. */
    private function tableType(string $type): string
    {
        return str_contains(strtoupper($type), 'VIEW') ? 'view' : 'table';
    }

    // ── plumbing ──────────────────────────────────────────────────────────

    private function auth(): SnowflakeKeyPairAuth
    {
        return $this->auth ??= new SnowflakeKeyPairAuth(
            account: $this->account,
            user: $this->user,
            privateKeyPem: $this->privateKey,
            passphrase: $this->passphrase,
        );
    }

    /** An optional identifier option (warehouse / role), resolved to its stored name. */
    private function identifierOption(string $key): ?string
    {
        $value = trim((string) ($this->options[$key] ?? ''));

        return $value === '' ? null : SnowflakeIdentifier::stored($value, $key);
    }

    private static function connectSeconds(): int
    {
        return max(1, (int) ceil(((int) config('mad-dash.timeouts.connect_ms', 5000)) / 1000));
    }
}
