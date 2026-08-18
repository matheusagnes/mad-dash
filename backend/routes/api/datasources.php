<?php

use App\Http\Controllers\Api\V1\AccessController;
use App\Http\Controllers\Api\V1\DataSourceController;
use App\Http\Controllers\Api\V1\DataSourceQueryController;
use App\Http\Controllers\Api\V1\DataSourceSchemaController;
use App\Http\Controllers\Api\V1\DataSourceTestController;
use Illuminate\Support\Facades\Route;

Route::prefix('datasources')->name('datasources.')
    ->middleware(['auth:sanctum', 'org'])
    ->group(function (): void {
        Route::get('/', [DataSourceController::class, 'index'])->name('index');
        Route::post('/', [DataSourceController::class, 'store'])
            ->middleware('org.role:editor')->name('store');
        Route::get('{datasource}', [DataSourceController::class, 'show'])->name('show');
        Route::patch('{datasource}', [DataSourceController::class, 'update'])
            ->middleware('org.role:editor')->name('update');
        Route::delete('{datasource}', [DataSourceController::class, 'destroy'])
            ->middleware('org.role:admin')->name('destroy');

        Route::post('{datasource}/test', [DataSourceTestController::class, 'test'])
            ->middleware(['org.role:editor', 'throttle:md-connection-test'])->name('test');
        Route::get('{datasource}/schema', [DataSourceSchemaController::class, 'show'])
            ->middleware('throttle:md-introspect')->name('schema');
        Route::post('{datasource}/query', [DataSourceQueryController::class, 'query'])
            ->middleware(['org.role:editor', 'throttle:md-query'])->name('query');

        // Granular permissions: restrict the connector and grant members.
        // Admin+ only — admins always see every resource of the organization.
        Route::get('{datasource}/access', [AccessController::class, 'showDataSource'])
            ->middleware('org.role:admin')->name('access.show');
        Route::put('{datasource}/access', [AccessController::class, 'updateDataSource'])
            ->middleware('org.role:admin')->name('access.update');
    });
