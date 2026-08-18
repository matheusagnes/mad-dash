<?php

use App\Http\Controllers\Api\V1\QueryRunController;
use Illuminate\Support\Facades\Route;

/*
 * Query history (`query_runs`). READ ONLY — rows are written by QueryRunner on
 * the execution paths; there is deliberately no write endpoint.
 *
 * The prefix is open to every member because the list scopes itself: a member
 * sees only their own runs, an admin sees the organization. `stats` is the one
 * admin-gated route here — a failure-rate chart over everyone's queries is
 * management information.
 *
 * `stats` is declared BEFORE `{queryRun}` so the literal segment is matched
 * first, and `{queryRun}` is constrained to digits (the audit table has a
 * plain auto-increment id, not a ulid — nothing else ever addresses a row).
 */
Route::prefix('query-runs')->name('query-runs.')
    ->middleware(['auth:sanctum', 'org'])
    ->group(function (): void {
        Route::get('/', [QueryRunController::class, 'index'])->name('index');

        Route::get('stats', [QueryRunController::class, 'stats'])
            ->middleware('org.role:admin')->name('stats');

        Route::get('{queryRun}', [QueryRunController::class, 'show'])
            ->whereNumber('queryRun')->name('show');
    });
