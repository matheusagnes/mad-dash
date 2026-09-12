<?php

use App\Http\Controllers\Api\V1\DashboardController;
use App\Http\Controllers\Api\V1\DashboardPublishController;
use App\Http\Controllers\Api\V1\DashboardShareController;
use App\Http\Controllers\Api\V1\EmbedIntegrationController;
use App\Http\Controllers\Api\V1\EmbedTokenController;
use App\Http\Controllers\Api\V1\PublicLinkController;
use Illuminate\Support\Facades\Route;

// Read for every org member; writes require editor+, delete requires admin+.
Route::prefix('dashboards')->name('dashboards.')
    ->middleware(['auth:sanctum', 'org'])
    ->group(function (): void {
        Route::get('/', [DashboardController::class, 'index'])->name('index');
        Route::post('/', [DashboardController::class, 'store'])
            ->middleware('org.role:editor')->name('store');
        Route::get('{dashboard}', [DashboardController::class, 'show'])->name('show');
        Route::patch('{dashboard}', [DashboardController::class, 'update'])
            ->middleware('org.role:editor')->name('update');
        Route::delete('{dashboard}', [DashboardController::class, 'destroy'])
            ->middleware('org.role:admin')->name('destroy');

        // Publish lifecycle (M3): version history is readable by every member,
        // publishing/rolling back are editor+ actions.
        Route::post('{dashboard}/publish', [DashboardPublishController::class, 'publish'])
            ->middleware('org.role:editor')->name('publish');
        Route::get('{dashboard}/versions', [DashboardPublishController::class, 'versions'])
            ->name('versions.index');
        Route::get('{dashboard}/versions/{version}', [DashboardPublishController::class, 'show'])
            ->whereNumber('version')->name('versions.show');
        Route::post('{dashboard}/versions/{version}/rollback', [DashboardPublishController::class, 'rollback'])
            ->middleware('org.role:editor')->whereNumber('version')->name('versions.rollback');

        // Public (anonymous) link lifecycle. Reading the state is open to every
        // member; minting/revoking a world-readable URL is editor+.
        Route::get('{dashboard}/public-link', [PublicLinkController::class, 'show'])
            ->name('public-link.show');
        Route::post('{dashboard}/public-link', [PublicLinkController::class, 'store'])
            ->middleware('org.role:editor')->name('public-link.store');
        Route::delete('{dashboard}/public-link', [PublicLinkController::class, 'destroy'])
            ->middleware('org.role:editor')->name('public-link.destroy');

        Route::get('{dashboard}/share', [DashboardShareController::class, 'show'])->name('share.show');
        Route::put('{dashboard}/share', [DashboardShareController::class, 'update'])
            ->middleware('org.role:editor')->name('share.update');

        Route::post('{dashboard}/embed-token', [EmbedTokenController::class, 'store'])
            ->middleware(['org.role:editor', 'throttle:md-query'])->name('embed-token');
        Route::get('{dashboard}/integration', [EmbedIntegrationController::class, 'show'])
            ->middleware('org.role:editor')->name('integration');
        Route::post('{dashboard}/integration-preview', [EmbedIntegrationController::class, 'preview'])
            ->middleware(['org.role:editor', 'throttle:md-query'])->name('integration-preview');
    });

// Org-wide embed token management (editor+): list active, revoke by jti.
Route::prefix('embed-tokens')->name('embed-tokens.')
    ->middleware(['auth:sanctum', 'org', 'org.role:editor'])
    ->group(function (): void {
        Route::get('/', [EmbedTokenController::class, 'index'])->name('index');
        Route::delete('{jti}', [EmbedTokenController::class, 'destroy'])->name('destroy');
    });
