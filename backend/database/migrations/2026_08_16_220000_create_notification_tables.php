<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * Notifications domain (M4) — scheduled digests and threshold alerts.
 *
 *  - `dashboard_subscriptions`  a recurring email digest of ONE dashboard's
 *      PUBLISHED version. The cadence is stored as its parts
 *      (kind + hour + weekday/monthday) plus the IANA timezone the parts are
 *      expressed in, never as a cron string: the scheduler must be able to
 *      answer "was an occurrence missed?" in the subscriber's own wall clock
 *      (see App\Services\Notifications\ScheduleWindow). `last_sent_at` is the
 *      delivery watermark — a UTC instant, compared against the most recent
 *      occurrence, so a stopped worker catches up instead of skipping.
 *
 *  - `widget_alerts`  a threshold on ONE numeric series of a widget render.
 *      `metric_path` names the series (a result column for sql/model widgets,
 *      a chart series/KPI label otherwise — BlockMetrics maps a rendered
 *      block to the available names), `aggregation` folds its rows to a
 *      single number and `operator`/`threshold` decide. `cooldown_minutes`
 *      guards against a re-trigger storm while a condition stays true.
 *
 * Both tables are org-scoped (BelongsToOrganization), ulid-addressed and
 * soft-deleted like the rest of the domain.
 */
return new class extends Migration
{
    public function up(): void
    {
        if (! Schema::hasTable('dashboard_subscriptions')) {
            Schema::create('dashboard_subscriptions', function (Blueprint $table): void {
                $table->id();
                $table->char('ulid', 26)->unique();
                $table->foreignId('organization_id')->constrained()->cascadeOnDelete();
                $table->foreignId('dashboard_id')->constrained()->cascadeOnDelete();
                $table->json('recipients'); // list of email addresses (max 20, validated)
                $table->string('schedule_kind', 8); // daily | weekly | monthly
                $table->unsignedTinyInteger('hour'); // 0-23, local to `timezone`
                $table->unsignedTinyInteger('weekday')->nullable(); // 0=Sunday … 6=Saturday (weekly)
                $table->unsignedTinyInteger('monthday')->nullable(); // 1-28 (monthly; clamped — see the model)
                $table->string('timezone', 64)->default('UTC'); // IANA identifier
                $table->boolean('enabled')->default(true);
                $table->timestamp('last_sent_at')->nullable();
                $table->foreignId('created_by')->nullable()->constrained('users')->nullOnDelete();
                $table->timestamps();
                $table->softDeletes();

                // The scheduler sweeps every enabled subscription each tick.
                $table->index(['enabled', 'schedule_kind']);
                $table->index(['organization_id', 'dashboard_id']);
            });
        }

        if (! Schema::hasTable('widget_alerts')) {
            Schema::create('widget_alerts', function (Blueprint $table): void {
                $table->id();
                $table->char('ulid', 26)->unique();
                $table->foreignId('organization_id')->constrained()->cascadeOnDelete();
                $table->foreignId('widget_id')->constrained()->cascadeOnDelete();
                $table->string('metric_path'); // result column / series name to watch
                $table->string('operator', 3); // gt | gte | lt | lte | eq
                $table->decimal('threshold', 20, 6);
                $table->string('aggregation', 5)->default('first'); // first | max | min | sum
                $table->json('recipients');
                $table->unsignedSmallInteger('cooldown_minutes')->default(60);
                $table->boolean('enabled')->default(true);
                $table->timestamp('last_triggered_at')->nullable();
                $table->decimal('last_value', 20, 6)->nullable();
                $table->foreignId('created_by')->nullable()->constrained('users')->nullOnDelete();
                $table->timestamps();
                $table->softDeletes();

                $table->index(['enabled']);
                $table->index(['organization_id', 'widget_id']);
            });
        }
    }

    public function down(): void
    {
        Schema::dropIfExists('widget_alerts');
        Schema::dropIfExists('dashboard_subscriptions');
    }
};
