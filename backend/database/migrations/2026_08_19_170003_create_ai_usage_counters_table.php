<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * The monthly spend ledger for the organization-funded AI surfaces.
 *
 * One row per (organization, YYYY-MM, surface). Deliberately a COUNTER table
 * and not an event log: the cap has to be checked before every single embedded
 * question, so the check must be one indexed row read, and the table must not
 * grow with traffic. Anyone who wants per-question forensics has the request
 * log; what this table owes the product is a cheap, honest "how much of the
 * month is gone".
 *
 * `questions` is what the cap is expressed in — it is the unit a host can
 * reason about ("1000 perguntas/mês"), unlike provider tokens, which vary by
 * model. The token columns ride along for cost reporting only.
 */
return new class extends Migration
{
    public function up(): void
    {
        Schema::create('ai_usage_counters', function (Blueprint $table): void {
            $table->id();
            $table->foreignId('organization_id')->constrained()->cascadeOnDelete();
            // 'YYYY-MM' in UTC — the billing month, not a timestamp.
            $table->string('period', 7);
            // embed_assistant | digest
            $table->string('surface', 32);
            $table->unsignedInteger('questions')->default(0);
            $table->unsignedBigInteger('input_tokens')->default(0);
            $table->unsignedBigInteger('output_tokens')->default(0);
            $table->timestamps();

            $table->unique(['organization_id', 'period', 'surface']);
        });
    }

    public function down(): void
    {
        Schema::dropIfExists('ai_usage_counters');
    }
};
