<?php

namespace App\Services\Semantic;

use App\Services\Semantic\Grammars\SnowflakeGrammar;
use Illuminate\Database\PostgresConnection;
use LogicException;

/**
 * Compile-only Snowflake connection: real grammar, no PDO. Every execution
 * entry point throws, and the PDO closure throws too (fail-closed, two
 * layers). getServerVersion() is answered from the injected version string.
 *
 * It extends PostgresConnection ONLY to inherit the double-quote-quoting,
 * LIMIT/OFFSET clause machinery its grammar family provides; the grammar
 * actually used is {@see SnowflakeGrammar}, built here with
 * `new Grammar($this)` exactly the way the framework builds its own (see the
 * portability rule in HeadlessConnectionFactory).
 *
 * Nothing here can execute anything — and nothing here needs a PDO driver
 * either, which is the point for Snowflake: it is reached over its SQL REST
 * API, so there is no ODBC/PDO driver to install. Compiling is pure PHP; the
 * wire is SnowflakeHttpTransport's job.
 */
final class HeadlessSnowflakeConnection extends PostgresConnection
{
    public function __construct(private readonly string $serverVersion)
    {
        parent::__construct(
            static function (): never {
                throw new LogicException('headless connection cannot execute');
            },
            '',
            '',
            ['driver' => 'snowflake', 'name' => 'headless-snowflake'],
        );
    }

    protected function getDefaultQueryGrammar()
    {
        return new SnowflakeGrammar($this);
    }

    public function getDriverTitle()
    {
        return 'Snowflake';
    }

    public function getServerVersion(): string
    {
        return $this->serverVersion;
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

    public function insert($query, $bindings = [])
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
