<?php

use App\Http\Controllers\Api\V1\UsageController;
use Illuminate\Support\Facades\Route;

/*
 * Internal usage analytics — read-only, and admin-only for the whole prefix
 * (the group carries `org.role:admin`, so a future endpoint here cannot be
 * added without the gate). Capture happens implicitly on the render and view
 * paths; there is deliberately no write endpoint a client could post to.
 */
Route::prefix('usage')->name('usage.')
    ->middleware(['auth:sanctum', 'org', 'org.role:admin'])
    ->group(function (): void {
        Route::get('summary', [UsageController::class, 'summary'])->name('summary');
    });
