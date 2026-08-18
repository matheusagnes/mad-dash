<?php

namespace App\Services\Semantic;

use Illuminate\Database\PostgresConnection;
use LogicException;

/**
 * Compile-only PostgreSQL connection: real grammar, no PDO. Every execution
 * entry point throws, and the PDO closure throws too (fail-closed, two
 * layers). getServerVersion() is answered from the injected version string.
 */
final class HeadlessPostgresConnection extends PostgresConnection
{
    public function __construct(private readonly string $serverVersion)
    {
        parent::__construct(
            static function (): never {
                throw new LogicException('headless connection cannot execute');
            },
            '',
            '',
            ['driver' => 'pgsql', 'name' => 'headless-pgsql'],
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
