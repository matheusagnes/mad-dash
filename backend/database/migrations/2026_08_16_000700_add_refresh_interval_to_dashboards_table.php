<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * Per-dashboard auto-refresh cadence, in seconds (null = off, the default for
 * every existing row). Purely additive: no data is rewritten, and the layout
 * document is NOT migrated here — legacy tab-less layouts stay exactly as they
 * are until their next draft save normalizes them (see LayoutDoc).
 */
return new class extends Migration
{
    public function up(): void
    {
        if (Schema::hasTable('dashboards') && ! Schema::hasColumn('dashboards', 'refresh_interval_s')) {
            Schema::table('dashboards', function (Blueprint $table): void {
                $table->unsignedInteger('refresh_interval_s')->nullable()->after('filters_json');
            });
        }
    }

    public function down(): void
    {
        if (Schema::hasTable('dashboards') && Schema::hasColumn('dashboards', 'refresh_interval_s')) {
            Schema::table('dashboards', function (Blueprint $table): void {
                $table->dropColumn('refresh_interval_s');
            });
        }
    }
};
