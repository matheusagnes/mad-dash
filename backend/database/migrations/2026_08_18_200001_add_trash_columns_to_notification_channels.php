<?php

use App\Models\Concerns\TracksDeleter;
use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * `notification_channels` joins the trash.
 *
 * The table shipped with `softDeletes()` but was created after
 * 2026_08_18_140001 had already swept every other soft-deleting table, so it
 * kept a `deleted_at` that nothing could ever list, restore or sweep: a
 * deleted channel — and the encrypted webhook URL inside it — simply stopped
 * existing from the product's point of view while staying in the database
 * forever. This adds the two things the trash needs, exactly as that
 * migration added them everywhere else:
 *
 *  - `deleted_by`, written by {@see TracksDeleter} and
 *    cleared on restore. A raw id with no foreign key on purpose — the
 *    attribution has to survive the deleting account being removed.
 *  - (organization_id, deleted_at), the one access path the trash listing
 *    ever uses on this table.
 */
return new class extends Migration
{
    public function up(): void
    {
        if (! Schema::hasTable('notification_channels')) {
            return;
        }

        Schema::table('notification_channels', function (Blueprint $table): void {
            if (! Schema::hasColumn('notification_channels', 'deleted_by')) {
                $table->unsignedBigInteger('deleted_by')->nullable()->after('deleted_at');
            }

            $table->index(['organization_id', 'deleted_at'], 'notification_channels_org_deleted_at_index');
        });
    }

    public function down(): void
    {
        if (! Schema::hasTable('notification_channels')) {
            return;
        }

        Schema::table('notification_channels', function (Blueprint $table): void {
            $table->dropIndex('notification_channels_org_deleted_at_index');

            if (Schema::hasColumn('notification_channels', 'deleted_by')) {
                $table->dropColumn('deleted_by');
            }
        });
    }
};
