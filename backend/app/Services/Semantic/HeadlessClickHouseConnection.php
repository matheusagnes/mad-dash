<?php

namespace App\Services\Semantic;

use App\Services\Semantic\Grammars\ClickHouseGrammar;
use Illuminate\Database\MySqlConnection;
use LogicException;

/**
 * Compile-only ClickHouse connection: real grammar, no PDO. Every execution
 * entry point throws, and the PDO closure throws too (fail-closed, two
 * layers). getServerVersion() is answered from the injected version string.
 *
 * It extends MySqlConnection ONLY to inherit the backtick-quoting,
 * LIMIT-based clause machinery its grammar family provides; the grammar
 * actually used is {@see ClickHouseGrammar}, built here with `new Grammar($this)`
 * exactly the way the framework builds its own (see the portability rule in
 * HeadlessConnectionFactory).
 *
 * Nothing here can execute anything — and nothing here needs a PDO driver
 * either, which is the point for ClickHouse: it speaks HTTP, so there is no
 * pdo_clickhouse to install. Compiling is pure PHP; the wire is
 * ClickHouseHttpTransport's job.
 */
final class HeadlessClickHouseConnection extends MySqlConnection
{
    public function __construct(private readonly string $serverVersion)
    {
        parent::__construct(
            static function (): never {
                throw new LogicException('headless connection cannot execute');
            },
            '',
            '',
            ['driver' => 'clickhouse', 'name' => 'headless-clickhouse'],
        );
    }

    protected function getDefaultQueryGrammar()
    {
        return new ClickHouseGrammar($this);
    }

    public function getDriverTitle()
    {
        return 'ClickHouse';
    }

    public function getServerVersion(): string
    {
        return $this->serverVersion;
    }

    /** ClickHouse is never MariaDB — the inherited detection must not run. */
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
