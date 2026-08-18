<?php

use App\Http\Controllers\Api\V1\TrashController;
use App\Services\Trash\TrashRegistry;
use Illuminate\Support\Facades\Route;

/*
 * Trash. Listing is open to every member — the service scopes it to what that
 * member could have seen before the deletion — and RESTORE deliberately has no
 * role middleware: each type requires the role its own DELETE endpoint
 * requires (admin for a dashboard, editor for a widget…), which only
 * TrashService can decide once the type is known.
 *
 * Permanent delete is the exception: `org.role:admin` for the whole verb,
 * because it is the one action in the product with no undo and it can cascade
 * (destroying a connection destroys its models and widgets).
 *
 * `{type}` is constrained to the registry, so an unknown type is a 404 from
 * the router instead of reaching the controller.
 */
Route::prefix('trash')->name('trash.')
    ->middleware(['auth:sanctum', 'org'])
    ->group(function (): void {
        Route::get('/', [TrashController::class, 'index'])->name('index');

        Route::post('{type}/{ulid}/restore', [TrashController::class, 'restore'])
            ->whereIn('type', TrashRegistry::types())
            ->name('restore');

        Route::delete('{type}/{ulid}', [TrashController::class, 'destroy'])
            ->whereIn('type', TrashRegistry::types())
            ->middleware('org.role:admin')
            ->name('destroy');
    });
