<?php

namespace App\Models;

use App\Models\Concerns\BelongsToOrganization;
use App\Models\Concerns\BindsNotificationExecution;
use App\Models\Concerns\HasUlid;
use App\Models\Concerns\TracksDeleter;
use App\Services\Notifications\AlertEvaluation;
use App\Services\Notifications\DeliveryAccess;
use Carbon\CarbonImmutable;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;
use Illuminate\Database\Eloquent\Relations\BelongsToMany;
use Illuminate\Database\Eloquent\SoftDeletes;

/**
 * A threshold watch on a numeric series or date-column age in a widget render.
 *
 * `metric_path` names the series: a result column for sql/model widgets, or a
 * chart series / KPI label for anything else — BlockMetrics is the authority
 * on numeric names, and DataAge on usable table date columns. `aggregation` folds the series to
 * a single number (first row by default — the common "one KPI row" shape) and
 * `operator`/`threshold` decide.
 *
 * `cooldown_minutes` is what keeps a persistently-true condition from mailing
 * every scheduler tick: after a trigger the alert stays quiet until the
 * cooldown elapses, regardless of how many evaluations happen in between.
 *
 * Destinations are inline `recipients` and/or notification `channels` (Slack,
 * a webhook, a saved mailbox list); both are additive and at least one must
 * be present.
 */
class WidgetAlert extends Model
{
    use BelongsToOrganization;
    use BindsNotificationExecution;
    use HasUlid;
    use SoftDeletes;
    use TracksDeleter;

    public const MAX_RECIPIENTS = 20;

    public const OPERATORS = ['gt', 'gte', 'lt', 'lte', 'eq'];

    public const AGGREGATIONS = ['first', 'max', 'min', 'sum', 'percent_change', 'age_hours'];

    protected $fillable = [
        'organization_id', 'widget_id', 'metric_path', 'operator', 'threshold',
        'aggregation', 'recipients', 'cooldown_minutes', 'enabled', 'created_by',
    ];

    /** Mirrors the column defaults so a freshly created model reads back whole. */
    protected $attributes = [
        'aggregation' => 'first',
        'cooldown_minutes' => 60,
        'enabled' => true,
    ];

    protected function casts(): array
    {
        return [
            'recipients' => 'array',
            'last_evaluation' => 'array',
            'threshold' => 'float',
            'last_value' => 'float',
            'cooldown_minutes' => 'integer',
            'enabled' => 'boolean',
            'execution_bound' => 'boolean',
            'run_as_user_id' => 'integer',
            'last_triggered_at' => 'datetime',
        ];
    }

    public function widget(): BelongsTo
    {
        return $this->belongsTo(Widget::class);
    }

    public function creator(): BelongsTo
    {
        return $this->belongsTo(User::class, 'created_by');
    }

    /**
     * Extra destinations for the notification (Slack, a webhook, a saved
     * mailbox list). ADDITIVE to `recipients` — see DashboardSubscription.
     */
    public function channels(): BelongsToMany
    {
        return $this->belongsToMany(
            NotificationChannel::class,
            'widget_alert_channels',
            'widget_alert_id',
            'notification_channel_id',
        );
    }

    /** Never triggered, or the cooldown window has fully elapsed. */
    public function isCooledDown(CarbonImmutable $now): bool
    {
        if ($this->last_triggered_at === null) {
            return true;
        }

        return CarbonImmutable::instance($this->last_triggered_at)
            ->addMinutes(max(0, (int) $this->cooldown_minutes))
            ->lessThanOrEqualTo($now);
    }

    public function toApiArray(): array
    {
        $showReading = app(DeliveryAccess::class)->canExposeReading($this);

        return [
            'ulid' => $this->ulid,
            'metricPath' => $this->metric_path,
            'operator' => $this->operator,
            'threshold' => (float) $this->threshold,
            'aggregation' => $this->aggregation,
            'recipients' => array_values((array) ($this->recipients ?? [])),
            'channels' => $this->channels->pluck('ulid')->values()->all(),
            'cooldownMinutes' => (int) $this->cooldown_minutes,
            'enabled' => (bool) $this->enabled,
            'needsAccessReview' => $this->needsExecutionReview(),
            'lastTriggeredAt' => $showReading ? $this->last_triggered_at?->toIso8601String() : null,
            'evaluation' => app(AlertEvaluation::class)->present($this),
            'lastValue' => ! $showReading || $this->last_value === null ? null : (float) $this->last_value,
            'createdAt' => $this->created_at?->toIso8601String(),
            'updatedAt' => $this->updated_at?->toIso8601String(),
        ];
    }
}
