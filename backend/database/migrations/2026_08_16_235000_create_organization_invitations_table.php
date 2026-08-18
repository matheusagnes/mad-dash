<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * Email invitations — the only way to add a member who does not have an
 * account yet.
 *
 * `token` is 64 hex characters from a CSPRNG and is the ONLY credential the
 * accept endpoints accept: the row is addressed by ulid inside the studio
 * (admin list / revoke / resend) and by token from the email link, so a
 * sequential id never appears in a URL.
 *
 * "One pending invitation per (organization, email)" is enforced in the
 * controller rather than by a unique index: the natural index would have to
 * be partial (`WHERE accepted_at IS NULL`), and NULLs compare as distinct in
 * a plain unique index on MySQL/SQLite/Postgres alike — so the index would
 * accept exactly the duplicates it is meant to stop. The composite index
 * below is the lookup path that check uses.
 *
 * Revoking DELETES the row (no soft delete): a revoked invitation must stop
 * resolving by token immediately, and keeping tombstones around would make
 * the "one pending per email" check ambiguous.
 */
return new class extends Migration
{
    public function up(): void
    {
        if (! Schema::hasTable('organization_invitations')) {
            Schema::create('organization_invitations', function (Blueprint $table): void {
                $table->id();
                $table->char('ulid', 26)->unique();
                $table->foreignId('organization_id')->constrained()->cascadeOnDelete();
                $table->string('email');
                $table->string('role', 16); // admin | editor | viewer (never owner)
                $table->char('token', 64)->unique();
                $table->foreignId('invited_by')->nullable()->constrained('users')->nullOnDelete();
                $table->timestamp('expires_at');
                $table->timestamp('accepted_at')->nullable();
                $table->timestamps();

                // Pending-duplicate check + the admin list, both org-scoped.
                $table->index(['organization_id', 'email']);
                // Accept-time lookup of "any pending invite for this address"
                // (SSO auto-join), which is org-agnostic by definition.
                $table->index(['email', 'accepted_at']);
            });
        }
    }

    public function down(): void
    {
        Schema::dropIfExists('organization_invitations');
    }
};
