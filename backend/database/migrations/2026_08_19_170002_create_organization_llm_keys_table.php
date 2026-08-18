<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * The ORGANIZATION's own LLM api key — the twin of `user_llm_keys`, for the
 * two AI surfaces that have no signed-in user to borrow a key from:
 *
 *  - the embedded assistant, whose caller is an end customer of the host
 *    application and by definition owns no key;
 *  - the scheduled insight digest, which runs in a queue worker.
 *
 * The distinction is a COST boundary, not a technical detail: a studio chat
 * spends the key of the person typing, while these two spend the key of the
 * organization that published the embed or the subscription. Keeping them in
 * separate tables makes that impossible to blur.
 *
 * Same storage rules as user_llm_keys: ciphertext under the APP_KEY, only the
 * last four characters ever displayed, and `encrypted_key` nullable so a row
 * may hold just a model choice.
 */
return new class extends Migration
{
    public function up(): void
    {
        Schema::create('organization_llm_keys', function (Blueprint $table): void {
            $table->id();
            $table->foreignId('organization_id')->constrained()->cascadeOnDelete();
            $table->string('provider', 32);
            $table->text('encrypted_key')->nullable();
            // Last 4 chars — display only ("sk-…a1b2"), never the key itself.
            $table->string('key_suffix', 8)->default('');
            $table->string('default_model', 120)->nullable();
            $table->foreignId('updated_by')->nullable()->constrained('users')->nullOnDelete();
            $table->timestamps();

            $table->unique(['organization_id', 'provider']);
        });
    }

    public function down(): void
    {
        Schema::dropIfExists('organization_llm_keys');
    }
};
