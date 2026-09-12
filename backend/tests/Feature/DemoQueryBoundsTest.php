<?php

namespace Tests\Feature;

use App\Exceptions\ApiException;
use App\Models\DataSource;
use App\Services\Demo\DemoSqliteTransport;
use PDO;
use Tests\TestCase;

class DemoQueryBoundsTest extends TestCase
{
    private string $path = '';

    private DemoSqliteTransport $transport;

    protected function setUp(): void
    {
        parent::setUp();
        if (PHP_OS_FAMILY !== 'Linux') {
            $this->markTestSkipped('The bounded public demo worker requires Linux.');
        }
        $this->path = tempnam(sys_get_temp_dir(), 'demo-bounds-');
        config(['mad-dash.security.allow_sqlite' => true, 'mad-dash.security.sqlite_root' => sys_get_temp_dir()]);
        $pdo = new PDO('sqlite:'.$this->path);
        $pdo->exec('CREATE TABLE sample (amount INTEGER); INSERT INTO sample VALUES (50), (60)');
        $this->transport = new DemoSqliteTransport(new DataSource(['engine' => 'sqlite', 'database' => $this->path]));
    }

    protected function tearDown(): void
    {
        if ($this->path !== '') {
            unlink($this->path);
        }
        parent::tearDown();
    }

    public function test_parameters_metadata_and_explain_work_through_the_child_process(): void
    {
        $result = $this->transport->run('SELECT sum(amount) AS total FROM sample WHERE amount > ?', [55]);
        $this->assertSame([[60]], $result['rows']);
        $this->assertSame('total', $result['columns'][0]['name']);
        $this->assertSame(1, $result['rowCount']);
        $plan = $this->transport->explain('SELECT * FROM sample');
        $this->assertSame('sqlite', $plan['driver']);
        $this->assertNotEmpty($plan['rows'][0]['detail']);
    }

    public function test_recursive_queries_large_allocations_and_large_results_fail_without_harming_the_next_read(): void
    {
        foreach ([
            'WITH RECURSIVE n(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM n) SELECT sum(x) FROM n',
            'SELECT length(randomblob(1000000000))',
            'SELECT hex(zeroblob(1100000))',
            'WITH RECURSIVE n(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM n WHERE x<10001) SELECT x FROM n',
            "SELECT load_extension('/not-an-extension')",
            "SELECT readfile('/etc/passwd')",
            'DELETE FROM sample',
        ] as $sql) {
            $start = microtime(true);
            try {
                $this->transport->run($sql);
                $this->fail('The demo must reject the resource-intensive or unsafe query.');
            } catch (ApiException $exception) {
                $this->assertContains($exception->status, [422, 504]);
                $this->assertStringNotContainsString($this->path, $exception->getMessage());
            }
            $this->assertLessThan(5, microtime(true) - $start);
            $this->assertSame([[110]], $this->transport->run('SELECT sum(amount) FROM sample')['rows']);
        }
    }
}
