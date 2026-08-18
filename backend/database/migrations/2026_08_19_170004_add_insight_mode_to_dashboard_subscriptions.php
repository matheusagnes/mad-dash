<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * A dashboard subscription becomes two products under one cadence:
 *
 *  - `mode = digest`  (the default, and what every existing row is): the
 *    tables of the published dashboard, exactly as before;
 *  - `mode = insight`: the same render, run through a DETERMINISTIC anomaly
 *    detector first, and only what the detector flagged is then narrated by
 *    the LLM. The AI is an enhancement of this mode, never its precondition —
 *    with no key configured the deterministic findings still ship.
 *
 * `insight_json` holds the knobs of the second mode ({sensitivity, drill}).
 * Null means "the defaults", so a row created before this column existed and
 * later switched to insight mode behaves like a freshly created one.
 */
return new class extends Migration
{
    public function up(): void
    {
        Schema::table('dashboard_subscriptions', function (Blueprint $table): void {
            $table->string('mode', 16)->default('digest')->after('dashboard_id');
            $table->json('insight_json')->nullable()->after('attachments');
        });
    }

    public function down(): void
    {
        Schema::table('dashboard_subscriptions', function (Blueprint $table): void {
            $table->dropColumn(['mode', 'insight_json']);
        });
    }
};
