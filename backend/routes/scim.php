<?php

use App\Http\Controllers\Scim\V2\ScimDiscoveryController;
use App\Http\Controllers\Scim\V2\ScimGroupController;
use App\Http\Controllers\Scim\V2\ScimUserController;
use Illuminate\Support\Facades\Route;

/*
 * SCIM 2.0 provisioning channel — RFC 7643 (schemas) + RFC 7644 (protocol).
 *
 * It lives OUTSIDE `routes/api.php` on purpose. Its consumer is Okta, Entra ID
 * or Google Workspace, not the studio: different envelope (SCIM's own error
 * shape), different content type (`application/scim+json`), different
 * credential (a per-organization bearer token, never Sanctum) and a different
 * throttle bucket. Mounting it under /api/v1 would drag all four of those into
 * a channel whose contract is written by someone else.
 *
 * The base URL an admin pastes into their IdP is {APP_URL}/scim/v2.
 */
Route::prefix('Users')->group(function (): void {
    Route::get('/', [ScimUserController::class, 'index'])->name('users.index');
    Route::post('/', [ScimUserController::class, 'store'])->name('users.store');
    Route::get('{id}', [ScimUserController::class, 'show'])->name('users.show');
    Route::put('{id}', [ScimUserController::class, 'update'])->name('users.update');
    Route::patch('{id}', [ScimUserController::class, 'patch'])->name('users.patch');
    Route::delete('{id}', [ScimUserController::class, 'destroy'])->name('users.destroy');
});

Route::prefix('Groups')->group(function (): void {
    Route::get('/', [ScimGroupController::class, 'index'])->name('groups.index');
    Route::post('/', [ScimGroupController::class, 'store'])->name('groups.store');
    Route::get('{id}', [ScimGroupController::class, 'show'])->name('groups.show');
    Route::put('{id}', [ScimGroupController::class, 'update'])->name('groups.update');
    Route::patch('{id}', [ScimGroupController::class, 'patch'])->name('groups.patch');
    Route::delete('{id}', [ScimGroupController::class, 'destroy'])->name('groups.destroy');
});

// Discovery. `ServiceProviderConfig` is singular in the spec — no trailing s —
// and a client that gets a 404 there gives up before it tries anything else.
Route::get('ServiceProviderConfig', [ScimDiscoveryController::class, 'serviceProviderConfig'])
    ->name('service-provider-config');
Route::get('ResourceTypes', [ScimDiscoveryController::class, 'resourceTypes'])->name('resource-types');
Route::get('ResourceTypes/{id}', [ScimDiscoveryController::class, 'resourceType'])->name('resource-type');
Route::get('Schemas', [ScimDiscoveryController::class, 'schemas'])->name('schemas');
Route::get('Schemas/{id}', [ScimDiscoveryController::class, 'schema'])
    ->where('id', '.*')->name('schema');
