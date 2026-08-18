<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * Cache POLICIES — one nullable JSON column on each of the three levels a
 * policy can be attached to, plus the warm-up watermark on dashboards.
 *
 * Why a JSON column rather than a `cache_ttl` integer: a policy is
 * {mode, ttl_s?, schedule?} and the modes are not interchangeable — `off` has
 * no TTL at all and `scheduled` carries a cadence. Three columns per level
 * (nine in total) to express one small document would be worse, and the
 * document is only ever read as a whole (CachePolicyResolver), never filtered
 * or aggregated on, so nothing here wants a queryable column.
 *
 * NULL means "inherit" everywhere — deliberately distinct from
 * `{"mode":"off"}`, which means "this level says: do not cache". Without that
 * distinction an organization could never turn caching off for one dashboard
 * without also detaching it from the org default.
 *
 * `cache_warmed_at` is the ScheduleWindow WATERMARK for `mad-dash:warm-cache`
 * (the same shape as `dashboard_subscriptions.last_sent_at`): due ⇔
 * previous(now) > (cache_warmed_at ?? created_at). Being a real column and
 * not part of the JSON matters — the warm sweep updates it on every run and a
 * read-modify-write over a JSON document would race with an editor saving a
 * policy at the same moment.
 */
return new class extends Migration
{
    public function up(): void
    {
        foreach (['organizations', 'data_sources', 'dashboards'] as $table) {
            if (Schema::hasColumn($table, 'cache_policy')) {
                continue;
            }

            Schema::table($table, function (Blueprint $blueprint): void {
                $blueprint->json('cache_policy')->nullable();
            });
        }

        if (! Schema::hasColumn('dashboards', 'cache_warmed_at')) {
            Schema::table('dashboards', function (Blueprint $blueprint): void {
                $blueprint->timestamp('cache_warmed_at')->nullable();
            });
        }
    }

    public function down(): void
    {
        foreach (['organizations', 'data_sources', 'dashboards'] as $table) {
            if (Schema::hasColumn($table, 'cache_policy')) {
                Schema::table($table, function (Blueprint $blueprint): void {
                    $blueprint->dropColumn('cache_policy');
                });
            }
        }

        if (Schema::hasColumn('dashboards', 'cache_warmed_at')) {
            Schema::table('dashboards', function (Blueprint $blueprint): void {
                $blueprint->dropColumn('cache_warmed_at');
            });
        }
    }
};
