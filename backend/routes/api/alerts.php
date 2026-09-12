<?php

use App\Http\Controllers\Api\V1\WidgetAlertController;
use App\Http\Controllers\Api\V1\WidgetAlertPreviewController;
use Illuminate\Support\Facades\Route;

// Threshold alerts on a widget, delivered to inline email recipients and/or
// notification channels (routes/api/channels.php). Same access shape as
// subscriptions: readable by every org member, writable by editor+.
Route::prefix('widgets/{widget}/alerts')->name('widgets.alerts.')
    ->middleware(['auth:sanctum', 'org'])
    ->group(function (): void {
        Route::get('/', [WidgetAlertController::class, 'index'])->name('index');
        Route::post('preview', WidgetAlertPreviewController::class)
            ->middleware(['org.role:editor', 'throttle:md-render'])->name('preview');
        Route::post('/', [WidgetAlertController::class, 'store'])
            ->middleware('org.role:editor')->name('store');
        Route::patch('{alert}', [WidgetAlertController::class, 'update'])
            ->middleware('org.role:editor')->name('update');
        Route::delete('{alert}', [WidgetAlertController::class, 'destroy'])
            ->middleware('org.role:editor')->name('destroy');
    });
