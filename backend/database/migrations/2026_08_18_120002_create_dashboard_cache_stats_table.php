<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * `dashboard_cache_stats` — cache health, PRE-AGGREGATED per (dashboard, day).
 *
 * The question the usage panel has to answer is "is this dashboard actually
 * being served from cache, and how long does a cell take?". That could have
 * ridden on `usage_events.meta`, but the answer would then require a JSON
 * extraction over the single highest-volume table in the schema, spelled four
 * different ways for the four engines mad-dash runs its own schema on.
 *
 * So it is a counter table instead: one row per dashboard per UTC day, upserted
 * after the response by CacheStatsRecorder. A dashboard rendering ten thousand
 * cells a day writes exactly one row, and the panel reads a handful of rows per
 * dashboard for a 30-day window.
 *
 * `render_ms` is the SUM of the pipeline wall time; the average is `render_ms /
 * (hits + misses)`, computed at read time so the sum stays associative under
 * concurrent increments (a stored average would need a read-modify-write).
 *
 * No ulid, no soft deletes, no `updated_at` semantics beyond the timestamps —
 * this is instrumentation, addressed only in aggregate, and pruned by
 * `mad-dash:prune-usage` on the same retention window as `usage_events`.
 */
return new class extends Migration
{
    public function up(): void
    {
        if (Schema::hasTable('dashboard_cache_stats')) {
            return;
        }

        Schema::create('dashboard_cache_stats', function (Blueprint $table): void {
            $table->id();
            $table->foreignId('organization_id')->constrained()->cascadeOnDelete();
            // Raw id, no FK: the counters outlive a deleted dashboard exactly
            // like usage_events do, and the panel tolerates a missing subject.
            $table->unsignedBigInteger('dashboard_id');
            // YYYY-MM-DD in the app connection's own zone, matching UsageSummary.
            $table->date('day');
            $table->unsignedBigInteger('hits')->default(0);
            $table->unsignedBigInteger('misses')->default(0);
            $table->unsignedBigInteger('render_ms')->default(0);
            $table->timestamps();

            // The upsert target: one row per dashboard per day, always.
            $table->unique(['organization_id', 'dashboard_id', 'day'], 'dashboard_cache_stats_bucket');
            // The retention sweep has no tenant predicate at all.
            $table->index('day');
        });
    }

    public function down(): void
    {
        Schema::dropIfExists('dashboard_cache_stats');
    }
};
