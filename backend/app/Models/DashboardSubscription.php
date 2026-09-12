<?php

namespace App\Models;

use App\Models\Concerns\BelongsToOrganization;
use App\Models\Concerns\BindsNotificationExecution;
use App\Models\Concerns\HasUlid;
use App\Models\Concerns\TracksDeleter;
use App\Services\Notifications\ScheduleWindow;
use App\Services\Notifications\SubscriptionDelivery;
use Carbon\CarbonImmutable;
use Illuminate\Database\Eloquent\Casts\Attribute;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;
use Illuminate\Database\Eloquent\Relations\BelongsToMany;
use Illuminate\Database\Eloquent\SoftDeletes;

/**
 * A recurring digest of one dashboard's PUBLISHED version, delivered to
 * inline email `recipients` and/or to notification `channels` (Slack, a
 * webhook, a saved mailbox list) — the two are additive, and at least one of
 * them must be present. The cadence
 * lives as its parts (kind + hour + weekday/monthday) in an IANA timezone —
 * ScheduleWindow turns them into instants and decides when a delivery is
 * owed. `last_sent_at` is the watermark; `created_at` stands in for it until
 * the first delivery, so creating a subscription never back-fires the
 * occurrence that already passed today.
 */
class DashboardSubscription extends Model
{
    use BelongsToOrganization;
    use BindsNotificationExecution;
    use HasUlid;
    use SoftDeletes;
    use TracksDeleter;

    /** Hard cap mirrored by the request validation. */
    public const MAX_RECIPIENTS = 20;

    /** Attachment formats a digest may carry (per widget, generated server-side). */
    public const ATTACHMENT_FORMATS = ['csv', 'xlsx'];

    /**
     * What the subscription delivers.
     *
     *  - `digest`  the dashboard's tables, exactly as they have always been.
     *  - `insight` the same render, run through a DETERMINISTIC anomaly
     *    detector, with an LLM narrating only what the detector flagged. The
     *    AI half is an enhancement: with no organization key configured the
     *    deterministic findings still ship.
     */
    public const MODE_DIGEST = 'digest';

    public const MODE_INSIGHT = 'insight';

    public const MODES = [self::MODE_DIGEST, self::MODE_INSIGHT];

    protected $fillable = [
        'organization_id', 'dashboard_id', 'mode', 'insight_json', 'recipients', 'attachments',
        'schedule_kind', 'hour', 'weekday', 'monthday', 'timezone', 'enabled', 'created_by',
    ];

    protected function casts(): array
    {
        return [
            'recipients' => 'array',
            'attachments' => 'array',
            'insight_json' => 'array',
            'hour' => 'integer',
            'weekday' => 'integer',
            'monthday' => 'integer',
            'enabled' => 'boolean',
            'execution_bound' => 'boolean',
            'run_as_user_id' => 'integer',
            'last_sent_at' => 'datetime',
            'last_delivery' => 'array',
        ];
    }

    /**
     * Days 29-31 do not exist in every month, and a monthly digest that
     * silently skips February is worse than one that lands on the 28th — so
     * anything above 28 is CLAMPED on write rather than rejected.
     */
    protected function monthday(): Attribute
    {
        return Attribute::make(
            set: fn (mixed $value) => $value === null ? null : max(1, min(28, (int) $value)),
        );
    }

    public function dashboard(): BelongsTo
    {
        return $this->belongsTo(Dashboard::class);
    }

    public function creator(): BelongsTo
    {
        return $this->belongsTo(User::class, 'created_by');
    }

    /**
     * Extra destinations (Slack, a webhook, a saved mailbox list). ADDITIVE to
     * `recipients`: a subscription may have addresses, channels or both, and
     * an install that never opens the channels screen keeps working unchanged.
     */
    public function channels(): BelongsToMany
    {
        return $this->belongsToMany(
            NotificationChannel::class,
            'dashboard_subscription_channels',
            'dashboard_subscription_id',
            'notification_channel_id',
        );
    }

    /** Does this subscription deliver an insight digest rather than tables? */
    public function isInsight(): bool
    {
        return $this->mode === self::MODE_INSIGHT;
    }

    /**
     * Insight knobs, defaulted. A null column means "the defaults", so a row
     * created before the column existed behaves like a fresh one.
     *
     * @return array{drill: bool}
     */
    public function insightOptions(): array
    {
        $stored = (array) ($this->insight_json ?? []);

        return ['drill' => (bool) ($stored['drill'] ?? true)];
    }

    /** @return list<string> */
    public function attachmentFormats(): array
    {
        return array_values(array_intersect(
            self::ATTACHMENT_FORMATS,
            array_map(strval(...), (array) ($this->attachments ?? [])),
        ));
    }

    /** `last_sent_at ?? created_at` — see the ScheduleWindow docblock. */
    public function watermark(): CarbonImmutable
    {
        return CarbonImmutable::instance($this->last_sent_at ?? $this->created_at ?? now());
    }

    public function isDue(ScheduleWindow $window, CarbonImmutable $now): bool
    {
        return $window->isDue(
            $this->schedule_kind,
            (int) $this->hour,
            $this->weekday,
            $this->monthday,
            (string) $this->timezone,
            $this->watermark(),
            $now,
        );
    }

    public function toApiArray(?ScheduleWindow $window = null): array
    {
        $window ??= app(ScheduleWindow::class);

        return [
            'ulid' => $this->ulid,
            'mode' => (string) ($this->mode ?: self::MODE_DIGEST),
            'insight' => $this->insightOptions(),
            'recipients' => array_values((array) ($this->recipients ?? [])),
            'channels' => $this->channels->pluck('ulid')->values()->all(),
            'attachments' => $this->attachmentFormats(),
            'scheduleKind' => $this->schedule_kind,
            'hour' => (int) $this->hour,
            'weekday' => $this->weekday,
            'monthday' => $this->monthday,
            'timezone' => $this->timezone,
            'enabled' => (bool) $this->enabled,
            'needsAccessReview' => $this->needsExecutionReview(),
            'lastSentAt' => $this->last_sent_at?->toIso8601String(),
            'delivery' => app(SubscriptionDelivery::class)->present($this),
            'nextRunAt' => $window->next(
                $this->schedule_kind,
                (int) $this->hour,
                $this->weekday,
                $this->monthday,
                (string) $this->timezone,
                CarbonImmutable::instance(now()),
            )->toIso8601String(),
            'createdAt' => $this->created_at?->toIso8601String(),
            'updatedAt' => $this->updated_at?->toIso8601String(),
        ];
    }
}
