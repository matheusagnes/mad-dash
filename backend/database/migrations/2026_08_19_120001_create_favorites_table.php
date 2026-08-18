<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * `favorites` — the per-user star on a dashboard, widget, model or collection.
 *
 * Shape decisions:
 *  - RAW subject columns (`subject_type` + `subject_id`, no foreign key) so
 *    one table serves four domains without four nullable FKs. Rows are pruned
 *    explicitly when a subject is force-deleted (FavoriteService::purge), and a
 *    star pointing at a soft-deleted item is simply never read back — every
 *    read joins the subject through its own model, whose SoftDeletes scope
 *    drops it.
 *  - NO ulid: a star is addressed by (user, subject), never by public id.
 *  - `created_at` only. A star is created or destroyed, never edited, so a
 *    second timestamp column would only cost writes.
 *  - The UNIQUE key is what makes "star" idempotent: a double tap on a flaky
 *    connection inserts once, and the toggle never has to read before writing.
 */
return new class extends Migration
{
    public function up(): void
    {
        Schema::create('favorites', function (Blueprint $table): void {
            $table->id();
            $table->foreignId('organization_id')->constrained()->cascadeOnDelete();
            $table->foreignId('user_id')->constrained()->cascadeOnDelete();
            // 'dashboard' | 'widget' | 'dataset' | 'collection'
            $table->string('subject_type', 16);
            $table->unsignedBigInteger('subject_id');
            $table->timestamp('created_at')->nullable();

            $table->unique(['user_id', 'subject_type', 'subject_id'], 'favorites_subject_unique');
            // Serves the list-page decoration (one existence subquery per list)
            // and the "my favorites" section on the home page.
            $table->index(['organization_id', 'user_id', 'subject_type']);
        });
    }

    public function down(): void
    {
        Schema::dropIfExists('favorites');
    }
};
