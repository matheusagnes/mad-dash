<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * Timelines & events — the commentary track a time chart needs to be an
 * answer instead of a question.
 *
 * "Revenue dropped on the 14th" is a finding; "revenue dropped on the 14th,
 * and here is the release marker on the 14th" is an explanation. An EVENT is
 * a dated note (a deploy, a price change, a campaign, an outage); a TIMELINE
 * is the named, colored collection those notes are filed under, so a viewer
 * can decide to see releases without also seeing marketing.
 *
 * SCOPE lives on the TIMELINE, not on the individual event, because the thing
 * a dashboard toggles is a timeline. A timeline is either organization-wide
 * (both FKs null — the default, and the only kind a fresh install has), or
 * attached to one dataset, or attached to one dashboard. The two nullable FKs
 * beat a (scope_type, scope_id) pair here: the database can then cascade the
 * timeline away with its subject, and the resolver's WHERE reads as itself.
 *
 * `occurred_at` is stored in **UTC** like every other timestamp in the schema,
 * with `all_day` recording whether the author gave a time of day at all. The
 * organization timezone (App\Support\Timezone) is applied on the way in and on
 * the way out, so an event authored as "14 August" in São Paulo lands on the
 * 14 August bucket of a chart bucketed in São Paulo — see
 * App\Services\Timelines\TimelineEventResolver.
 *
 * Both tables soft-delete and are registered in the TrashRegistry, so removing
 * a timeline is as recoverable as removing a dashboard. Deleting a timeline
 * does NOT cascade its events at the database level (the FK is restricted to a
 * soft delete): the events come back with it on restore.
 */
return new class extends Migration
{
    public function up(): void
    {
        if (! Schema::hasTable('timelines')) {
            Schema::create('timelines', function (Blueprint $table): void {
                $table->id();
                $table->char('ulid', 26)->unique();
                $table->foreignId('organization_id')->constrained()->cascadeOnDelete();
                $table->string('name');
                $table->string('description', 500)->nullable();
                // Glyph name from the shared marker set (Timeline::ICONS).
                $table->string('icon', 32)->default('flag');
                // `var(--c-N)` by preference so dark mode follows the theme.
                $table->string('color', 32)->default('var(--c-1)');
                // Archived = kept, never drawn. The soft delete is for "gone".
                $table->boolean('archived')->default(false);
                // Scope. Both null = organization-wide.
                $table->foreignId('dataset_id')->nullable()->constrained()->cascadeOnDelete();
                $table->foreignId('dashboard_id')->nullable()->constrained()->cascadeOnDelete();
                $table->foreignId('created_by')->nullable()->constrained('users')->nullOnDelete();
                $table->timestamps();
                $table->softDeletes();
                // Attribution for the trash listing; a raw id with no FK, like
                // every other `deleted_by` in the schema — the attribution has
                // to survive the deleting account being removed.
                $table->unsignedBigInteger('deleted_by')->nullable();

                // The render resolver reads "every live timeline of this
                // organization" once per render; the trash reads by deletion.
                $table->index(['organization_id', 'archived', 'deleted_at']);
                $table->index(['organization_id', 'deleted_at']);
                $table->index(['dashboard_id']);
                $table->index(['dataset_id']);
            });
        }

        if (! Schema::hasTable('timeline_events')) {
            Schema::create('timeline_events', function (Blueprint $table): void {
                $table->id();
                $table->char('ulid', 26)->unique();
                $table->foreignId('organization_id')->constrained()->cascadeOnDelete();
                $table->foreignId('timeline_id')->constrained()->cascadeOnDelete();
                $table->string('title');
                $table->string('description', 1000)->nullable();
                // Per-event overrides; null inherits the timeline's.
                $table->string('icon', 32)->nullable();
                $table->string('color', 32)->nullable();
                // UTC, always. `all_day` = the author gave a DATE, not a time.
                $table->timestamp('occurred_at');
                $table->boolean('all_day')->default(true);
                $table->foreignId('created_by')->nullable()->constrained('users')->nullOnDelete();
                $table->timestamps();
                $table->softDeletes();
                $table->unsignedBigInteger('deleted_by')->nullable();

                // The one access path the resolver uses: everything live for
                // this organization, oldest first.
                $table->index(['organization_id', 'occurred_at']);
                $table->index(['timeline_id', 'occurred_at']);
                $table->index(['organization_id', 'deleted_at']);
            });
        }
    }

    public function down(): void
    {
        Schema::dropIfExists('timeline_events');
        Schema::dropIfExists('timelines');
    }
};
