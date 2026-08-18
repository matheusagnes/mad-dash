<?php

namespace App\Http\Controllers\Api\V1;

use App\Ai\Agents\StudioAssistant;
use App\Ai\AssistantContext;
use App\Exceptions\ApiException;
use App\Http\Controllers\ApiController;
use App\Models\User;
use App\Services\Ai\ByokKeyService;
use App\Support\ErrorCodes;
use App\Support\TenantContext;
use Illuminate\Http\Request;
use Illuminate\Support\Str;
use Illuminate\Validation\Rule;
use Laravel\Ai\Approvals\Decision;
use Laravel\Ai\Approvals\Decisions;
use Laravel\Ai\Models\Conversation;
use Symfony\Component\HttpFoundation\Response;

/**
 * POST /ai/chat — one turn of the Studio assistant, streamed back with the
 * Vercel AI SDK data protocol (SSE).
 *
 * BYOK: the provider key belongs to the signed-in USER and is injected into
 * the laravel/ai provider config for the duration of this request only —
 * drivers read `ai.providers.*.key` when they are resolved, which happens
 * inside prompt(). Nothing is ever written to env or shared between users.
 *
 * Conversations: laravel/ai's store does not authorize `continue()` and its
 * table only knows a polymorphic participant, so this controller owns both
 * halves of the check — it CREATES the conversation row itself (id, user,
 * title, organization_id) and verifies participant + organization before
 * resuming one. That also means the conversation id exists BEFORE the stream
 * starts, so it can ride out on the `X-Conversation-Id` header the dock reads
 * to keep a thread together (the SDK only reveals it after the stream ends).
 *
 * Failures raised before the first byte are ordinary JSON errors; only the
 * agent loop itself streams.
 */
class AiChatController extends ApiController
{
    private const MAX_MESSAGE_LENGTH = 8000;

    public function __construct(private readonly ByokKeyService $keys) {}

    public function chat(Request $request): Response
    {
        $data = $request->validate([
            'message' => ['required_without:decisions', 'string', 'max:'.self::MAX_MESSAGE_LENGTH],
            'decisions' => ['required_without:message', 'array', 'min:1'],
            'conversationId' => ['sometimes', 'nullable', 'string', 'max:36'],
            'context' => ['sometimes', 'array'],
            'context.route' => ['sometimes', 'nullable', 'string', 'max:200'],
            'context.dashboardUlid' => ['sometimes', 'nullable', 'string', 'max:26'],
            'context.datasetUlid' => ['sometimes', 'nullable', 'string', 'max:26'],
            'context.widgetUlid' => ['sometimes', 'nullable', 'string', 'max:26'],
            'provider' => ['sometimes', 'string', Rule::in(ByokKeyService::PROVIDERS)],
            'model' => ['sometimes', 'nullable', 'string', 'max:120'],
        ]);

        $user = $request->user();

        $provider = $this->resolveProvider($user, $data['provider'] ?? null);
        $key = $this->keys->get($user, $provider);

        if ($key === null) {
            throw new ApiException(
                ErrorCodes::AI_KEY_REQUIRED,
                'No api key stored for provider '.$provider.'. Configure one in the assistant settings.',
                422,
                ['provider' => $provider],
            );
        }

        $model = $this->resolveModel($user, $provider, $data['model'] ?? null);

        // Drivers read the key when the provider is resolved (inside stream()).
        config(["ai.providers.{$provider}.key" => $key]);

        $decisions = isset($data['decisions']) ? $this->decisions($data['decisions']) : null;
        $existing = $data['conversationId'] ?? null;

        // Resuming a paused run needs the conversation that holds the pending
        // approvals — there is nothing to approve in a brand new thread.
        if ($decisions !== null && ($existing === null || $existing === '')) {
            throw new ApiException(
                ErrorCodes::AI_CONVERSATION_NOT_FOUND,
                'Approval decisions must be sent with the conversationId they belong to.',
                404,
            );
        }

        $conversationId = $existing !== null && $existing !== ''
            ? $this->authorizedConversationId($user, $existing)
            : $this->startConversation($user, $data['message'] ?? '');

        // Names are resolved HERE (inside the org-scoped request) rather than
        // trusted from the client: the dock only ever sends ulids.
        $context = AssistantContext::fromArray($data['context'] ?? null)->withResolvedNames();

        $agent = (new StudioAssistant($user, $context))->continue($conversationId, $user);

        // Resuming an approval continues the assistant message that holds the
        // paused tool call: without a message id the Vercel encoder drops
        // every tool result whose CALL was streamed in the previous turn, so
        // the dock would never see the approved tool finish.
        $messageId = $decisions !== null ? (string) Str::uuid7() : null;

        $stream = $agent
            ->stream($decisions ?? (string) ($data['message'] ?? ''), provider: $provider, model: $model)
            ->usingVercelDataProtocol(messageId: $messageId)
            ->withinConversation($conversationId, $user);

        $response = $stream->toResponse($request);

        // The dock keys the thread off this header; `X-Accel-Buffering` stops
        // nginx from holding the SSE frames back.
        $response->headers->set('X-Conversation-Id', $conversationId);
        $response->headers->set('X-Accel-Buffering', 'no');
        $response->headers->set('Access-Control-Expose-Headers', 'X-Conversation-Id');

        return $response;
    }

    /**
     * Request choice > the first provider the user actually has a key for >
     * the install default. The key gate below turns an unusable choice into
     * `ai.key_required` rather than a silent fallback to someone else's model.
     */
    private function resolveProvider(User $user, ?string $requested): string
    {
        if ($requested !== null) {
            return $requested;
        }

        foreach (ByokKeyService::PROVIDERS as $provider) {
            if ($this->keys->has($user, $provider)) {
                return $provider;
            }
        }

        $default = (string) config('mad-dash.ai.default_provider', 'openrouter');

        return ByokKeyService::supports($default) ? $default : ByokKeyService::PROVIDERS[0];
    }

    /**
     * Request model > the user's stored default for this provider > the
     * install default. MiniMax direct speaks its own model ids
     * (`MiniMax-M2`), so an OpenRouter slug (`vendor/model`) inherited from
     * the config default is replaced by the first curated MiniMax model.
     */
    private function resolveModel(User $user, string $provider, ?string $requested): string
    {
        $model = $requested !== null && trim($requested) !== ''
            ? trim($requested)
            : ($this->keys->defaultModel($user, $provider) ?? (string) config('mad-dash.ai.default_model'));

        if ($provider === 'minimax' && ($model === '' || str_contains($model, '/'))) {
            $curated = (array) config('mad-dash.ai.minimax_models', []);
            $model = (string) ($curated[0]['id'] ?? 'MiniMax-M2');
        }

        return $model;
    }

    /**
     * Approval decisions arrive keyed by the tool-call id the stream reported.
     * A value may be a bare boolean or `{approved, reason}` (a rejection
     * reason is fed back to the model as the tool result).
     *
     * @param  array<string, mixed>  $decisions
     */
    private function decisions(array $decisions): Decisions
    {
        $map = [];

        foreach ($decisions as $id => $decision) {
            if (! is_string($id) || $id === '') {
                continue;
            }

            $approved = is_array($decision) ? ($decision['approved'] ?? false) : $decision;
            $reason = is_array($decision) && is_string($decision['reason'] ?? null)
                ? $decision['reason']
                : null;

            $map[$id] = filter_var($approved, FILTER_VALIDATE_BOOLEAN)
                ? Decision::approve()
                : Decision::reject($reason);
        }

        if ($map === []) {
            throw new ApiException(
                ErrorCodes::VALIDATION_FAILED,
                'No usable approval decisions were sent.',
                422,
                ['field' => 'decisions'],
            );
        }

        return Decisions::from($map);
    }

    /**
     * Creating the row here (instead of letting the SDK do it lazily at the
     * end of the turn) buys three things: the id is known before the first
     * streamed byte, the organization is recorded, and the extra "generate a
     * title" model call the SDK would make is avoided.
     */
    private function startConversation(User $user, string $message): string
    {
        $conversation = Conversation::query()->create([
            'id' => (string) Str::uuid7(),
            'organization_id' => app(TenantContext::class)->organizationId(),
            'participant_type' => Conversation::participantType($user),
            'participant_id' => Conversation::participantKey($user),
            'title' => Str::limit(trim($message) !== '' ? trim($message) : 'Nova conversa', 100, preserveWords: true),
        ]);

        return (string) $conversation->id;
    }

    /** Same participant AND same organization, or it does not exist for us. */
    private function authorizedConversationId(User $user, string $conversationId): string
    {
        $exists = Conversation::query()
            ->whereKey($conversationId)
            ->where('participant_type', Conversation::participantType($user))
            ->where('participant_id', Conversation::participantKey($user))
            ->where('organization_id', app(TenantContext::class)->organizationId())
            ->exists();

        if (! $exists) {
            throw new ApiException(
                ErrorCodes::AI_CONVERSATION_NOT_FOUND,
                'Conversation not found.',
                404,
                ['conversationId' => $conversationId],
            );
        }

        return $conversationId;
    }
}
