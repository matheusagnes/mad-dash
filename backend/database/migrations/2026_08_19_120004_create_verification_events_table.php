<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * `verification_events` — the audit trail behind the badge: who verified what,
 * when, and every time the content changed underneath it.
 *
 * Append-only. The columns on `dashboards`/`datasets` hold the CURRENT state
 * (one row read with the object, no join on a list page); this table holds the
 * HISTORY, read only when somebody opens the badge's detail popover.
 *
 * `actor_id` is nullable because the interesting half of the trail has no
 * human actor at all: an automatic expiry is written by the publish hook.
 */
return new class extends Migration
{
    public function up(): void
    {
        Schema::create('verification_events', function (Blueprint $table): void {
            $table->id();
            $table->foreignId('organization_id')->constrained()->cascadeOnDelete();
            // 'dashboard' | 'dataset'
            $table->string('subject_type', 16);
            $table->unsignedBigInteger('subject_id');
            // 'verified' | 'unverified' | 'expired'
            $table->string('action', 16);
            // Only on 'expired': what moved ('dashboard_published', …).
            $table->string('reason', 32)->nullable();
            $table->string('note', 500)->nullable();
            $table->foreignId('actor_id')->nullable()->constrained('users')->nullOnDelete();
            $table->timestamp('occurred_at');

            $table->index(
                ['organization_id', 'subject_type', 'subject_id', 'occurred_at'],
                'verification_events_subject_index',
            );
        });
    }

    public function down(): void
    {
        Schema::dropIfExists('verification_events');
    }
};
