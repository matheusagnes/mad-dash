<?php

namespace App\Services\Semantic;

use Illuminate\Database\SqlServerConnection;
use LogicException;

/**
 * Compile-only SQL Server connection: real grammar, no PDO. Every execution
 * entry point throws, and the PDO closure throws too (fail-closed, two
 * layers). getServerVersion() is answered from the injected version string.
 *
 * Nothing here needs the pdo_sqlsrv extension: the grammar is plain PHP built
 * BY the connection, so compiling a sqlsrv query works on any host — only
 * actually CONNECTING to a SQL Server needs the driver installed.
 */
final class HeadlessSqlServerConnection extends SqlServerConnection
{
    public function __construct(private readonly string $serverVersion)
    {
        parent::__construct(
            static function (): never {
                throw new LogicException('headless connection cannot execute');
            },
            '',
            '',
            ['driver' => 'sqlsrv', 'name' => 'headless-sqlsrv'],
        );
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
