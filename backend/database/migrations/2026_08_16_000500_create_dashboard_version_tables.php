<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * Publish/versions/embed domain (M3):
 *  - `dashboard_versions`  IMMUTABLE frozen snapshots of a dashboard (layout +
 *                          filters + full widget specs + full dataset
 *                          definitions + data source name/engine — NEVER
 *                          credentials/host/data). Append-only: created_at
 *                          only, and the model throws on update/delete.
 *  - `dashboard_shares`    per-dashboard sharing config: org visibility,
 *                          link shares (token_hash) and embed origin
 *                          allowlists.
 *  - `embed_tokens`        one row per issued embed JWT (jti) — the revocation
 *                          and audit ledger for the embed channel.
 *
 * Also attaches the FK deferred in the M1 dashboards migration:
 * dashboards.published_version_id → dashboard_versions.id. On SQLite the
 * grammar silently skips ALTER-time foreign keys (constraints there only exist
 * at CREATE time), which is fine — mysql/pgsql get the real constraint.
 */
return new class extends Migration
{
    public function up(): void
    {
        if (! Schema::hasTable('dashboard_versions')) {
            Schema::create('dashboard_versions', function (Blueprint $table): void {
                $table->id();
                $table->char('ulid', 26)->unique();
                $table->foreignId('dashboard_id')->constrained()->cascadeOnDelete();
                $table->unsignedInteger('version');
                $table->json('snapshot');
                $table->char('content_hash', 40);
                $table->string('source', 16)->default('publish'); // manual | publish | rollback
                $table->text('notes')->nullable();
                $table->foreignId('created_by')->nullable()->constrained('users')->nullOnDelete();
                $table->timestamp('created_at')->nullable(); // append-only: no updated_at

                $table->unique(['dashboard_id', 'version']);
                $table->index(['dashboard_id', 'content_hash']);
            });
        }

        if (! Schema::hasTable('dashboard_shares')) {
            Schema::create('dashboard_shares', function (Blueprint $table): void {
                $table->id();
                $table->char('ulid', 26)->unique();
                $table->foreignId('dashboard_id')->constrained()->cascadeOnDelete();
                $table->string('mode', 16); // org | link | embed
                $table->char('token_hash', 64)->nullable()->unique();
                $table->json('allowed_origins')->nullable();
                $table->json('allow_params')->nullable();
                $table->timestamp('expires_at')->nullable();
                $table->foreignId('created_by')->nullable()->constrained('users')->nullOnDelete();
                $table->timestamps();

                $table->index(['dashboard_id', 'mode']);
            });
        }

        if (! Schema::hasTable('embed_tokens')) {
            Schema::create('embed_tokens', function (Blueprint $table): void {
                $table->id();
                $table->char('jti', 26)->unique();
                $table->foreignId('organization_id')->constrained()->cascadeOnDelete();
                $table->foreignId('dashboard_id')->constrained()->cascadeOnDelete();
                // Pinned version; NULL = token follows the published pointer.
                $table->foreignId('dashboard_version_id')->nullable()
                    ->constrained('dashboard_versions')->nullOnDelete();
                $table->string('subject')->nullable(); // `eu` claim (audit only)
                $table->json('params_json')->nullable(); // locked params
                $table->json('allow_json')->nullable(); // adjustable param keys
                $table->foreignId('issued_by')->nullable()->constrained('users')->nullOnDelete();
                $table->timestamp('expires_at')->index();
                $table->timestamp('revoked_at')->nullable();
                $table->timestamp('last_used_at')->nullable();
                $table->timestamp('created_at')->nullable(); // append-ish: no updated_at
            });
        }

        // Deferred FK from M1 (the column predates this table). hasColumn-guarded
        // so a re-run or a pruned schema never breaks; SQLite no-ops the ALTER.
        if (Schema::hasTable('dashboards') && Schema::hasColumn('dashboards', 'published_version_id')) {
            Schema::table('dashboards', function (Blueprint $table): void {
                $table->foreign('published_version_id')
                    ->references('id')->on('dashboard_versions')
                    ->nullOnDelete();
            });
        }
    }

    public function down(): void
    {
        if (Schema::hasTable('dashboards') && Schema::getConnection()->getDriverName() !== 'sqlite') {
            Schema::table('dashboards', function (Blueprint $table): void {
                $table->dropForeign(['published_version_id']);
            });
        }

        Schema::dropIfExists('embed_tokens');
        Schema::dropIfExists('dashboard_shares');
        Schema::dropIfExists('dashboard_versions');
    }
};
