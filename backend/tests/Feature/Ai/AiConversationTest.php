<?php

namespace Tests\Feature\Ai;

use App\Models\Organization;
use App\Models\User;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Support\Str;
use Laravel\Ai\Models\Conversation;
use Laravel\Ai\Models\ConversationMessage;
use Laravel\Sanctum\Sanctum;
use Tests\TestCase;

/**
 * Chat history endpoints. The laravel/ai tables have no tenancy of their own,
 * so these tests are the guard rail: a thread is only visible to the user who
 * had it, in the organization it happened in.
 */
class AiConversationTest extends TestCase
{
    use RefreshDatabase;

    private function conversation(
        ?User $participant = null,
        ?Organization $organization = null,
        string $title = 'Vendas por país',
    ): Conversation {
        return Conversation::query()->create([
            'id' => (string) Str::uuid7(),
            'organization_id' => ($organization ?? $this->organization)->id,
            'participant_type' => ($participant ?? $this->user)->getMorphClass(),
            'participant_id' => ($participant ?? $this->user)->id,
            'title' => $title,
        ]);
    }

    /**
     * @param  list<array<string, mixed>>  $toolCalls
     * @param  list<array<string, mixed>>  $toolResults
     */
    private function message(
        Conversation $conversation,
        string $role,
        string $content,
        array $toolCalls = [],
        array $toolResults = [],
    ): ConversationMessage {
        return ConversationMessage::query()->create([
            'id' => (string) Str::uuid7(),
            'conversation_id' => $conversation->id,
            'agent' => 'App\\Ai\\Agents\\StudioAssistant',
            'role' => $role,
            'content' => $content,
            'attachments' => [],
            'tool_calls' => $toolCalls,
            'tool_results' => $toolResults,
            'usage' => [],
            'meta' => [],
        ]);
    }

    public function test_the_index_lists_the_users_threads_newest_first(): void
    {
        $this->actingAsOrgUser('editor');

        $older = $this->conversation(title: 'Primeira');
        $older->forceFill(['updated_at' => now()->subDay()])->save();
        $newer = $this->conversation(title: 'Segunda');

        $response = $this->getJson('/api/v1/ai/conversations')->assertOk();

        $this->assertSame(
            [$newer->id, $older->id],
            array_column($response->json('data'), 'id'),
        );
        $this->assertSame('Segunda', $response->json('data.0.title'));
        $this->assertNotNull($response->json('data.0.updatedAt'));
    }

    public function test_the_index_hides_other_users_and_other_organizations(): void
    {
        $this->actingAsOrgUser('editor');
        $mine = $this->conversation(title: 'Minha');

        $stranger = User::factory()->create();
        $this->conversation($stranger, title: 'De outro usuário');

        $other = Organization::create(['name' => 'Other', 'slug' => 'other-'.fake()->unique()->lexify('????')]);
        $this->conversation($this->user, $other, 'De outra organização');

        $response = $this->getJson('/api/v1/ai/conversations')->assertOk();

        $this->assertSame([$mine->id], array_column($response->json('data'), 'id'));
    }

    public function test_show_returns_the_messages_in_order(): void
    {
        $this->actingAsOrgUser('editor');
        $conversation = $this->conversation();

        $this->message($conversation, 'user', 'crie um widget de vendas');
        $this->message($conversation, 'assistant', 'Widget criado com sucesso.');

        $response = $this->getJson("/api/v1/ai/conversations/{$conversation->id}")->assertOk();

        $this->assertSame($conversation->id, $response->json('data.id'));
        $this->assertSame(['user', 'assistant'], array_column($response->json('data.messages'), 'role'));
        $this->assertSame('crie um widget de vendas', $response->json('data.messages.0.content'));
        $this->assertNotNull($response->json('data.messages.0.createdAt'));
    }

    public function test_show_replays_the_tool_trail_of_a_message(): void
    {
        $this->actingAsOrgUser('editor');
        $conversation = $this->conversation();

        $this->message(
            $conversation,
            'assistant',
            'Encontrei uma conexão.',
            toolCalls: [[
                'id' => 'call_1',
                'name' => 'list_data_sources',
                'arguments' => [],
                'result_id' => 'call_1',
                'reasoning_id' => null,
            ]],
            toolResults: [[
                'id' => 'call_1',
                'name' => 'list_data_sources',
                'arguments' => [],
                'result' => '{"count":1}',
                'result_id' => 'call_1',
            ]],
        );

        $response = $this->getJson("/api/v1/ai/conversations/{$conversation->id}")->assertOk();

        $this->assertSame('call_1', $response->json('data.messages.0.toolCalls.0.id'));
        $this->assertSame('list_data_sources', $response->json('data.messages.0.toolCalls.0.name'));
        $this->assertSame([], $response->json('data.messages.0.toolCalls.0.arguments'));
        $this->assertSame('call_1', $response->json('data.messages.0.toolResults.0.id'));
        $this->assertSame('{"count":1}', $response->json('data.messages.0.toolResults.0.output'));
        // Reasoning bookkeeping the dock has no use for must not ride along.
        $this->assertArrayNotHasKey('reasoning_id', $response->json('data.messages.0.toolCalls.0'));
    }

    public function test_show_returns_empty_tool_arrays_for_a_plain_message(): void
    {
        $this->actingAsOrgUser('editor');
        $conversation = $this->conversation();
        $this->message($conversation, 'user', 'oi');

        $response = $this->getJson("/api/v1/ai/conversations/{$conversation->id}")->assertOk();

        $this->assertSame([], $response->json('data.messages.0.toolCalls'));
        $this->assertSame([], $response->json('data.messages.0.toolResults'));
    }

    public function test_show_drops_tool_entries_without_an_identifier(): void
    {
        $this->actingAsOrgUser('editor');
        $conversation = $this->conversation();

        $this->message(
            $conversation,
            'assistant',
            '',
            toolCalls: [['name' => 'orphan'], ['id' => 'call_2', 'name' => 'get_widget', 'arguments' => ['ulid' => 'W']]],
        );

        $response = $this->getJson("/api/v1/ai/conversations/{$conversation->id}")->assertOk();

        $this->assertCount(1, $response->json('data.messages.0.toolCalls'));
        $this->assertSame('call_2', $response->json('data.messages.0.toolCalls.0.id'));
    }

    public function test_show_refuses_another_users_conversation(): void
    {
        $this->actingAsOrgUser('editor');

        $stranger = User::factory()->create();
        $conversation = $this->conversation($stranger);

        $this->getJson("/api/v1/ai/conversations/{$conversation->id}")
            ->assertStatus(404)
            ->assertJsonPath('error.code', 'ai.conversation_not_found');
    }

    public function test_show_refuses_a_conversation_from_another_organization(): void
    {
        $this->actingAsOrgUser('editor');

        $other = Organization::create(['name' => 'Other', 'slug' => 'other-'.fake()->unique()->lexify('????')]);
        $conversation = $this->conversation($this->user, $other);

        $this->getJson("/api/v1/ai/conversations/{$conversation->id}")
            ->assertStatus(404)
            ->assertJsonPath('error.code', 'ai.conversation_not_found');
    }

    public function test_an_unknown_conversation_is_a_404(): void
    {
        $this->actingAsOrgUser('editor');

        $this->getJson('/api/v1/ai/conversations/'.Str::uuid7())
            ->assertStatus(404)
            ->assertJsonPath('error.code', 'ai.conversation_not_found');
    }

    public function test_viewers_may_not_read_the_history(): void
    {
        $this->actingAsOrgUser('viewer');

        $this->getJson('/api/v1/ai/conversations')
            ->assertStatus(403)
            ->assertJsonPath('error.code', 'auth.forbidden');
    }

    public function test_the_history_requires_authentication(): void
    {
        $this->getJson('/api/v1/ai/conversations')
            ->assertStatus(401)
            ->assertJsonPath('error.code', 'auth.unauthenticated');
    }

    public function test_a_second_member_of_the_same_org_sees_only_their_own(): void
    {
        $this->actingAsOrgUser('editor');
        $this->conversation(title: 'Minha');

        $colleague = User::factory()->create(['current_organization_id' => $this->organization->id]);
        $this->organization->users()->attach($colleague->id, ['role' => 'editor', 'joined_at' => now()]);

        Sanctum::actingAs($colleague);

        $this->getJson('/api/v1/ai/conversations')->assertOk()->assertJsonCount(0, 'data');
    }
}
