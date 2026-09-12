<?php

namespace App\Http\Controllers\Api\V1;

use App\Exceptions\ApiException;
use App\Http\Controllers\ApiController;
use App\Models\Dashboard;
use App\Models\DashboardSubscription;
use App\Models\NotificationChannel;
use App\Services\Notifications\ScheduleWindow;
use App\Support\ErrorCodes;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\DB;

/**
 * CRUD for a dashboard's email subscriptions (M4).
 *
 * Listing is open to every org member (knowing a board is mailed out is not
 * privileged); creating, editing and deleting are editor+ actions, enforced
 * by the route middleware.
 *
 * Cadence validation is split in two on purpose: the SHAPE (kind in the enum,
 * hour in range, at most 20 valid addresses) is inline request validation and
 * fails as `validation.failed` with per-field rule keys, while the
 * CONSISTENCY of the cadence — weekly needs a weekday, monthly needs a day,
 * the timezone must be a real IANA identifier — is one domain error,
 * `subscription.schedule_invalid`, carrying the offending field. A client can
 * render the first inline and the second as a dialog-level message.
 *
 * Every write resolves the EFFECTIVE cadence (payload merged over the stored
 * row) before validating and persisting it, so a PATCH that flips
 * `scheduleKind` to weekly without sending a weekday is rejected rather than
 * silently stored half-configured.
 *
 * `monthday` is accepted up to 31 and CLAMPED to 28 by the model: every month
 * has a 28th, so a monthly digest can never silently skip February.
 *
 * DESTINATIONS — `recipients` (inline addresses) and `channels` (ULIDs of
 * organization-level NotificationChannels) are ADDITIVE and either may be
 * empty, but not both: a subscription with nowhere to deliver is
 * `notification.no_destination` rather than a row that runs every day and
 * does nothing. `attachments` (`csv`/`xlsx`) applies to the email deliveries.
 */
class DashboardSubscriptionController extends ApiController
{
    public function __construct(private readonly ScheduleWindow $window) {}

    public function index(string $dashboard): JsonResponse
    {
        $subscriptions = DashboardSubscription::query()
            ->with('channels:id,ulid')
            ->where('dashboard_id', $this->dashboard($dashboard)->id)
            ->orderByDesc('created_at')
            ->get();

        return $this->ok($subscriptions->map(fn (DashboardSubscription $s) => $s->toApiArray($this->window))->all());
    }

    public function store(Request $request, string $dashboard): JsonResponse
    {
        $model = $this->dashboard($dashboard);

        $effective = $this->effective($request, creating: true, stored: [
            'recipients' => [],
            'channels' => [],
            'attachments' => [],
            'timezone' => 'UTC',
            'enabled' => true,
        ]);

        $columns = array_merge(
            [
                'dashboard_id' => $model->id,
                'created_by' => $request->user()?->id,
                'recipients' => $effective['recipients'],
                'attachments' => $effective['attachments'],
                'timezone' => $effective['timezone'],
                'enabled' => (bool) $effective['enabled'],
            ],
            $this->mode($effective),
            $this->cadence($effective),
        );
        $channels = $this->channelIds($effective['channels']);
        $subscription = DB::transaction(function () use ($columns, $channels, $request): DashboardSubscription {
            $subscription = new DashboardSubscription($columns);
            $subscription->forceFill(['run_as_user_id' => $request->user()->id, 'execution_bound' => true])->save();
            $subscription->channels()->sync($channels);

            return $subscription;
        });

        return $this->created($subscription->load('channels:id,ulid')->toApiArray($this->window));
    }

    public function update(Request $request, string $dashboard, string $subscription): JsonResponse
    {
        $current = $this->subscription($this->dashboard($dashboard), $subscription);

        $effective = $this->effective($request, creating: false, stored: [
            'recipients' => array_values((array) ($current->recipients ?? [])),
            'channels' => $current->channels()->pluck('ulid')->all(),
            'attachments' => $current->attachmentFormats(),
            'mode' => (string) ($current->mode ?: DashboardSubscription::MODE_DIGEST),
            'insight' => $current->insightOptions(),
            'scheduleKind' => $current->schedule_kind,
            'hour' => (int) $current->hour,
            'weekday' => $current->weekday,
            'monthday' => $current->monthday,
            'timezone' => (string) $current->timezone,
            'enabled' => (bool) $current->enabled,
        ]);

        $columns = array_merge(
            [
                'recipients' => $effective['recipients'],
                'attachments' => $effective['attachments'],
                'timezone' => $effective['timezone'],
                'enabled' => (bool) $effective['enabled'],
            ],
            $this->mode($effective),
            $this->cadence($effective),
        );
        $channels = $this->channelIds($effective['channels']);
        DB::transaction(function () use ($current, $columns, $channels, $request): void {
            $current->fill($columns)->forceFill(['run_as_user_id' => $request->user()->id, 'execution_bound' => true, 'last_delivery' => null])->save();
            $current->channels()->sync($channels);
        });

        return $this->ok($current->load('channels:id,ulid')->toApiArray($this->window));
    }

    public function destroy(string $dashboard, string $subscription): JsonResponse
    {
        $this->subscription($this->dashboard($dashboard), $subscription)->delete();

        return $this->noContent();
    }

    /**
     * Request payload merged over `$stored`, shape-validated and then checked
     * for cadence consistency.
     *
     * @param  array<string, mixed>  $stored  current row values (defaults on create)
     * @return array<string, mixed>
     */
    private function effective(Request $request, bool $creating, array $stored): array
    {
        $required = $creating ? 'required' : 'sometimes';

        $validated = $request->validate([
            // Recipients are no longer the only destination (channels exist),
            // so the list may be empty — but a subscription with NO destination
            // at all is rejected below as `notification.no_destination`.
            'recipients' => ['sometimes', 'array', 'max:'.DashboardSubscription::MAX_RECIPIENTS],
            'recipients.*' => ['required', 'email:rfc', 'max:255'],
            'channels' => ['sometimes', 'array', 'max:'.$this->maxChannels()],
            'channels.*' => ['required', 'string', 'size:26'],
            'attachments' => ['sometimes', 'array', 'max:'.count(DashboardSubscription::ATTACHMENT_FORMATS)],
            'attachments.*' => ['required', 'string', 'in:'.implode(',', DashboardSubscription::ATTACHMENT_FORMATS)],
            // What the subscription delivers: the tables (digest, the default
            // and what every existing row is) or the AI insight report.
            'mode' => ['sometimes', 'string', 'in:'.implode(',', DashboardSubscription::MODES)],
            'insight' => ['sometimes', 'array'],
            'insight.drill' => ['sometimes', 'boolean'],
            'scheduleKind' => [$required, 'string', 'in:'.implode(',', ScheduleWindow::KINDS)],
            'hour' => [$required, 'integer', 'between:0,23'],
            'weekday' => ['sometimes', 'nullable', 'integer', 'between:0,6'],
            'monthday' => ['sometimes', 'nullable', 'integer', 'between:1,31'],
            'timezone' => ['sometimes', 'string', 'max:64'],
            'enabled' => ['sometimes', 'boolean'],
        ]);

        // Payload wins; anything absent falls back to the stored row. `sometimes`
        // means an omitted key is missing (not null), so the union is safe.
        $effective = $validated + $stored;
        $effective['recipients'] = array_values(array_unique((array) ($effective['recipients'] ?? [])));
        $effective['channels'] = array_values(array_unique((array) ($effective['channels'] ?? [])));
        $effective['attachments'] = array_values(array_intersect(
            DashboardSubscription::ATTACHMENT_FORMATS,
            (array) ($effective['attachments'] ?? []),
        ));

        if ($effective['recipients'] === [] && $effective['channels'] === []) {
            throw new ApiException(
                ErrorCodes::NOTIFICATION_NO_DESTINATION,
                'A subscription needs at least one email recipient or one notification channel.',
                422,
                ['field' => 'recipients'],
            );
        }

        $kind = (string) ($effective['scheduleKind'] ?? 'daily');

        if ($kind === 'weekly' && ($effective['weekday'] ?? null) === null) {
            throw $this->scheduleInvalid('weekday', 'A weekly subscription needs a weekday (0 = Sunday … 6 = Saturday).');
        }

        if ($kind === 'monthly' && ($effective['monthday'] ?? null) === null) {
            throw $this->scheduleInvalid('monthday', 'A monthly subscription needs a day of month (1-28; higher days are clamped).');
        }

        $timezone = (string) ($effective['timezone'] ?? 'UTC');

        if (! ScheduleWindow::isValidTimezone($timezone)) {
            throw $this->scheduleInvalid('timezone', "\"{$timezone}\" is not a valid IANA timezone identifier.");
        }

        return $effective;
    }

    /**
     * Delivery-mode columns. The insight knobs are stored for both modes so
     * flipping a subscription to `insight` and back does not lose the choice
     * the user already made about drilling.
     *
     * @return array<string, mixed>
     */
    private function mode(array $effective): array
    {
        $mode = (string) ($effective['mode'] ?? DashboardSubscription::MODE_DIGEST);
        $insight = (array) ($effective['insight'] ?? []);

        return [
            'mode' => in_array($mode, DashboardSubscription::MODES, true)
                ? $mode
                : DashboardSubscription::MODE_DIGEST,
            'insight_json' => ['drill' => (bool) ($insight['drill'] ?? true)],
        ];
    }

    /**
     * Cadence columns. The parts that do not belong to the kind are NULLED
     * rather than carried over: a subscription switched from weekly to daily
     * must not keep a stale weekday that would resurface on the next switch.
     *
     * @return array<string, mixed>
     */
    private function cadence(array $effective): array
    {
        $kind = (string) ($effective['scheduleKind'] ?? 'daily');

        return [
            'schedule_kind' => $kind,
            'hour' => (int) ($effective['hour'] ?? 8),
            'weekday' => $kind === 'weekly' ? (int) $effective['weekday'] : null,
            'monthday' => $kind === 'monthly' ? (int) $effective['monthday'] : null,
        ];
    }

    /**
     * ULIDs → primary keys, tenant-scoped. An unknown (or another
     * organization's) channel is a 404, never a silent no-op: a subscription
     * that quietly dropped a destination would be the worst kind of bug here.
     *
     * @param  list<string>  $ulids
     * @return list<int>
     */
    private function channelIds(array $ulids): array
    {
        if ($ulids === []) {
            return [];
        }

        $channels = NotificationChannel::query()->whereIn('ulid', $ulids)->get();

        if ($channels->count() !== count($ulids)) {
            $missing = array_values(array_diff($ulids, $channels->pluck('ulid')->all()));

            throw new ApiException(
                ErrorCodes::RESOURCE_NOT_FOUND,
                'Unknown notification channel.',
                404,
                ['channels' => $missing],
            );
        }

        return $channels->pluck('id')->all();
    }

    private function maxChannels(): int
    {
        return max(1, (int) config('mad-dash.notifications.max_channels', 10));
    }

    private function scheduleInvalid(string $field, string $message): ApiException
    {
        return new ApiException(
            ErrorCodes::SUBSCRIPTION_SCHEDULE_INVALID,
            $message,
            422,
            ['field' => $field],
        );
    }

    /** Tenant scope applies — a cross-tenant ulid is a 404, never a 403. */
    private function dashboard(string $ulid): Dashboard
    {
        return Dashboard::query()->where('ulid', $ulid)->firstOrFail();
    }

    /** Scoped to the dashboard too: a subscription of another board is a 404. */
    private function subscription(Dashboard $dashboard, string $ulid): DashboardSubscription
    {
        return DashboardSubscription::query()
            ->where('dashboard_id', $dashboard->id)
            ->where('ulid', $ulid)
            ->firstOrFail();
    }
}
