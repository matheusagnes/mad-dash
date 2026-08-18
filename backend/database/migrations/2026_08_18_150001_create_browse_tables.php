<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * Browse data + X-ray storage.
 *
 * `browse_tables` — the SEARCHABLE PROJECTION of the cached client schemas.
 * `data_source_schemas` already holds the introspection, but as ONE json blob
 * per connection: answering "which table or column in this workspace mentions
 * `pedido`?" over it means decoding every blob on every keystroke, which stops
 * being viable somewhere around the first few hundred tables. This table
 * flattens the same data to one indexed row per table, refreshed by the model
 * hook on `data_source_schemas` (so the six-hourly sweep and the read-through
 * cache both keep it current for free). It is a derived index, never a source
 * of truth: dropping it costs nothing but the next sync rebuilds it.
 *
 * `search_text` is the lowercased "table name + every column name" haystack the
 * LIKE runs against; `columns_json` keeps {name, type} so a hit can say WHICH
 * column matched without a second lookup. The (organization_id, table_name)
 * index serves the prefix half of the search (`term%`, index-eligible) and the
 * list ordering; the contains half is a scan bounded by the org's table count.
 *
 * `xray_runs` — provenance for one auto-generated dashboard: what X-ray built,
 * so "descartar" can trash exactly that (and nothing a user added afterwards)
 * in a single action, and so the editor knows to show the "generated
 * automatically" banner after a reload.
 */
return new class extends Migration
{
    public function up(): void
    {
        if (! Schema::hasTable('browse_tables')) {
            Schema::create('browse_tables', function (Blueprint $table): void {
                $table->id();
                $table->foreignId('organization_id')->constrained()->cascadeOnDelete();
                $table->foreignId('data_source_id')->constrained()->cascadeOnDelete();
                // Introspection reports names inside the connection's default
                // schema, so `schema_name` is the DATABASE label shown as the
                // grouping level in the browser, not a second namespace.
                $table->string('schema_name', 191)->nullable();
                $table->string('table_name', 191);
                $table->string('table_type', 16)->default('table');
                // Whatever the engine's introspection reported — exact on
                // sqlite, an optimizer estimate on mysql/pgsql. Never counted
                // here: an unbounded COUNT(*) is the one query this feature
                // must never issue.
                $table->unsignedBigInteger('row_estimate')->nullable();
                $table->unsignedInteger('columns_count')->default(0);
                $table->json('columns_json')->nullable();
                $table->text('search_text');
                $table->timestamp('synced_at')->nullable();
                $table->timestamps();

                $table->unique(['data_source_id', 'table_name'], 'browse_tables_source_name');
                $table->index(['organization_id', 'table_name'], 'browse_tables_org_name');
            });
        }

        if (! Schema::hasTable('xray_runs')) {
            Schema::create('xray_runs', function (Blueprint $table): void {
                $table->id();
                $table->foreignId('organization_id')->constrained()->cascadeOnDelete();
                $table->foreignId('dashboard_id')->constrained()->cascadeOnDelete();
                // The semantic model the widgets read from. `generated` tells
                // discard whether X-ray minted it (trash it too) or whether the
                // user already owned it (leave it alone).
                $table->foreignId('dataset_id')->nullable()->constrained()->nullOnDelete();
                $table->boolean('dataset_generated')->default(false);
                // Public ids of the widgets X-ray created, in layout order.
                $table->json('widget_ulids');
                $table->string('source_table', 191)->nullable();
                $table->foreignId('created_by')->nullable()->constrained('users')->nullOnDelete();
                $table->timestamps();

                // One run per dashboard: re-running X-ray always mints a new
                // dashboard rather than rewriting an edited one.
                $table->unique('dashboard_id');
            });
        }
    }

    public function down(): void
    {
        Schema::dropIfExists('xray_runs');
        Schema::dropIfExists('browse_tables');
    }
};
