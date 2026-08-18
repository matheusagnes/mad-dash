<?php

namespace App\Services\DatabaseManager\Transport;

use App\Services\DatabaseManager\ClientDbIntrospector;
use PDO;
use RuntimeException;
use Throwable;

/**
 * Base for the PDO-backed transports (direct and SSH tunnel). All SQL
 * execution / EXPLAIN / introspection lives here; subclasses only DELIVER a
 * connected PDO (and tear down whatever they opened in close()).
 *
 * Session hardening happens in {@see prime()}, called right after connect:
 * a per-session statement timeout and — when the data source is read-only —
 * a session-level read-only switch. Each SET degrades gracefully (never
 * fails the connection) since not every server/version supports them.
 *
 * The `read_only` flag additionally blocks any SQL whose first keyword is not
 * a read — a cheap belt on top of the session hardening, applied before the
 * client database is even touched.
 */
abstract class PdoTransport implements DbTransport
{
    private const READ_KEYWORDS = ['select', 'with', 'explain', 'show', 'pragma', 'describe', 'desc'];

    protected ?PDO $pdo = null;

    public function __construct(
        protected readonly bool $readOnly = false,
        protected readonly ClientDbIntrospector $introspector = new ClientDbIntrospector,
    ) {}

    /** Subclass returns the connected PDO (lazy, memoized in $this->pdo). */
    abstract protected function connect(): PDO;

    protected function pdo(): PDO
    {
        if ($this->pdo === null) {
            $this->pdo = $this->connect();
            $this->prime($this->pdo);
        }

        return $this->pdo;
    }

    /**
     * Session hardening, executed once right after connect:
     *  - statement timeout: pgsql `statement_timeout`, mysql `max_execution_time`
     *    (ms), mariadb `max_statement_time` (s, detected via server version).
     *    sqlite has no session timeout — mitigated by row caps (documented).
     *    sqlsrv has no session-level statement timeout either: its query
     *    timeout is a CLIENT attribute, set in pdoOptions().
     *  - read-only session (only when the source is read-only): pgsql
     *    `default_transaction_read_only`, mysql `SESSION TRANSACTION READ ONLY`,
     *    sqlite `PRAGMA query_only`. sqlsrv has no session switch at all
     *    (read-only is a DATABASE property), so it relies on the keyword belt
     *    in assertReadOnlyAllowed() plus a read-only login.
     * Every SET is wrapped in try/catch: degrade, never fail the connection.
     */
    protected function prime(PDO $pdo): void
    {
        $driver = $this->introspector->driver($pdo);
        $timeoutMs = (int) config('mad-dash.timeouts.statement_ms', 15000);

        if ($driver === 'pgsql') {
            $this->trySet($pdo, "SET statement_timeout = {$timeoutMs}");
        } elseif ($driver === 'mysql') {
            $version = '';
            try {
                $version = (string) $pdo->getAttribute(PDO::ATTR_SERVER_VERSION);
            } catch (Throwable) {
                // no version — assume stock MySQL
            }

            if (stripos($version, 'MariaDB') !== false) {
                $seconds = max(1, (int) ceil($timeoutMs / 1000));
                $this->trySet($pdo, "SET SESSION max_statement_time = {$seconds}");
            } else {
                $this->trySet($pdo, "SET SESSION max_execution_time = {$timeoutMs}");
            }
        }

        if ($this->readOnly) {
            match ($driver) {
                'pgsql' => $this->trySet($pdo, 'SET default_transaction_read_only = on'),
                'sqlite' => $this->trySet($pdo, 'PRAGMA query_only = 1'),
                // No session-level equivalent on SQL Server — see the docblock.
                'sqlsrv' => null,
                default => $this->trySet($pdo, 'SET SESSION TRANSACTION READ ONLY'),
            };
        }
    }

    private function trySet(PDO $pdo, string $statement): void
    {
        try {
            $pdo->exec($statement);
        } catch (Throwable) {
            // Unsupported on this server/version — degrade gracefully.
        }
    }

    public function introspect(bool $withCounts = true): array
    {
        return $this->introspector->introspect($this->pdo(), $withCounts);
    }

    public function tableStructure(string $table): array
    {
        return $this->introspector->tableStructure($this->pdo(), $table);
    }

    public function run(string $sql, array $params = []): array
    {
        $this->assertReadOnlyAllowed($sql);

        $pdo = $this->pdo();
        $start = microtime(true);

        $stmt = $pdo->prepare($sql);
        $stmt->execute($params);

        $columns = [];
        $rows = [];
        $colCount = $stmt->columnCount();

        if ($colCount > 0) {
            for ($i = 0; $i < $colCount; $i++) {
                $meta = @$stmt->getColumnMeta($i) ?: [];
                $columns[] = [
                    'name' => $meta['name'] ?? "col_{$i}",
                    'type' => isset($meta['native_type']) ? strtoupper((string) $meta['native_type']) : null,
                ];
            }
            $rows = $stmt->fetchAll(PDO::FETCH_NUM);
            $rowCount = count($rows);
        } else {
            $rowCount = $stmt->rowCount(); // statements without a result set → affected rows
        }

        return [
            'columns' => $columns,
            'rows' => $rows,
            'rowCount' => $rowCount,
            'execMs' => (int) round((microtime(true) - $start) * 1000),
        ];
    }

    public function explain(string $sql): array
    {
        $driver = $this->introspector->driver($this->pdo());
        // SQL Server has no EXPLAIN: plans come from SET SHOWPLAN_ALL ON, a
        // session switch that must run as its own batch and changes what the
        // NEXT statement returns. Not worth the round trips here — an empty
        // plan is reported instead of a driver error.
        if ($driver === 'sqlsrv') {
            return ['driver' => $driver, 'rows' => []];
        }

        $prefixed = match ($driver) {
            'pgsql' => 'EXPLAIN '.$sql,
            'sqlite' => 'EXPLAIN QUERY PLAN '.$sql,
            default => 'EXPLAIN '.$sql, // mysql
        };
        $stmt = $this->pdo()->query($prefixed);

        return ['driver' => $driver, 'rows' => $stmt->fetchAll(PDO::FETCH_ASSOC)];
    }

    public function ping(): array
    {
        $start = microtime(true);
        $pdo = $this->pdo();
        $version = null;
        try {
            $version = (string) $pdo->getAttribute(PDO::ATTR_SERVER_VERSION);
        } catch (Throwable) {
            // some drivers do not support it — continue without a version
        }

        return ['ok' => true, 'version' => $version, 'latencyMs' => (int) round((microtime(true) - $start) * 1000)];
    }

    public function close(): void
    {
        $this->pdo = null;
    }

    /**
     * Default PDO options (exceptions + assoc fetch + connect timeout).
     *
     * pdo_sqlsrv has no session statement timeout, so the statement budget
     * other engines get as a SET is passed as a driver attribute instead. It
     * is added ONLY for the sqlsrv driver (PDO rejects foreign driver options)
     * and only when the extension is loaded, so a host without pdo_sqlsrv
     * still boots.
     */
    protected function pdoOptions(?string $driver = null): array
    {
        $connectMs = (int) config('mad-dash.timeouts.connect_ms', 5000);

        $options = [
            PDO::ATTR_ERRMODE => PDO::ERRMODE_EXCEPTION,
            PDO::ATTR_DEFAULT_FETCH_MODE => PDO::FETCH_ASSOC,
            PDO::ATTR_TIMEOUT => max(1, (int) ceil($connectMs / 1000)),
        ];

        if ($driver === 'sqlsrv' && defined('PDO::SQLSRV_ATTR_QUERY_TIMEOUT')) {
            $statementMs = (int) config('mad-dash.timeouts.statement_ms', 15000);
            $options[PDO::SQLSRV_ATTR_QUERY_TIMEOUT] = max(1, (int) ceil($statementMs / 1000));
        }

        return $options;
    }

    /** Identifier quoting per driver (validated — extra defense). */
    protected function quoteIdent(string $ident, string $driver): string
    {
        if (! preg_match('/^[A-Za-z0-9_$.]+$/', $ident)) {
            throw new RuntimeException("Invalid identifier: {$ident}");
        }
        if ($driver === 'mysql') {
            return '`'.str_replace('`', '``', $ident).'`';
        }
        if ($driver === 'sqlsrv') {
            // Brackets work whatever QUOTED_IDENTIFIER is set to; `]` doubles.
            return '['.str_replace(']', ']]', $ident).']';
        }

        return '"'.str_replace('"', '""', $ident).'"';
    }

    protected function assertReadOnlyAllowed(string $sql): void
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
