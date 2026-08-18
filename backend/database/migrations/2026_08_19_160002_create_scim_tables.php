<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * SCIM 2.0 provisioning — the directory's write channel into mad-dash.
 *
 * `scim_tokens` follows the `mcp_access_tokens` idiom exactly (ledger row,
 * sha256 of the secret, prefix for identification, revoke/expire/last-used):
 * the credential is a per-organization bearer token an admin mints once and
 * pastes into Okta/Entra/Google. It is deliberately NOT a Sanctum token —
 * a Sanctum token is a human's session and carries no tenant.
 *
 * `scim_groups` exists because /scim/v2/Groups is a first-class SCIM
 * resource: the IdP creates, renames and patches membership on it, and
 * expects to read back exactly what it wrote. The group→role decision is
 * derived from these rows, never stored on them, so re-mapping a group in the
 * settings screen re-computes every member's role without a re-sync.
 */
return new class extends Migration
{
    public function up(): void
    {
        if (! Schema::hasTable('scim_tokens')) {
            Schema::create('scim_tokens', function (Blueprint $table): void {
                $table->id();
                $table->foreignId('organization_id')->constrained()->cascadeOnDelete();
                // The admin who minted it. Provisioning does not run "as" this
                // person (SCIM writes are the directory's, not theirs), but a
                // credential with no owner is a credential nobody revokes.
                $table->foreignId('created_by')->nullable()->constrained('users')->nullOnDelete();
                $table->string('name');
                $table->string('token_prefix', 24)->index();
                $table->char('token_hash', 64)->unique();
                $table->timestamp('last_used_at')->nullable();
                $table->timestamp('revoked_at')->nullable();
                $table->timestamp('expires_at')->nullable()->index();
                $table->timestamps();

                $table->index(['organization_id', 'revoked_at']);
            });
        }

        if (! Schema::hasTable('scim_groups')) {
            Schema::create('scim_groups', function (Blueprint $table): void {
                $table->id();
                $table->foreignId('organization_id')->constrained()->cascadeOnDelete();
                $table->char('ulid', 26)->unique();
                $table->string('display_name');
                // The IdP's own identifier for the group, when it sends one.
                $table->string('external_id')->nullable();
                $table->timestamps();

                // A directory cannot hold two groups with the same name, and
                // neither can the mapping table that reads them.
                $table->unique(['organization_id', 'display_name']);
                $table->index(['organization_id', 'external_id']);
            });
        }

        if (! Schema::hasTable('scim_group_user')) {
            Schema::create('scim_group_user', function (Blueprint $table): void {
                $table->id();
                $table->foreignId('scim_group_id')->constrained('scim_groups')->cascadeOnDelete();
                $table->foreignId('user_id')->constrained()->cascadeOnDelete();
                $table->timestamps();

                $table->unique(['scim_group_id', 'user_id']);
                $table->index('user_id');
            });
        }
    }

    public function down(): void
    {
        Schema::dropIfExists('scim_group_user');
        Schema::dropIfExists('scim_groups');
        Schema::dropIfExists('scim_tokens');
    }
};
