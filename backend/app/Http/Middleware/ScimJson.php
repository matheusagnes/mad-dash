<?php

namespace App\Http\Middleware;

use Closure;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Symfony\Component\HttpFoundation\Response;

/**
 * Stamps `application/scim+json` on everything leaving the SCIM channel.
 *
 * RFC 7644 §3.1 defines that media type for SCIM payloads, and clients that
 * content-negotiate strictly reject anything else. Successful responses are
 * built by ScimController with the header already set; this catches the ones
 * the framework produced on its own — a rendered exception, a throttle
 * response — so the channel never answers `application/json`.
 *
 * The ERROR SHAPE is not decided here: `Illuminate\Routing\Pipeline` converts
 * an exception into a response at the point of throw, so a middleware's
 * try/catch never sees one raised further down the stack. That job belongs to
 * ScimErrorRenderer, registered as a render callback in bootstrap/app.php.
 */
class ScimJson
{
    public function handle(Request $request, Closure $next): Response
    {
        $response = $next($request);

        if ($response instanceof JsonResponse && $response->getStatusCode() !== 204) {
            $response->headers->set('Content-Type', 'application/scim+json');
        }

        return $response;
    }
}
