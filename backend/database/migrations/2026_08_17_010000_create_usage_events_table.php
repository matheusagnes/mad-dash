<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * `usage_events` — internal product analytics: who looked at what, through
 * which channel, and when.
 *
 * This is the ONE high-volume table in the schema (one row per dashboard view
 * and per widget render, on every channel), so it deliberately breaks the
 * conventions the domain tables follow:
 *
 *  - plain auto-increment id, NO ulid — nothing addresses a single event by
 *    public id; the rows are only ever read in aggregate;
 *  - NO soft deletes — retention is a hard delete by `mad-dash:prune-usage`,
 *    and a `deleted_at` column would only make the retention sweep slower;
 *  - NO `timestamps()` — `occurred_at` IS the timestamp, and a second
 *    (identical) `created_at` would double the write cost of the hot column;
 *  - RAW subject ids (`subject_type` + `subject_id`, no foreign key) so an
 *    event outlives the dashboard or widget it describes. The summary joins
 *    dashboards back in for names and tolerates the row being gone.
 *
 * Indexes, and why exactly these:
 *  - (organization_id, occurred_at) serves EVERY read: the summary always
 *    filters one organization over one window, and the leading column also
 *    covers a bare `organization_id` lookup;
 *  - (occurred_at) serves the cross-organization retention sweep, which has
 *    no tenant predicate at all;
 *  - (organization_id, kind, subject_type, subject_id) serves the top-lists
 *    grouping and the dedupe existence probe.
 * A fourth index would cost more on write than it saves on a read that only
 * an admin makes.
 */
return new class extends Migration
{
    public function up(): void
    {
        if (Schema::hasTable('usage_events')) {
            return;
        }

        Schema::create('usage_events', function (Blueprint $table): void {
            $table->id();
            $table->foreignId('organization_id')->constrained()->cascadeOnDelete();
            // Null on the anonymous channels (embed, public link) — there is
            // no studio account behind those reads, only a token.
            $table->foreignId('user_id')->nullable()->constrained()->nullOnDelete();
            // 'studio' | 'embed' | 'public' — a string, not an enum: adding a
            // channel must not need a migration on a table this large.
            $table->string('channel', 16);
            // 'dashboard_view' | 'widget_render'
            $table->string('kind', 32);
            // 'dashboard' | 'widget'
            $table->string('subject_type', 16);
            $table->unsignedBigInteger('subject_id');
            $table->timestamp('occurred_at');
            // Channel-specific breadcrumbs (embed jti, public link id, the
            // dashboard a render belonged to). Never a credential.
            $table->json('meta')->nullable();

            $table->index(['organization_id', 'occurred_at']);
            $table->index('occurred_at');
            $table->index(['organization_id', 'kind', 'subject_type', 'subject_id']);
        });
    }

    public function down(): void
    {
        Schema::dropIfExists('usage_events');
    }
};
