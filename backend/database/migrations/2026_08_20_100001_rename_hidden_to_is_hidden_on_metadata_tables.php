<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * Repairs installs that ran `create_table_metadata_tables` BEFORE the column
 * was renamed `hidden` → `is_hidden`.
 *
 * The create migration was edited in place after it had already shipped, which
 * is invisible on a fresh database (the file simply creates `is_hidden`) and
 * fatal on one that had already migrated: the tables still carry `hidden`, the
 * models read and write `is_hidden`, and every table-metadata write 500s with
 * "no such column". A migration that has run cannot be un-run by editing it —
 * only a NEW migration can reach an existing database — which is what this is.
 *
 * Written as a rename rather than add/copy/drop so the value a human typed
 * survives, and guarded on both sides so it is a no-op in the two states that
 * are already correct:
 *
 *   fresh install (only `is_hidden`)  → nothing to do;
 *   already repaired                  → nothing to do;
 *   both columns present              → left alone. That is not a state this
 *                                       product can produce, and picking a
 *                                       winner would silently discard data.
 *
 * Keep it idempotent: it is the shape a self-hoster re-runs after restoring a
 * backup taken at an unknown point in the history.
 */
return new class extends Migration
{
    /** @var list<string> */
    private const TABLES = ['table_metadata', 'column_metadata'];

    public function up(): void
    {
        foreach (self::TABLES as $table) {
            $this->rename($table, from: 'hidden', to: 'is_hidden');
        }
    }

    /**
     * The reverse is equally guarded, so rolling back a repaired database
     * lands exactly on the shape the create migration's original version left
     * behind.
     */
    public function down(): void
    {
        foreach (self::TABLES as $table) {
            $this->rename($table, from: 'is_hidden', to: 'hidden');
        }
    }

    private function rename(string $table, string $from, string $to): void
    {
        if (! Schema::hasTable($table)) {
            return;
        }

        if (! Schema::hasColumn($table, $from) || Schema::hasColumn($table, $to)) {
            return;
        }

        Schema::table($table, function (Blueprint $blueprint) use ($from, $to): void {
            $blueprint->renameColumn($from, $to);
        });
    }
};
