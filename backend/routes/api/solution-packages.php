<?php

use App\Http\Controllers\Api\V1\SolutionPackageController;
use Illuminate\Support\Facades\Route;

Route::prefix('solution-packages')->name('solution-packages.')
    ->middleware(['auth:sanctum', 'org', 'org.role:editor'])
    ->group(function (): void {
        Route::get('export', [SolutionPackageController::class, 'export'])->name('export');
        Route::post('inspect', [SolutionPackageController::class, 'inspect'])->name('inspect');
        Route::post('plan', [SolutionPackageController::class, 'plan'])->name('plan');
        Route::post('apply', [SolutionPackageController::class, 'apply'])->middleware('org.role:admin')->name('apply');
    });
