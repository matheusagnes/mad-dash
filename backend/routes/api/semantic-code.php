<?php

use App\Http\Controllers\Api\V1\SemanticCodeController;
use Illuminate\Support\Facades\Route;

/*
 * Models as code — the in-product half of the git workflow.
 *
 * Download the organization's semantic layer as a .zip of YAML, or upload one
 * and see the dry-run diff before applying it. The CLI (`mad-dash:export`,
 * `mad-dash:import`, `mad-dash:validate`) is the full workflow; these three
 * endpoints are what Settings needs.
 *
 * Reading and planning are editor+ (whoever may edit a model in the builder);
 * applying is admin+ — one archive can rewrite every model in the organization.
 */
Route::prefix('semantic-code')->name('semantic-code.')
    ->middleware(['auth:sanctum', 'org'])
    ->group(function (): void {
        Route::get('archive', [SemanticCodeController::class, 'archive'])
            ->middleware('org.role:editor')->name('archive');

        Route::post('plan', [SemanticCodeController::class, 'plan'])
            ->middleware('org.role:editor')->name('plan');

        Route::post('import', [SemanticCodeController::class, 'import'])
            ->middleware('org.role:admin')->name('import');
    });
