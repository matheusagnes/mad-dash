<?php

namespace App\Http\Controllers\Api\Embed;

use App\Http\Controllers\ApiController;
use App\Services\Embed\EmbedAssistantService;
use App\Support\EmbedContext;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

/**
 * GET /api/embed/v1/dashboards/{ulid}/assistant?q=…
 *
 * A GET, not a POST, and that is a design decision rather than an oversight:
 * the embed channel is read-only by contract (EmbedCors rejects every non-GET
 * method outright), and an assistant that only reads has no business being the
 * exception. Keeping the verb honest also means the existing CORS preflight,
 * the existing rate limiter and the existing route-vs-claim dashboard check
 * all apply unchanged.
 *
 * The dashboard ulid is in the path for two reasons: EmbedTokenAuth compares
 * it against the token's `dash` claim (a cross-dashboard replay dies before
 * this controller), and EmbedCors can resolve the dashboard's own origin
 * allowlist for the preflight.
 *
 * Everything the answer is allowed to know comes from EmbedAssistantScope,
 * built from the token — never from the query string.
 */
class EmbedAssistantController extends ApiController
{
    public function __construct(private readonly EmbedAssistantService $assistant) {}

    public function ask(Request $request, string $dashboard): JsonResponse
    {
        /** @var EmbedContext $context */
        $context = $request->attributes->get('embedContext');

        $scope = $this->assistant->forEmbed($context);

        $answer = $this->assistant->ask(
            $scope,
            $context->aiEnabled,
            (string) $request->query('q', ''),
        );

        return $this->ok(
            ['answer' => $answer['answer']],
            ['usage' => $answer['usage']],
        );
    }
}
