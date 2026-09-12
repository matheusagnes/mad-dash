<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::create('upload_imports', function (Blueprint $table): void {
            $table->id();
            $table->ulid('ulid')->unique();
            $table->foreignId('organization_id')->constrained()->cascadeOnDelete();
            $table->foreignId('data_source_id')->nullable()->constrained()->nullOnDelete();
            $table->foreignId('created_by')->nullable()->constrained('users')->nullOnDelete();
            $table->string('table_name', 40);
            $table->string('file_name');
            $table->string('file_hash', 64);
            $table->string('sheet_name')->nullable();
            $table->string('mode', 16);
            $table->unsignedInteger('row_count');
            $table->json('columns');
            $table->timestamps();
            $table->index(['organization_id', 'table_name', 'id']);
        });
    }

    public function down(): void
    {
        Schema::dropIfExists('upload_imports');
    }
};
