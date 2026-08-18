<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * `datasets.materialization` — the dataset's persistence document:
 *
 *   {mode: 'off'|'table', schedule: {kind, hour, weekday?, monthday?, timezone},
 *    last_run_at, last_row_count, status: 'idle'|'ok'|'error', error,
 *    columns: [...], token}
 *
 * CONFIGURATION and STATE deliberately share one document. They are written by
 * different actors (an editor saves mode+schedule; the materializer job writes
 * the rest), so every writer merges over the stored document instead of
 * replacing it — see DatasetMaterialization, which is the only place either
 * half is assembled.
 *
 * `token` is what makes result-cache busting free: it changes on every
 * successful run and QueryCache folds it into the dataset fingerprint, so a
 * re-materialized dataset can never be answered from an entry built over the
 * previous contents. Without it the cache would happily serve yesterday's
 * numbers for the whole TTL after a refresh.
 *
 * A separate `dataset_materializations` table was the alternative. It would buy
 * a run history — which nothing in the product asks for — at the price of a
 * join on the render hot path, where the ONLY question is "is this dataset
 * fresh right now".
 */
return new class extends Migration
{
    public function up(): void
    {
        if (Schema::hasColumn('datasets', 'materialization')) {
            return;
        }

        Schema::table('datasets', function (Blueprint $table): void {
            $table->json('materialization')->nullable();
        });
    }

    public function down(): void
    {
        if (! Schema::hasColumn('datasets', 'materialization')) {
            return;
        }

        Schema::table('datasets', function (Blueprint $table): void {
            $table->dropColumn('materialization');
        });
    }
};
