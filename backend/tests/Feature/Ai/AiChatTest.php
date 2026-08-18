<?php

namespace Tests\Feature\Ai;

use App\Ai\Agents\StudioAssistant;
use App\Models\Dashboard;
use App\Models\DataSource;
use App\Models\Organization;
use App\Models\User;
use App\Models\Widget;
use App\Services\Ai\ByokKeyService;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Support\Str;
use Laravel\Ai\Ai;
use Laravel\Ai\Models\Conversation;
use Laravel\Sanctum\Sanctum;
use Tests\TestCase;

/**
 * The chat route: BYOK gating, provider/model resolution, conversation
 * ownership + organization scoping, and the SSE contract the dock parses.
 */
class AiChatTest extends TestCase
{
    use RefreshDatabase;

    private const KEY = 'sk-or-v1-test-key-9zzz';

    private function withKey(string $provider = 'openrouter', ?string $model = null): void
    {
        app(ByokKeyService::class)->set($this->user, $provider, self::KEY, $model);
    }

    private function fakeAssistant(array|string $responses = ['Pronto!']): void
    {
        Ai::fakeAgent(StudioAssistant::class, is_array($responses) ? $responses : [$responses]);
    }

    public function test_chat_requires_a_byok_key_for_the_resolved_provider(): void
    {
        $this->actingAsOrgUser('editor');

        $this->postJson('/api/v1/ai/chat', ['message' => 'oi'])
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'ai.key_required')
            ->assertJsonPath('error.details.provider', 'openrouter');
    }

    public function test_key_required_is_a_plain_json_error_not_an_sse_frame(): void
    {
        $this->actingAsOrgUser('editor');

        $response = $this->postJson('/api/v1/ai/chat', ['message' => 'oi'])->assertStatus(422);

        $this->assertStringContainsString('application/json', (string) $response->headers->get('Content-Type'));
        $this->assertStringNotContainsString('data:', $response->getContent());
    }

    public function test_a_faked_turn_streams_the_vercel_protocol(): void
    {
        $this->actingAsOrgUser('editor');
        $this->withKey();
        $this->fakeAssistant('Widget criado');

        $response = $this->postJson('/api/v1/ai/chat', ['message' => 'crie um widget'])->assertOk();

        $this->assertStringContainsString('text/event-stream', (string) $response->headers->get('Content-Type'));
        $this->assertSame('v1', $response->headers->get('x-vercel-ai-ui-message-stream'));
        $this->assertSame('no', $response->headers->get('X-Accel-Buffering'));

        $body = $response->streamedContent();
        $this->assertStringContainsString('"type":"start"', $body);
        $this->assertStringContainsString('data: [DONE]', $body);
    }

    public function test_the_response_carries_the_conversation_id_header_before_streaming(): void
    {
        $this->actingAsOrgUser('editor');
        $this->withKey();
        $this->fakeAssistant();

        $response = $this->postJson('/api/v1/ai/chat', ['message' => 'olá assistente'])->assertOk();

        $conversationId = $response->headers->get('X-Conversation-Id');

        $this->assertNotEmpty($conversationId);
        $this->assertStringContainsString(
            'X-Conversation-Id',
            (string) $response->headers->get('Access-Control-Expose-Headers'),
        );
        $this->assertDatabaseHas('agent_conversations', [
            'id' => $conversationId,
            'organization_id' => $this->organization->id,
            'participant_id' => $this->user->id,
        ]);
    }

    public function test_a_new_conversation_is_titled_from_the_first_message(): void
    {
        $this->actingAsOrgUser('editor');
        $this->withKey();
        $this->fakeAssistant();

        $response = $this->postJson('/api/v1/ai/chat', ['message' => 'quero um gráfico de vendas'])->assertOk();
        $response->streamedContent();

        $this->assertSame(
            'quero um gráfico de vendas',
            Conversation::query()->whereKey($response->headers->get('X-Conversation-Id'))->value('title'),
        );
    }

    public function test_continuing_a_conversation_reuses_its_id(): void
    {
        $this->actingAsOrgUser('editor');
        $this->withKey();
        $this->fakeAssistant(['Primeira', 'Segunda']);

        $first = $this->postJson('/api/v1/ai/chat', ['message' => 'oi'])->assertOk();
        $first->streamedContent();
        $conversationId = $first->headers->get('X-Conversation-Id');

        $second = $this->postJson('/api/v1/ai/chat', [
            'message' => 'e agora?',
            'conversationId' => $conversationId,
        ])->assertOk();
        $second->streamedContent();

        $this->assertSame($conversationId, $second->headers->get('X-Conversation-Id'));
        $this->assertSame(1, Conversation::query()->count());
    }

    public function test_a_conversation_of_another_user_is_a_404(): void
    {
        $this->actingAsOrgUser('editor');
        $this->withKey();
        $this->fakeAssistant();

        $stranger = User::factory()->create();
        $conversation = Conversation::query()->create([
            'id' => (string) Str::uuid7(),
            'organization_id' => $this->organization->id,
            'participant_type' => $stranger->getMorphClass(),
            'participant_id' => $stranger->id,
            'title' => 'Not yours',
        ]);

        $this->postJson('/api/v1/ai/chat', ['message' => 'oi', 'conversationId' => $conversation->id])
            ->assertStatus(404)
            ->assertJsonPath('error.code', 'ai.conversation_not_found');
    }

    public function test_a_conversation_from_another_organization_is_a_404(): void
    {
        $this->actingAsOrgUser('editor');
        $this->withKey();
        $this->fakeAssistant();

        $other = Organization::create(['name' => 'Other', 'slug' => 'other-'.fake()->unique()->lexify('????')]);
        $conversation = Conversation::query()->create([
            'id' => (string) Str::uuid7(),
            'organization_id' => $other->id,
            'participant_type' => $this->user->getMorphClass(),
            'participant_id' => $this->user->id,
            'title' => 'Elsewhere',
        ]);

        $this->postJson('/api/v1/ai/chat', ['message' => 'oi', 'conversationId' => $conversation->id])
            ->assertStatus(404)
            ->assertJsonPath('error.code', 'ai.conversation_not_found');
    }

    public function test_decisions_without_a_conversation_are_rejected(): void
    {
        $this->actingAsOrgUser('editor');
        $this->withKey();
        $this->fakeAssistant();

        $this->postJson('/api/v1/ai/chat', ['decisions' => ['call_1' => true]])
            ->assertStatus(404)
            ->assertJsonPath('error.code', 'ai.conversation_not_found');
    }

    public function test_a_body_without_message_or_decisions_is_invalid(): void
    {
        $this->actingAsOrgUser('editor');
        $this->withKey();

        $this->postJson('/api/v1/ai/chat', [])
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'validation.failed');
    }

    public function test_viewers_may_not_use_the_assistant(): void
    {
        $this->actingAsOrgUser('viewer');
        $this->withKey();
        $this->fakeAssistant();

        $this->postJson('/api/v1/ai/chat', ['message' => 'oi'])
            ->assertStatus(403)
            ->assertJsonPath('error.code', 'auth.forbidden');
    }

    public function test_chat_requires_authentication(): void
    {
        $this->postJson('/api/v1/ai/chat', ['message' => 'oi'])
            ->assertStatus(401)
            ->assertJsonPath('error.code', 'auth.unauthenticated');
    }

    public function test_an_unsupported_provider_is_rejected(): void
    {
        $this->actingAsOrgUser('editor');
        $this->withKey();

        $this->postJson('/api/v1/ai/chat', ['message' => 'oi', 'provider' => 'anthropic'])
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'validation.failed');
    }

    public function test_the_provider_falls_back_to_the_one_the_user_has_a_key_for(): void
    {
        $this->actingAsOrgUser('editor');
        $this->withKey('minimax');
        $this->fakeAssistant();

        // No key for openrouter (the install default) — minimax is picked.
        $this->postJson('/api/v1/ai/chat', ['message' => 'oi'])->assertOk();
    }

    public function test_minimax_never_inherits_an_openrouter_model_slug(): void
    {
        $this->actingAsOrgUser('editor');
        $this->withKey('minimax');
        $this->fakeAssistant();

        config(['mad-dash.ai.default_model' => 'minimax/minimax-m2']);

        $this->postJson('/api/v1/ai/chat', ['message' => 'oi', 'provider' => 'minimax'])->assertOk();

        Ai::assertAgentWasPrompted(
            StudioAssistant::class,
            fn ($prompt) => $prompt->model === 'MiniMax-M2',
        );
    }

    public function test_the_requested_model_wins_over_every_default(): void
    {
        $this->actingAsOrgUser('editor');
        $this->withKey('openrouter', 'anthropic/claude-3-haiku');
        $this->fakeAssistant();

        $this->postJson('/api/v1/ai/chat', ['message' => 'oi', 'model' => 'openai/gpt-4o-mini'])->assertOk();

        Ai::assertAgentWasPrompted(
            StudioAssistant::class,
            fn ($prompt) => $prompt->model === 'openai/gpt-4o-mini',
        );
    }

    public function test_the_stored_default_model_is_used_when_none_is_requested(): void
    {
        $this->actingAsOrgUser('editor');
        $this->withKey('openrouter', 'anthropic/claude-3-haiku');
        $this->fakeAssistant();

        $this->postJson('/api/v1/ai/chat', ['message' => 'oi'])->assertOk();

        Ai::assertAgentWasPrompted(
            StudioAssistant::class,
            fn ($prompt) => $prompt->model === 'anthropic/claude-3-haiku',
        );
    }

    public function test_the_page_context_reaches_the_agent_instructions(): void
    {
        $this->actingAsOrgUser('editor');
        $this->withKey();
        $this->fakeAssistant();

        $this->postJson('/api/v1/ai/chat', [
            'message' => 'adicione o widget aqui',
            'context' => ['route' => '/dashboards/abc/edit', 'dashboardUlid' => str_repeat('a', 26)],
        ])->assertOk();

        Ai::assertAgentWasPrompted(
            StudioAssistant::class,
            fn ($prompt) => str_contains((string) $prompt->agent->instructions(), str_repeat('a', 26))
                && str_contains((string) $prompt->agent->instructions(), '/dashboards/abc/edit'),
        );
    }

    public function test_the_context_ulids_are_resolved_to_display_names(): void
    {
        $this->actingAsOrgUser('editor');
        $this->withKey();
        $this->fakeAssistant();

        $dashboard = Dashboard::create(['name' => 'Sales Demo', 'slug' => 'sales-demo']);

        $this->postJson('/api/v1/ai/chat', [
            'message' => 'resuma este dashboard',
            'context' => ['route' => '/dashboards/'.$dashboard->ulid, 'dashboardUlid' => $dashboard->ulid],
        ])->assertOk();

        Ai::assertAgentWasPrompted(
            StudioAssistant::class,
            fn ($prompt) => str_contains(
                (string) $prompt->agent->instructions(),
                'Open dashboard: "Sales Demo" (ulid '.$dashboard->ulid.')',
            ),
        );
    }

    public function test_a_dashboard_from_another_organization_resolves_to_no_name(): void
    {
        $this->actingAsOrgUser('editor');
        $this->withKey();
        $this->fakeAssistant();

        $other = Organization::create(['name' => 'Other', 'slug' => 'other-'.fake()->unique()->lexify('????')]);
        $foreign = Dashboard::create([
            'organization_id' => $other->id,
            'name' => 'Segredo alheio',
            'slug' => 'segredo-alheio',
        ]);

        $this->postJson('/api/v1/ai/chat', [
            'message' => 'resuma este dashboard',
            'context' => ['dashboardUlid' => $foreign->ulid],
        ])->assertOk();

        Ai::assertAgentWasPrompted(
            StudioAssistant::class,
            fn ($prompt) => ! str_contains((string) $prompt->agent->instructions(), 'Segredo alheio')
                && str_contains((string) $prompt->agent->instructions(), 'Open dashboard: ulid '.$foreign->ulid),
        );
    }

    public function test_the_focused_widget_reaches_the_agent_instructions(): void
    {
        $this->actingAsOrgUser('editor');
        $this->withKey();
        $this->fakeAssistant();

        $dataSource = DataSource::create([
            'name' => 'Demo',
            'engine' => 'sqlite',
            'mode' => 'direct',
            'database' => ':memory:',
            'read_only' => true,
        ]);
        $widget = Widget::create([
            'data_source_id' => $dataSource->id,
            'kind' => 'sql',
            'name' => 'Receita por mês',
            'spec' => ['sql' => 'select 1', 'display' => ['type' => 'kpis']],
        ]);

        $this->postJson('/api/v1/ai/chat', [
            'message' => 'sobre este widget',
            'context' => ['widgetUlid' => $widget->ulid],
        ])->assertOk();

        Ai::assertAgentWasPrompted(
            StudioAssistant::class,
            fn ($prompt) => str_contains(
                (string) $prompt->agent->instructions(),
                'Focused widget: "Receita por mês" (ulid '.$widget->ulid.')',
            ),
        );
    }

    public function test_the_assistant_throttle_is_registered(): void
    {
        $this->actingAsOrgUser('editor');
        $this->withKey();
        $this->fakeAssistant(array_fill(0, 25, 'ok'));

        for ($i = 0; $i < 20; $i++) {
            $this->postJson('/api/v1/ai/chat', ['message' => 'oi '.$i])->assertOk();
        }

        $this->postJson('/api/v1/ai/chat', ['message' => 'mais um'])
            ->assertStatus(429)
            ->assertJsonPath('error.code', 'rate_limit.exceeded');
    }

    public function test_the_key_of_another_user_is_never_used(): void
    {
        $this->actingAsOrgUser('editor');
        $this->withKey();
        $this->fakeAssistant();

        $other = User::factory()->create(['current_organization_id' => $this->organization->id]);
        $this->organization->users()->attach($other->id, ['role' => 'editor', 'joined_at' => now()]);

        Sanctum::actingAs($other);

        $this->postJson('/api/v1/ai/chat', ['message' => 'oi'])
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'ai.key_required');
    }
}
