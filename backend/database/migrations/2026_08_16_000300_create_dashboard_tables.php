<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * Dashboards domain (M1 — draft only):
 *  - `dashboards`  the draft document: a grid layout referencing widgets by
 *                  ulid (`layout_json`) plus global filter DEFINITIONS
 *                  (`filters_json`). Publishing, versions and embed arrive in
 *                  M3 — `published_version_id` is already reserved here as a
 *                  plain column so M3 only has to add the FK once
 *                  `dashboard_versions` exists.
 */
return new class extends Migration
{
    public function up(): void
    {
        if (! Schema::hasTable('dashboards')) {
            Schema::create('dashboards', function (Blueprint $table): void {
                $table->id();
                $table->char('ulid', 26)->unique();
                $table->foreignId('organization_id')->constrained()->cascadeOnDelete();
                $table->string('name');
                $table->string('slug');
                $table->text('description')->nullable();
                $table->json('layout_json')->default('[]');
                $table->json('filters_json')->default('[]');
                // FK to dashboard_versions is added in M3 when that table exists.
                $table->unsignedBigInteger('published_version_id')->nullable();
                $table->timestamp('published_at')->nullable();
                $table->timestamp('draft_updated_at')->nullable();
                $table->foreignId('created_by')->nullable()->constrained('users')->nullOnDelete();
                $table->timestamps();
                $table->softDeletes();

                $table->unique(['organization_id', 'slug']);
                $table->index(['organization_id', 'name']);
            });
        }
    }

    public function down(): void
    {
        Schema::dropIfExists('dashboards');
    }
};
