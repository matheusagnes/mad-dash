<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * Collections: user-defined folders grouping dashboards, widgets and datasets
 * inside one organization.
 *
 *  - `collections`             the folder itself. `color` stores a TOKEN NAME
 *                              from Collection::COLORS, never a hex value —
 *                              the palette is a theme decision the frontend
 *                              owns and re-tunes per light/dark mode.
 *  - `<item>.collection_id`    membership lives on the ITEM (an item belongs to
 *                              at most one collection, null = uncollected), so
 *                              a collection carries no join table and deleting
 *                              one only has to null the pointers.
 *
 * The FK is nullOnDelete, which covers a HARD delete; collections soft-delete,
 * so CollectionWriter::delete() uncollects the items explicitly.
 */
return new class extends Migration
{
    /** Item tables that gain the nullable `collection_id` pointer. */
    private const ITEM_TABLES = ['dashboards', 'widgets', 'datasets'];

    public function up(): void
    {
        if (! Schema::hasTable('collections')) {
            Schema::create('collections', function (Blueprint $table): void {
                $table->id();
                $table->char('ulid', 26)->unique();
                $table->foreignId('organization_id')->constrained()->cascadeOnDelete();
                $table->string('name', 120);
                $table->string('slug');
                $table->text('description')->nullable();
                $table->string('color', 16)->nullable();
                $table->foreignId('created_by')->nullable()->constrained('users')->nullOnDelete();
                $table->timestamps();
                $table->softDeletes();

                $table->unique(['organization_id', 'slug']);
                $table->index(['organization_id', 'name']);
            });
        }

        foreach (self::ITEM_TABLES as $name) {
            if (Schema::hasTable($name) && ! Schema::hasColumn($name, 'collection_id')) {
                Schema::table($name, function (Blueprint $table): void {
                    $table->foreignId('collection_id')->nullable()->after('organization_id')
                        ->constrained('collections')->nullOnDelete();
                });
            }
        }
    }

    public function down(): void
    {
        foreach (self::ITEM_TABLES as $name) {
            if (Schema::hasTable($name) && Schema::hasColumn($name, 'collection_id')) {
                Schema::table($name, function (Blueprint $table): void {
                    $table->dropConstrainedForeignId('collection_id');
                });
            }
        }

        Schema::dropIfExists('collections');
    }
};
