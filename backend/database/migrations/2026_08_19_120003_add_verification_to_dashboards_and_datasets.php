<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * Verified ("official") content: the badge that tells a newcomer which of the
 * four dashboards called "Vendas" is the real one.
 *
 * FIVE columns, because the interesting state is not "verified yes/no" but
 * "verified, and still true":
 *  - `verified_at` / `verified_by` / `verification_note` — the act itself;
 *  - `verification_revoked_at` / `verification_revoked_reason` — the moment the
 *    content moved underneath the badge (a new published version, an edited
 *    model definition) and why.
 *
 * The pair is what makes expiry expressible: `verified_at` survives revocation
 * so the UI can say "verificado em 12/03, alterado desde então" instead of
 * silently dropping the badge. Re-verifying clears the revocation; a manual
 * un-verify clears everything (the object was never official, full stop).
 *
 * The partial-ish index on `verified_at` is what keeps "verified first"
 * ordering in /search and the "verificado" list filter off a table scan.
 */
return new class extends Migration
{
    /** Tables that can carry a verification badge. */
    private const TABLES = ['dashboards', 'datasets'];

    public function up(): void
    {
        foreach (self::TABLES as $name) {
            Schema::table($name, function (Blueprint $table) use ($name): void {
                $table->timestamp('verified_at')->nullable();
                $table->foreignId('verified_by')->nullable()->constrained('users')->nullOnDelete();
                $table->string('verification_note', 500)->nullable();
                $table->timestamp('verification_revoked_at')->nullable();
                // 'dashboard_published' | 'model_changed' — a short machine
                // token the frontend turns into copy, never a sentence.
                $table->string('verification_revoked_reason', 32)->nullable();

                $table->index(['organization_id', 'verified_at'], $name.'_verified_index');
            });
        }
    }

    public function down(): void
    {
        foreach (self::TABLES as $name) {
            Schema::table($name, function (Blueprint $table) use ($name): void {
                $table->dropIndex($name.'_verified_index');
                $table->dropConstrainedForeignId('verified_by');
                $table->dropColumn([
                    'verified_at', 'verification_note',
                    'verification_revoked_at', 'verification_revoked_reason',
                ]);
            });
        }
    }
};
