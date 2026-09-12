<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::table('query_runs', function (Blueprint $table): void {
            // Legacy runs stay unbound; their original connection cannot be inferred.
            $table->string('source_fingerprint', 64)->nullable();
        });
    }

    public function down(): void
    {
        Schema::table('query_runs', fn (Blueprint $table) => $table->dropColumn('source_fingerprint'));
    }
};
