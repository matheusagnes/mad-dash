<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::table('users', function (Blueprint $table) {
            $table->timestamp('demo_expires_at')->nullable();
        });
        Schema::create('demo_sessions', function (Blueprint $table) {
            $table->id();
            $table->foreignId('organization_id')->unique()->constrained()->cascadeOnDelete();
            $table->foreignId('user_id')->unique()->constrained()->cascadeOnDelete();
            $table->string('database_path');
            $table->char('dashboard_ulid', 26);
            $table->timestamp('expires_at')->index();
            $table->timestamps();
        });
    }

    public function down(): void
    {
        // Dropping the marker while demo credentials exist would turn temporary
        // visitors into ordinary users when demo mode is disabled.
        if (DB::table('users')->whereNotNull('demo_expires_at')->exists()
            || DB::table('demo_sessions')->exists()) {
            throw new RuntimeException('Disable demo mode, let sessions expire, and run mad-dash:prune-demos before rolling back this migration.');
        }
        Schema::dropIfExists('demo_sessions');
        Schema::table('users', fn (Blueprint $table) => $table->dropColumn('demo_expires_at'));
    }
};
