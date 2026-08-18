<?php

use App\Http\Controllers\Api\V1\FavoriteController;
use App\Http\Controllers\Api\V1\GovernanceHomeController;
use App\Http\Controllers\Api\V1\PinController;
use App\Http\Controllers\Api\V1\RecentController;
use App\Http\Controllers\Api\V1\VerificationController;
use App\Services\Governance\GovernanceSubjects;
use Illuminate\Support\Facades\Route;

/*
 * Navigation and trust: favorites (private), pins (shared), recents (derived)
 * and verified content (audited).
 *
 * The role gates are the feature's product rules, expressed once here:
 *  - READS are open to every org member — a page's own furniture;
 *  - PINS need editor+, because a pin changes what colleagues see;
 *  - VERIFICATION needs admin+, because a badge everyone can grant is a badge
 *    that means nothing;
 *  - FAVORITES need nothing beyond membership: a star is private.
 *
 * `{type}` is constrained to the known subjects at the route level, so an
 * unknown domain never reaches a controller.
 */
Route::prefix('governance')->name('governance.')
    ->middleware(['auth:sanctum', 'org'])
    ->where(['type' => implode('|', GovernanceSubjects::ALL)])
    ->group(function (): void {
        // The three sections above a list page, in one request.
        Route::get('home', [GovernanceHomeController::class, 'show'])->name('home');

        Route::get('favorites', [FavoriteController::class, 'index'])->name('favorites.index');
        Route::get('recents', [RecentController::class, 'index'])->name('recents.index');
        Route::get('pins', [PinController::class, 'index'])->name('pins.index');

        // PUT/DELETE state the DESIRED state rather than toggling: the client
        // fires them optimistically, and a retry must not undo the user.
        Route::put('favorites/{type}/{ulid}', [FavoriteController::class, 'store'])
            ->name('favorites.store');
        Route::delete('favorites/{type}/{ulid}', [FavoriteController::class, 'destroy'])
            ->name('favorites.destroy');

        Route::middleware('org.role:editor')->group(function (): void {
            Route::post('pins/order', [PinController::class, 'reorder'])->name('pins.reorder');
            Route::put('pins/{type}/{ulid}', [PinController::class, 'store'])->name('pins.store');
            Route::delete('pins/{type}/{ulid}', [PinController::class, 'destroy'])->name('pins.destroy');
        });

        Route::get('verifications/{type}/{ulid}', [VerificationController::class, 'show'])
            ->name('verifications.show');
        Route::middleware('org.role:admin')->group(function (): void {
            Route::put('verifications/{type}/{ulid}', [VerificationController::class, 'store'])
                ->name('verifications.store');
            Route::delete('verifications/{type}/{ulid}', [VerificationController::class, 'destroy'])
                ->name('verifications.destroy');
        });
    });
