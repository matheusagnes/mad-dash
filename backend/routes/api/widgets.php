<?php

use App\Http\Controllers\Api\V1\WidgetController;
use App\Http\Controllers\Api\V1\WidgetPreviewController;
use App\Http\Controllers\Api\V1\WidgetRenderController;
use Illuminate\Support\Facades\Route;

Route::prefix('widgets')->name('widgets.')
    ->middleware(['auth:sanctum', 'org'])
    ->group(function (): void {
        Route::get('/', [WidgetController::class, 'index'])->name('index');
        Route::post('/', [WidgetController::class, 'store'])
            ->middleware('org.role:editor')->name('store');
        Route::post('preview', [WidgetPreviewController::class, 'preview'])
            ->middleware(['org.role:editor', 'throttle:md-query'])->name('preview');
        Route::get('{widget}', [WidgetController::class, 'show'])->name('show');
        Route::patch('{widget}', [WidgetController::class, 'update'])
            ->middleware('org.role:editor')->name('update');
        Route::delete('{widget}', [WidgetController::class, 'destroy'])
            ->middleware('org.role:editor')->name('destroy');

        Route::get('{widget}/render', [WidgetRenderController::class, 'render'])
            ->middleware('throttle:md-render')->name('render');
    });
