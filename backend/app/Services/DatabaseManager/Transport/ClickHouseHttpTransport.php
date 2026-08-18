<?php

namespace App\Services\DatabaseManager\Transport;

use App\Models\DataSource;
use App\Services\DatabaseManager\ClickHouseIntrospectionSql;
use App\Services\DatabaseManager\ClickHouseTypeMap;
use App\Services\Query\NamedParamBinder;
use Illuminate\Http\Client\ConnectionException;
use Illuminate\Http\Client\Response;
use Illuminate\Support\Facades\Http;
use RuntimeException;

/**
 * ClickHouse transport — the first non-PDO member of the {@see DbTransport}
 * family.
 *
 * ClickHouse ships no PDO driver: it is queried over its HTTP interface, so
 * this class sits ALONGSIDE PdoTransport rather than under it, implementing
 * the same high-level contract (introspect / tableStructure / run / explain /
 * ping / close) so QueryRunner and every controller stay unaware of the
 * difference.
 *
 * ── The wire ──────────────────────────────────────────────────────────────
 * One request per statement:
 *
 *   POST {scheme}://{host}:{port}/?database=…&{settings}&param_x=…
 *   Authorization: Basic …
 *   <the SQL, raw, as the request body>
 *
 * The SQL travels in the BODY and everything else in the query string, which
 * is ClickHouse's canonical shape (`echo 'SELECT 1' | curl 'host:8123/?…'
 * --data-binary @-`). Values never join the SQL text: `?`/`:name` markers are
 * rewritten to native `{name:Type}` parameters and sent as `param_<name>`
 * fields by {@see NamedParamBinder::toClickHouse()}.
 *
 * ── Hardening ─────────────────────────────────────────────────────────────
 * The per-request settings ({@see ClickHouseEndpoint::settings()}) are the
 * HTTP equivalent of what PdoTransport::prime() SETs on a session:
 * `readonly=1` (the server itself refuses writes), a statement time budget and
 * a result-row cap that BREAKS instead of throwing. The read-keyword belt from
 * PdoTransport is kept as well, so a write is refused before a socket is even
 * opened.
 *
 * ── SSH ───────────────────────────────────────────────────────────────────
 * `mode=ssh` works unchanged: an SSH local forward carries TCP, so it carries
 * HTTP. The tunnel is opened lazily on the first request and the endpoint
 * becomes 127.0.0.1:{local port} (always plain http — see
 * ClickHouseEndpoint::tunnelUrl()).
 */
final class ClickHouseHttpTransport implements DbTransport
{
    /** Same belt PdoTransport applies before touching a client database. */
    private const READ_KEYWORDS = ['select', 'with', 'explain', 'show', 'describe', 'desc'];

    private ?SshTunnel $tunnel = null;

    private ?string $endpoint = null;

    /**
     * @param  array<string, mixed>  $options  engine-specific extras (`secure`)
     * @param  array<string, mixed>  $ssh  tunnel settings, empty for direct mode
     */
    public function __construct(
        private readonly string $host,
        private readonly ?int $port,
        private readonly string $database,
        private readonly ?string $username,
        private readonly ?string $password,
        private readonly bool $readOnly = true,
        private readonly array $options = [],
        private readonly array $ssh = [],
        private readonly NamedParamBinder $binder = new NamedParamBinder,
    ) {}

    /** Builds from a saved data source (encrypted casts decrypt on read). */
    public static function fromDataSource(DataSource $dataSource): self
    {
        $options = is_array($dataSource->options) ? $dataSource->options : [];

        return new self(
            host: (string) $dataSource->host,
            port: $dataSource->port,
            database: (string) $dataSource->database,
            username: $dataSource->username,
            password: $dataSource->password,
            readOnly: (bool) $dataSource->read_only,
            options: $options,
            ssh: $dataSource->mode === 'ssh' ? [
                'host' => (string) $dataSource->ssh_host,
                'port' => (int) ($dataSource->ssh_port ?: 22),
                'user' => (string) $dataSource->ssh_user,
                'password' => $dataSource->ssh_password,
                'privateKey' => $dataSource->ssh_private_key,
                'useKey' => (bool) $dataSource->ssh_use_key,
            ] : [],
        );
    }

    // ── DbTransport ───────────────────────────────────────────────────────

    public function run(string $sql, array $params = []): array
    {
        $this->assertReadOnlyAllowed($sql);

        $start = microtime(true);
        [$rewritten, $chParams] = $this->binder->toClickHouse($sql, $params);
        $payload = $this->send($rewritten, $chParams);

        $columns = array_map(
            fn (array $m) => ['name' => (string) ($m['name'] ?? ''), 'type' => (string) ($m['type'] ?? '')],
            is_array($payload['meta'] ?? null) ? $payload['meta'] : [],
        );
        $rows = array_map('array_values', is_array($payload['data'] ?? null) ? $payload['data'] : []);

        return [
            'columns' => $columns,
            'rows' => array_values($rows),
            'rowCount' => count($rows),
            'execMs' => (int) round((microtime(true) - $start) * 1000),
        ];
    }

    public function explain(string $sql): array
    {
        // ClickHouse EXPLAIN returns one `explain` column of plan lines; the
        // shape below matches what the PDO transports hand back.
        return ['driver' => 'clickhouse', 'rows' => $this->select('EXPLAIN '.$sql)];
    }

    public function ping(): array
    {
        $start = microtime(true);
        $rows = $this->select('SELECT version() AS version');

        return [
            'ok' => true,
            'version' => isset($rows[0]['version']) ? (string) $rows[0]['version'] : null,
            'latencyMs' => (int) round((microtime(true) - $start) * 1000),
        ];
    }

    public function introspect(bool $withCounts = true): array
    {
        $tables = $this->select(ClickHouseIntrospectionSql::tables(), ['db' => $this->database]);

        // ONE query for every column of the database, grouped here — ClickHouse
        // databases are flat, so this replaces the per-table N+1 the PDO
        // introspector cannot avoid.
        $byTable = [];
        foreach ($this->select(ClickHouseIntrospectionSql::columns(), ['db' => $this->database]) as $column) {
            $byTable[(string) $column['table']][] = $this->column($column);
        }

        $out = [];
        foreach ($tables as $table) {
            $name = (string) $table['name'];
            $type = $this->tableType((string) ($table['engine'] ?? ''));
            $out[] = [
                'name' => $name,
                'type' => $type,
                // total_rows is the engine's own counter (exact on MergeTree,
                // NULL where it cannot be answered cheaply) — never a COUNT(*).
                'rowCount' => $withCounts && $type === 'table' && $table['total_rows'] !== null
                    ? (int) $table['total_rows']
                    : null,
                'columns' => $byTable[$name] ?? [],
                // ClickHouse has no secondary indexes; the sparse primary key
                // is reported per column as isPrimary instead.
                'indexes' => [],
            ];
        }

        return ['engine' => 'clickhouse', 'tables' => $out];
    }

    public function tableStructure(string $table): array
    {
        $rows = $this->select(
            ClickHouseIntrospectionSql::tableColumns(),
            ['db' => $this->database, 't' => $table],
        );

        return [
            'name' => $table,
            'columns' => array_map(fn (array $c) => $this->column($c), $rows),
            'indexes' => [],
        ];
    }

    public function close(): void
    {
        $this->tunnel?->close();
        $this->tunnel = null;
        $this->endpoint = null;
    }

    // ── internals ─────────────────────────────────────────────────────────

    /**
     * Execute and return ASSOCIATIVE rows (JSONCompact gives positional ones,
     * so the column names from `meta` are zipped back on). Used by every
     * internal statement — introspection, ping, explain.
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
     * One HTTP round trip. Returns the decoded JSONCompact envelope
     * ({meta, data, rows, statistics}).
     *
     * @param  array<string, string>  $params  ClickHouse query parameters (bare names)
     * @return array<string, mixed>
     */
    private function send(string $sql, array $params): array
    {
        // database first, then the ORDER-SENSITIVE settings (readonly=1 last),
        // then the parameters — which are handler inputs, not settings, so
        // they are unaffected by readonly.
        $query = ['database' => $this->database] + ClickHouseEndpoint::settings($this->readOnly);
        foreach ($params as $name => $value) {
            $query['param_'.$name] = $value;
        }

        $statementMs = (int) config('mad-dash.timeouts.statement_ms', 15000);
        $connectMs = (int) config('mad-dash.timeouts.connect_ms', 5000);

        try {
            $response = Http::withBasicAuth($this->username ?: 'default', (string) $this->password)
                ->connectTimeout(max(1, (int) ceil($connectMs / 1000)))
                // A few seconds of slack over the server's own budget, so the
                // server's (much clearer) timeout error wins the race against
                // the client's.
                ->timeout(max(1, (int) ceil($statementMs / 1000)) + 5)
                ->withQueryParameters($query)
                ->withBody($sql, 'text/plain; charset=UTF-8')
                ->post($this->endpoint());
        } catch (ConnectionException $e) {
            // Kept verbatim: QueryErrorTranslator classifies connect-phase
            // failures from the driver's own wording.
            throw new RuntimeException($e->getMessage(), 0, $e);
        }

        if ($response->failed()) {
            throw new RuntimeException($this->errorMessage($response));
        }

        // A statement with no result set answers with an EMPTY body, not with
        // an empty JSONCompact envelope. mad-dash never issues one (there is no
        // write operation on DbTransport), but a `read_only = false` source can
        // — and PdoTransport reports those as zero rows rather than an error,
        // so this does too.
        if (trim($response->body()) === '') {
            return ['meta' => [], 'data' => []];
        }

        $payload = $response->json();
        if (! is_array($payload) || ! array_key_exists('meta', $payload)) {
            throw new RuntimeException('ClickHouse returned an unexpected response body (expected JSONCompact).');
        }

        // A failure detected AFTER the response started streaming cannot change
        // the status code any more, so ClickHouse appends the error to the
        // JSON body instead. Without this check such a query would silently
        // look like an empty — but successful — result set.
        if (isset($payload['exception'])) {
            throw new RuntimeException('ClickHouse: '.trim((string) $payload['exception']));
        }

        return $payload;
    }

    /**
     * ClickHouse puts the exception text in the response BODY (there is no
     * structured error envelope), e.g. "Code: 47. DB::Exception: Unknown
     * identifier: total. (UNKNOWN_IDENTIFIER)". It is passed through so the
     * translator can classify it and — for owners/admins — surface it.
     */
    private function errorMessage(Response $response): string
    {
        $body = trim($response->body());

        return 'ClickHouse HTTP '.$response->status().($body === '' ? '' : ': '.$body);
    }

    /** Lazily resolved: opens the SSH tunnel on the first request when needed. */
    private function endpoint(): string
    {
        if ($this->endpoint !== null) {
            return $this->endpoint;
        }

        if ($this->ssh === []) {
            return $this->endpoint = ClickHouseEndpoint::url($this->host, $this->port, $this->options);
        }

        $this->tunnel = new SshTunnel(
            targetHost: $this->host,
            targetPort: $this->port ?: ClickHouseEndpoint::defaultPort($this->options),
            sshHost: (string) $this->ssh['host'],
            sshPort: (int) $this->ssh['port'],
            sshUser: (string) $this->ssh['user'],
            sshPassword: $this->ssh['password'] ?? null,
            sshPrivateKey: $this->ssh['privateKey'] ?? null,
            useKey: (bool) ($this->ssh['useKey'] ?? false),
        );

        return $this->endpoint = ClickHouseEndpoint::tunnelUrl($this->tunnel->open());
    }

    /** system.columns row => the schema-tree column shape. */
    private function column(array $row): array
    {
        $type = (string) $row['type'];

        return [
            'name' => (string) $row['name'],
            // The RAW ClickHouse type, in its canonical casing
            // (`Nullable(DateTime64(3))`): the other engines report their raw
            // type too, and ClickHouseTypeMap does the normalizing where a
            // normalized type is actually wanted.
            'type' => $type,
            'isPrimary' => (int) ($row['is_in_primary_key'] ?? 0) === 1,
            // No foreign keys exist in ClickHouse — see ClickHouseIntrospectionSql.
            'isForeign' => false,
            // Columns are NOT NULL unless explicitly wrapped in Nullable().
            'allowNull' => ClickHouseTypeMap::isNullable($type),
            'references' => null,
        ];
    }

    /** system.tables.engine => 'view' | 'table'. */
    private function tableType(string $engine): string
    {
        return str_contains(strtolower($engine), 'view') ? 'view' : 'table';
    }

    private function assertReadOnlyAllowed(string $sql): void
    {
        if (! $this->readOnly) {
            return;
        }
        $first = strtolower((string) (preg_split('/\s+/', trim($sql), 2)[0] ?? ''));
        if (! in_array($first, self::READ_KEYWORDS, true)) {
            throw new RuntimeException('Data source is read-only: write statement blocked.');
        }
    }
}
