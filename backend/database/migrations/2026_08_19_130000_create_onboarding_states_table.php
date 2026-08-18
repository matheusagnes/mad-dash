<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * First-run setup progress, tracked PER (organization, user).
 *
 * Per organization because the checklist is about the workspace ("is a
 * database connected?"), and per user because the *prompt* is about a person:
 * a colleague joining an established organization has never seen the flow and
 * still deserves the tour, while the founder must never be nagged twice.
 *
 * `steps` is a {step => ISO-8601} map rather than a column per step, so a
 * later wave can add a step without a migration. The three timestamps are the
 * ones the UI actually branches on:
 *   started_at    the flow was opened once — the auto-redirect never fires again
 *   skipped_at    "pular" — the checklist stays reachable, the prompt does not
 *   completed_at  every required step is done
 *
 * `sample_data_at` records the one-click demo load so the button can say
 * "already loaded" instead of silently doing nothing the second time.
 */
return new class extends Migration
{
    public function up(): void
    {
        if (Schema::hasTable('onboarding_states')) {
            return;
        }

        Schema::create('onboarding_states', function (Blueprint $table): void {
            $table->id();
            $table->char('ulid', 26)->unique();
            $table->foreignId('organization_id')->constrained()->cascadeOnDelete();
            $table->foreignId('user_id')->constrained()->cascadeOnDelete();
            $table->json('steps')->nullable();
            $table->timestamp('started_at')->nullable();
            $table->timestamp('skipped_at')->nullable();
            $table->timestamp('completed_at')->nullable();
            $table->timestamp('sample_data_at')->nullable();
            $table->timestamps();

            // One row per member per workspace — the uniqueness that makes
            // firstOrCreate an idempotent upsert under concurrent tabs.
            $table->unique(['organization_id', 'user_id']);
        });
    }

    public function down(): void
    {
        Schema::dropIfExists('onboarding_states');
    }
};
