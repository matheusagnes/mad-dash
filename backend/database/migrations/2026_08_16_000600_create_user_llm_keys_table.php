<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * BYOK for the Studio AI assistant: the user's OWN LLM api key, encrypted with
 * the APP_KEY (Crypt::encryptString). One row per (user, provider).
 *
 * Deliberately scoped to the USER, not the organization — the key is a
 * personal credential billed to a personal account, and the same person keeps
 * it across every org they belong to. Hence no `organization_id` and no
 * BelongsToOrganization scope on the model.
 *
 * `encrypted_key` is nullable so a row can hold only `default_model` (the user
 * may pick a model before pasting the key). Key gates must therefore test
 * `whereNotNull('encrypted_key')`, never the mere existence of the row.
 */
return new class extends Migration
{
    public function up(): void
    {
        Schema::create('user_llm_keys', function (Blueprint $table): void {
            $table->id();
            $table->foreignId('user_id')->constrained()->cascadeOnDelete();
            $table->string('provider', 32);
            $table->text('encrypted_key')->nullable();
            // Last 4 chars — display only ("sk-…a1b2"), never the key itself.
            $table->string('key_suffix', 8)->default('');
            $table->string('default_model', 120)->nullable();
            $table->timestamps();

            $table->index('user_id');
            $table->unique(['user_id', 'provider']);
        });
    }

    public function down(): void
    {
        Schema::dropIfExists('user_llm_keys');
    }
};
