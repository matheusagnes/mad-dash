<?php

use App\Http\Controllers\Api\V1\DatasetController;
use App\Http\Controllers\Api\V1\DatasetFieldValuesController;
use App\Http\Controllers\Api\V1\DatasetPreviewController;
use App\Http\Controllers\Api\V1\DatasetProbeController;
use Illuminate\Support\Facades\Route;

Route::prefix('datasets')->name('datasets.')
    ->middleware(['auth:sanctum', 'org'])
    ->group(function (): void {
        Route::get('/', [DatasetController::class, 'index'])->name('index');
        Route::post('/', [DatasetController::class, 'store'])
            ->middleware('org.role:editor')->name('store');

        // Static segment before the {dataset} routes: probes a DRAFT base
        // SELECT for the SQL-dataset editor's "Detect fields" scaffold.
        Route::post('probe', [DatasetProbeController::class, 'probe'])
            ->middleware(['org.role:editor', 'throttle:md-query'])->name('probe');

        Route::get('{dataset}', [DatasetController::class, 'show'])->name('show');
        Route::patch('{dataset}', [DatasetController::class, 'update'])
            ->middleware('org.role:editor')->name('update');
        Route::delete('{dataset}', [DatasetController::class, 'destroy'])
            ->middleware('org.role:admin')->name('destroy');

        Route::post('{dataset}/preview', [DatasetPreviewController::class, 'preview'])
            ->middleware(['org.role:editor', 'throttle:md-query'])->name('preview');
        Route::get('{dataset}/field-values', [DatasetFieldValuesController::class, 'index'])
            ->middleware('throttle:md-query')->name('field-values');
    });
