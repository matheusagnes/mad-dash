<?php

use App\Http\Controllers\Api\V1\DashboardSubscriptionController;
use Illuminate\Support\Facades\Route;

// Scheduled digests of a dashboard, delivered to inline email recipients
// and/or notification channels (Slack, webhooks, saved mailbox lists — see
// routes/api/channels.php). Any org member may see who receives one;
// creating/editing/deleting is an editor+ action (a subscription sends data
// out of the product, so it belongs with the people who can publish it).
Route::prefix('dashboards/{dashboard}/subscriptions')->name('dashboards.subscriptions.')
    ->middleware(['auth:sanctum', 'org'])
    ->group(function (): void {
        Route::get('/', [DashboardSubscriptionController::class, 'index'])->name('index');
        Route::post('/', [DashboardSubscriptionController::class, 'store'])
            ->middleware('org.role:editor')->name('store');
        Route::patch('{subscription}', [DashboardSubscriptionController::class, 'update'])
            ->middleware('org.role:editor')->name('update');
        Route::delete('{subscription}', [DashboardSubscriptionController::class, 'destroy'])
            ->middleware('org.role:editor')->name('destroy');
    });
