<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/*
 * Organization bucketing timezone — an IANA identifier (e.g.
 * 'America/Sao_Paulo'), NULL when unset.
 *
 * A dedicated column rather than a `settings` JSON key: it is read on the
 * render hot path (every date bucket) and it participates in the query cache
 * key, so it must be cheap to select and easy to index/inspect.
 *
 * NULL means "no conversion" — date buckets are computed on the stored values
 * verbatim, which is the correct setting for a data source that already stores
 * local time. A non-null value asserts the datetimes are UTC.
 */
return new class extends Migration
{
    public function up(): void
    {
        if (! Schema::hasColumn('organizations', 'timezone')) {
            Schema::table('organizations', function (Blueprint $table): void {
                $table->string('timezone', 64)->nullable()->after('plan_code');
            });
        }
    }

    public function down(): void
    {
        if (Schema::hasColumn('organizations', 'timezone')) {
            Schema::table('organizations', function (Blueprint $table): void {
                $table->dropColumn('timezone');
            });
        }
    }
};
