<?php

namespace App\Mcp\Tools;

use App\Support\TenantContext;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Mcp\Request;

/**
 * Orientation. The agent's first call: who it is acting as, in which
 * organization, with what role — so it knows up front whether it may publish,
 * and stops guessing at ulids it cannot see.
 */
class Whoami extends McpTool
{
    public function description(): string
    {
        return 'Who this connection acts as: user, organization and role. '
            .'Call this FIRST — the role decides which tools will work: viewer reads, '
            .'editor builds and publishes, admin deletes, owner is admin plus ownership. '
            .'Note a token ALSO carries its own tool allowlist, which can refuse a tool your role allows.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [];
    }

    protected function run(Request $request): array
    {
        $user = $this->toolUser();
        $organization = app(TenantContext::class)->organization();

        return [
            'user' => ['name' => $user->name, 'email' => $user->email],
            'organization' => $organization === null ? null : [
                'ulid' => $organization->ulid,
                'name' => $organization->name,
                'timezone' => $organization->timezone,
            ],
            'role' => $organization !== null ? $user->roleIn($organization) : null,
        ];
    }
}
