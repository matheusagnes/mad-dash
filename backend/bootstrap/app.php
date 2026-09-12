<?php

use App\Exceptions\ApiException;
use App\Exceptions\UnhandledApiErrorRenderer;
use App\Http\Middleware\DemoChannelFence;
use App\Http\Middleware\DemoSessionGuard;
use App\Http\Middleware\EmbedCors;
use App\Http\Middleware\EmbedTokenAuth;
use App\Http\Middleware\EnsureOrganizationRole;
use App\Http\Middleware\ForceJsonResponse;
use App\Http\Middleware\McpTokenAuth;
use App\Http\Middleware\ObservabilityContext;
use App\Http\Middleware\PublicLinkAuth;
use App\Http\Middleware\ResolveOrganization;
use App\Http\Middleware\ScimJson;
use App\Http\Middleware\ScimTokenAuth;
use App\Services\Auth\Scim\ScimErrorRenderer;
use App\Support\ErrorCodes;
use Illuminate\Auth\AuthenticationException;
use Illuminate\Auth\Middleware\Authenticate;
use Illuminate\Database\Eloquent\ModelNotFoundException;
use Illuminate\Foundation\Application;
use Illuminate\Foundation\Configuration\Exceptions;
use Illuminate\Foundation\Configuration\Middleware;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\Route;
use Illuminate\Support\Str;
use Illuminate\Validation\ValidationException;
use Symfony\Component\HttpKernel\Exception\AccessDeniedHttpException;
use Symfony\Component\HttpKernel\Exception\MethodNotAllowedHttpException;
use Symfony\Component\HttpKernel\Exception\NotFoundHttpException;
use Symfony\Component\HttpKernel\Exception\TooManyRequestsHttpException;

return Application::configure(basePath: dirname(__DIR__))
    ->withRouting(
        web: __DIR__.'/../routes/web.php',
        api: __DIR__.'/../routes/api.php',
        commands: __DIR__.'/../routes/console.php',
        health: '/up',
        then: function (): void {
            // Embed channel: its own auth (JWT, never sanctum), its own CORS,
            // its own throttle bucket. Deliberately outside the `api` group.
            Route::prefix('api/embed/v1')->name('embed.')
                ->middleware([
                    EmbedCors::class,
                    ForceJsonResponse::class,
                    EmbedTokenAuth::class,
                    'throttle:md-embed',
                ])
                ->group(base_path('routes/embed.php'));

            // Public link channel: anonymous, credential in the URL, its own
            // throttle bucket. Same-origin (the /p/{token} page ships in our
            // own bundle) so it needs no CORS layer, unlike embed.
            Route::prefix('api/public/v1')->name('public.')
                ->middleware([
                    ForceJsonResponse::class,
                    PublicLinkAuth::class,
                    'throttle:md-public',
                ])
                ->group(base_path('routes/public.php'));

            // SCIM 2.0 provisioning channel. Outside /api on purpose: the base
            // URL an identity provider is configured with is {APP_URL}/scim/v2,
            // and the whole channel answers SCIM's error envelope and content
            // type rather than ours (ScimJson), authenticated by a
            // per-organization bearer token (ScimTokenAuth).
            Route::prefix('scim/v2')->name('scim.')
                ->middleware([
                    ForceJsonResponse::class,
                    ScimJson::class,
                    'throttle:md-scim',
                    ScimTokenAuth::class,
                ])
                ->group(base_path('routes/scim.php'));
        },
    )
    ->withMiddleware(function (Middleware $middleware): void {
        // GLOBAL, and first: it mints the correlation id every log line and
        // span is stamped with, and it measures the whole request — including
        // the middleware that follows it. Everything it does is wrapped, and
        // with metrics/tracing off (the default) it is a handful of array
        // writes. See App\Http\Middleware\ObservabilityContext.
        $middleware->prepend(ObservabilityContext::class);

        $middleware->prepend(DemoChannelFence::class);
        $middleware->api(prepend: [ForceJsonResponse::class], append: [DemoSessionGuard::class]);
        $middleware->appendToPriorityList(Authenticate::class, DemoSessionGuard::class);

        // Row access keys must retain exact spaces and empty strings. Request
        // normalization would otherwise grant different rows than were reviewed.
        $rowPolicyRequest = fn (Request $request) => $request->is(
            'api/v1/datasources/*/row-policy', 'api/v1/datasources/*/row-policy/review',
            'api/v1/datasources/*/row-policy/preview',
        );
        $middleware->trimStrings(except: [$rowPolicyRequest]);
        $middleware->convertEmptyStringsToNull(except: [$rowPolicyRequest]);

        $middleware->alias([
            'mcp.token' => McpTokenAuth::class,
            'org' => ResolveOrganization::class,
            'org.role' => EnsureOrganizationRole::class,
        ]);
    })
    ->withExceptions(function (Exceptions $exceptions): void {
        $exceptions->shouldRenderJsonWhen(
            fn (Request $request) => $request->is('api/*') || $request->is('scim/*') || $request->expectsJson(),
        );

        // FIRST, so it wins over every renderer below: the SCIM channel speaks
        // RFC 7644's error envelope, not ours. Its client is an identity
        // provider that parses `schemas`/`status`/`scimType`, and a mad-dash
        // envelope reaches its admin console as an unexplained sync failure.
        $exceptions->render(fn (Throwable $e, Request $request) => ScimErrorRenderer::render($e, $request));

        // Single error envelope: {error: {code, message, details}}.
        // `code` values are stable machine keys (the frontend's i18n keys).
        $exceptions->render(function (ValidationException $e, Request $request) {
            if ($request->is('api/*')) {
                // Rule keys only (e.g. "required", "max:255") so clients can localize.
                $details = collect($e->validator->failed())
                    ->map(fn (array $rules) => collect($rules)
                        ->map(function (array $params, string $rule) {
                            $rule = Str::snake($rule);

                            return $params === [] ? $rule : $rule.':'.implode(',', $params);
                        })->values()->all())
                    ->all();

                return response()->json([
                    'error' => [
                        'code' => ErrorCodes::VALIDATION_FAILED,
                        'message' => 'The request payload is invalid.',
                        'details' => $details,
                    ],
                ], 422);
            }
        });

        $exceptions->render(function (AuthenticationException $e, Request $request) {
            if ($request->is('api/*')) {
                return response()->json([
                    'error' => ['code' => ErrorCodes::AUTH_UNAUTHENTICATED, 'message' => 'Unauthenticated.'],
                ], 401);
            }
        });

        $exceptions->render(function (AccessDeniedHttpException $e, Request $request) {
            if ($request->is('api/*')) {
                return response()->json([
                    'error' => ['code' => ErrorCodes::AUTH_FORBIDDEN, 'message' => 'Forbidden.'],
                ], 403);
            }
        });

        $exceptions->render(function (ModelNotFoundException|NotFoundHttpException $e, Request $request) {
            if ($request->is('api/*')) {
                return response()->json([
                    'error' => ['code' => ErrorCodes::RESOURCE_NOT_FOUND, 'message' => 'Not found.'],
                ], 404);
            }
        });

        $exceptions->render(function (MethodNotAllowedHttpException $e, Request $request) {
            if ($request->is('api/*')) {
                return response()->json([
                    'error' => ['code' => ErrorCodes::REQUEST_MALFORMED, 'message' => 'Method not allowed.'],
                ], 405, $e->getHeaders());
            }
        });

        $exceptions->render(function (TooManyRequestsHttpException $e, Request $request) {
            if ($request->is('api/*')) {
                return response()->json([
                    'error' => ['code' => ErrorCodes::RATE_LIMIT_EXCEEDED, 'message' => 'Too many requests.'],
                ], 429, $e->getHeaders());
            }
        });

        $exceptions->render(function (ApiException $e, Request $request) {
            return $e->render();
        });

        // LAST, so every renderer above still wins: the catch-all that makes
        // the envelope a guarantee rather than a convention. Anything the
        // product did not anticipate would otherwise reach the client as
        // Laravel's own body — which, with APP_DEBUG on, is the exception
        // message (for a QueryException: the SQL and its bindings), the file
        // path and the stack trace. See App\Exceptions\UnhandledApiErrorRenderer.
        $exceptions->render(fn (Throwable $e, Request $request) => UnhandledApiErrorRenderer::render($e, $request));
    })->create();
