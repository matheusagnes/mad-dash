<?php

namespace App\Models;

use App\Models\Concerns\BelongsToOrganization;
use App\Models\Concerns\HasUlid;
use App\Models\Concerns\TracksDeleter;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;
use Illuminate\Database\Eloquent\Relations\BelongsToMany;
use Illuminate\Database\Eloquent\SoftDeletes;

/**
 * One reusable destination for notifications: a mailbox list, a Slack incoming
 * webhook, or an HTTP endpoint of your own.
 *
 * SECRETS — `config` holds the whole per-type payload and is stored with the
 * `encrypted:array` cast (APP_KEY, same treatment as a data source password).
 * It is in `$hidden` so no accidental `toJson()` can leak it, and the API only
 * ever serializes {@see toApiArray()}, which returns a REDACTED summary: the
 * host of a webhook URL, whether a secret is set — never the value. A user who
 * loses the URL rotates it; the product never shows it back.
 *
 * Config shapes:
 *   email    {"recipients": ["a@b.com", …]}
 *   slack    {"url": "https://hooks.slack.com/services/…"}
 *   webhook  {"url": "https://…", "secret": "…"}   secret optional but advised
 *
 * HEALTH — `last_delivery_at`, `last_error` and `last_error_at` are written by
 * the dispatcher after every attempt so the settings screen can say "working"
 * or "failing since Tuesday" without a log dive. `last_error` is always the
 * redacted message (Redactor), never a raw response body.
 */
class NotificationChannel extends Model
{
    use BelongsToOrganization;
    use HasUlid;
    use SoftDeletes;
    use TracksDeleter;

    public const TYPE_EMAIL = 'email';

    public const TYPE_SLACK = 'slack';

    public const TYPE_WEBHOOK = 'webhook';

    /** @var list<string> */
    public const TYPES = [self::TYPE_EMAIL, self::TYPE_SLACK, self::TYPE_WEBHOOK];

    /** Mirrors the per-notification recipient cap. */
    public const MAX_RECIPIENTS = 20;

    /** Stored errors are truncated — a provider can answer with a whole page. */
    public const MAX_ERROR_LENGTH = 500;

    protected $fillable = [
        'organization_id', 'type', 'name', 'config', 'enabled', 'created_by',
    ];

    /** The config is a credential: never serialized, only summarized. */
    protected $hidden = ['config'];

    protected $attributes = [
        'enabled' => true,
    ];

    protected function casts(): array
    {
        return [
            'config' => 'encrypted:array',
            'enabled' => 'boolean',
            'last_delivery_at' => 'datetime',
            'last_error_at' => 'datetime',
        ];
    }

    protected static function booted(): void
    {
        // Deleting a channel detaches it everywhere. The soft delete alone
        // would leave orphan pivot rows around that a later restore would
        // silently reconnect — a subscription must never regain a destination
        // its owner removed.
        //
        // That detachment is exactly why the trash carries a `channel.detached`
        // note: the channel IS restorable (its config is a credential the
        // product never shows back, so an accidental delete would otherwise
        // cost a webhook rotation), but it comes back wired to nothing.
        static::deleted(function (NotificationChannel $channel): void {
            $channel->subscriptions()->detach();
            $channel->alerts()->detach();
        });
    }

    public function creator(): BelongsTo
    {
        return $this->belongsTo(User::class, 'created_by');
    }

    public function subscriptions(): BelongsToMany
    {
        return $this->belongsToMany(
            DashboardSubscription::class,
            'dashboard_subscription_channels',
            'notification_channel_id',
            'dashboard_subscription_id',
        );
    }

    public function alerts(): BelongsToMany
    {
        return $this->belongsToMany(
            WidgetAlert::class,
            'widget_alert_channels',
            'notification_channel_id',
            'widget_alert_id',
        );
    }

    /** @return array<string, mixed> */
    public function config(): array
    {
        $config = $this->config;

        return is_array($config) ? $config : [];
    }

    /** Recipient list of an `email` channel (empty for every other type). */
    public function recipients(): array
    {
        return array_values(array_filter(
            (array) ($this->config()['recipients'] ?? []),
            fn (mixed $one) => is_string($one) && $one !== '',
        ));
    }

    public function url(): string
    {
        return (string) ($this->config()['url'] ?? '');
    }

    public function secret(): string
    {
        return (string) ($this->config()['secret'] ?? '');
    }

    /**
     * Wire shape. Deliberately asymmetric with the write payload: `config`
     * goes IN whole and comes back only as `summary` (+ `hasSecret`), because
     * an incoming-webhook URL is a bearer credential — showing it in a GET
     * would hand it to anyone who can read the settings page.
     */
    public function toApiArray(): array
    {
        return [
            'ulid' => $this->ulid,
            'type' => $this->type,
            'name' => $this->name,
            'enabled' => (bool) $this->enabled,
            'summary' => $this->summary(),
            'hasSecret' => $this->secret() !== '',
            // Mailbox lists are NOT secret inside the organization (the
            // summary already shows the first few), and hiding them would
            // mean retyping twenty addresses to add one. URLs and secrets
            // stay hidden — those are credentials, an address is not.
            'recipients' => $this->type === self::TYPE_EMAIL ? $this->recipients() : [],
            'recipientCount' => $this->type === self::TYPE_EMAIL ? count($this->recipients()) : 0,
            'lastDeliveryAt' => $this->last_delivery_at?->toIso8601String(),
            'lastError' => $this->last_error,
            'lastErrorAt' => $this->last_error_at?->toIso8601String(),
            'createdAt' => $this->created_at?->toIso8601String(),
            'updatedAt' => $this->updated_at?->toIso8601String(),
        ];
    }

    /**
     * One line a human recognizes the destination by, with nothing secret in
     * it: the mailbox list for email, the HOST (never the path — the path is
     * the credential) for slack and webhook.
     */
    public function summary(): string
    {
        if ($this->type === self::TYPE_EMAIL) {
            $recipients = $this->recipients();
            $shown = array_slice($recipients, 0, 3);
            $rest = count($recipients) - count($shown);

            return implode(', ', $shown).($rest > 0 ? " +{$rest}" : '');
        }

        $host = parse_url($this->url(), PHP_URL_HOST);

        return is_string($host) ? $host : '';
    }

    /** Marks a successful delivery; clears any stored failure. */
    public function markDelivered(): void
    {
        $this->forceFill([
            'last_delivery_at' => now(),
            'last_error' => null,
            'last_error_at' => null,
        ])->save();
    }

    /** Marks a hard failure. The message is expected to be redacted already. */
    public function markFailed(string $message): void
    {
        $this->forceFill([
            'last_error' => mb_substr($message, 0, self::MAX_ERROR_LENGTH),
            'last_error_at' => now(),
        ])->save();
    }
}
