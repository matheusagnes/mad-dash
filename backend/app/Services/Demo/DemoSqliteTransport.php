<?php

namespace App\Services\Demo;

use App\Exceptions\ApiException;
use App\Models\DataSource;
use App\Services\DatabaseManager\SqlitePathGuard;
use App\Services\DatabaseManager\Transport\DbTransport;
use App\Services\DatabaseManager\Transport\DirectPdoTransport;
use App\Support\ErrorCodes;
use Symfony\Component\Process\Exception\ProcessSignaledException;
use Symfony\Component\Process\Exception\ProcessTimedOutException;
use Symfony\Component\Process\Process;

/** Keep untrusted demo reads off the web process, with CPU/memory/output bounds. */
class DemoSqliteTransport implements DbTransport
{
    private readonly DirectPdoTransport $metadata;

    public function __construct(private readonly DataSource $source)
    {
        $this->metadata = DirectPdoTransport::fromDataSource($source);
    }

    public function run(string $sql, array $params = []): array
    {
        return $this->read($sql, $params);
    }

    private function read(string $sql, array $params = [], bool $explain = false): array
    {
        app(SqlitePathGuard::class)->assertAllowed($this->source);
        $process = new Process([
            PHP_BINDIR.'/php', '-d', 'memory_limit=64M', '-d', 'display_errors=0',
            base_path('bin/demo-query.php'),
        ], timeout: 3);
        $process->setInput(json_encode(['database' => $this->source->database, 'sql' => $sql, 'params' => $params, 'explain' => $explain], JSON_THROW_ON_ERROR));
        try {
            $process->run();
        } catch (ProcessTimedOutException) {
            throw new ApiException(ErrorCodes::QUERY_TIMEOUT, 'This query exceeded the demonstration time limit.', 504);
        } catch (ProcessSignaledException) {
            throw new ApiException(ErrorCodes::QUERY_FAILED, 'This query exceeded the demonstration resource limits. Try a simpler question.', 422);
        }
        $result = json_decode($process->getOutput(), true);
        if (! $process->isSuccessful() || ! is_array($result) || isset($result['error'])) {
            throw new ApiException(ErrorCodes::QUERY_FAILED, 'This query could not run within the demonstration limits. Try a simpler question.', 422);
        }

        return $result;
    }

    public function introspect(bool $withCounts = true): array
    {
        return $this->metadata->introspect($withCounts);
    }

    public function tableStructure(string $table): array
    {
        return $this->metadata->tableStructure($table);
    }

    public function explain(string $sql): array
    {
        $result = $this->read($sql, explain: true);

        return ['driver' => 'sqlite', 'rows' => array_map(fn ($row) => array_combine(array_column($result['columns'], 'name'), $row), $result['rows'])];
    }

    public function ping(): array
    {
        return $this->metadata->ping();
    }

    public function close(): void
    {
        $this->metadata->close();
    }
}
