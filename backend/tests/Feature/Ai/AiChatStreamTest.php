<?php

namespace Tests\Feature\Ai;

use App\Ai\Agents\StudioAssistant;
use App\Models\Widget;
use App\Services\Ai\ByokKeyService;
use App\Services\Widgets\WidgetWriter;
use Laravel\Ai\Ai;
use Laravel\Ai\Responses\Data\ToolCall;
use Tests\ClientDatabaseTestCase;

/**
 * The wire contract the assistant dock parses: Vercel data-protocol parts for
 * tool calls, tool output and the approval pause that guards every delete.
 */
class AiChatStreamTest extends ClientDatabaseTestCase
{
    /** @return list<array<string, mixed>> the decoded protocol parts */
    private function parts(string $body): array
    {
        $parts = [];

        foreach (explode("\n", $body) as $line) {
            if (! str_starts_with($line, 'data: ') || trim($line) === 'data: [DONE]') {
                continue;
            }

            $decoded = json_decode(substr($line, 6), true);
            if (is_array($decoded)) {
                $parts[] = $decoded;
            }
        }

        return $parts;
    }

    private function chat(array $payload): array
    {
        $response = $this->postJson('/api/v1/ai/chat', $payload)->assertOk();

        return [$response, $this->parts($response->streamedContent())];
    }

    private function boot(): void
    {
        $this->actingAsOrgUser('owner');
        app(ByokKeyService::class)->set($this->user, 'openrouter', 'sk-or-v1-stream-key-abcd');
    }

    public function test_a_tool_call_streams_its_name_input_and_output(): void
    {
        $this->boot();
        $this->dataSource(['name' => 'Sales DB']);

        Ai::fakeAgent(StudioAssistant::class, [
            new ToolCall('call_list_1', 'list_data_sources', []),
            'Você tem 1 conector: Sales DB.',
        ]);

        [, $parts] = $this->chat(['message' => 'quais conectores existem?']);

        $types = array_column($parts, 'type');
        $this->assertContains('start', $types);
        $this->assertContains('tool-input-available', $types);
        $this->assertContains('tool-output-available', $types);

        $call = collect($parts)->firstWhere('type', 'tool-input-available');
        $this->assertSame('list_data_sources', $call['toolName']);
        $this->assertSame('call_list_1', $call['toolCallId']);

        $output = collect($parts)->firstWhere('type', 'tool-output-available');
        $this->assertSame('call_list_1', $output['toolCallId']);
        $this->assertStringContainsString('Sales DB', (string) $output['output']);
    }

    public function test_a_tool_result_carries_the_affected_ulid(): void
    {
        $this->boot();
        $this->seedSales();
        $dataSource = $this->dataSource();

        Ai::fakeAgent(StudioAssistant::class, [
            new ToolCall('call_create_1', 'create_widget', [
                'name' => 'Receita por país',
                'kind' => 'sql',
                'dataSourceUlid' => $dataSource->ulid,
                'spec' => json_encode([
                    'sql' => 'SELECT country, COUNT(*) AS n FROM customers GROUP BY country',
                    'map' => ['labelCol' => 'country', 'valueCol' => 'n'],
                    'display' => ['type' => 'bar'],
                ]),
            ]),
            'Widget criado.',
        ]);

        [, $parts] = $this->chat(['message' => 'crie um widget de clientes por país']);

        $output = collect($parts)->firstWhere('type', 'tool-output-available');
        $decoded = json_decode((string) $output['output'], true);

        $this->assertTrue($decoded['created']);
        $this->assertSame(Widget::query()->value('ulid'), $decoded['widget']['ulid']);
    }

    public function test_a_delete_pauses_the_stream_with_an_approval_request(): void
    {
        $this->boot();
        $this->seedSales();
        $widget = $this->makeWidget();

        Ai::fakeAgent(StudioAssistant::class, [
            new ToolCall('call_delete_1', 'delete_widget', ['widgetUlid' => $widget->ulid]),
            'Removido.',
        ]);

        [$response, $parts] = $this->chat(['message' => 'apague o widget']);

        $approval = collect($parts)->firstWhere('type', 'tool-approval-request');

        $this->assertNotNull($approval, 'The delete tool must pause for approval.');
        $this->assertSame('call_delete_1', $approval['approvalId']);
        $this->assertSame('call_delete_1', $approval['toolCallId']);
        $this->assertNotEmpty($approval['reason']);

        // Nothing was executed while the run is paused.
        $this->assertSame(1, Widget::query()->count());
        $this->assertNotEmpty($response->headers->get('X-Conversation-Id'));
    }

    /**
     * The SDK deliberately skips tool execution when a resume runs against a
     * FAKED gateway (ResumesToolApprovals::resumesAgainstRealGateway), so what
     * can be asserted here is the half this app owns: the `decisions` map the
     * dock posts back is translated into the SDK's Decision objects and
     * reaches the same conversation.
     */
    public function test_approving_a_pending_call_resumes_the_same_conversation(): void
    {
        $this->boot();
        $this->seedSales();
        $widget = $this->makeWidget();

        Ai::fakeAgent(StudioAssistant::class, [
            new ToolCall('call_delete_1', 'delete_widget', ['widgetUlid' => $widget->ulid]),
            'Widget removido.',
        ]);

        [$first] = $this->chat(['message' => 'apague o widget']);
        $conversationId = $first->headers->get('X-Conversation-Id');

        [$second] = $this->chat([
            'conversationId' => $conversationId,
            'decisions' => ['call_delete_1' => true],
        ]);

        $this->assertSame($conversationId, $second->headers->get('X-Conversation-Id'));

        Ai::assertAgentWasPrompted(
            StudioAssistant::class,
            fn ($prompt) => $prompt->approvalDecisions?->get('call_delete_1')?->isApproved() === true,
        );
    }

    public function test_a_rejection_carries_its_reason_back_to_the_model(): void
    {
        $this->boot();
        $this->seedSales();
        $widget = $this->makeWidget();

        Ai::fakeAgent(StudioAssistant::class, [
            new ToolCall('call_delete_1', 'delete_widget', ['widgetUlid' => $widget->ulid]),
            'Tudo bem, mantive o widget.',
        ]);

        [$first] = $this->chat(['message' => 'apague o widget']);

        $this->chat([
            'conversationId' => $first->headers->get('X-Conversation-Id'),
            'decisions' => ['call_delete_1' => ['approved' => false, 'reason' => 'o usuário desistiu']],
        ]);

        Ai::assertAgentWasPrompted(StudioAssistant::class, function ($prompt): bool {
            $decision = $prompt->approvalDecisions?->get('call_delete_1');

            return $decision?->isRejected() === true && $decision->result === 'o usuário desistiu';
        });

        $this->assertSame(1, Widget::query()->count());
    }

    public function test_the_conversation_records_the_turn(): void
    {
        $this->boot();

        Ai::fakeAgent(StudioAssistant::class, ['Olá! Como posso ajudar?']);

        [$response] = $this->chat(['message' => 'bom dia']);
        $conversationId = $response->headers->get('X-Conversation-Id');

        $show = $this->getJson("/api/v1/ai/conversations/{$conversationId}")->assertOk();

        $this->assertSame(['user', 'assistant'], array_column($show->json('data.messages'), 'role'));
        $this->assertSame('bom dia', $show->json('data.messages.0.content'));
        $this->assertSame('Olá! Como posso ajudar?', $show->json('data.messages.1.content'));
    }

    private function makeWidget(): Widget
    {
        return app(WidgetWriter::class)->create([
            'name' => 'Clientes por país',
            'kind' => 'sql',
            'dataSourceUlid' => $this->dataSource()->ulid,
            'spec' => [
                'sql' => 'SELECT country, COUNT(*) AS n FROM customers GROUP BY country',
                'map' => ['labelCol' => 'country', 'valueCol' => 'n'],
                'display' => ['type' => 'bar'],
            ],
        ]);
    }
}
