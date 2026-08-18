<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * Datasets domain (M2 — semantic layer):
 *  - `datasets`  a semantic model over ONE data source: the canonical
 *                definition JSON ({primary, tables, joins, fields, metrics})
 *                plus its content hash. `version` bumps ONLY when the
 *                definition hash actually changes (cosmetic renames never
 *                bump) — cache keys and dashboard snapshots derive from
 *                (definition_hash, version).
 *  - widgets.dataset_id gains its deferred FK: the column shipped in M1 as a
 *    plain nullable bigint because this table did not exist yet.
 */
return new class extends Migration
{
    public function up(): void
    {
        if (! Schema::hasTable('datasets')) {
            Schema::create('datasets', function (Blueprint $table): void {
                $table->id();
                $table->char('ulid', 26)->unique();
                $table->foreignId('organization_id')->constrained()->cascadeOnDelete();
                $table->foreignId('data_source_id')->constrained()->cascadeOnDelete();
                $table->string('name');
                $table->string('slug');
                $table->text('description')->nullable();
                $table->json('definition');
                $table->char('definition_hash', 40)->index();
                $table->unsignedInteger('version')->default(1);
                $table->string('status', 16)->default('draft');
                $table->foreignId('created_by')->nullable()->constrained('users')->nullOnDelete();
                $table->timestamps();
                $table->softDeletes();

                $table->index('organization_id');
                $table->unique(['organization_id', 'slug']);
            });
        }

        // Deferred FK from M1: widgets.dataset_id existed before this table.
        if (Schema::hasColumn('widgets', 'dataset_id')) {
            Schema::table('widgets', function (Blueprint $table): void {
                $table->foreign('dataset_id')->references('id')->on('datasets')->nullOnDelete();
            });
        }
    }

    public function down(): void
    {
        if (Schema::hasColumn('widgets', 'dataset_id')) {
            Schema::table('widgets', function (Blueprint $table): void {
                $table->dropForeign(['dataset_id']);
            });
        }

        Schema::dropIfExists('datasets');
    }
};
