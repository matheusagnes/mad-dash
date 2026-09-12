<?php

namespace Tests\Feature;

use App\Models\User;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;
use Tests\TestCase;

class DemoMigrationTest extends TestCase
{
    use RefreshDatabase;

    public function test_rollback_refuses_to_remove_the_temporary_identity_boundary(): void
    {
        $user = User::factory()->create();
        DB::table('users')->where('id', $user->id)->update(['demo_expires_at' => now()->addMinutes(30)]);
        $migration = require database_path('migrations/2026_09_09_140000_create_demo_sessions.php');
        try {
            $migration->down();
            $this->fail('Rollback must refuse while temporary identities remain.');
        } catch (\RuntimeException $exception) {
            $this->assertStringContainsString('mad-dash:prune-demos', $exception->getMessage());
        }
        $this->assertTrue(Schema::hasTable('demo_sessions'));
        $this->assertTrue(Schema::hasColumn('users', 'demo_expires_at'));
        $this->assertNotNull($user->fresh()->demo_expires_at);
    }

    public function test_empty_demo_migration_round_trip_preserves_ordinary_accounts(): void
    {
        $user = User::factory()->create();
        $migration = require database_path('migrations/2026_09_09_140000_create_demo_sessions.php');
        try {
            $migration->down();
            $this->assertFalse(Schema::hasTable('demo_sessions'));
            $this->assertFalse(Schema::hasColumn('users', 'demo_expires_at'));
            $this->assertDatabaseHas('users', ['id' => $user->id, 'email' => $user->email]);
        } finally {
            $migration->up();
        }
        $this->assertNull($user->fresh()->demo_expires_at);
    }
}
