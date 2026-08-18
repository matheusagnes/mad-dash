<?php

use App\Http\Controllers\Api\V1\LineageController;
use Illuminate\Support\Facades\Route;

/*
 * Lineage & impact analysis. READ-ONLY for the whole prefix — the graph is
 * derived from the stored definitions on every build, so there is nothing to
 * write and deliberately no endpoint that could.
 *
 * Open to every role (viewers included): the answers are already filtered to
 * what the caller can see, and "who uses this model" is exactly the question a
 * viewer should be able to answer without asking an admin.
 */
Route::prefix('lineage')->name('lineage.')
    ->middleware(['auth:sanctum', 'org'])
    ->group(function (): void {
        Route::get('graph', [LineageController::class, 'graph'])->name('graph');
        Route::get('impact', [LineageController::class, 'impact'])->name('impact');
        Route::get('counts', [LineageController::class, 'counts'])->name('counts');
        Route::get('overview', [LineageController::class, 'overview'])->name('overview');
        Route::get('datasets/{dataset}/usage', [LineageController::class, 'datasetUsage'])
            ->name('datasets.usage');
    });
