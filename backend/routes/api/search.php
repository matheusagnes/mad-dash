<?php

use App\Http\Controllers\Api\V1\SearchController;
use Illuminate\Support\Facades\Route;

// Global search feeding the command palette. Read-only for every org member;
// throttled on its own bucket because it fans out over five tables per key
// stroke (the client debounces, this is the server-side floor).
Route::get('search', [SearchController::class, 'index'])
    ->middleware(['auth:sanctum', 'org', 'throttle:md-search'])
    ->name('search');
