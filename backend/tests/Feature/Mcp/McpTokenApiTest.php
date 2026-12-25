<?php

namespace Tests\Feature\Mcp;

use App\Mcp\ToolCatalog;
use App\Models\Mcp\McpAccessLog;
use App\Models\Mcp\McpAccessToken;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Tests\TestCase;

/**
 * Settings › MCP — the screen that hands out gateway credentials.
 *
 * The rules under test: the secret is shown exactly once and never again,
 * writes are administrative, revoking keeps the audit trail, and one
 * organization's tokens are invisible to another.
 */
class McpTokenApiTest extends TestCase
{
    use RefreshDatabase;

    public function test_the_config_endpoint_describes_the_connection(): void
    {
        $this->actingAsOrgUser('editor');

        $data = $this->getJson('/api/v1/mcp/config')->assertOk()->json('data');

        // The path is what a client posts to; the org is what the token pins.
        $this->assertStringEndsWith('/mcp/v1', $data['url']);
        $this->assertSame($this->organization->ulid, $data['organization']['ulid']);
    }

    public function test_the_tool_catalog_marks_what_is_grantable_by_default(): void
    {
        $this->actingAsOrgUser('editor');

        $data = $this->getJson('/api/v1/mcp/tool-catalog')->assertOk()->json('data');

        $this->assertNotEmpty($data['tools']);
        $this->assertSame(ToolCatalog::defaultAllowed(), $data['defaultAllowed']);

        $destructive = array_values(array_filter($data['tools'], fn ($t) => $t['destructive']));
        $this->assertNotEmpty($destructive);
        $this->assertNotContains($destructive[0]['name'], $data['defaultAllowed']);
    }

    public function test_minting_returns_the_secret_exactly_once(): void
    {
        $this->actingAsOrgUser('admin');

        $created = $this->postJson('/api/v1/mcp/tokens', ['name' => 'Claude Code'])
            ->assertStatus(201)->json('data');

        $this->assertStringStartsWith(McpAccessToken::PREFIX, $created['token']);
        $this->assertSame('Claude Code', $created['name']);

        // Every later read has the prefix and nothing else.
        $listed = $this->getJson('/api/v1/mcp/tokens')->assertOk()->json('data');
        $this->assertCount(1, $listed);
        $this->assertArrayNotHasKey('token', $listed[0]);
        $this->assertSame($created['tokenPrefix'], $listed[0]['tokenPrefix']);
    }

    public function test_an_allowlist_is_stored_and_validated(): void
    {
        $this->actingAsOrgUser('admin');

        $this->postJson('/api/v1/mcp/tokens', [
            'name' => 'read only', 'allowedTools' => ['whoami', 'list_widgets'],
        ])->assertStatus(201)->assertJsonPath('data.allowedTools', ['whoami', 'list_widgets']);

        // A tool that does not exist cannot be granted.
        $this->postJson('/api/v1/mcp/tokens', ['name' => 'bogus', 'allowedTools' => ['drop_database']])
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'validation.failed');
    }

    public function test_writes_are_admin_only(): void
    {
        $this->actingAsOrgUser('editor');

        // An editor may LOOK — knowing the gateway exists is harmless.
        $this->getJson('/api/v1/mcp/tokens')->assertOk();

        // Minting hands an outside process the org's build rights.
        $this->postJson('/api/v1/mcp/tokens', ['name' => 'nope'])
            ->assertStatus(403)
            ->assertJsonPath('error.code', 'auth.forbidden');
    }

    public function test_revoking_hides_the_token_but_keeps_the_row(): void
    {
        $this->actingAsOrgUser('admin');
        $id = $this->postJson('/api/v1/mcp/tokens', ['name' => 'temp'])->json('data.id');

        $this->deleteJson("/api/v1/mcp/tokens/{$id}")->assertStatus(204);

        $this->assertEmpty($this->getJson('/api/v1/mcp/tokens')->json('data'));
        // The audit trail has to keep pointing at something.
        $this->assertDatabaseHas('mcp_access_tokens', ['id' => $id]);
        $this->assertNotNull(McpAccessToken::withoutGlobalScopes()->find($id)->revoked_at);
    }

    public function test_a_token_can_be_renamed_without_showing_its_secret_again(): void
    {
        $this->actingAsOrgUser('admin');
        $id = $this->postJson('/api/v1/mcp/tokens', ['name' => 'temp'])->json('data.id');

        $response = $this->patchJson("/api/v1/mcp/tokens/{$id}", ['name' => 'reporting'])->assertOk();

        $this->assertStringContainsString('"reporting"', $response->getContent());
        $this->assertStringNotContainsString('plain', strtolower($response->getContent()));
        $this->assertDatabaseHas('mcp_access_tokens', ['id' => $id, 'name' => 'reporting']);
    }

    public function test_a_revoked_token_cannot_be_edited_back_to_life(): void
    {
        $this->actingAsOrgUser('admin');
        $id = $this->postJson('/api/v1/mcp/tokens', ['name' => 'temp'])->json('data.id');
        $this->deleteJson("/api/v1/mcp/tokens/{$id}")->assertStatus(204);

        $this->patchJson("/api/v1/mcp/tokens/{$id}", ['name' => 'back'])->assertStatus(404);
    }

    public function test_tokens_are_scoped_to_their_organization(): void
    {
        $this->actingAsOrgUser('admin');
        $this->postJson('/api/v1/mcp/tokens', ['name' => 'mine'])->assertStatus(201);

        // A different organization sees none of it.
        $this->actingAsOrgUser('admin');
        $this->assertEmpty($this->getJson('/api/v1/mcp/tokens')->json('data'));
    }

    public function test_the_log_endpoint_returns_what_the_agent_called(): void
    {
        $this->actingAsOrgUser('admin');
        $id = $this->postJson('/api/v1/mcp/tokens', ['name' => 'logged'])->json('data.id');

        $token = McpAccessToken::withoutGlobalScopes()->find($id);
        McpAccessLog::record($token, 'run_sql', false, 12, 'sql.forbidden', ['sql' => 'DELETE']);

        $logs = $this->getJson("/api/v1/mcp/tokens/{$id}/logs")->assertOk()->json('data');

        $this->assertCount(1, $logs);
        $this->assertSame('run_sql', $logs[0]['tool']);
        $this->assertFalse($logs[0]['ok']);
        $this->assertSame('sql.forbidden', $logs[0]['errorCode']);
    }
}
