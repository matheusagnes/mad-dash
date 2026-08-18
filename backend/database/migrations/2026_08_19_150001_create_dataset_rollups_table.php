<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * `dataset_rollups` — the PRE-AGGREGATIONS of one model.
 *
 * A materialization stores a model at ROW grain and answers everything from
 * that copy. A rollup stores one AGGREGATE of it — "revenue and orders, by
 * country and by month" — and can answer only the queries that are provably
 * derivable from those numbers. That is the difference between copying a
 * hundred-million-row fact table and storing the four hundred rows a
 * dashboard actually reads.
 *
 * Why a table rather than another JSON document on `datasets` (which is where
 * materialization lives): a dataset has MANY rollups, they are created and
 * dropped independently, each carries its own schedule and its own run state,
 * and the router has to pick one per query. A list inside a JSON column would
 * have to be rewritten wholesale on every run — two schedulers refreshing two
 * rollups of the same model would then race and lose one of the run records.
 *
 * Columns, and why:
 *  - `definition` is the CONFIG half — {dimensions, timeDimension, metrics,
 *    filters} — written only by an editor;
 *  - everything from `status` down is the STATE half, written only by a run.
 *    Keeping them in separate columns (rather than one document) is what makes
 *    a refresh a single narrow UPDATE that cannot clobber a concurrent edit;
 *  - `definition_hash` records the DATASET definition the stored numbers were
 *    computed under. A model whose metric changed from `sum(total)` to
 *    `sum(net)` keeps the same metric NAME, so without this the router would
 *    happily answer the new question with the old answer. Mismatch → the
 *    rollup is refused until it is rebuilt.
 *  - `timezone` is the organization zone the buckets were cut in. Date
 *    truncation happens at BUILD time against the source engine (the managed
 *    store is SQLite, which has no timezone database), so a re-timezoned
 *    organization must fall back to the source until the next run.
 *
 * The physical table lives in the organization's managed SQLite store as
 * `rollup_{ulid}` — the same file materialized tables and CSV uploads use.
 *
 * `(dataset_id, name)` is unique: the name is how a human refers to the rollup
 * ("respondido por pré-agregação: Receita mensal"), and two of them sharing a
 * name would make that sentence a lie.
 */
return new class extends Migration
{
    public function up(): void
    {
        if (Schema::hasTable('dataset_rollups')) {
            return;
        }

        Schema::create('dataset_rollups', function (Blueprint $table): void {
            $table->id();
            $table->string('ulid', 26)->unique();
            $table->foreignId('organization_id')->constrained()->cascadeOnDelete();
            $table->foreignId('dataset_id')->constrained()->cascadeOnDelete();
            $table->foreignId('created_by')->nullable()->constrained('users')->nullOnDelete();
            $table->string('name');

            // {dimensions: [...], timeDimension: {field, grain}|null,
            //  metrics: [...], filters: [...]} — see RollupDefinition.
            $table->json('definition');
            // {kind, hour, weekday, monthday, timezone} — see ScheduleDoc.
            $table->json('schedule')->nullable();

            // Run state.
            $table->string('status', 16)->default('idle');
            $table->timestamp('last_run_at')->nullable();
            $table->unsignedBigInteger('last_row_count')->nullable();
            // The TRANSLATED failure sentence, never a driver message: it is
            // handed to every reader of the rollup.
            $table->string('error', 500)->nullable();
            // Changes on every successful run and rides in the query-cache
            // fingerprint, so a refresh mints a fresh key space.
            $table->string('token', 32)->nullable();
            // The physical columns written, in order — {name, type}.
            $table->json('columns')->nullable();
            $table->string('timezone', 64)->nullable();
            $table->string('definition_hash', 64)->nullable();

            $table->timestamps();

            // The router lists one dataset's rollups on every render of a
            // widget over that model — the one read that has to be fast.
            $table->index(['organization_id', 'dataset_id']);
            // The scheduler sweeps due rollups across every tenant.
            $table->index('last_run_at');
            $table->unique(['dataset_id', 'name']);
        });
    }

    public function down(): void
    {
        Schema::dropIfExists('dataset_rollups');
    }
};
