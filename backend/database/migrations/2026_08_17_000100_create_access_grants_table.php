<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * Granular permissions, Metabase-style "restrict + grant".
 *
 *  - `<subject>.restricted`  opt-in flag, DEFAULT FALSE. Everything stays
 *                            org-visible until an admin flips it, so the
 *                            feature is strictly additive over existing data.
 *  - `access_grants`         who may see a RESTRICTED subject. A polymorphic
 *                            pair (`subject_type`, `subject_id`) instead of two
 *                            pivot tables: the two subject kinds carry exactly
 *                            the same columns and the read path always loads
 *                            them together (AccessPolicy).
 *
 * `subject_id` intentionally has NO foreign key — it points at two different
 * tables — so the grants of a deleted subject are pruned explicitly by the
 * model's `deleted` hook (both subjects soft-delete, which no FK would catch).
 * Admins and owners bypass the whole mechanism and always see everything.
 */
return new class extends Migration
{
    /** Tables that gain the `restricted` opt-in flag. */
    private const RESTRICTABLE_TABLES = ['data_sources', 'collections'];

    public function up(): void
    {
        foreach (self::RESTRICTABLE_TABLES as $name) {
            if (Schema::hasTable($name) && ! Schema::hasColumn($name, 'restricted')) {
                Schema::table($name, function (Blueprint $table): void {
                    $table->boolean('restricted')->default(false)->after('organization_id');
                });
            }
        }

        if (! Schema::hasTable('access_grants')) {
            Schema::create('access_grants', function (Blueprint $table): void {
                $table->id();
                $table->foreignId('organization_id')->constrained()->cascadeOnDelete();
                // 'datasource' | 'collection' — see AccessGrant::SUBJECTS.
                $table->string('subject_type', 16);
                $table->unsignedBigInteger('subject_id');
                $table->foreignId('user_id')->constrained()->cascadeOnDelete();
                $table->foreignId('created_by')->nullable()->constrained('users')->nullOnDelete();
                $table->timestamps();

                // One grant per (subject, member) — re-granting is idempotent.
                $table->unique(['subject_type', 'subject_id', 'user_id']);
                // The read path asks "what may THIS member see in THIS org?".
                $table->index(['organization_id', 'user_id', 'subject_type']);
            });
        }
    }

    public function down(): void
    {
        Schema::dropIfExists('access_grants');

        foreach (self::RESTRICTABLE_TABLES as $name) {
            if (Schema::hasTable($name) && Schema::hasColumn($name, 'restricted')) {
                Schema::table($name, function (Blueprint $table): void {
                    $table->dropColumn('restricted');
                });
            }
        }
    }
};
