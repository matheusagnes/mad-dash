<?php

use App\Http\Controllers\Api\V1\CachePolicyController;
use App\Http\Controllers\Api\V1\DatasetMaterializationController;
use App\Http\Controllers\Api\V1\DatasetRollupController;
use Illuminate\Support\Facades\Route;

/*
 * Caching and materialization.
 *
 * Grouped under their own `/cache` prefix rather than hung off each object's
 * own resource routes, because a policy is ONE concept expressed at three
 * levels and the studio reads them as a set. The dataset persistence endpoints
 * live next to them for the same reason — same feature, same screen family —
 * while staying separate from the dataset CRUD routes so an ordinary rename can
 * never trigger a warehouse query.
 *
 * Roles:
 *  - reads are open to any member who can see the object (how long something
 *    caches is not privileged information);
 *  - the ORGANIZATION policy is admin+ — it is the default everyone inherits;
 *  - dashboard / data source policies and dataset persistence are editor+,
 *    matching who may edit those objects at all.
 *
 * The two ACTIONS (warm a dashboard, refresh a dataset) run inline and execute
 * real queries, so both carry the heavy-query throttle bucket.
 */
Route::prefix('cache')->name('cache.')
    ->middleware(['auth:sanctum', 'org'])
    ->group(function (): void {
        Route::get('organization', [CachePolicyController::class, 'showOrganization'])
            ->name('organization.show');
        Route::put('organization', [CachePolicyController::class, 'updateOrganization'])
            ->middleware('org.role:admin')->name('organization.update');

        Route::get('datasources/{datasource}', [CachePolicyController::class, 'showDataSource'])
            ->name('datasources.show');
        Route::put('datasources/{datasource}', [CachePolicyController::class, 'updateDataSource'])
            ->middleware('org.role:editor')->name('datasources.update');

        Route::get('dashboards/{dashboard}', [CachePolicyController::class, 'showDashboard'])
            ->name('dashboards.show');
        Route::put('dashboards/{dashboard}', [CachePolicyController::class, 'updateDashboard'])
            ->middleware('org.role:editor')->name('dashboards.update');
        Route::post('dashboards/{dashboard}/warm', [CachePolicyController::class, 'warmDashboard'])
            ->middleware(['org.role:editor', 'throttle:md-query'])->name('dashboards.warm');
    });

Route::prefix('datasets')->name('datasets.')
    ->middleware(['auth:sanctum', 'org'])
    ->group(function (): void {
        Route::get('{dataset}/materialization', [DatasetMaterializationController::class, 'show'])
            ->name('materialization.show');
        Route::put('{dataset}/materialization', [DatasetMaterializationController::class, 'update'])
            ->middleware('org.role:editor')->name('materialization.update');
        Route::post('{dataset}/materialize', [DatasetMaterializationController::class, 'refresh'])
            ->middleware(['org.role:editor', 'throttle:md-query'])->name('materialize');

        /*
         * PRE-AGGREGATIONS. Same family as the materialization endpoints above
         * (same screen, same freshness contract), and the same role split:
         * reading the list is open to anyone who can see the model — which
         * pre-aggregations exist is not privileged information, and the studio
         * needs it to draw the "respondido por pré-agregação" badge — while
         * creating, editing, deleting and refreshing are editor+.
         *
         * The refresh executes a real aggregate against the customer database,
         * so it carries the heavy-query throttle bucket.
         */
        Route::get('{dataset}/rollups', [DatasetRollupController::class, 'index'])
            ->name('rollups.index');
        Route::post('{dataset}/rollups', [DatasetRollupController::class, 'store'])
            ->middleware('org.role:editor')->name('rollups.store');
        Route::put('{dataset}/rollups/{rollup}', [DatasetRollupController::class, 'update'])
            ->middleware('org.role:editor')->name('rollups.update');
        Route::delete('{dataset}/rollups/{rollup}', [DatasetRollupController::class, 'destroy'])
            ->middleware('org.role:editor')->name('rollups.destroy');
        Route::post('{dataset}/rollups/{rollup}/refresh', [DatasetRollupController::class, 'refresh'])
            ->middleware(['org.role:editor', 'throttle:md-query'])->name('rollups.refresh');
    });
