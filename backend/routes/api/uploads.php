<?php

use App\Http\Controllers\Api\V1\CsvUploadController;
use Illuminate\Support\Facades\Route;

// CSV upload: creates/replaces one table in the organization's managed SQLite
// database and provisions its "Uploads" data source. Editor+ — it writes a
// source everyone in the org can then query. Throttled with the query bucket:
// each call is a multi-thousand-row write, not a cheap read.
Route::prefix('uploads')->name('uploads.')
    ->middleware(['auth:sanctum', 'org', 'org.role:editor'])
    ->group(function (): void {
        Route::post('csv', [CsvUploadController::class, 'store'])
            ->middleware('throttle:md-query')->name('csv');
    });
