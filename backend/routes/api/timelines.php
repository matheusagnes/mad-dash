<?php

use App\Http\Controllers\Api\V1\TimelineController;
use App\Http\Controllers\Api\V1\TimelineEventController;
use Illuminate\Support\Facades\Route;

/*
 * Timelines & events — the commentary layer on time charts.
 *
 * Reading is open to every member (a viewer sees the markers, so the list that
 * explains them cannot be hidden from them); every write is editor+, the same
 * bar as building the widget the marker lands on.
 *
 * The CSV import shares the `md-query` throttle bucket: it is one deliberate,
 * potentially large action per press, exactly like running a query.
 */
Route::prefix('timelines')->name('timelines.')
    ->middleware(['auth:sanctum', 'org'])
    ->group(function (): void {
        Route::get('/', [TimelineController::class, 'index'])->name('index');
        Route::post('/', [TimelineController::class, 'store'])
            ->middleware('org.role:editor')->name('store');

        // Events are listed across timelines (?timeline= narrows), so this
        // sits BEFORE the {timeline} wildcard.
        Route::get('events', [TimelineEventController::class, 'index'])->name('events.index');
        Route::patch('events/{event}', [TimelineEventController::class, 'update'])
            ->middleware('org.role:editor')->name('events.update');
        Route::delete('events/{event}', [TimelineEventController::class, 'destroy'])
            ->middleware('org.role:editor')->name('events.destroy');

        Route::get('{timeline}', [TimelineController::class, 'show'])->name('show');
        Route::patch('{timeline}', [TimelineController::class, 'update'])
            ->middleware('org.role:editor')->name('update');
        Route::delete('{timeline}', [TimelineController::class, 'destroy'])
            ->middleware('org.role:editor')->name('destroy');

        Route::post('{timeline}/events', [TimelineEventController::class, 'store'])
            ->middleware('org.role:editor')->name('events.store');
        Route::post('{timeline}/import', [TimelineEventController::class, 'import'])
            ->middleware(['org.role:editor', 'throttle:md-query'])->name('events.import');
    });
