<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Jobs\SendDashboardSubscription;
use App\Models\NotificationChannel;
use App\Services\Notifications\ChannelConfigValidator;
use App\Services\Notifications\ChannelDispatcher;
use App\Services\Notifications\NotificationMessage;
use App\Support\TenantContext;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

/**
 * CRUD + test delivery for an organization's notification channels.
 *
 * Access is deliberately split: every member may LIST channels (the
 * subscription and alert forms need the picker, and the list carries no
 * secret — see NotificationChannel::toApiArray), while creating, editing,
 * deleting and test-sending are admin actions. A channel is a credential and
 * an outbound egress point; it belongs with the people who manage the
 * organization, not with everyone who can build a widget.
 *
 * SECRETS — `config` goes in whole and never comes back. A generated webhook
 * signing secret is returned EXACTLY ONCE, in the response that created or
 * rotated it, the same contract as an API token: the product cannot show it
 * again, so the UI has to make the user copy it there and then.
 *
 * The test endpoint is the point of the whole screen. It performs a REAL
 * delivery (one attempt, no retry — a human is waiting) and answers 200 with
 * `{ok:false, error}` on failure rather than an error status: "your webhook
 * answered 404" is a result of the test, not a failure of the request, and
 * the UI renders it inline next to the channel.
 */
class NotificationChannelController extends ApiController
{
    public function __construct(
        private readonly ChannelConfigValidator $validator,
        private readonly ChannelDispatcher $dispatcher,
    ) {}

    public function index(): JsonResponse
    {
        $channels = NotificationChannel::query()
            ->orderBy('name')
            ->get();

        return $this->ok($channels->map(fn (NotificationChannel $channel) => $channel->toApiArray())->all());
    }

    public function store(Request $request): JsonResponse
    {
        $validated = $request->validate([
            'type' => ['required', 'string', 'in:'.implode(',', NotificationChannel::TYPES)],
            'name' => ['required', 'string', 'max:120'],
            'config' => ['required', 'array'],
            'enabled' => ['sometimes', 'boolean'],
        ]);

        $result = $this->validator->validate($validated['type'], (array) $validated['config']);

        $channel = NotificationChannel::create([
            'type' => $validated['type'],
            'name' => $validated['name'],
            'config' => $result['config'],
            'enabled' => (bool) ($validated['enabled'] ?? true),
            'created_by' => $request->user()?->id,
        ]);

        return $this->created($this->withSecret($channel, $result['secret']));
    }

    public function update(Request $request, string $channel): JsonResponse
    {
        $model = $this->channel($channel);

        $validated = $request->validate([
            'name' => ['sometimes', 'string', 'max:120'],
            'config' => ['sometimes', 'array'],
            'enabled' => ['sometimes', 'boolean'],
        ]);

        // The type is immutable: switching an email channel to Slack would
        // keep the subscriptions pointed at it while silently changing where
        // their data goes. Delete and recreate instead.
        $secret = null;

        if (array_key_exists('config', $validated)) {
            $result = $this->validator->validate((string) $model->type, (array) $validated['config'], $model->config());
            $model->config = $result['config'];
            $secret = $result['secret'];
        }

        if (array_key_exists('name', $validated)) {
            $model->name = $validated['name'];
        }

        if (array_key_exists('enabled', $validated)) {
            $model->enabled = (bool) $validated['enabled'];
        }

        $model->save();

        return $this->ok($this->withSecret($model, $secret));
    }

    public function destroy(string $channel): JsonResponse
    {
        // The pivots are ON DELETE CASCADE, so a subscription simply loses one
        // destination — it keeps its own recipients and its schedule.
        $this->channel($channel)->delete();

        return $this->noContent();
    }

    /** Real delivery, one attempt, reported inline. */
    public function test(string $channel, TenantContext $tenant): JsonResponse
    {
        $model = $this->channel($channel);
        $organization = $tenant->organization();
        $now = now();

        $message = new NotificationMessage(
            kind: NotificationMessage::KIND_TEST,
            title: (string) ($organization?->name ?? 'mad-dash'),
            url: SendDashboardSubscription::studioUrl('/settings'),
            generatedAt: $now->toDayDateTimeString().' UTC',
            generatedAtIso: $now->toIso8601String(),
            context: $organization === null ? [] : [
                'organization' => ['ulid' => $organization->ulid, 'name' => (string) $organization->name],
            ],
        );

        $result = $this->dispatcher->deliver($model, $message, force: true, maxAttempts: 1);

        return $this->ok([
            'ok' => $result->ok,
            'error' => $result->error,
            'channel' => $model->fresh()?->toApiArray(),
        ]);
    }

    /**
     * The API shape, plus a one-time `secret` when one was just generated.
     *
     * @return array<string, mixed>
     */
    private function withSecret(NotificationChannel $channel, ?string $secret): array
    {
        $payload = $channel->toApiArray();

        if ($secret !== null) {
            $payload['secret'] = $secret;
        }

        return $payload;
    }

    /** Tenant scope applies — a cross-tenant ulid is a 404, never a 403. */
    private function channel(string $ulid): NotificationChannel
    {
        return NotificationChannel::query()->where('ulid', $ulid)->firstOrFail();
    }
}
