<?php

namespace App\Mcp\Tools;

use App\Services\Embed\EmbedTokenService;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Mcp\Request;

/**
 * A short-lived JWT for putting a dashboard inside someone else's product.
 *
 * Different from share_dashboard: a public link is a permanent no-login URL,
 * this is a per-viewer credential that expires and can lock filter values —
 * which is how row-level security is done here.
 */
class CreateEmbedToken extends McpTool
{
    public static function minimumRole(): string
    {
        return 'editor';
    }

    public function description(): string
    {
        return 'Mint a short-lived embed token (JWT) for iframing a dashboard into another product. '
            .'`params` LOCKS filter values for that viewer — the row-level-security primitive. '
            .'For a plain "open this in a browser" link use share_dashboard instead. Returned once.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'dashboardUlid' => $schema->string()->required(),
            'ttl' => $schema->integer()->description('Lifetime in seconds. Defaults to the instance setting.'),
            'subject' => $schema->string()->description('Who the token is for — audit only.'),
            'params' => $schema->object()->description('Locked filter values the viewer cannot change.'),
            'allow' => $schema->array()->description('Filter keys the viewer MAY change.'),
        ];
    }

    protected function run(Request $request): array
    {
        $dashboard = $this->dashboardQuery()
            ->where('ulid', (string) $request->get('dashboardUlid'))
            ->firstOrFail();

        $payload = array_filter([
            'ttl' => $request->get('ttl') !== null ? (int) $request->get('ttl') : null,
            'subject' => $request->get('subject'),
            'params' => $this->doc($request, 'params', required: false) ?: null,
            'allow' => $this->doc($request, 'allow', required: false) ?: null,
        ], fn ($v) => $v !== null);

        $result = app(EmbedTokenService::class)->issue($dashboard, $this->toolUser(), $payload);

        return [
            'token' => $result['token'],
            'jti' => $result['jti'] ?? null,
            'expiresIn' => $result['expiresIn'] ?? null,
            'expiresAt' => $result['expiresAt'] ?? null,
            'note' => 'The raw token is returned once and never again.',
        ];
    }
}
