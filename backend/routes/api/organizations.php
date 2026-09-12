<?php

use App\Http\Controllers\Api\V1\AccessGroupController;
use App\Http\Controllers\Api\V1\OperationalMonitoringController;
use App\Http\Controllers\Api\V1\OrganizationController;
use App\Http\Controllers\Api\V1\OrganizationInvitationController;
use App\Http\Controllers\Api\V1\OrganizationMemberController;
use App\Http\Controllers\Api\V1\RowSecurityInventoryController;
use Illuminate\Support\Facades\Route;

Route::get('operations/organizations', [OperationalMonitoringController::class, 'index'])
    ->middleware('auth:sanctum')->name('operations.organizations');

Route::prefix('organizations')->name('organizations.')
    ->middleware(['auth:sanctum', 'org'])
    ->group(function (): void {
        Route::get('current', [OrganizationController::class, 'current'])->name('current');
        Route::get('current/operational-diagnostics', [OperationalMonitoringController::class, 'diagnostics'])->name('operational-diagnostics');
        Route::patch('current', [OrganizationController::class, 'update'])
            ->middleware('org.role:admin')->name('update');
        Route::post('switch', [OrganizationController::class, 'switch'])->name('switch');
        Route::get('timezones', [OrganizationController::class, 'timezones'])->name('timezones');

        Route::get('current/data-access-inventory', [RowSecurityInventoryController::class, 'show'])
            ->middleware('org.role:admin')->name('data-access-inventory');

        Route::get('members', [OrganizationMemberController::class, 'index'])->name('members.index');
        Route::post('members', [OrganizationMemberController::class, 'store'])
            ->middleware('org.role:admin')->name('members.store');
        Route::patch('members/{userUlid}', [OrganizationMemberController::class, 'update'])
            ->middleware('org.role:admin')->name('members.update');
        Route::put('members/{userUlid}/operational-monitoring', [OperationalMonitoringController::class, 'update'])
            ->middleware('org.role:admin')->name('members.operational-monitoring');
        Route::delete('members/{userUlid}', [OrganizationMemberController::class, 'destroy'])
            ->middleware('org.role:admin')->name('members.destroy');

        Route::prefix('current/groups')->name('groups.')->middleware('org.role:admin')
            ->group(function (): void {
                Route::get('/', [AccessGroupController::class, 'index'])->name('index');
                Route::post('/', [AccessGroupController::class, 'store'])->name('store');
                Route::put('{ulid}', [AccessGroupController::class, 'update'])->name('update');
                Route::delete('{ulid}', [AccessGroupController::class, 'destroy'])->name('destroy');
            });

        // Email invitations (admin only). Resending is throttled on its own
        // bucket: it is the one action here that puts mail on the wire, and a
        // loop over it would turn the studio into an open relay for spam.
        Route::prefix('current/invitations')->name('invitations.')
            ->middleware('org.role:admin')
            ->group(function (): void {
                Route::get('/', [OrganizationInvitationController::class, 'index'])->name('index');
                Route::post('/', [OrganizationInvitationController::class, 'store'])
                    ->middleware('throttle:md-invite')->name('store');
                Route::delete('{ulid}', [OrganizationInvitationController::class, 'destroy'])->name('destroy');
                Route::post('{ulid}/resend', [OrganizationInvitationController::class, 'resend'])
                    ->middleware('throttle:md-invite')->name('resend');
            });
    });
