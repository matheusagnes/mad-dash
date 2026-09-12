<?php

namespace App\Http\Middleware;

use Closure;
use Illuminate\Http\Request;
use Symfony\Component\HttpFoundation\Response;

/** Other authentication channels cannot bypass the dedicated demo's Studio policy. */
class DemoChannelFence
{
    public function handle(Request $request, Closure $next): Response
    {
        if (config('demo.enabled') && $request->is('api/embed/*', 'api/public/*', 'scim/*', 'mcp', 'mcp/*')) {
            return response()->json(['error' => ['code' => 'auth.forbidden', 'message' => 'This channel is unavailable in the demonstration.']], 403);
        }

        return $next($request);
    }
}
