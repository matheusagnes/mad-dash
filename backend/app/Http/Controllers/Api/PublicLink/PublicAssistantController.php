<?php

namespace App\Http\Controllers\Api\PublicLink;

use App\Http\Controllers\ApiController;
use App\Services\Embed\EmbedAssistantService;
use App\Support\PublicLinkContext;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

/**
 * GET /api/public/v1/dashboards/{token}/assistant?q=…
 *
 * The public channel's twin of the embed assistant, running against the SAME
 * service and the same scope object — the only difference is what the
 * credential asserts. A public link makes no claim about who is looking, so
 * its scope has no locked params and its adjustable set is the dashboard's own
 * published filters, exactly as on the public render endpoint.
 *
 * It is therefore off by default and separately switchable: publishing a
 * dashboard to the world is one decision, letting the world spend the
 * organization's AI budget on it is another.
 */
class PublicAssistantController extends ApiController
{
    public function __construct(private readonly EmbedAssistantService $assistant) {}

    public function ask(Request $request, string $token): JsonResponse
    {
        /** @var PublicLinkContext $context */
        $context = $request->attributes->get('publicLinkContext');

        $scope = $this->assistant->forPublicLink($context);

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
