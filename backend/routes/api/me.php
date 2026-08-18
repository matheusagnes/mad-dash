<?php

use App\Http\Controllers\Api\V1\UserLlmKeyController;
use Illuminate\Support\Facades\Route;

// Personal settings for the signed-in user. No `org` middleware on purpose:
// BYOK LLM keys belong to the user and follow them across organizations.
Route::prefix('me')->name('me.')
    ->middleware('auth:sanctum')
    ->group(function (): void {
        Route::get('llm-keys', [UserLlmKeyController::class, 'index'])->name('llm-keys.index');
        Route::put('llm-keys/{provider}', [UserLlmKeyController::class, 'update'])->name('llm-keys.update');
        Route::delete('llm-keys/{provider}', [UserLlmKeyController::class, 'destroy'])->name('llm-keys.destroy');
        Route::get('llm-keys/{provider}/models', [UserLlmKeyController::class, 'models'])->name('llm-keys.models');
    });
