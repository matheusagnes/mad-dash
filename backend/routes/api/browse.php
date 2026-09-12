<?php

use App\Http\Controllers\Api\V1\Browse\BrowseController;
use App\Http\Controllers\Api\V1\Browse\BrowseModelController;
use App\Http\Controllers\Api\V1\Browse\BrowseTableController;
use App\Http\Controllers\Api\V1\Browse\BusinessKitController;
use App\Http\Controllers\Api\V1\Browse\XrayController;
use Illuminate\Support\Facades\Route;

// "Explorar dados" + X-ray. Listing and searching are plain reads over the app
// database (no role gate, no client connection); everything that touches a
// customer database or creates content carries the matching bucket and role.
Route::prefix('browse')->name('browse.')
    ->middleware(['auth:sanctum', 'org'])
    ->group(function (): void {
        Route::get('datasources', [BrowseController::class, 'index'])->name('datasources');
        Route::post('datasources/{datasource}/sync', [BrowseController::class, 'sync'])
            ->middleware('throttle:md-introspect')->name('datasources.sync');

        // Static segments first: `preview`/`profile` must not be swallowed by
        // a wildcard, and the table itself travels as a query parameter.
        Route::get('tables/preview', [BrowseTableController::class, 'preview'])
            ->middleware('throttle:md-query')->name('tables.preview');
        Route::get('tables/profile', [BrowseTableController::class, 'profile'])
            ->middleware('throttle:md-query')->name('tables.profile');
        Route::get('tables', [BrowseTableController::class, 'index'])
            ->middleware('throttle:md-search')->name('tables');

        Route::post('models', [BrowseModelController::class, 'store'])
            ->middleware('org.role:editor')->name('models.store');

        Route::post('xray', [XrayController::class, 'store'])
            ->middleware(['org.role:editor', 'throttle:md-query'])->name('xray.store');
        Route::get('business-kits/fields', [BusinessKitController::class, 'fields'])
            ->middleware('org.role:editor')->name('business-kits.fields');
        Route::post('business-kits/preview', [BusinessKitController::class, 'preview'])
            ->middleware('org.role:editor')->name('business-kits.preview');
        Route::post('business-kits', [BusinessKitController::class, 'store'])
            ->middleware(['org.role:editor', 'throttle:md-query'])->name('business-kits.store');
        Route::get('xray/{dashboard}', [XrayController::class, 'show'])->name('xray.show');
        Route::delete('xray/{dashboard}', [XrayController::class, 'destroy'])
            ->middleware('org.role:editor')->name('xray.destroy');
    });
