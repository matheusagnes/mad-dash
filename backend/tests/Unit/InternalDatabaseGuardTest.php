<?php

namespace Tests\Unit;

use App\Exceptions\ApiException;
use App\Models\DataSource;
use App\Services\DatabaseManager\InternalDatabaseGuard;
use App\Support\ErrorCodes;
use Tests\TestCase;

class InternalDatabaseGuardTest extends TestCase
{
    private function assertBlocked(DataSource $dataSource): void
    {
        try {
            (new InternalDatabaseGuard)->assertExternal($dataSource);
            $this->fail('Expected the guard to block this data source.');
        } catch (ApiException $e) {
            $this->assertSame(ErrorCodes::DATASOURCE_INVALID, $e->errorCode);
            $this->assertSame(422, $e->status);
        }
    }

    private function assertAllowed(DataSource $dataSource): void
    {
        (new InternalDatabaseGuard)->assertExternal($dataSource);
        $this->addToAssertionCount(1);
    }

    public function test_blocks_host_and_database_matching_an_internal_connection(): void
    {
        config()->set('database.connections.mysql', [
            'driver' => 'mysql', 'host' => 'db.internal', 'database' => 'maddash',
        ]);

        $this->assertBlocked(new DataSource([
            'engine' => 'mysql', 'mode' => 'direct', 'host' => 'db.internal', 'database' => 'maddash',
        ]));
    }

    public function test_blocks_loopback_target_with_internal_database_name(): void
    {
        config()->set('database.connections.mysql', [
            'driver' => 'mysql', 'host' => 'db.internal', 'database' => 'maddash',
        ]);

        // Host differs from the internal one, but it is loopback + same db name.
        $this->assertBlocked(new DataSource([
            'engine' => 'mysql', 'mode' => 'direct', 'host' => '127.0.0.1', 'database' => 'maddash',
        ]));
    }

    public function test_allows_external_host_and_database(): void
    {
        $this->assertAllowed(new DataSource([
            'engine' => 'mysql', 'mode' => 'direct', 'host' => 'db.customer.example', 'database' => 'shop',
        ]));
    }

    public function test_blocks_sqlite_path_matching_the_internal_database_file(): void
    {
        $file = tempnam(sys_get_temp_dir(), 'mdint').'.sqlite';
        touch($file);
        config()->set('database.connections.sqlite.database', $file);

        try {
            $this->assertBlocked(new DataSource(['engine' => 'sqlite', 'mode' => 'direct', 'database' => $file]));
        } finally {
            @unlink($file);
        }
    }

    public function test_allows_sqlite_path_distinct_from_the_internal_database(): void
    {
        $file = tempnam(sys_get_temp_dir(), 'mdext').'.sqlite';
        touch($file);

        try {
            $this->assertAllowed(new DataSource(['engine' => 'sqlite', 'mode' => 'direct', 'database' => $file]));
        } finally {
            @unlink($file);
        }
    }

    public function test_private_and_reserved_targets_blocked_when_flag_enabled(): void
    {
        config()->set('mad-dash.security.block_private_networks', true);

        foreach (['10.0.0.5', '172.16.8.1', '192.168.1.10', '169.254.169.254', '127.0.0.1', '100.64.1.1'] as $host) {
            $this->assertBlocked(new DataSource([
                'engine' => 'mysql', 'mode' => 'direct', 'host' => $host, 'database' => 'shop',
            ]));
        }
    }

    public function test_hostname_is_rechecked_after_dns_resolution(): void
    {
        config()->set('mad-dash.security.block_private_networks', true);

        // `localhost` is not an IP literal — only DNS resolution exposes 127.0.0.1.
        $this->assertBlocked(new DataSource([
            'engine' => 'mysql', 'mode' => 'direct', 'host' => 'localhost', 'database' => 'shop',
        ]));
    }

    public function test_public_ip_allowed_when_flag_enabled(): void
    {
        config()->set('mad-dash.security.block_private_networks', true);

        $this->assertAllowed(new DataSource([
            'engine' => 'mysql', 'mode' => 'direct', 'host' => '8.8.8.8', 'database' => 'shop',
        ]));
    }

    public function test_private_targets_allowed_when_flag_disabled(): void
    {
        config()->set('mad-dash.security.block_private_networks', false);

        $this->assertAllowed(new DataSource([
            'engine' => 'mysql', 'mode' => 'direct', 'host' => '10.0.0.5', 'database' => 'shop',
        ]));
    }

    public function test_ssh_mode_checks_the_bastion_host(): void
    {
        config()->set('mad-dash.security.block_private_networks', true);

        // The socket target in ssh mode is the bastion — a private bastion is blocked
        // even though the (unreachable-from-here) db host looks fine.
        $this->assertBlocked(new DataSource([
            'engine' => 'mysql', 'mode' => 'ssh',
            'host' => 'db.customer.example', 'database' => 'shop',
            'ssh_host' => '192.168.10.20',
        ]));
    }
}
