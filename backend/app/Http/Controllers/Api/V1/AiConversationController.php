<?php

namespace App\Http\Controllers\Api\V1;

use App\Exceptions\ApiException;
use App\Http\Controllers\ApiController;
use App\Models\User;
use App\Support\ErrorCodes;
use App\Support\TenantContext;
use Illuminate\Database\Eloquent\Builder;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Laravel\Ai\Models\Conversation;
use Laravel\Ai\Models\ConversationMessage;

/**
 * Assistant chat history. The laravel/ai tables carry no tenancy of their own,
 * so every query here is filtered by BOTH the polymorphic participant (the
 * signed-in user) and the `organization_id` the chat route stamps on the
 * conversation — a thread from another organization is a 404, never a 403.
 *
 * Messages are returned in storage order. `show` also replays the TOOL trail
 * (`tool_calls` / `tool_results`) so reopening a thread rebuilds the same
 * activity chips the stream drew live; `index` stays a cheap title list.
 */
class AiConversationController extends ApiController
{
    private const MAX_CONVERSATIONS = 50;

    private const MAX_MESSAGES = 200;

    public function index(Request $request): JsonResponse
    {
        $rows = $this->scoped($request->user())
            ->orderByDesc('updated_at')
            ->limit(self::MAX_CONVERSATIONS)
            ->get();

        return $this->ok($rows->map(fn (Conversation $conversation) => [
            'id' => $conversation->id,
            'title' => $conversation->title,
            'updatedAt' => $conversation->updated_at?->toIso8601String(),
        ])->values()->all());
    }

    public function show(Request $request, string $conversation): JsonResponse
    {
        $model = $this->scoped($request->user())->whereKey($conversation)->first();

        if ($model === null) {
            throw new ApiException(
                ErrorCodes::AI_CONVERSATION_NOT_FOUND,
                'Conversation not found.',
                404,
                ['conversationId' => $conversation],
            );
        }

        $messages = ConversationMessage::query()
            ->where('conversation_id', $model->id)
            ->orderBy('created_at')
            ->orderBy('id')
            ->limit(self::MAX_MESSAGES)
            ->get();

        return $this->ok([
            'id' => $model->id,
            'title' => $model->title,
            'updatedAt' => $model->updated_at?->toIso8601String(),
            'messages' => $messages->map(fn (ConversationMessage $message) => [
                'id' => $message->id,
                'role' => $message->role,
                'content' => (string) $message->content,
                'toolCalls' => $this->toolCalls($message),
                'toolResults' => $this->toolResults($message),
                'createdAt' => $message->created_at?->toIso8601String(),
            ])->values()->all(),
        ]);
    }

    /**
     * The SDK stores calls as
     * `[{id, name, arguments, result_id, reasoning_*}]` — the dock only needs
     * the first three (the chip label comes from `name`, the expandable body
     * from `arguments`).
     *
     * @return list<array{id: string, name: string, arguments: mixed}>
     */
    private function toolCalls(ConversationMessage $message): array
    {
        $calls = [];

        foreach ((array) ($message->tool_calls ?? []) as $call) {
            if (! is_array($call)) {
                continue;
            }

            $id = $this->id($call);

            if ($id === null) {
                continue;
            }

            $calls[] = [
                'id' => $id,
                'name' => is_string($call['name'] ?? null) ? $call['name'] : '',
                'arguments' => $call['arguments'] ?? null,
            ];
        }

        return $calls;
    }

    /**
     * Results are `[{id, name, arguments, result, result_id}]` where `result`
     * is the tool's JSON-encoded return value. It rides out verbatim: the dock
     * pretty-prints it, and re-decoding here would only guess at the shape.
     *
     * @return list<array{id: string, output: mixed}>
     */
    private function toolResults(ConversationMessage $message): array
    {
        $results = [];

        foreach ((array) ($message->tool_results ?? []) as $result) {
            if (! is_array($result)) {
                continue;
            }

            $id = $this->id($result);

            if ($id === null) {
                continue;
            }

            $results[] = [
                'id' => $id,
                'output' => $result['result'] ?? null,
            ];
        }

        return $results;
    }

    /**
     * Calls and results are matched on the call id. `result_id` is the SDK's
     * own back-reference and is used as the fallback when `id` is absent.
     *
     * @param  array<string, mixed>  $entry
     */
    private function id(array $entry): ?string
    {
        foreach (['id', 'result_id'] as $key) {
            $value = $entry[$key] ?? null;

            if (is_string($value) && $value !== '') {
                return $value;
            }
        }

        return null;
    }

    /** @return Builder<Conversation> */
    private function scoped(User $user): Builder
    {
        return Conversation::query()
            ->where('participant_type', Conversation::participantType($user))
            ->where('participant_id', Conversation::participantKey($user))
            ->where('organization_id', app(TenantContext::class)->organizationId());
    }
}
