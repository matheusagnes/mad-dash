<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Models\Dashboard;
use App\Models\EmbedToken;
use App\Services\Access\AccessPolicy;
use App\Services\Embed\EmbedTokenService;
use App\Support\TenantContext;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

/**
 * Studio-side embed token management (editor+):
 *
 *   POST   /dashboards/{ulid}/embed-token   mint a token (published required)
 *   GET    /embed-tokens                    list the org's ACTIVE tokens
 *   DELETE /embed-tokens/{jti}              revoke (immediate — cache busted)
 *
 * The mint response returns the raw JWT exactly once; the server only ever
 * stores the jti ledger row. Hosts deliver the token through the origin-checked
 * postMessage handshake, never through URLs or logs — see docs/embedding.md.
 */
class EmbedTokenController extends ApiController
{
    public function __construct(
        private readonly EmbedTokenService $tokens,
        private readonly TenantContext $tenant,
    ) {}

    public function store(Request $request, string $dashboard): JsonResponse
    {
        $validated = $request->validate([
            'ttl' => ['sometimes', 'integer', 'min:60'],
            'subject' => ['sometimes', 'nullable', 'string', 'max:255'],
            'params' => ['sometimes', 'array', 'max:20'],
            'allow' => ['sometimes', 'array', 'max:20'],
            'allow.*' => ['string', 'max:64', 'regex:/^[A-Za-z_][A-Za-z0-9_]*$/'],
            'latest' => ['sometimes', 'boolean'],
            // Opt-in, per token: the embedded assistant answers questions on
            // the ORGANIZATION's LLM key, so enabling it is a spend decision.
            'ai' => ['sometimes', 'boolean'],
        ]);

        $model = Dashboard::query()->where('ulid', $dashboard)->firstOrFail();

        $issued = $this->tokens->issue($model, $request->user(), [
            'ttl' => $validated['ttl'] ?? null,
            'subject' => $validated['subject'] ?? null,
            'params' => $validated['params'] ?? [],
            'allow' => $validated['allow'] ?? [],
            'latest' => (bool) ($validated['latest'] ?? false),
            'ai' => (bool) ($validated['ai'] ?? false),
        ]);

        return $this->created([
            'token' => $issued['token'],
            'jti' => $issued['jti'],
            'expiresIn' => $issued['expiresIn'],
            'expiresAt' => $issued['expiresAt'],
            'docsUrl' => '/docs/embedding.md',
        ]);
    }

    public function index(Request $request): JsonResponse
    {
        $validated = $request->validate([
            'perPage' => ['sometimes', 'integer', 'between:1,100'],
        ]);

        // EmbedToken has no tenant global scope (the embed auth path runs
        // pre-tenant) — the org filter is explicit here, always.
        $query = EmbedToken::query()
            ->with(['dashboard', 'version'])
            ->where('organization_id', $this->tenant->organizationId())
            ->whereNull('revoked_at')
            ->where('expires_at', '>', now())
            ->orderByDesc('id');

        return $this->paginated(
            $query->paginate((int) ($validated['perPage'] ?? 25)),
            fn (EmbedToken $token) => $token->toApiArray(),
        );
    }

    public function destroy(string $jti): JsonResponse
    {
        $token = EmbedToken::query()
            ->where('organization_id', $this->tenant->organizationId())
            ->where('jti', $jti)
            ->firstOrFail();

        app(AccessPolicy::class)->assertResourceEditable(auth()->user(), $token->dashboard);
        $this->tokens->revoke($jti);

        return $this->noContent();
    }
}
