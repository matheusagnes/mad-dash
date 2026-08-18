<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * Widgets domain:
 *  - `widgets`  a saved visualization: kind (model|sql|pivot — M1 ships sql
 *               only), the canonical spec JSON ({sql, params, map, display, …})
 *               and its content hash (spec_hash, computed on save — cache keys
 *               and change detection derive from it). `dataset_id` is a plain
 *               nullable column for now: the datasets table only lands in M2,
 *               so no FK constraint yet.
 */
return new class extends Migration
{
    public function up(): void
    {
        if (! Schema::hasTable('widgets')) {
            Schema::create('widgets', function (Blueprint $table): void {
                $table->id();
                $table->char('ulid', 26)->unique();
                $table->foreignId('organization_id')->constrained()->cascadeOnDelete();
                $table->unsignedBigInteger('dataset_id')->nullable(); // FK added in M2 (datasets)
                $table->foreignId('data_source_id')->constrained()->cascadeOnDelete();
                $table->string('kind', 8); // model | sql | pivot
                $table->string('name');
                $table->text('description')->nullable();
                $table->json('spec');
                $table->char('spec_hash', 40);
                $table->foreignId('created_by')->nullable()->constrained('users')->nullOnDelete();
                $table->timestamps();
                $table->softDeletes();

                $table->index(['organization_id', 'kind']);
            });
        }
    }

    public function down(): void
    {
        Schema::dropIfExists('widgets');
    }
};
