<?php

namespace Tests\Feature;

use Illuminate\Process\Pool;
use Illuminate\Support\Facades\Process;
use PDO;
use Tests\TestCase;

/**
 * A SQLite application database is a supported single-node install, and a
 * dashboard renders its widgets in parallel. Every render writes to that one
 * file (rate limiter, result cache, audit), so two requests at once is the
 * normal case: the second must WAIT for the lock, never answer 500 with
 * "database is locked".
 *
 * Real processes on purpose — one process shares one connection and can never
 * contend with itself.
 */
class SqliteConcurrencyTest extends TestCase
{
    private const WORKERS = 4;

    private const WRITES = 40;

    public function test_parallel_read_then_write_transactions_wait_instead_of_failing(): void
    {
        $path = tempnam(sys_get_temp_dir(), 'md-concurrency-');

        try {
            $pdo = new PDO('sqlite:'.$path);
            $pdo->exec('CREATE TABLE counter (n INTEGER NOT NULL)');
            $pdo->exec('INSERT INTO counter VALUES (0)');

            // The shape of Cache::increment(), which the throttle middleware
            // runs on every request: read the row, then write it back.
            $script = <<<'PHP'
                require 'vendor/autoload.php';
                $app = require 'bootstrap/app.php';
                $app->make(Illuminate\Contracts\Console\Kernel::class)->bootstrap();
                $db = $app->make('db')->connection('sqlite');
                for ($i = 0; $i < (int) $argv[1]; $i++) {
                    $db->transaction(function () use ($db) {
                        $n = $db->table('counter')->value('n');
                        $db->table('counter')->update(['n' => $n + 1]);
                    });
                }
                PHP;

            $results = Process::pool(function (Pool $pool) use ($path, $script): void {
                for ($worker = 0; $worker < self::WORKERS; $worker++) {
                    $pool->path(base_path())
                        ->env(['DB_CONNECTION' => 'sqlite', 'DB_DATABASE' => $path, 'DB_URL' => ''])
                        ->timeout(60)
                        ->command([PHP_BINARY, '-r', $script, (string) self::WRITES]);
                }
            })->start()->wait();

            foreach ($results->collect() as $result) {
                $this->assertTrue($result->successful(), $result->output().$result->errorOutput());
            }

            // No failure AND no lost update.
            $this->assertSame(
                self::WORKERS * self::WRITES,
                (int) $pdo->query('SELECT n FROM counter')->fetchColumn(),
            );
        } finally {
            array_map(unlink(...), glob($path.'*') ?: []);
        }
    }
}
