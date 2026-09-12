<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::table('data_sources', function (Blueprint $table): void {
            $table->char('row_security_connection_hash', 64)->nullable();
        });
        Schema::table('organizations', function (Blueprint $table): void {
            $table->boolean('row_security_enforced')->default(false);
        });
        DB::table('organizations')->whereIn('id', DB::table('data_sources')
            ->where('row_security_enabled', true)->select('organization_id'))
            ->update(['row_security_enforced' => true]);
    }

    public function down(): void
    {
        Schema::table('data_sources', function (Blueprint $table): void {
            $table->dropColumn('row_security_connection_hash');
        });
        Schema::table('organizations', function (Blueprint $table): void {
            $table->dropColumn('row_security_enforced');
        });
    }
};
