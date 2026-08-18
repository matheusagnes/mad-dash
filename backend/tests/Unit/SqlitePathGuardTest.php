<?php

namespace Tests\Unit;

use App\Exceptions\ApiException;
use App\Models\DataSource;
use App\Services\DatabaseManager\SqlitePathGuard;
use App\Support\ErrorCodes;
use Tests\TestCase;

class SqlitePathGuardTest extends TestCase
{
    private string $root = '';

    protected function setUp(): void
    {
        parent::setUp();

        $this->root = sys_get_temp_dir().DIRECTORY_SEPARATOR.'md-sqlite-root-'.uniqid();
        mkdir($this->root, 0755, true);
    }

    protected function tearDown(): void
    {
        foreach ((array) glob($this->root.DIRECTORY_SEPARATOR.'*') as $file) {
            @unlink((string) $file);
        }
        @rmdir($this->root);

        parent::tearDown();
    }

    private function assertBlocked(DataSource $dataSource): void
    {
        try {
            (new SqlitePathGuard)->assertAllowed($dataSource);
            $this->fail('Expected the guard to block this data source.');
        } catch (ApiException $e) {
            $this->assertSame(ErrorCodes::DATASOURCE_INVALID, $e->errorCode);
        }
    }

    private function assertAllowed(DataSource $dataSource): void
    {
        (new SqlitePathGuard)->assertAllowed($dataSource);
        $this->addToAssertionCount(1);
    }

    public function test_rejects_sqlite_engine_entirely_when_disabled(): void
    {
        config()->set('mad-dash.security.allow_sqlite', false);

        $this->assertBlocked(new DataSource(['engine' => 'sqlite', 'database' => $this->root.'/any.sqlite']));
    }

    public function test_non_sqlite_engines_are_never_touched(): void
    {
        config()->set('mad-dash.security.allow_sqlite', false);
        config()->set('mad-dash.security.sqlite_root', $this->root);

        $this->assertAllowed(new DataSource(['engine' => 'mysql', 'host' => 'db.example', 'database' => 'shop']));
    }

    public function test_path_under_root_is_allowed(): void
    {
        $inside = $this->root.DIRECTORY_SEPARATOR.'ok.sqlite';
        touch($inside);
        config()->set('mad-dash.security.sqlite_root', $this->root);

        $this->assertAllowed(new DataSource(['engine' => 'sqlite', 'database' => $inside]));
    }

    public function test_path_outside_root_is_rejected(): void
    {
        $outside = tempnam(sys_get_temp_dir(), 'mdout').'.sqlite';
        touch($outside);
        config()->set('mad-dash.security.sqlite_root', $this->root);

        try {
            $this->assertBlocked(new DataSource(['engine' => 'sqlite', 'database' => $outside]));
        } finally {
            @unlink($outside);
        }
    }

    public function test_traversal_out_of_root_is_rejected_via_realpath(): void
    {
        $outside = tempnam(sys_get_temp_dir(), 'mdout').'.sqlite';
        touch($outside);
        config()->set('mad-dash.security.sqlite_root', $this->root);

        // Path syntactically under root, resolving outside via `..`.
        $sneaky = $this->root.DIRECTORY_SEPARATOR.'..'.DIRECTORY_SEPARATOR.basename($outside);

        try {
            $this->assertBlocked(new DataSource(['engine' => 'sqlite', 'database' => $sneaky]));
        } finally {
            @unlink($outside);
        }
    }

    public function test_missing_file_is_rejected_when_root_is_set(): void
    {
        config()->set('mad-dash.security.sqlite_root', $this->root);

        $this->assertBlocked(new DataSource(['engine' => 'sqlite', 'database' => $this->root.'/does-not-exist.sqlite']));
    }

    public function test_without_root_any_path_is_allowed(): void
    {
        config()->set('mad-dash.security.sqlite_root', null);

        $this->assertAllowed(new DataSource(['engine' => 'sqlite', 'database' => '/anywhere/at/all.sqlite']));
    }
}
