<?php

use App\Http\Controllers\Api\V1\OnboardingController;
use Illuminate\Support\Facades\Route;

// First-run setup. Personal progress is viewer-safe; the sample-data load
// writes real content and therefore carries the editor gate. The step name is
// constrained in the route so an unknown one is a 404 rather than a silent
// write nothing reads.
Route::prefix('onboarding')->name('onboarding.')
    ->middleware(['auth:sanctum', 'org'])
    ->group(function (): void {
        Route::get('/', [OnboardingController::class, 'show'])->name('show');
        Route::post('intent', [OnboardingController::class, 'intent'])->name('intent');
        Route::post('start', [OnboardingController::class, 'start'])->name('start');
        Route::post('skip', [OnboardingController::class, 'skip'])->name('skip');
        Route::post('reset', [OnboardingController::class, 'reset'])->name('reset');
        Route::post('steps/{step}', [OnboardingController::class, 'completeStep'])
            ->where('step', '[a-z]+')->name('steps.complete');

        Route::post('sample-data', [OnboardingController::class, 'sampleData'])
            ->middleware(['org.role:editor', 'throttle:md-introspect'])->name('sample-data');
    });
