<?php

namespace App\Services\Semantic;

use Illuminate\Database\MySqlConnection;
use Illuminate\Support\Str;
use LogicException;

/**
 * Compile-only MySQL connection: real grammar, no PDO. Every execution entry
 * point throws, and the PDO closure throws too (fail-closed, two layers).
 * getServerVersion()/isMaria() are answered from the injected version string
 * so even version-dependent grammar paths (groupLimit) stay headless.
 */
final class HeadlessMySqlConnection extends MySqlConnection
{
    public function __construct(private readonly string $serverVersion)
    {
        parent::__construct(
            static function (): never {
                throw new LogicException('headless connection cannot execute');
            },
            '',
            '',
            ['driver' => 'mysql', 'name' => 'headless-mysql'],
        );
    }

    public function getServerVersion(): string
    {
        return str_contains($this->serverVersion, 'MariaDB')
            ? Str::between($this->serverVersion, '5.5.5-', '-MariaDB')
            : $this->serverVersion;
    }

    public function isMaria()
    {
        return str_contains($this->serverVersion, 'MariaDB');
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
