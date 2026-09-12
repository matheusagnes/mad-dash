<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::table('upload_imports', function (Blueprint $table): void {
            // Old history cannot prove that its connection still points to the
            // original file. An admin reimport establishes provenance explicitly.
            $table->char('storage_fingerprint', 64)->nullable();
            $table->index(['organization_id', 'storage_fingerprint', 'table_name', 'id'], 'upload_imports_storage_table_index');
        });
    }

    public function down(): void
    {
        Schema::table('upload_imports', function (Blueprint $table): void {
            $table->dropIndex('upload_imports_storage_table_index');
            $table->dropColumn('storage_fingerprint');
        });
    }
};
