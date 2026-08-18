<?php

use App\Http\Controllers\Api\V1\SsoAdminController;
use Illuminate\Support\Facades\Route;

/*
 * Settings › SSO — the admin side of SAML + SCIM.
 *
 * Everything here is `org.role:admin`: this screen decides who can sign in at
 * all, and the SCIM token it mints lets an external directory add and remove
 * members. There is deliberately no member-level read: unlike MCP, seeing the
 * federation's certificates and its provisioning credentials is not harmless.
 *
 * The public SAML endpoints (metadata / login / ACS) live in routes/api/auth.php
 * with the rest of the unauthenticated auth surface.
 */
Route::prefix('sso')->name('sso.')
    ->middleware(['auth:sanctum', 'org', 'org.role:admin'])
    ->group(function (): void {
        Route::get('connection', [SsoAdminController::class, 'show'])->name('connection.show');
        Route::put('connection', [SsoAdminController::class, 'update'])->name('connection.update');
        Route::post('connection/metadata', [SsoAdminController::class, 'parseMetadata'])
            ->name('connection.metadata');
        Route::post('connection/keypair', [SsoAdminController::class, 'generateKeypair'])
            ->name('connection.keypair');
        Route::post('connection/test', [SsoAdminController::class, 'test'])->name('connection.test');

        Route::get('scim/tokens', [SsoAdminController::class, 'tokens'])->name('scim.tokens.index');
        Route::post('scim/tokens', [SsoAdminController::class, 'mintToken'])->name('scim.tokens.store');
        Route::delete('scim/tokens/{id}', [SsoAdminController::class, 'revokeToken'])
            ->whereNumber('id')->name('scim.tokens.destroy');

        Route::get('members', [SsoAdminController::class, 'members'])->name('members');
    });
