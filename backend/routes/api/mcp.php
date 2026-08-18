<?php

use App\Http\Controllers\Api\V1\McpTokenController;
use Illuminate\Support\Facades\Route;

/*
 * Settings › MCP. Manages the credentials an EXTERNAL agent uses against
 * routes/ai.php's gateway — it is not itself part of the MCP protocol.
 *
 * Reads are open to any member (seeing that the gateway exists is harmless);
 * every WRITE is admin, because minting a token hands an outside process the
 * ability to build, publish and share on the organization's behalf.
 */
Route::prefix('mcp')->name('mcp.')
    ->middleware(['auth:sanctum', 'org'])
    ->group(function (): void {
        Route::get('config', [McpTokenController::class, 'config'])->name('config');
        Route::get('tool-catalog', [McpTokenController::class, 'toolCatalog'])->name('tool-catalog');
        Route::get('tokens', [McpTokenController::class, 'index'])->name('tokens.index');
        Route::get('tokens/{id}/logs', [McpTokenController::class, 'logs'])
            ->whereNumber('id')->name('tokens.logs');

        Route::middleware('org.role:admin')->group(function (): void {
            Route::post('tokens', [McpTokenController::class, 'store'])->name('tokens.store');
            Route::patch('tokens/{id}', [McpTokenController::class, 'update'])
                ->whereNumber('id')->name('tokens.update');
            Route::delete('tokens/{id}', [McpTokenController::class, 'destroy'])
                ->whereNumber('id')->name('tokens.destroy');
        });
    });
