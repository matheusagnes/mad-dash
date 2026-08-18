<?php

use App\Http\Controllers\Api\PublicLink\PublicAssistantController;
use App\Http\Controllers\Api\PublicLink\PublicDashboardController;
use App\Http\Controllers\Api\PublicLink\PublicWidgetRenderController;
use Illuminate\Support\Facades\Route;

/*
 * Public channel — /api/public/v1 (registered in bootstrap/app.php with the
 * [ForceJsonResponse, PublicLinkAuth, throttle:md-public] stack; NEVER the
 * sanctum stack and never the embed one). GET only, anonymous, no CORS
 * middleware: unlike embed this page is served from our own origin, so it is
 * a same-origin fetch and third-party origins get nothing.
 *
 * The {token} segment is the credential and is constrained to the 64 hex
 * chars PublicLink mints, so garbage never reaches the database. The
 * constraint is per-route (not Route::pattern, which is global state other
 * route files would inherit).
 */
Route::get('dashboards/{token}', [PublicDashboardController::class, 'show'])
    ->where('token', '[0-9a-fA-F]{64}')->name('dashboards.show');
Route::get('dashboards/{token}/widgets/{widget}/render', [PublicWidgetRenderController::class, 'render'])
    ->where('token', '[0-9a-fA-F]{64}')->name('widgets.render');

// The embedded assistant on a public link. Off unless the link row says
// otherwise — publishing a dashboard and funding strangers' questions about it
// are two separate decisions.
Route::get('dashboards/{token}/assistant', [PublicAssistantController::class, 'ask'])
    ->where('token', '[0-9a-fA-F]{64}')->name('assistant.ask');
