<?php

namespace Tests\Feature;

use App\Ai\Tools\ProbeDatasetSql;
use App\Exceptions\ApiException;
use App\Models\DataSource;
use App\Models\Mcp\McpAccessToken;
use App\Models\QueryRun;
use App\Models\User;
use App\Services\Access\RowConnectionPolicy;
use App\Services\Query\SqlProbeRunner;
use Illuminate\Support\Facades\Auth;
use Laravel\Ai\Tools\Request as ToolRequest;
use Laravel\Sanctum\Sanctum;
use Tests\ClientDatabaseTestCase;

class ScopedSqlToolsTest extends ClientDatabaseTestCase
{
    private DataSource $source;

    private User $editor;

    protected function setUp(): void
    {
        parent::setUp();
        $this->seedSales();
        $this->actingAsOrgUser();
        $this->source = $this->dataSource();
        $this->source->forceFill(['row_security_enabled' => true,
            'row_security_connection_hash' => app(RowConnectionPolicy::class)->fingerprint($this->source)])->save();
        $this->editor = User::factory()->create(['current_organization_id' => $this->organization->id]);
        $this->organization->users()->attach($this->editor->id, ['role' => 'editor']);
    }

    public function test_http_and_ai_sql_probes_refuse_restricted_people_after_an_admin_query(): void
    {
        $args = ['dataSourceUlid' => $this->source->ulid, 'sql' => 'SELECT * FROM customers'];
        $admin = json_decode((new ProbeDatasetSql($this->user))->handle(new ToolRequest($args, 'admin')), true);
        $this->assertCount(4, $admin['sampleRows']);
        $runs = QueryRun::count();
        Sanctum::actingAs($this->editor);
        $this->postJson('/api/v1/datasources/'.$this->source->ulid.'/query', ['sql' => $args['sql']])
            ->assertForbidden()->assertJsonPath('error.details.reason', 'row_scope_prepared_query_required');
        $result = json_decode((new ProbeDatasetSql($this->editor))->handle(new ToolRequest($args, 'editor')), true);
        $this->assertSame('auth.forbidden', $result['error']['code']);
        $this->assertArrayNotHasKey('sampleRows', $result);
        $this->assertSame($runs, QueryRun::count());
    }

    public function test_sql_probe_cannot_substitute_the_authenticated_administrator_for_its_explicit_editor(): void
    {
        $this->expectException(ApiException::class);
        app(SqlProbeRunner::class)->probe($this->source, 'SELECT * FROM customers', [], $this->editor);
    }

    public function test_explicit_admin_service_context_works_without_a_browser_session(): void
    {
        Auth::forgetGuards();
        $result = app(SqlProbeRunner::class)->probe($this->source, 'SELECT * FROM customers', [], $this->user);
        $this->assertCount(4, $result['rows']);
    }

    public function test_mcp_sql_tool_uses_its_token_identity_and_refuses_restricted_reads(): void
    {
        $token = McpAccessToken::issueFor($this->organization->id, $this->editor->id, 'Scoped SQL', ['run_sql'], null);
        Auth::forgetGuards();
        $response = $this->withHeaders(['Authorization' => 'Bearer '.$token->plainSecret,
            'MCP-Protocol-Version' => '2026-07-28', 'Mcp-Method' => 'tools/call', 'Mcp-Name' => 'run_sql',
            'Accept' => 'application/json, text/event-stream'])->postJson('/mcp/v1', [
                'jsonrpc' => '2.0', 'id' => 1, 'method' => 'tools/call', 'params' => [
                    '_meta' => ['io.modelcontextprotocol/protocolVersion' => '2026-07-28',
                        'io.modelcontextprotocol/clientCapabilities' => [],
                        'io.modelcontextprotocol/clientInfo' => ['name' => 'test', 'version' => '1']],
                    'name' => 'run_sql', 'arguments' => ['dataSourceUlid' => $this->source->ulid, 'sql' => 'SELECT * FROM customers'],
                ],
            ])->assertOk();
        $this->assertStringContainsString('row_scope_prepared_query_required', $response->getContent());
        $this->assertStringNotContainsString('José', $response->getContent());
        $this->assertSame(0, QueryRun::count());
    }
}
