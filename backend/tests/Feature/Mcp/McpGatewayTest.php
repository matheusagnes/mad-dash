<?php

namespace Tests\Feature\Mcp;

use App\Mcp\Resources\WidgetSpecReference;
use App\Mcp\Servers\MadDashServer;
use App\Mcp\ToolCatalog;
use App\Mcp\Tools\McpTool;
use App\Models\Mcp\McpAccessLog;
use App\Models\Mcp\McpAccessToken;
use App\Models\Organization;
use App\Models\User;
use App\Services\Widgets\BlockBuilder;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Testing\TestResponse;
use Laravel\Mcp\Request;
use PHPUnit\Framework\Attributes\DataProvider;
use Tests\TestCase;

/**
 * The MCP Gateway's contract with an external agent.
 *
 * The assertions that matter are the boundaries, not the happy path: a token
 * must not reach a tool it was never granted, a revoked or expired token must
 * be indistinguishable from a made-up one, and every call must leave an audit
 * row — including the ones that failed.
 */
class McpGatewayTest extends TestCase
{
    use RefreshDatabase;

    private function token(?array $allowed = null, ?int $ttlDays = null, string $role = 'owner'): McpAccessToken
    {
        $this->actingAsOrgUser($role);

        return McpAccessToken::issueFor(
            $this->organization->id,
            $this->user->id,
            'test',
            $allowed,
            $ttlDays,
        );
    }

    // ------------------------------------------------------------- catalogue

    public function test_the_catalog_reflects_the_servers_own_tool_list(): void
    {
        $catalog = ToolCatalog::all();

        $this->assertSameSize(MadDashServer::toolClasses(), $catalog);
        $this->assertContains('whoami', array_column($catalog, 'name'));
        $this->assertContains('share_dashboard', array_column($catalog, 'name'));
    }

    public function test_destructive_tools_are_off_the_default_allowlist(): void
    {
        $default = ToolCatalog::defaultAllowed();

        foreach (ToolCatalog::all() as $tool) {
            if ($tool['destructive']) {
                $this->assertNotContains($tool['name'], $default, "{$tool['name']} must not be granted by default.");
            } else {
                $this->assertContains($tool['name'], $default);
            }
        }

        // The guard is worthless if nothing is actually marked destructive.
        $this->assertNotEmpty(array_filter(ToolCatalog::all(), fn ($t) => $t['destructive']));
    }

    public function test_every_tool_declares_a_known_role(): void
    {
        foreach (ToolCatalog::all() as $tool) {
            $this->assertContains($tool['minimumRole'], ['viewer', 'editor', 'admin', 'owner'], $tool['name']);
            $this->assertNotSame('', trim($tool['description']), "{$tool['name']} needs a description.");
        }
    }

    /**
     * A destructive tool that forgot to say so would be granted by default —
     * the single most expensive mistake available in this file.
     */
    public function test_delete_tools_are_marked_destructive(): void
    {
        foreach (MadDashServer::toolClasses() as $class) {
            if (str_starts_with(class_basename($class), 'Delete')) {
                /** @var class-string<McpTool> $class */
                $this->assertTrue($class::destructive(), "{$class} deletes but is not marked destructive.");
            }
        }
    }

    // ------------------------------------------------------------------ auth

    public function test_a_valid_token_reaches_a_tool(): void
    {
        $token = $this->token();

        $response = $this->postMcp($token->plainSecret, 'whoami');

        $response->assertOk();
        $this->assertStringContainsString($this->organization->ulid, $response->getContent());
    }

    /** @return list<array{string}> */
    public static function badCredentials(): array
    {
        return [
            'garbage' => ['mdmcp_'.str_repeat('0', 64)],
            'not a mcp token' => ['some-sanctum-token'],
            'empty' => [''],
        ];
    }

    #[DataProvider('badCredentials')]
    public function test_a_bad_credential_is_always_the_same_401(string $presented): void
    {
        $this->postMcp($presented, 'whoami')
            ->assertStatus(401)
            ->assertJsonPath('error.code', 'auth.unauthenticated');
    }

    public function test_a_revoked_or_expired_token_is_rejected_like_an_unknown_one(): void
    {
        $revoked = $this->token();
        $revoked->forceFill(['revoked_at' => now()])->save();

        $this->postMcp($revoked->plainSecret, 'whoami')
            ->assertStatus(401)
            ->assertJsonPath('error.code', 'auth.unauthenticated');

        $expired = $this->token();
        $expired->forceFill(['expires_at' => now()->subDay()])->save();

        $this->postMcp($expired->plainSecret, 'whoami')->assertStatus(401);
    }

    public function test_the_secret_is_never_stored_in_the_clear(): void
    {
        $token = $this->token();

        $this->assertDatabaseMissing('mcp_access_tokens', ['token_hash' => $token->plainSecret]);
        $this->assertSame(McpAccessToken::hashSecret($token->plainSecret), $token->fresh()->token_hash);
        $this->assertArrayNotHasKey('token', $token->toApiArray());
    }

    public function test_using_a_token_touches_last_used_at(): void
    {
        $token = $this->token();
        $this->assertNull($token->last_used_at);

        $this->postMcp($token->plainSecret, 'whoami')->assertOk();

        $this->assertNotNull($token->fresh()->last_used_at);
    }

    /** A token must die with its owner's membership, not outlive it. */
    public function test_a_token_whose_owner_left_the_organization_stops_working(): void
    {
        $token = $this->token();
        $this->organization->users()->detach($this->user->id);

        $this->postMcp($token->plainSecret, 'whoami')->assertStatus(401);
    }

    // ------------------------------------------------------------- allowlist

    public function test_a_tool_outside_the_allowlist_is_refused(): void
    {
        $token = $this->token(allowed: ['whoami']);

        $body = $this->callTool($token->plainSecret, 'list_data_sources');

        $this->assertTrue($body['isError'] ?? false);
        $this->assertStringContainsString('tool_not_allowed', $this->text($body));
    }

    public function test_a_granted_destructive_tool_is_reachable(): void
    {
        // The allowlist is the guard, not a ban: an admin who ticks the box
        // gets the tool.
        $token = $this->token(allowed: ['delete_widget']);

        $body = $this->callTool($token->plainSecret, 'delete_widget', [
            'widgetUlid' => 'nope', 'confirm' => true,
        ]);

        // It got PAST the allowlist and failed on the missing widget instead.
        $this->assertStringNotContainsString('tool_not_allowed', $this->text($body));
        $this->assertStringContainsString('resource.not_found', $this->text($body));
    }

    public function test_a_destructive_tool_still_needs_the_confirm_flag(): void
    {
        $token = $this->token(allowed: ['delete_dashboard']);

        $body = $this->callTool($token->plainSecret, 'delete_dashboard', ['dashboardUlid' => 'x']);

        $this->assertStringContainsString('confirm', $this->text($body));
    }

    // ------------------------------------------------------------------ role

    public function test_a_viewer_cannot_reach_an_editor_tool(): void
    {
        $token = $this->token(role: 'viewer');

        $body = $this->callTool($token->plainSecret, 'run_sql', [
            'dataSourceUlid' => 'x', 'sql' => 'SELECT 1',
        ]);

        $this->assertStringContainsString('auth.forbidden', $this->text($body));
        $this->assertStringContainsString('editor', $this->text($body));
    }

    // ----------------------------------------------------------------- audit

    public function test_every_call_leaves_an_audit_row_including_failures(): void
    {
        $token = $this->token(allowed: ['whoami']);

        $this->callTool($token->plainSecret, 'whoami');
        $this->callTool($token->plainSecret, 'run_sql', ['dataSourceUlid' => 'x', 'sql' => 'SELECT 1']);

        $logs = McpAccessLog::query()->orderBy('id')->get();

        $this->assertCount(2, $logs);
        $this->assertTrue($logs[0]->ok);
        $this->assertFalse($logs[1]->ok);
        $this->assertSame('run_sql', $logs[1]->tool);
        $this->assertNotNull($logs[1]->error_code);
    }

    public function test_the_audit_row_redacts_secrets_from_the_arguments(): void
    {
        $token = $this->token(allowed: ['whoami']);

        McpAccessLog::record($token, 'whoami', true, 1, null, [
            'password' => 'hunter2', 'apiKey' => 'sk-live', 'name' => 'fine',
        ]);

        $summary = (string) McpAccessLog::query()->latest('id')->first()->args_summary;

        $this->assertStringNotContainsString('hunter2', $summary);
        $this->assertStringNotContainsString('sk-live', $summary);
        $this->assertStringContainsString('fine', $summary);
    }

    // ------------------------------------------------------------- resources

    /**
     * The spec reference is what stops an agent inventing visualization types.
     * If a new one is added to the catalog and never documented, the agent
     * cannot discover it — so the doc must mention every single one.
     */
    public function test_the_widget_spec_reference_documents_every_visualization(): void
    {
        $markdown = (new WidgetSpecReference)
            ->handle(new Request)
            ->content()
            ->toArray()['text'] ?? '';

        foreach (BlockBuilder::TYPES as $type) {
            $this->assertStringContainsString($type, $markdown, "display.type `{$type}` is undocumented.");
        }
    }

    // ------------------------------------------------------------- multitenant

    public function test_a_token_cannot_see_another_organizations_resources(): void
    {
        $token = $this->token();

        $other = Organization::create(['name' => 'Other', 'slug' => 'other']);
        $stranger = User::factory()->create();
        $other->users()->attach($stranger->id, ['role' => 'owner', 'joined_at' => now()]);

        $body = $this->callTool($token->plainSecret, 'get_dashboard', ['dashboardUlid' => 'whatever']);

        $this->assertStringContainsString('resource.not_found', $this->text($body));
    }

    // --------------------------------------------------------------- helpers

    /** A raw MCP tools/call over HTTP, headers and all. */
    private function postMcp(string $secret, string $tool, array $arguments = []): TestResponse
    {
        return $this->withHeaders([
            'Authorization' => 'Bearer '.$secret,
            'MCP-Protocol-Version' => '2026-07-28',
            'Mcp-Method' => 'tools/call',
            'Mcp-Name' => $tool,
            'Accept' => 'application/json, text/event-stream',
        ])->postJson('/mcp/v1', [
            'jsonrpc' => '2.0',
            'id' => 1,
            'method' => 'tools/call',
            'params' => [
                '_meta' => [
                    'io.modelcontextprotocol/protocolVersion' => '2026-07-28',
                    'io.modelcontextprotocol/clientCapabilities' => [],
                    'io.modelcontextprotocol/clientInfo' => ['name' => 'test', 'version' => '1'],
                ],
                'name' => $tool,
                'arguments' => (object) $arguments,
            ],
        ]);
    }

    /** @return array<string, mixed> the JSON-RPC `result` */
    private function callTool(string $secret, string $tool, array $arguments = []): array
    {
        return $this->postMcp($secret, $tool, $arguments)->json('result') ?? [];
    }

    /** @param  array<string, mixed>  $result */
    private function text(array $result): string
    {
        return implode(' ', array_column($result['content'] ?? [], 'text'));
    }
}
