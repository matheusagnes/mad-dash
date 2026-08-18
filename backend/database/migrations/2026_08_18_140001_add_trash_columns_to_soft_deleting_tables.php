<?php

use App\Models\Concerns\TracksDeleter;
use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * Makes the existing soft deletes BROWSABLE — the storage half of the trash.
 *
 * Every domain table already carried `deleted_at`, but nothing recorded WHO
 * removed a row and nothing indexed the "show me what is deleted" access
 * path, so a soft delete was indistinguishable from a hard one from the
 * outside. Two columns-worth of change per table fixes both:
 *
 *  - `deleted_by` — the user id behind the deletion, written by
 *    {@see TracksDeleter} and cleared on restore. A RAW
 *    id with no foreign key, deliberately: the trash must survive the deleting
 *    account being removed, and a `nullOnDelete` FK would silently erase the
 *    attribution instead. The read side resolves it with one batched lookup
 *    and renders "unknown" when the user is gone.
 *  - (organization_id, deleted_at) — the trash listing is always one
 *    organization ordered by deletion time, per table, and the union that
 *    backs `GET /api/v1/trash` runs exactly that query eight times. Without
 *    the index each part is a full table scan with `deleted_at IS NOT NULL`
 *    as a residual, which is the one predicate the default indexes never help
 *    with (the rows are a tiny minority of the table).
 *
 * `deleted_at` alone is not indexed: the retention sweep is a rare batch job
 * and can afford the tenant-prefixed index above, while a second index would
 * be paid for on every write to these hot tables.
 */
return new class extends Migration
{
    /** Every table with a `deleted_at` column, i.e. everything the trash lists. */
    private const TABLES = [
        'dashboards',
        'widgets',
        'datasets',
        'data_sources',
        'collections',
        'sql_snippets',
        'widget_alerts',
        'dashboard_subscriptions',
    ];

    public function up(): void
    {
        foreach (self::TABLES as $table) {
            if (! Schema::hasTable($table)) {
                continue;
            }

            Schema::table($table, function (Blueprint $blueprint) use ($table): void {
                if (! Schema::hasColumn($table, 'deleted_by')) {
                    $blueprint->unsignedBigInteger('deleted_by')->nullable()->after('deleted_at');
                }

                $blueprint->index(['organization_id', 'deleted_at'], $table.'_org_deleted_at_index');
            });
        }
    }

    public function down(): void
    {
        foreach (self::TABLES as $table) {
            if (! Schema::hasTable($table)) {
                continue;
            }

            Schema::table($table, function (Blueprint $blueprint) use ($table): void {
                $blueprint->dropIndex($table.'_org_deleted_at_index');

                if (Schema::hasColumn($table, 'deleted_by')) {
                    $blueprint->dropColumn('deleted_by');
                }
            });
        }
    }
};
