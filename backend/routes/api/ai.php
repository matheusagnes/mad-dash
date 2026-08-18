<?php

/*
 * Studio AI assistant — the chat dock INSIDE the app (SSE, Vercel data
 * protocol). Not to be confused with routes/ai.php at the routes root, which
 * is the MCP Gateway for EXTERNAL agents (Claude Code, an IDE). Same word,
 * different audience.
 */

use App\Http\Controllers\Api\V1\AiChatController;
use App\Http\Controllers\Api\V1\AiConversationController;
use App\Http\Controllers\Api\V1\OrgLlmKeyController;
use Illuminate\Support\Facades\Route;

// Studio AI assistant. The agent writes through the same services the REST
// API uses, so the whole surface needs editor+ — a viewer has nothing to gain
// from a chat that can only be refused. `md-ai` throttles the model calls per
// user (they cost the user's own BYOK credits).
Route::prefix('ai')->name('ai.')
    ->middleware(['auth:sanctum', 'org', 'org.role:editor'])
    ->group(function (): void {
        Route::post('chat', [AiChatController::class, 'chat'])
            ->middleware('throttle:md-ai')->name('chat');

        Route::get('conversations', [AiConversationController::class, 'index'])->name('conversations.index');
        Route::get('conversations/{conversation}', [AiConversationController::class, 'show'])
            ->name('conversations.show');
    });

// The ORGANIZATION's key — what the embedded assistant and the insight digest
// spend, as opposed to the per-user BYOK key under /me/llm-keys. Admin only:
// it authorizes spend on behalf of everyone in the org, including the host's
// own customers inside an embed.
Route::prefix('ai')->name('ai.')
    ->middleware(['auth:sanctum', 'org', 'org.role:admin'])
    ->group(function (): void {
        Route::get('org-keys', [OrgLlmKeyController::class, 'index'])->name('org-keys.index');
        Route::put('org-keys/{provider}', [OrgLlmKeyController::class, 'update'])->name('org-keys.update');
        Route::delete('org-keys/{provider}', [OrgLlmKeyController::class, 'destroy'])->name('org-keys.destroy');
    });
