<?php

use App\Http\Controllers\Api\V1\TableMetadataController;
use Illuminate\Support\Facades\Route;

/*
 * Table metadata — the presentation layer over a raw connection.
 *
 * Roles:
 *  - the MAP (`GET .../{datasource}`) is open to any member who can see the
 *    connection: it is what the data browser, the model builder and the schema
 *    tree render names from, so gating it would un-apply the feature for
 *    everyone but admins. It carries no data — only labels an admin chose.
 *  - the editor payloads and every write are admin-only. Cleaning up a
 *    customer's schema is an administrative act, and a mistaken "hide" would
 *    otherwise be one click away for every editor.
 *
 * No throttle bucket: every endpoint here answers from the APP database. The
 * one client-database read the feature performs (the FK label lookup) happens
 * inside the already-throttled browse preview.
 */
Route::prefix('metadata')->name('metadata.')
    ->middleware(['auth:sanctum', 'org'])
    ->group(function (): void {
        Route::get('datasources/{datasource}', [TableMetadataController::class, 'show'])
            ->name('show');

        Route::middleware('org.role:admin')->group(function (): void {
            Route::get('datasources/{datasource}/tables', [TableMetadataController::class, 'tables'])
                ->name('tables');
            Route::get('datasources/{datasource}/columns', [TableMetadataController::class, 'columns'])
                ->name('columns');
            Route::get('datasources/{datasource}/orphans', [TableMetadataController::class, 'orphans'])
                ->name('orphans');
            Route::put('datasources/{datasource}', [TableMetadataController::class, 'update'])
                ->name('update');
            Route::delete('datasources/{datasource}/orphans', [TableMetadataController::class, 'pruneOrphans'])
                ->name('orphans.prune');
            Route::delete('datasources/{datasource}', [TableMetadataController::class, 'destroy'])
                ->name('destroy');
        });
    });
