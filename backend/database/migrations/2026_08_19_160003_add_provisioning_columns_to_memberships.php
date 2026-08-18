<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * Where a membership CAME FROM, and whether it is still live.
 *
 * DEPROVISIONING IS THE POINT. When HR offboards someone the directory sends
 * `active: false` (or a DELETE) and access has to stop — but the dashboards,
 * models and collections that person built belong to the ORGANIZATION and
 * must survive untouched. So a deprovision is a timestamp on the MEMBERSHIP,
 * never a delete of the user and never a cascade into their content.
 *
 * `provision_source` is what makes precedence decidable: a membership a human
 * granted in the members screen is `local` and the IdP does not get to
 * overwrite its role, while a `scim`/`saml` membership is the directory's to
 * manage. `users.deactivated_at` is the global mirror — set when the person
 * has no live membership left anywhere, so password login stops too.
 */
return new class extends Migration
{
    public function up(): void
    {
        Schema::table('organization_user', function (Blueprint $table): void {
            if (! Schema::hasColumn('organization_user', 'provision_source')) {
                // local | saml | scim
                $table->string('provision_source', 16)->default('local');
            }
            if (! Schema::hasColumn('organization_user', 'external_id')) {
                // The directory's stable id for this person (SCIM externalId).
                $table->string('external_id')->nullable();
            }
            if (! Schema::hasColumn('organization_user', 'deactivated_at')) {
                $table->timestamp('deactivated_at')->nullable();
            }
        });

        Schema::table('organization_user', function (Blueprint $table): void {
            // Every membership read filters on "still live", so the index has
            // to cover the flag, not just the tenant.
            $table->index(['organization_id', 'deactivated_at'], 'organization_user_org_live_idx');
            $table->index(['organization_id', 'external_id'], 'organization_user_org_ext_idx');
        });

        Schema::table('users', function (Blueprint $table): void {
            if (! Schema::hasColumn('users', 'deactivated_at')) {
                $table->timestamp('deactivated_at')->nullable()->index();
            }
        });
    }

    public function down(): void
    {
        Schema::table('organization_user', function (Blueprint $table): void {
            $table->dropIndex('organization_user_org_live_idx');
            $table->dropIndex('organization_user_org_ext_idx');
            $table->dropColumn(['provision_source', 'external_id', 'deactivated_at']);
        });

        Schema::table('users', function (Blueprint $table): void {
            $table->dropColumn('deactivated_at');
        });
    }
};
