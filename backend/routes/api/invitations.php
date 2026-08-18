<?php

use App\Http\Controllers\Api\V1\InvitationController;
use Illuminate\Support\Facades\Route;

/**
 * PUBLIC invitation endpoints — the /convite/{token} landing page.
 *
 * No `auth:sanctum`, no `org`: the invitee may have no account and has no
 * organization until they accept. The token is the credential, so both routes
 * share the `md-auth` throttle bucket with login/register. `accept` still
 * reads an OPTIONAL bearer (see InvitationController) to support the
 * "already signed in as the invited address" one-click path.
 */
Route::prefix('invitations')->name('invitations.')
    ->middleware('throttle:md-auth')
    ->group(function (): void {
        Route::get('{token}', [InvitationController::class, 'show'])->name('show');
        Route::post('{token}/accept', [InvitationController::class, 'accept'])->name('accept');
    });
