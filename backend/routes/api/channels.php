<?php

use App\Http\Controllers\Api\V1\NotificationChannelController;
use Illuminate\Support\Facades\Route;

/*
 * Notification channels — organization-level delivery destinations (email
 * lists, Slack incoming webhooks, signed HTTP webhooks).
 *
 * Reading is open to every member because the subscription and alert forms
 * need the picker, and the list never carries a secret (only a redacted
 * summary). Everything that writes — or that makes the server send something
 * outward — is admin only: a channel is a credential and an egress point.
 *
 * `test` reuses the `md-connection-test` throttle bucket (10/min/user): it is
 * the same class of action as testing a database connection, and without a
 * limit the button is a small outbound request amplifier.
 */
Route::prefix('notification-channels')->name('notification-channels.')
    ->middleware(['auth:sanctum', 'org'])
    ->group(function (): void {
        Route::get('/', [NotificationChannelController::class, 'index'])->name('index');
        Route::post('/', [NotificationChannelController::class, 'store'])
            ->middleware('org.role:admin')->name('store');
        Route::patch('{channel}', [NotificationChannelController::class, 'update'])
            ->middleware('org.role:admin')->name('update');
        Route::delete('{channel}', [NotificationChannelController::class, 'destroy'])
            ->middleware('org.role:admin')->name('destroy');
        Route::post('{channel}/test', [NotificationChannelController::class, 'test'])
            ->middleware(['org.role:admin', 'throttle:md-connection-test'])->name('test');
    });
