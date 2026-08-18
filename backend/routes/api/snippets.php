<?php

use App\Http\Controllers\Api\V1\SqlSnippetController;
use Illuminate\Support\Facades\Route;

// Org-shared SQL snippets. Every member can LIST them (the SQL editors show
// the dropdown to anyone who can open a builder); creating, renaming and
// deleting one is an editor+ action — a snippet is shared authoring material,
// not personal state.
Route::prefix('snippets')->name('snippets.')
    ->middleware(['auth:sanctum', 'org'])
    ->group(function (): void {
        Route::get('/', [SqlSnippetController::class, 'index'])->name('index');
        Route::post('/', [SqlSnippetController::class, 'store'])
            ->middleware('org.role:editor')->name('store');
        Route::get('{snippet}', [SqlSnippetController::class, 'show'])->name('show');
        Route::patch('{snippet}', [SqlSnippetController::class, 'update'])
            ->middleware('org.role:editor')->name('update');
        Route::delete('{snippet}', [SqlSnippetController::class, 'destroy'])
            ->middleware('org.role:editor')->name('destroy');
    });
