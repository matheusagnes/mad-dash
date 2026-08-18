<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * `public_links` — the anonymous read channel for a dashboard.
 *
 * One row per issued link. The 64-char `token` IS the credential: it is the
 * only thing the public page sends, so it is indexed and unique. Revocation is
 * a timestamp rather than a delete, keeping the audit trail (who published a
 * dashboard to the world, and when it was taken down); re-enabling always
 * mints a NEW token, so a revoked URL can never come back to life.
 *
 * Deliberately NOT covered by the BelongsToOrganization global scope on read:
 * PublicLinkAuth resolves the row BEFORE any tenant context exists and then
 * derives the context from it.
 */
return new class extends Migration
{
    public function up(): void
    {
        if (Schema::hasTable('public_links')) {
            return;
        }

        Schema::create('public_links', function (Blueprint $table): void {
            $table->id();
            $table->foreignId('organization_id')->constrained()->cascadeOnDelete();
            $table->foreignId('dashboard_id')->constrained()->cascadeOnDelete();
            $table->char('token', 64)->unique();
            $table->boolean('enabled')->default(true);
            $table->foreignId('created_by')->nullable()->constrained('users')->nullOnDelete();
            $table->timestamp('revoked_at')->nullable();
            $table->timestamps();

            // Lookup for the studio endpoints: "the active link of this dashboard".
            $table->index(['dashboard_id', 'revoked_at']);
        });
    }

    public function down(): void
    {
        Schema::dropIfExists('public_links');
    }
};
