<?php

use App\Http\Controllers\Api\V1\AccessController;
use App\Http\Controllers\Api\V1\CollectionController;
use Illuminate\Support\Facades\Route;

// Read for every org member; writes require editor+, delete requires admin+
// (deleting uncollects items across three domains at once).
Route::prefix('collections')->name('collections.')
    ->middleware(['auth:sanctum', 'org'])
    ->group(function (): void {
        Route::get('/', [CollectionController::class, 'index'])->name('index');
        Route::post('/', [CollectionController::class, 'store'])
            ->middleware('org.role:editor')->name('store');
        Route::get('{collection}', [CollectionController::class, 'show'])->name('show');
        Route::patch('{collection}', [CollectionController::class, 'update'])
            ->middleware('org.role:editor')->name('update');
        Route::delete('{collection}', [CollectionController::class, 'destroy'])
            ->middleware('org.role:admin')->name('destroy');

        // Granular permissions: restrict the folder and grant members.
        Route::get('{collection}/access', [AccessController::class, 'showCollection'])
            ->middleware('org.role:editor')->name('access.show');
        Route::put('{collection}/access', [AccessController::class, 'updateCollection'])
            ->middleware('org.role:editor')->name('access.update');
    });
