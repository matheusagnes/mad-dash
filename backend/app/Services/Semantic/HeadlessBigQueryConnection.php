<?php

namespace App\Services\Semantic;

use App\Services\Semantic\Grammars\BigQueryGrammar;
use Illuminate\Database\MySqlConnection;
use LogicException;

/**
 * Compile-only BigQuery connection: real grammar, no PDO. Every execution
 * entry point throws, and the PDO closure throws too (fail-closed, two
 * layers). getServerVersion() is answered from the injected version string.
 *
 * It extends MySqlConnection ONLY to inherit the backtick-quoting,
 * LIMIT-based clause machinery its grammar family provides; the grammar
 * actually used is {@see BigQueryGrammar}, built here with `new Grammar($this)`
 * exactly the way the framework builds its own (see the portability rule in
 * HeadlessConnectionFactory).
 *
 * Nothing here can execute anything — and nothing here needs a PDO driver
 * either, which is the point for BigQuery: it is a REST API, so there is no
 * driver to install. Compiling is pure PHP; the wire is
 * BigQueryHttpTransport's job.
 */
final class HeadlessBigQueryConnection extends MySqlConnection
{
    public function __construct(private readonly string $serverVersion)
    {
        parent::__construct(
            static function (): never {
                throw new LogicException('headless connection cannot execute');
            },
            '',
            '',
            ['driver' => 'bigquery', 'name' => 'headless-bigquery'],
        );
    }

    protected function getDefaultQueryGrammar()
    {
        return new BigQueryGrammar($this);
    }

    public function getDriverTitle()
    {
        return 'BigQuery';
    }

    public function getServerVersion(): string
    {
        return $this->serverVersion;
    }

    /** BigQuery is never MariaDB — the inherited detection must not run. */
    public function isMaria()
    {
        return false;
    }

    private function refuse(): never
    {
        throw new LogicException('headless connection cannot execute');
    }

    public function select($query, $bindings = [], $useReadPdo = true, array $fetchUsing = [])
    {
        $this->refuse();
    }

    public function selectOne($query, $bindings = [], $useReadPdo = true)
    {
        $this->refuse();
    }

    public function selectResultSets($query, $bindings = [], $useReadPdo = true, array $fetchUsing = [])
    {
        $this->refuse();
    }

    public function scalar($query, $bindings = [], $useReadPdo = true)
    {
        $this->refuse();
    }

    public function cursor($query, $bindings = [], $useReadPdo = true, array $fetchUsing = [])
    {
        $this->refuse();
    }

    public function statement($query, $bindings = [])
    {
        $this->refuse();
    }

    public function affectingStatement($query, $bindings = [])
    {
        $this->refuse();
    }

    public function unprepared($query)
    {
        $this->refuse();
    }

    public function insert($query, $bindings = [], $sequence = null)
    {
        $this->refuse();
    }

    public function update($query, $bindings = [])
    {
        $this->refuse();
    }

    public function delete($query, $bindings = [])
    {
        $this->refuse();
    }

    public function reconnect()
    {
        $this->refuse();
    }
}
