<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Mcp\ToolCatalog;
use App\Models\Mcp\McpAccessToken;
use App\Support\TenantContext;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

/**
 * Settings › MCP — the screen where a human wires Claude Code to this
 * organization.
 *
 *   GET    /mcp/config          endpoint URL + organization, for the snippet
 *   GET    /mcp/tool-catalog    every grantable tool, for the allowlist UI
 *   GET    /mcp/tokens          this organization's tokens (never the secrets)
 *   POST   /mcp/tokens          mint one — the secret is returned EXACTLY ONCE
 *   PATCH  /mcp/tokens/{id}     rename / re-scope the allowlist
 *   DELETE /mcp/tokens/{id}     revoke, immediately
 *   GET    /mcp/tokens/{id}/logs  what the agent actually called
 *
 * Writes are admin-only: minting a token hands an external process the ability
 * to build, publish and share on the organization's behalf, which is an
 * administrative act even though the token itself can never outrank its owner.
 */
class McpTokenController extends ApiController
{
    /** Audit rows returned per request. */
    private const LOG_PAGE = 50;

    /** Connection details the settings screen turns into a copy-paste snippet. */
    public function config(): JsonResponse
    {
        $organization = app(TenantContext::class)->organization();

        return $this->ok([
            'url' => rtrim((string) config('mad-dash.mcp.url'), '/').config('mad-dash.mcp.path'),
            'organization' => $organization === null ? null : [
                'ulid' => $organization->ulid,
                'name' => $organization->name,
            ],
            // The client sends no X-Organization: the token IS the tenant.
            'transport' => 'http',
        ]);
    }

    public function toolCatalog(): JsonResponse
    {
        return $this->ok([
            'tools' => ToolCatalog::all(),
            'defaultAllowed' => ToolCatalog::defaultAllowed(),
        ]);
    }

    public function index(): JsonResponse
    {
        $tokens = McpAccessToken::query()
            ->with('creator')
            ->whereNull('revoked_at')
            ->latest('id')
            ->get();

        return $this->ok($tokens->map(fn (McpAccessToken $t) => $t->toApiArray())->all());
    }

    public function store(Request $request): JsonResponse
    {
        $validated = $request->validate([
            'name' => ['required', 'string', 'max:80'],
            'allowedTools' => ['nullable', 'array'],
            'allowedTools.*' => ['string', 'in:'.implode(',', ToolCatalog::names())],
            'ttlDays' => ['nullable', 'integer', 'min:1', 'max:3650'],
        ]);

        $organization = app(TenantContext::class)->organization();

        $token = McpAccessToken::issueFor(
            $organization->id,
            $request->user()->id,
            $validated['name'],
            $validated['allowedTools'] ?? null,
            $validated['ttlDays'] ?? null,
        );

        // The ONLY time the secret exists outside the client's hands. It is not
        // stored, so a lost token is re-minted, never recovered.
        return $this->created($token->toApiArray() + ['token' => $token->plainSecret]);
    }

    public function update(Request $request, int $id): JsonResponse
    {
        $validated = $request->validate([
            'name' => ['sometimes', 'string', 'max:80'],
            'allowedTools' => ['sometimes', 'nullable', 'array'],
            'allowedTools.*' => ['string', 'in:'.implode(',', ToolCatalog::names())],
        ]);

        $token = McpAccessToken::query()->whereNull('revoked_at')->findOrFail($id);
        $token->fill($validated)->save();

        return $this->ok($token->fresh()->toApiArray());
    }

    public function destroy(int $id): JsonResponse
    {
        $token = McpAccessToken::query()->whereNull('revoked_at')->findOrFail($id);

        // Revoked, never deleted: the audit rows have to keep pointing at
        // something, and "which token did this" must survive the revocation.
        $token->forceFill(['revoked_at' => now()])->save();

        return $this->noContent();
    }

    public function logs(int $id): JsonResponse
    {
        $token = McpAccessToken::query()->findOrFail($id);

        $logs = $token->logs()->latest('id')->limit(self::LOG_PAGE)->get();

        return $this->ok($logs->map(fn ($l) => $l->toApiArray())->all());
    }
}
