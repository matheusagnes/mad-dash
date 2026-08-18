<?php

/*
 * MCP servers (laravel/mcp).
 *
 * NOT to be confused with routes/api/ai.php, which is the in-app studio
 * assistant's SSE chat endpoint. Same word, different audience: that one serves
 * the chat dock inside the studio; this one serves EXTERNAL agents — Claude
 * Code, an IDE, a script — over the Model Context Protocol.
 *
 * Auth is McpTokenAuth rather than Sanctum: an MCP token carries its own
 * organization and its own per-tool allowlist, so the tenant and the grant both
 * come from the credential instead of from headers the client controls.
 */

use App\Mcp\Servers\MadDashServer;
use Laravel\Mcp\Facades\Mcp;

Mcp::web('/mcp/v1', MadDashServer::class)
    ->middleware(['mcp.token', 'throttle:md-mcp']);
