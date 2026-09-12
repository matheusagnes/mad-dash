<?php

use App\Http\Controllers\MadDashEmbedSessionController;
use Illuminate\Support\Facades\Route;

// Merge into the host's existing web routes: retain session and CSRF middleware.
Route::post('/analytics/session', MadDashEmbedSessionController::class)
    ->middleware(['auth', 'throttle:60,1'])->name('analytics.session');
