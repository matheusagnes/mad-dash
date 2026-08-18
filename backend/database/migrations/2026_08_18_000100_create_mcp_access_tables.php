<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * MCP Gateway — credentials an EXTERNAL agent (Claude Code, an IDE, a script)
 * presents to drive this organization over the Model Context Protocol.
 *
 * Deliberately not Sanctum: a Sanctum token is the SPA's own session, carries
 * no organization, no per-tool allowlist and no audit trail. These two tables
 * follow the `embed_tokens` idiom already in this schema (ledger row, secret
 * never stored in the clear, revoke/expiry/last-used) and add the two things
 * an agent credential needs on top: WHICH tools it may call, and a record of
 * what it actually called.
 *
 * One token belongs to exactly ONE organization — that is what makes "the
 * token for this project" true, and it is why the MCP client never has to send
 * an X-Organization header.
 */
return new class extends Migration
{
    public function up(): void
    {
        if (! Schema::hasTable('mcp_access_tokens')) {
            Schema::create('mcp_access_tokens', function (Blueprint $table): void {
                $table->id();
                $table->foreignId('organization_id')->constrained()->cascadeOnDelete();
                // The human who issued it. Every tool call runs AS this user,
                // so the token can never outrank its owner.
                $table->foreignId('created_by')->nullable()->constrained('users')->nullOnDelete();
                $table->string('name');
                // First chars of the secret, shown in the UI so a token is
                // identifiable after the one-time reveal.
                $table->string('token_prefix', 16)->index();
                // sha256 of the secret. Unique so a lookup is a single indexed
                // equality check and a duplicate mint is impossible.
                $table->char('token_hash', 64)->unique();
                // Tool names this token may call. NULL = the safe default set
                // (everything except the destructive tools).
                $table->json('allowed_tools')->nullable();
                $table->timestamp('last_used_at')->nullable();
                $table->timestamp('revoked_at')->nullable();
                $table->timestamp('expires_at')->nullable()->index();
                $table->timestamps();

                $table->index(['organization_id', 'revoked_at']);
            });
        }

        if (! Schema::hasTable('mcp_access_logs')) {
            Schema::create('mcp_access_logs', function (Blueprint $table): void {
                $table->id();
                $table->foreignId('token_id')->constrained('mcp_access_tokens')->cascadeOnDelete();
                $table->foreignId('organization_id')->constrained()->cascadeOnDelete();
                $table->string('tool', 64)->index();
                $table->boolean('ok')->default(true);
                $table->unsignedInteger('duration_ms')->nullable();
                // The `code` of the error envelope when ok = false.
                $table->string('error_code', 64)->nullable();
                // Redacted + truncated by the writer; never the raw arguments.
                $table->text('args_summary')->nullable();
                // Append-only audit rows: written once, never updated.
                $table->timestamp('created_at')->nullable()->index();

                $table->index(['token_id', 'created_at']);
            });
        }
    }

    public function down(): void
    {
        Schema::dropIfExists('mcp_access_logs');
        Schema::dropIfExists('mcp_access_tokens');
    }
};
