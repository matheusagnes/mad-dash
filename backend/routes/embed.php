<?php

use App\Http\Controllers\Api\Embed\EmbedAssistantController;
use App\Http\Controllers\Api\Embed\EmbedDashboardController;
use App\Http\Controllers\Api\Embed\EmbedWidgetRenderController;
use Illuminate\Support\Facades\Route;

/*
 * Embed channel — /api/embed/v1 (registered in bootstrap/app.php with the
 * [EmbedCors, ForceJsonResponse, EmbedTokenAuth, throttle:md-embed] stack;
 * NEVER the sanctum stack: a PAT is not accepted here and the embed JWT is
 * not accepted on /api/v1). GET only. The OPTIONS catch-all exists so CORS
 * preflights reach EmbedCors, which short-circuits them before auth.
 */
Route::get('dashboards/{dashboard}', [EmbedDashboardController::class, 'show'])
    ->name('dashboards.show');
Route::get('widgets/{widget}/render', [EmbedWidgetRenderController::class, 'render'])
    ->name('widgets.render');

// The embedded assistant. A GET like everything else on this channel — it only
// reads. Off unless the token carries the `ai` claim; the dashboard segment is
// what lets EmbedTokenAuth reject a cross-dashboard replay and EmbedCors
// resolve this dashboard's own origin allowlist for the preflight.
Route::get('dashboards/{dashboard}/assistant', [EmbedAssistantController::class, 'ask'])
    ->name('assistant.ask');

Route::options('{any}', fn () => response()->noContent())
    ->where('any', '.*')->name('preflight');
