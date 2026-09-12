<?php

use App\Http\Controllers\Api\V1\DemoController;
use Illuminate\Support\Facades\Route;

Route::get('demo/config', [DemoController::class, 'config'])->name('demo.config');
Route::post('demo/sessions', [DemoController::class, 'start'])->middleware('throttle:md-demo')->name('demo.start');
Route::post('demo/reset', [DemoController::class, 'reset'])->middleware(['auth:sanctum', 'throttle:md-demo'])->name('demo.reset');
