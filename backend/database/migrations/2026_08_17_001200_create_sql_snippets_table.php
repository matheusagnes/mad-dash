<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * SQL snippets: org-shared, reusable fragments of SQL that the Monaco editors
 * (widget SQL builder, sql-mode model builder) insert at the cursor.
 *
 * v1 is deliberately dumb — the body is plain text, NOT a template: there are
 * no placeholders, no interpolation and no execution path. A snippet only ever
 * reaches a database after the user ran it themselves through the normal
 * query endpoints, which keep their own read-only guard.
 *
 * `name` is unique per organization and, exactly like `collections.slug`, the
 * index SPANS soft-deleted rows: a deleted name stays taken until the row is
 * purged, so a restore can never collide.
 */
return new class extends Migration
{
    public function up(): void
    {
        if (Schema::hasTable('sql_snippets')) {
            return;
        }

        Schema::create('sql_snippets', function (Blueprint $table): void {
            $table->id();
            $table->char('ulid', 26)->unique();
            $table->foreignId('organization_id')->constrained()->cascadeOnDelete();
            $table->string('name', 80);
            $table->text('description')->nullable();
            // `sql` is a reserved word on some engines; the schema grammar
            // quotes every identifier, so the column name stays literal.
            $table->text('sql');
            $table->foreignId('created_by')->nullable()->constrained('users')->nullOnDelete();
            $table->timestamps();
            $table->softDeletes();

            $table->unique(['organization_id', 'name']);
            $table->index(['organization_id', 'updated_at']);
        });
    }

    public function down(): void
    {
        Schema::dropIfExists('sql_snippets');
    }
};
