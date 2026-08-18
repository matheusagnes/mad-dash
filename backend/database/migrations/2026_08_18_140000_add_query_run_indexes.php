<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * Indexes for the query-run history endpoints (`GET /api/v1/query-runs`).
 *
 * `query_runs` was write-only until now — one row per execution against a
 * client database — so the create migration shipped exactly the two indexes
 * the writer needed: `organization_id`, `data_source_id`, and the composite
 * (organization_id, created_at). Reading it back introduces three more access
 * paths, and every one of them is a leading-column match on the tenant:
 *
 *  - (organization_id, exec_ms) — the SLOW-QUERY view. Ordering by duration
 *    inside one organization is the whole point of the performance panel, and
 *    without this index it is a full scan plus a filesort of the biggest
 *    audit table in the schema.
 *  - (organization_id, data_source_id, created_at) — the per-connector filter
 *    and the per-connector averages. The bare `data_source_id` index from the
 *    create migration cannot serve it: it has no tenant prefix, so it degrades
 *    to a scan on any install with more than one organization.
 *  - (organization_id, user_id, created_at) — the DEFAULT list for a
 *    non-admin, who only ever sees their own runs. This is the hottest read
 *    of the three, because it is what the SQL editor's history panel fires on
 *    every open.
 *  - (created_at) — the retention sweep (`mad-dash:prune-query-runs`), which
 *    has no tenant predicate at all, exactly like the usage-event sweep.
 *
 * Status is deliberately NOT indexed: it has two values, so a filter on it is
 * better served by one of the composites above plus a cheap residual test.
 */
return new class extends Migration
{
    public function up(): void
    {
        if (! Schema::hasTable('query_runs')) {
            return;
        }

        Schema::table('query_runs', function (Blueprint $table): void {
            $table->index(['organization_id', 'exec_ms'], 'query_runs_org_exec_ms_index');
            $table->index(['organization_id', 'data_source_id', 'created_at'], 'query_runs_org_source_created_index');
            $table->index(['organization_id', 'user_id', 'created_at'], 'query_runs_org_user_created_index');
            $table->index('created_at', 'query_runs_created_at_index');
        });
    }

    public function down(): void
    {
        if (! Schema::hasTable('query_runs')) {
            return;
        }

        Schema::table('query_runs', function (Blueprint $table): void {
            $table->dropIndex('query_runs_org_exec_ms_index');
            $table->dropIndex('query_runs_org_source_created_index');
            $table->dropIndex('query_runs_org_user_created_index');
            $table->dropIndex('query_runs_created_at_index');
        });
    }
};
