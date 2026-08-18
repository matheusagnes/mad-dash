<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * Table metadata — the PRESENTATION layer over a raw customer schema.
 *
 * A connection nobody modelled still shows `cust_id_fk`, `tot_amt_cnts` and
 * `is_del` everywhere a name reaches a human. These two tables let an admin fix
 * that once, per connection, without building a semantic model: a display name,
 * a description, a "hide this" flag, a semantic type (the SAME vocabulary a
 * dataset field uses — currency/percent/quantity/country/url/email/identifier),
 * default format options, and an FK display target ("show `customers.name`
 * wherever `customer_id` appears").
 *
 * ADVISORY, NEVER A QUERY INPUT. Nothing stored here changes what any saved
 * widget queries or returns. Hiding a column removes it from pickers, previews
 * and generated models; a widget whose spec already names that column keeps
 * running and keeps returning the same bytes. This is the whole contract, and
 * it is the reason an admin can clean a schema up without an audit of every
 * dashboard first.
 *
 * SYNC-SAFE. `mad-dash:sync-schemas` (and every other path that refreshes a
 * cached schema) reconciles these rows against what introspection now reports.
 * A row whose table or column disappeared is MARKED `orphaned_at`, never
 * deleted: a column renamed away and back must not lose the label somebody
 * typed. The admin UI lists orphans so a human can prune them deliberately.
 *
 * Keyed by NAME, not by a foreign key to `browse_tables`: the browse index is
 * a derived projection that is fully rebuilt on every sync, so a row pointing
 * at it would be destroyed by the very event orphan-marking exists to survive.
 */
return new class extends Migration
{
    public function up(): void
    {
        if (! Schema::hasTable('table_metadata')) {
            Schema::create('table_metadata', function (Blueprint $table): void {
                $table->id();
                $table->foreignId('organization_id')->constrained()->cascadeOnDelete();
                $table->foreignId('data_source_id')->constrained()->cascadeOnDelete();
                $table->string('table_name', 191);
                $table->string('display_name', 191)->nullable();
                $table->string('description', 1000)->nullable();
                // `is_hidden`, not `hidden`: Eloquent's Model already declares a
                // `$hidden` property (the serialization blocklist), so an
                // attribute of that name is unreadable from inside the model.
                $table->boolean('is_hidden')->default(false);
                // The column shown when this table is the TARGET of an FK
                // remap: "customer_id → customers.name" reads `name` from here
                // unless the referencing column names another one explicitly.
                $table->string('label_column', 191)->nullable();
                // Set when introspection stopped reporting this table; cleared
                // when it comes back. Never a delete — see the class docblock.
                $table->timestamp('orphaned_at')->nullable();
                $table->timestamps();

                $table->unique(['data_source_id', 'table_name'], 'table_metadata_source_name');
                $table->index(['organization_id', 'data_source_id'], 'table_metadata_org_source');
            });
        }

        if (! Schema::hasTable('column_metadata')) {
            Schema::create('column_metadata', function (Blueprint $table): void {
                $table->id();
                $table->foreignId('organization_id')->constrained()->cascadeOnDelete();
                $table->foreignId('data_source_id')->constrained()->cascadeOnDelete();
                $table->string('table_name', 191);
                $table->string('column_name', 191);
                $table->string('display_name', 191)->nullable();
                $table->string('description', 1000)->nullable();
                // `is_hidden`, not `hidden`: Eloquent's Model already declares a
                // `$hidden` property (the serialization blocklist), so an
                // attribute of that name is unreadable from inside the model.
                $table->boolean('is_hidden')->default(false);
                // DatasetValidator::SEMANTIC_TYPES — one vocabulary for the
                // whole product, deliberately not a second enum.
                $table->string('semantic_type', 32)->nullable();
                $table->json('format_options')->nullable();
                // FK display remap. `fk_table` is a table name in the SAME
                // connection; `fk_key_column` is what this column matches on
                // (the target's key), `fk_label_column` what gets displayed
                // (null = the target table's own `label_column`).
                $table->string('fk_table', 191)->nullable();
                $table->string('fk_key_column', 191)->nullable();
                $table->string('fk_label_column', 191)->nullable();
                $table->timestamp('orphaned_at')->nullable();
                $table->timestamps();

                $table->unique(
                    ['data_source_id', 'table_name', 'column_name'],
                    'column_metadata_source_table_column',
                );
                $table->index(['organization_id', 'data_source_id'], 'column_metadata_org_source');
            });
        }
    }

    public function down(): void
    {
        Schema::dropIfExists('column_metadata');
        Schema::dropIfExists('table_metadata');
    }
};
