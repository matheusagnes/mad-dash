<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * `pinned_items` — the shared, org-visible counterpart of a favorite.
 *
 * A favorite is private ("what *I* look at"); a pin is an editorial act ("what
 * *this team* should look at first"), so it carries no user_id in its key:
 * editors pin, everybody sees the same cards, in the same order.
 *
 * SCOPE is `collection_id`: null pins to the home page, a collection id pins
 * inside that folder. The unique key is (organization, subject) WITHOUT the
 * scope on purpose — an item is pinned in exactly one place, so re-pinning it
 * elsewhere moves it instead of duplicating it, and the unique index stays
 * NULL-free (a nullable column inside a UNIQUE compares NULLs as distinct on
 * every engine we support, which would silently allow duplicates).
 *
 * `position` is an explicit integer the user reorders by dragging. Gaps are
 * fine — reads order by it, writes renumber the whole scope densely.
 */
return new class extends Migration
{
    public function up(): void
    {
        Schema::create('pinned_items', function (Blueprint $table): void {
            $table->id();
            $table->foreignId('organization_id')->constrained()->cascadeOnDelete();
            // null = pinned to the home page.
            $table->foreignId('collection_id')->nullable()->constrained()->cascadeOnDelete();
            // 'dashboard' | 'widget' | 'dataset' | 'collection'
            $table->string('subject_type', 16);
            $table->unsignedBigInteger('subject_id');
            $table->unsignedInteger('position')->default(0);
            $table->foreignId('pinned_by')->nullable()->constrained('users')->nullOnDelete();
            $table->timestamps();

            $table->unique(['organization_id', 'subject_type', 'subject_id'], 'pins_subject_unique');
            $table->index(['organization_id', 'collection_id', 'position']);
        });
    }

    public function down(): void
    {
        Schema::dropIfExists('pinned_items');
    }
};
