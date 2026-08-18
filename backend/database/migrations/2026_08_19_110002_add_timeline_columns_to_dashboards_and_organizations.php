<?php

use App\Services\Timelines\TimelineEventResolver;
use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * The two columns that make event annotations FREE for the installs that do
 * not use them, and selectable for the ones that do.
 *
 * `organizations.timelines_epoch` is the zero-cost gate. It is null on every
 * organization that has never created a timeline, and the TenantContext
 * already holds the organization row for the request — so
 * {@see TimelineEventResolver} can answer "this
 * organization has no events" with NO query at all, not even a cheap one, and
 * a render on a fresh install costs exactly what it cost before this feature
 * existed. Once anything is written it becomes a monotonic counter, which
 * doubles as the cache key of the per-organization event index: bumping it on
 * every timeline/event write invalidates that cache for free.
 *
 * `dashboards.timelines_json` is the per-dashboard selection: null means "show
 * every timeline that applies here" (the default — a new dashboard needs no
 * setup), a JSON list of timeline ulids restricts it, and an EMPTY list means
 * "show none". It is a LIVE dashboard setting like `refresh_interval_s`, so it
 * is deliberately NOT part of the version snapshot — publishing a dashboard
 * must not churn the version diff because somebody ticked a timeline on, and
 * a published dashboard shows the events that exist NOW (events are
 * commentary about the data, not the data).
 */
return new class extends Migration
{
    public function up(): void
    {
        if (Schema::hasTable('organizations') && ! Schema::hasColumn('organizations', 'timelines_epoch')) {
            Schema::table('organizations', function (Blueprint $table): void {
                $table->unsignedBigInteger('timelines_epoch')->nullable();
            });
        }

        if (Schema::hasTable('dashboards') && ! Schema::hasColumn('dashboards', 'timelines_json')) {
            Schema::table('dashboards', function (Blueprint $table): void {
                $table->json('timelines_json')->nullable();
            });
        }
    }

    public function down(): void
    {
        if (Schema::hasTable('organizations') && Schema::hasColumn('organizations', 'timelines_epoch')) {
            Schema::table('organizations', function (Blueprint $table): void {
                $table->dropColumn('timelines_epoch');
            });
        }

        if (Schema::hasTable('dashboards') && Schema::hasColumn('dashboards', 'timelines_json')) {
            Schema::table('dashboards', function (Blueprint $table): void {
                $table->dropColumn('timelines_json');
            });
        }
    }
};
