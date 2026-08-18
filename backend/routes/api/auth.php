<?php

use App\Http\Controllers\Api\V1\AuthController;
use App\Http\Controllers\Api\V1\SamlController;
use App\Http\Controllers\Api\V1\SsoController;
use Illuminate\Support\Facades\Route;

Route::prefix('auth')->name('auth.')->group(function (): void {
    Route::post('register', [AuthController::class, 'register'])
        ->middleware('throttle:md-auth')->name('register');
    Route::post('login', [AuthController::class, 'login'])
        ->middleware('throttle:md-auth')->name('login');

    // OIDC single sign-on. All three are public by necessity: the login page
    // has to ask whether SSO exists before anyone is authenticated, and the
    // redirect/callback pair IS the authentication. `md-auth` throttles them
    // with login and register. The callback URL registered at the identity
    // provider is {APP_URL}/api/v1/auth/oidc/callback.
    Route::get('sso-config', [SsoController::class, 'config'])->name('sso-config');
    Route::get('oidc/redirect', [SsoController::class, 'redirect'])
        ->middleware('throttle:md-auth')->name('oidc.redirect');
    Route::get('oidc/callback', [SsoController::class, 'callback'])
        ->middleware('throttle:md-auth')->name('oidc.callback');

    // SAML 2.0. Public for the same reasons the OIDC pair is: the metadata
    // document is what an IdP admin uploads before anyone can authenticate,
    // and login/ACS ARE the authentication. The ACS is a CROSS-SITE POST from
    // the identity provider, which is exactly why every guarantee lives in the
    // assertion validator and none of it in the request's origin.
    //
    // `{connection}` is the SsoConnection ULID: it is what lets an
    // IdP-initiated POST — no session, no header, no query — resolve to one
    // tenant. The URLs to register at the IdP are
    // {APP_URL}/api/v1/auth/saml/{connection}/acs and .../metadata.
    Route::prefix('saml/{connection}')->name('saml.')
        ->whereAlphaNumeric('connection')
        ->group(function (): void {
            Route::get('metadata', [SamlController::class, 'metadata'])->name('metadata');
            Route::get('login', [SamlController::class, 'login'])
                ->middleware('throttle:md-auth')->name('login');
            Route::post('acs', [SamlController::class, 'acs'])
                ->middleware('throttle:md-auth')->name('acs');
        });

    Route::middleware('auth:sanctum')->group(function (): void {
        Route::post('logout', [AuthController::class, 'logout'])->name('logout');
        Route::get('me', [AuthController::class, 'me'])->name('me');
    });
});
